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
	lookTime = 2 * time.Minute  // no look takes longer
	askTime  = 15 * time.Minute // Microsoft's list of updates can take long, so can counting files
	fixTime  = 8 * time.Hour    // a full search for viruses can take most of it
	planTime = 10 * time.Minute // so long a person can think before the yes
	mostOpen = 20               // plans that wait for a yes
)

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

	points int // restore points made in this visit

	guard sync.Mutex // see rescue.go
	kept  []string   // folders for the way back, gone when the helper ends
	held  map[int]func()
	holds int
}

type waiting struct {
	plan
	until time.Time
}

func newHelper(c computer, show func(string)) *helper {
	return &helper{c: c, now: time.Now, show: show, undo: map[int]func(context.Context, func(int, string)) result{},
		plans: map[string]waiting{}, held: map[int]func(){}}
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
			// A look can be broken off at any time, a repair only where that does no harm
			most, breakable := lookTime, true
			switch a.Do {
			case "plan":
				most = askTime
			case "yes":
				most, breakable = fixTime, h.plans[a.Plan].breakable
			}
			ctx, cancel := context.WithTimeout(context.Background(), most)
			running, fixing = true, !breakable
			if stop = func() {}; breakable {
				stop = cancel
			}
			go func() {
				b := h.answer(ctx, a, h.steps(l, a.N))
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

func (h *helper) answer(ctx context.Context, a link.Ask, step func(int, string)) (b link.Answer) {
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
	case "plan":
		x := find(a.Name, true)
		if x == nil {
			return link.Answer{Why: "I have no such repair"}
		}
		if err := h.check(x, a.With); err != nil {
			return link.Answer{Why: err.Error()}
		}
		p, err := x.plan(h, ctx, a.With)
		if ctx.Err() == context.DeadlineExceeded {
			err = errors.New("Windows did not answer in time")
		}
		if err != nil {
			return link.Answer{Why: err.Error()}
		}
		for id, w := range h.plans {
			if h.now().After(w.until) {
				delete(h.plans, id)
			}
		}
		if len(h.plans) >= mostOpen {
			return link.Answer{Why: "Too many plans are waiting for a yes"}
		}
		p.ID, p.Name = strings.ToLower(rand.Text()[:12]), x.Name
		h.plans[p.ID] = waiting{p, h.now().Add(planTime)}
		h.show("Proposed on the phone, nothing is done yet: " + x.Does)
		for _, l := range append(p.Lines, p.Screen...) { // so that this screen shows it too, whatever the phone does
			h.show("  " + link.Clean(l, link.MaxLine))
		}
		h.show("  Way back: " + link.Clean(p.Back, link.MaxLine))
		b.Plan = &p.Plan
	case "yes":
		w, ok := h.plans[a.Plan]
		delete(h.plans, a.Plan) // one yes, one time
		if !ok || h.now().After(w.until) {
			return link.Answer{Why: "This plan is not valid any more. Ask for a new one"}
		}
		d := h.carryOut(ctx, w.plan, step)
		b.Done = &d
	default:
		b.Why = "I do not know what that means"
	}
	return
}

func (h *helper) look(ctx context.Context, x *action) link.Found {
	f := x.look(h, ctx).Found
	if f.What = x.Name; ctx.Err() != nil {
		return f
	}
	f.Clean()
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

func (h *helper) carryOut(ctx context.Context, p plan, step func(int, string)) link.Done {
	h.show("A yes on the phone: " + find(p.Name, true).Does)
	h.busy.Store(true)
	defer h.busy.Store(false)
	defer h.c.awake()()
	r := func() (r result) {
		defer func() {
			if e := recover(); e != nil {
				r = bad("Something unexpected happened in the helper.")
				h.show(fmt.Sprintf("  Unexpected: %v", e))
			}
		}()
		return p.do(ctx, step)
	}()
	d := r.Done
	d.Record, d.Name, d.Undo = len(h.done)+1, p.Name, r.undo != nil
	if d.Back == "" {
		d.Back = p.Back
	}
	if r.undo != nil {
		h.undo[d.Record] = r.undo
	}
	if p.look != "" && ctx.Err() == nil {
		step(99, "looking again")
		look, cancel := context.WithTimeout(ctx, lookTime)
		f := h.look(look, find(p.look, false))
		cancel()
		d.Check = &f
	}
	h.done = append(h.done, d)
	for _, l := range d.Lines {
		h.show("  " + link.Clean(l, link.MaxLine))
	}
	return d
}

func (h *helper) planUndo(_ context.Context, with map[string]string) (p plan, err error) {
	n, _ := strconv.Atoi(with["record"])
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
		r := back(ctx, step)
		if r.State == link.Good {
			delete(h.undo, n)
			h.done[n-1].Undo, h.done[n-1].Back = false, fmt.Sprintf("Taken back with number %d.", len(h.done)+1)
		}
		return r
	}
	return
}
