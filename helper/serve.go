package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bytesos/phone/link"
)

const (
	agreeTime = 2 * time.Minute  // so long a person at the computer can think about scripts
	askTime   = 15 * time.Minute // Microsoft's list of updates can take long, so can counting files
	fixTime   = 8 * time.Hour    // a full search for viruses can take most of it
	planTime  = 10 * time.Minute // so long a person can think before the yes
	mostOpen  = 20               // plans that wait for a yes
)

var lookTime = 2 * time.Minute // no look takes longer. Only a test changes it

// helper is one visit at one computer
type helper struct {
	c       computer
	now     func() time.Time
	show    func(string) // on the computer's own screen: everything that happens
	found   []link.Found // the newest finding of each look
	done    []link.Done
	undo    map[int]func(context.Context, func(int, string)) result
	plans   map[string]waiting
	busy    atomic.Bool // a repair is running
	leaving atomic.Bool // somebody wants the helper to end after it

	points      int                        // restore points made in this visit
	deep        bool                       // the looks also say exact numbers and versions, see everything.go
	scripts     bool                       // somebody at this computer has allowed scripts for this visit, see script.go
	covered     bool                       // there is a restore point from before the first script
	agree       func(context.Context) bool // asks that person. nil: there is nobody to ask
	names       []string                   // to take out of texts, see findNames
	named       time.Time                  // when they were looked for
	allNames    bool                       // Windows has answered all of it
	proposals   int                        // so that the window can say which one got the yes
	halt        atomic.Pointer[func()]     // ends what may be ended in the middle, or between two steps
	scriptsBack map[int]link.Script        // what takes a script back

	last  context.Context // ends when Windows ends the helper, see rescue.go
	hurry func()
	guard sync.Mutex
	kept  []string // folders for the way back, gone when the helper ends
	held  map[int]func()
	holds int
}

type waiting struct {
	plan
	number int
	until  time.Time
}

func newHelper(c computer, show func(string)) *helper {
	last, hurry := context.WithCancel(context.Background())
	return &helper{c: c, now: time.Now, show: show, last: last, hurry: hurry, undo: map[int]func(context.Context, func(int, string)) result{},
		plans: map[string]waiting{}, held: map[int]func(){}, scriptsBack: map[int]link.Script{}}
}

// serve does what the phone asks for, one thing after the other, until the phone
// says goodbye or is pulled out. A look is then broken off. A repair that has
// begun is finished first: half a repair is worse than none.
func (h *helper) serve(l *link.Link) error {
	asks, gone, over := make(chan link.Ask), make(chan error, 1), make(chan bool)
	defer close(over)
	go func() {
		for {
			var a link.Ask
			if err := l.Receive(&a); err != nil {
				gone <- err
				return
			}
			select {
			case asks <- a:
			case <-over:
				return
			}
		}
	}()
	var running, fixing bool
	stop := func() {}
	finished := make(chan link.Answer)
	leave := func(err error) error {
		stop()
		if running {
			if fixing {
				h.show("The phone is gone. I finish what I have begun, then I end.")
			}
			<-finished
		}
		return err
	}
	for {
		select {
		case b := <-finished:
			running, fixing = false, false // before the phone knows, because it may ask the next thing at once
			if err := l.Send(b); err != nil {
				l.Send(link.Answer{N: b.N, Kind: "answer", Why: link.NotSent})
			}
			if h.leaving.Load() {
				return leave(nil)
			}
		case err := <-gone:
			return leave(err)
		case a := <-asks:
			switch a.Do {
			case "still there":
				l.Send(link.Answer{N: a.N, Kind: a.Do})
				continue
			case "stop": // the answer comes from the look itself
				stop()
				continue
			case "end":
				return leave(nil)
			}
			if running {
				l.Send(link.Answer{N: a.N, Kind: "answer", Why: "I am still busy with something else"})
				continue
			}
			// A look can be broken off at any time. A repair ends early only where that
			// does no harm, and a list of steps between two of them: that is what halt
			// is for.
			most := map[string]time.Duration{"plan": askTime, "steps": askTime, "everything": askTime, "scripts": agreeTime, "yes": fixTime}[a.Do]
			if most == 0 {
				most = lookTime
			}
			ctx, cancel := context.WithTimeout(context.Background(), most)
			halt, halted := context.WithCancel(ctx)
			running, stop = true, cancel
			if a.Do == "yes" {
				fixing, stop = !h.plans[a.Plan].breakable, halted
				end := func() { halted() }
				h.halt.Store(&end)
			}
			go func() {
				b := h.answer(ctx, halt, a, h.steps(l, a.N), func(b link.Answer) {
					b.N, b.Kind = a.N, "part"
					b.Clean()
					if l.Send(b) != nil && b.Done != nil { // too long: without what is less important
						b.Done.Check, b.Done.Output = nil, ""
						l.Send(b)
					}
				})
				h.halt.Store(nil)
				halted()
				cancel()
				b.N, b.Kind = a.N, "answer"
				b.Clean()
				finished <- b
			}()
		}
	}
}

// steps tells the phone how far a repair is, but not more often than somebody reads
func (h *helper) steps(l *link.Link, n int) func(int, string) {
	var last time.Time
	line, at := "", -1
	return func(percent int, s string) {
		if s == line && (percent == at || time.Since(last) < 2*time.Second) {
			return
		}
		if s != line {
			h.show("  " + s)
		}
		last, line, at = time.Now(), s, percent
		a := link.Answer{N: n, Kind: "step", Percent: percent, Line: s}
		a.Clean()
		l.Send(a)
	}
}

func (h *helper) answer(ctx, halt context.Context, a link.Ask, step func(int, string), part func(link.Answer)) (b link.Answer) {
	defer func() {
		if e := recover(); e != nil { // what a computer says can always be stranger than expected
			b = link.Answer{Why: "Something unexpected happened in the helper"}
			h.show(fmt.Sprintf("  Unexpected: %v", e))
		}
	}()
	switch a.Do {
	case "list":
		for _, x := range actions {
			b.Actions = append(b.Actions, x.Action)
		}
	case "look":
		x := find(a.Name, false)
		if x == nil || len(a.With) > 0 {
			return link.Answer{Why: "I have no such look"}
		}
		h.show("Looking: " + x.Does)
		f := h.look(ctx, x)
		switch ctx.Err() {
		case nil:
		case context.DeadlineExceeded:
			return link.Answer{Why: "Windows did not answer in time"}
		default:
			return link.Answer{Why: "The look was broken off"}
		}
		b.Found = &f
	case "everything":
		h.show("Gathering everything about this computer that a larger model may need. The phone shows it before it goes anywhere.")
		h.everything(ctx, step, func(f link.Found) { part(link.Answer{Found: &f}) })
		if ctx.Err() != nil {
			return link.Answer{Why: "It was broken off, or took too long"}
		}
	case "scripts":
		if !h.scripts && (h.agree == nil || !h.agree(ctx)) {
			h.show("Scripts stay off.")
			return link.Answer{Why: "Nobody at the computer has allowed scripts"}
		}
		h.scripts = true
		h.show("Scripts are allowed until I end. Each one is shown here and needs its own yes on the phone.")
	case "plan", "steps", "script":
		p, err := h.plan(ctx, a)
		if ctx.Err() == context.DeadlineExceeded {
			err = errors.New("Windows did not answer in time")
		}
		if err != nil {
			return link.Answer{Why: h.hideName(err.Error())}
		}
		for id, w := range h.plans {
			if h.now().After(w.until) {
				delete(h.plans, id)
			}
		}
		if len(h.plans) >= mostOpen {
			return link.Answer{Why: "Too many plans are waiting for a yes"}
		}
		p.ID = strings.ToLower(rand.Text()[:12])
		for _, q := range append(p.Steps, p.Plan) {
			h.hideNames(q.Lines)
		}
		h.proposals++
		h.plans[p.ID] = waiting{p, h.proposals, h.now().Add(planTime)}
		h.show(fmt.Sprintf("Proposal %d from the phone, nothing is done yet: %s", h.proposals, title(p.Name)))
		h.showPlan(p.Plan)
		b.Plan = &p.Plan
	case "yes":
		w, ok := h.plans[a.Plan]
		delete(h.plans, a.Plan) // one yes, one time
		if !ok || h.now().After(w.until) {
			return link.Answer{Why: "This plan is not valid any more. Ask for a new one"}
		}
		h.show(fmt.Sprintf("A yes on the phone to proposal %d: %s", w.number, title(w.Name)))
		var d link.Done
		if w.list != nil {
			d = h.oneByOne(ctx, halt, w.plan, step, func(d link.Done) { part(link.Answer{Done: &d}) })
		} else {
			d = h.carryOut(ctx, halt, w.plan, step)
		}
		b.Done = &d
	default:
		b.Why = "I do not know what that means"
	}
	return
}

// plan says what would be done, for one repair, a list of steps or a script
func (h *helper) plan(ctx context.Context, a link.Ask) (p plan, err error) {
	switch a.Do {
	case "steps":
		return h.planList(ctx, a.Steps)
	case "script":
		if a.Script == nil {
			return p, errors.New("There is no script")
		}
		return h.planScript(*a.Script, "script")
	}
	x := find(a.Name, true)
	if x == nil {
		return p, errors.New("I have no such repair")
	}
	if err := h.check(x, a.With); err != nil {
		return p, err
	}
	p, err = x.plan(h, ctx, a.With)
	if p.Name == "" {
		p.Name = x.Name
	}
	return
}

// showPlan puts the whole proposal on this computer's screen too, whatever the
// phone shows
func (h *helper) showPlan(p link.Plan) {
	tell := func(p link.Plan, in string) {
		for _, l := range slices.Concat(p.Lines, p.Screen) {
			h.show(in + link.Clean(l, link.MaxLine))
		}
		if p.Script != nil {
			h.show(in + "Word for word:")
			for _, l := range strings.Split(p.Script.Text, "\n") { // plain letters only, see link.Script
				h.show(in + "| " + l)
			}
		}
		if p.Back != "" {
			h.show(in + "Way back: " + link.Clean(p.Back, link.MaxLine))
		}
	}
	tell(p, "  ")
	for i, s := range p.Steps {
		what := title(s.Name)
		if s.Look {
			what = "only a look, " + s.Name
		}
		h.show(fmt.Sprintf("  %d. %s", i+1, what))
		tell(s, "     ")
	}
}

func title(name string) string {
	if x := find(name, true); x != nil {
		return x.Does
	}
	return map[string]string{"steps": "several steps, one after the other", "script": "A SCRIPT THAT A MODEL HAS WRITTEN"}[name]
}

func (h *helper) look(ctx context.Context, x *action) link.Found {
	f := x.look(h, ctx).Found
	if f.What = x.Name; ctx.Err() != nil {
		return f
	}
	f.Clean()
	h.hideNames(f.Lines)
	h.hideNames(f.More)
	for i := range f.Items {
		f.Items[i].Text = h.hideName(f.Items[i].Text)
	}
	f.Clean() // once more: a line may have become longer
	if i := slices.IndexFunc(h.found, func(o link.Found) bool { return o.What == f.What }); i >= 0 {
		h.found[i] = f
	} else {
		h.found = append(h.found, f)
	}
	return f
}

// check lets only values through that the action itself offers
func (h *helper) check(x *action, with map[string]string) error {
	if len(with) != len(x.Values) {
		return errors.New("The values do not fit this repair")
	}
	for _, v := range x.Values {
		s, ok := with[v.Name]
		switch {
		case !ok:
		case v.One != nil:
			ok = slices.Contains(v.One, s)
		case v.From != "":
			i := slices.IndexFunc(h.found, func(f link.Found) bool { return f.What == v.From })
			if i < 0 {
				return errors.New("Look first: " + v.From)
			}
			ok = slices.ContainsFunc(h.found[i].Items, func(t link.Item) bool { return t.ID == s })
		default:
			n, err := strconv.Atoi(s)
			ok = err == nil && n > 0
		}
		if !ok {
			return errors.New("This value is not one of those to choose from: " + v.Name)
		}
	}
	return nil
}

// carryOut does what a person has agreed to. halt ends early only what is made
// for it.
func (h *helper) carryOut(ctx, halt context.Context, p plan, step func(int, string)) link.Done {
	h.busy.Store(true)
	defer h.busy.Store(false)
	defer h.c.awake()()
	if p.breakable {
		ctx = halt
	}
	look := func() *link.Found { // nil when Windows did not answer in time
		short, cancel := context.WithTimeout(ctx, lookTime)
		defer cancel()
		if f := h.look(short, find(p.look, false)); short.Err() == nil {
			return &f
		}
		return nil
	}
	var before *link.Found
	if p.look != "" && p.compare {
		step(0, "looking how it is before")
		before = look()
	}
	r := func() (r result) {
		defer func() {
			if e := recover(); e != nil {
				r = bad("Something unexpected happened in the helper.")
				h.show(fmt.Sprintf("  Unexpected: %v", e))
			}
		}()
		if halt.Err() != nil || h.leaving.Load() {
			return bad("It was not begun, because you wanted to stop or the phone was gone.")
		}
		return p.do(ctx, step)
	}()
	d := r.Done
	d.Record, d.Name, d.Undo = len(h.done)+1, p.Name, r.undo != nil || r.script != nil
	if d.Back == "" {
		d.Back = p.Back
	}
	if r.undo != nil {
		h.undo[d.Record] = r.undo
	}
	if r.script != nil {
		h.scriptsBack[d.Record] = *r.script
	}
	if p.look != "" && ctx.Err() == nil {
		step(99, "looking again")
		d.Check = look()
		if p.compare && d.State == link.Good {
			why := ""
			switch {
			case d.Check == nil || d.Check.State == link.Unknown:
				why = "But Windows did not say afterwards how it is now, so I cannot tell whether it helped: %s."
			case before != nil && worse[d.Check.State] > worse[before.State]:
				why = "But this looks worse than before: %s."
			case d.Check.State != link.Good && (before == nil || worse[d.Check.State] == worse[before.State]):
				why = "But this is not better than before: %s."
			}
			if why != "" {
				d.State = link.Careful
				d.Lines = append(d.Lines, fmt.Sprintf(why, p.look))
			}
		}
	}
	h.hideNames(d.Lines)
	h.done = append(h.done, d)
	for _, l := range d.Lines {
		h.show("  " + link.Clean(l, link.MaxLine))
	}
	return d
}

func (h *helper) planUndo(_ context.Context, with map[string]string) (p plan, err error) {
	n, _ := strconv.Atoi(with["record"])
	taken := func(r result) result {
		if r.State == link.Good {
			delete(h.undo, n)
			delete(h.scriptsBack, n)
			h.done[n-1].Undo, h.done[n-1].Back = false, fmt.Sprintf("Taken back with number %d.", len(h.done)+1)
		}
		return r
	}
	if s, ok := h.scriptsBack[n]; ok { // a script as well, so it is shown like every other
		if p, err = h.planScript(s, "undo"); err == nil {
			do := p.do
			p.do = func(ctx context.Context, step func(int, string)) result { return taken(do(ctx, step)) }
		}
		return
	}
	back := h.undo[n]
	if back == nil {
		return p, errors.New("I cannot take this one back")
	}
	was := h.done[n-1]
	p.Lines = append([]string{fmt.Sprintf("Take number %d back: %s.", n, find(was.Name, true).Does)}, was.Lines...)
	p.Back, p.Minutes = "Do the repair again.", 1
	if was.Check != nil {
		p.look = was.Check.What
	}
	p.do = func(ctx context.Context, step func(int, string)) result {
		return taken(back(ctx, step))
	}
	return
}
