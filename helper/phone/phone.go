// Package phone is the phone's half of the helper: it waits for the computer on
// the cable, asks, shows, lets a person agree, and keeps the record. The start
// screen uses it. It needs nothing but Go. See docs/helper.md.
package phone

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bytesos/phone/link"
)

// Visit is one computer on the cable, from the digits to the goodbye. Its
// methods may be called from several places at once; they wait for each other.
type Visit struct {
	Code    string // six digits like "482 113", the same as on the computer's screen
	Actions []link.Action

	l     *link.Link
	turn  sync.Mutex // one question at a time
	n     int
	reply chan link.Answer // closed after the last one
	gone  chan bool        // closed when the computer is gone

	book sync.Mutex
	rec  *Record
	look []link.Found
	did  []link.Done
	at   time.Time

	scripts bool                // allowed on both sides
	back    map[int]link.Script // what takes a script back, by its number
}

// Meet makes a fresh key with the helper that has called. Show Code then, and
// call Same with what the person at the phone says.
func Meet(conn net.Conn, rec *Record) (*Visit, error) {
	l, err := link.Meet(conn, true)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return &Visit{Code: l.Code, l: l, reply: make(chan link.Answer, 64), gone: make(chan bool), rec: rec, at: time.Now(), back: map[int]link.Script{}}, nil
}

// Same waits until the people at both screens have compared the digits.
func (v *Visit) Same(ask func() bool) error {
	if err := v.l.Same(ask); err != nil {
		return err
	}
	go v.hear()
	go v.beat()
	a, err := v.ask(link.Ask{Do: "list"}, nil, nil)
	if err != nil {
		return err
	}
	v.Actions = v.known(a.Actions)
	if len(v.Actions) == 0 {
		return errors.New("the helper cannot do anything")
	}
	v.rec.note(entry{What: "met"})
	return nil
}

// known takes from the phone's own list what this helper can do as well. So the
// words that a person and a model read never come from the computer.
func (v *Visit) known(all []link.Action) (list []link.Action) {
	for _, k := range link.Known {
		if slices.ContainsFunc(all, func(a link.Action) bool { return a.Name == k.Name && a.Fix == k.Fix }) {
			list = append(list, k)
		}
	}
	return
}

// hear passes on what the computer says, and notices when it is gone
func (v *Visit) hear() {
	for {
		var a link.Answer
		if err := v.l.Receive(&a); err != nil {
			close(v.reply)
			close(v.gone)
			v.l.Close()
			return
		}
		if a.Kind == "still there" || a.Kind == "step" && len(v.reply) > 32 { // nobody can read that fast
			continue
		}
		a.Clean()
		select {
		case v.reply <- a:
		default: // this computer talks without being asked
			v.l.Close()
		}
	}
}

func (v *Visit) beat() {
	for {
		select {
		case <-v.gone:
			return
		case <-time.After(link.Quiet / 5):
			v.l.Send(link.Ask{Do: "still there"})
		}
	}
}

// Gone is closed when the helper has ended or the cable is out.
func (v *Visit) Gone() <-chan bool { return v.gone }

var errGone = errors.New("the computer is gone")

func (v *Visit) ask(q link.Ask, step func(int, string), part func(link.Answer)) (link.Answer, error) {
	v.turn.Lock()
	defer v.turn.Unlock()
	v.n++
	q.N = v.n
	if err := v.l.Send(q); err != nil {
		return link.Answer{}, errGone
	}
	// Everything that came before the goodbye counts: a helper that ends sends the
	// result first, and both can be here at the same moment
	for a := range v.reply {
		v.only(a.Found)
		if d := a.Done; d != nil && d.Check != nil {
			if v.only(d.Check); v.Action(d.Check.What, false) == nil {
				d.Check = nil
			}
		}
		switch {
		case a.N != q.N: // late, from something that was broken off
		case a.Kind == "step":
			if step != nil {
				step(a.Percent, a.Line)
			}
		case a.Kind == "part":
			if part != nil {
				part(a)
			}
		case a.Why != "":
			return a, errors.New(a.Why)
		default:
			return a, nil
		}
	}
	return link.Answer{}, errGone
}

// only leaves the repairs in a finding that the phone knows by itself. Their names
// go to a model and onto the screen, so they are no place for other words.
func (v *Visit) only(f *link.Found) {
	if f != nil {
		f.Fix = slices.DeleteFunc(f.Fix, func(name string) bool { return v.Action(name, true) == nil })
	}
}

// Action finds what the helper can do by its name.
func (v *Visit) Action(name string, fix bool) *link.Action {
	for i := range v.Actions {
		if a := &v.Actions[i]; a.Name == name && a.Fix == fix {
			return a
		}
	}
	return nil
}

// Look asks for one look. It changes nothing, so it needs no yes.
func (v *Visit) Look(name string) (link.Found, error) {
	if v.Action(name, false) == nil {
		return link.Found{}, errors.New("there is no such look: " + link.Clean(name, 40))
	}
	a, err := v.ask(link.Ask{Do: "look", Name: name}, nil, nil)
	if err == nil && a.Found == nil {
		err = errors.New("an answer without a finding")
	}
	if err == nil && a.Found.What != name {
		err = errors.New("the answer is about something else than what was asked")
	}
	if err != nil {
		v.rec.note(entry{What: "look", Name: name, Why: err.Error()})
		return link.Found{}, err
	}
	v.see(*a.Found)
	return *a.Found, nil
}

func (v *Visit) see(f link.Found) {
	if v.Action(f.What, false) == nil { // nothing that this visit could have asked for
		return
	}
	v.book.Lock()
	defer v.book.Unlock()
	kept := f
	kept.Screen, kept.Items, kept.More = nil, nil, nil // the record holds nothing that is only for the screen
	v.rec.note(entry{What: "look", Name: f.What, State: f.State, Lines: f.Lines})
	for i := range v.look {
		if v.look[i].What == f.What {
			v.look[i] = kept
			return
		}
	}
	v.look = append(v.look, kept)
}

// Stop breaks off a look, or a repair where that does no harm.
func (v *Visit) Stop() { v.l.Send(link.Ask{Do: "stop"}) }

// Plan is what a repair, a list of steps or a script would do. Nothing has
// happened yet. Show all of it: Lines, Screen, Back, the same of every one of
// Steps, and Script word for word, marked as what it is.
type Plan struct {
	link.Plan
	Why  []string        // what a larger model gave as its reason, for each step
	Each func(link.Done) // for a list: called after every step, may be nil. It must not ask the computer for something

	v        *Visit
	with     map[string]string
	work     *Work
	at       time.Time
	answered atomic.Bool // one yes or no, one time
}

var errAnswered = errors.New("this was answered already")

// Plan asks what a repair would do. with holds a value for each thing that the
// action wants to know.
func (v *Visit) Plan(name string, with map[string]string) (*Plan, error) {
	if v.Action(name, true) == nil {
		return nil, errors.New("there is no such repair: " + link.Clean(name, 40))
	}
	return v.plan(link.Ask{Do: "plan", Name: name, With: with})
}

func (v *Visit) plan(q link.Ask) (*Plan, error) {
	name := q.Name
	if name == "" {
		name = q.Do
	}
	a, err := v.ask(q, nil, nil)
	if err == nil {
		err = v.fits(q, a.Plan)
	}
	if err != nil {
		v.rec.note(entry{What: "plan", Name: name, Why: err.Error()})
		return nil, err
	}
	a.Plan.Name = name // the phone's own word, also for a list and a script
	e := entry{What: "plan", Name: name, Lines: a.Plan.Lines}
	for i, s := range a.Plan.Steps {
		e.Lines = append(e.Lines, fmt.Sprintf("%d. %s: %s", i+1, stepName(s), strings.Join(s.Lines, " ")))
	}
	if a.Plan.Script != nil {
		e.Script = a.Plan.Script.Text
	}
	v.rec.note(e)
	return &Plan{Plan: *a.Plan, v: v, with: q.With, at: time.Now()}, nil
}

func stepName(p link.Plan) string {
	if p.Look {
		return "look " + p.Name
	}
	return p.Name
}

// fits: a yes must count for what was asked and for nothing else
func (v *Visit) fits(q link.Ask, p *link.Plan) error {
	if p == nil {
		return errors.New("an answer without a plan")
	}
	other := errors.New("the computer proposes something else than what was asked")
	want := q.Script
	if q.Name == "undo" {
		n, _ := strconv.Atoi(q.With["record"])
		v.book.Lock()
		if s, ok := v.back[n]; ok {
			want = &s
		}
		v.book.Unlock()
	}
	if (want == nil) != (p.Script == nil) || len(p.Steps) != len(q.Steps) {
		return other
	}
	if want != nil {
		if p.Script.Text != want.Text || p.Script.Undo != want.Undo || p.Script.Minutes != want.Minutes {
			return other
		}
		p.Script = want // the phone shows its own copy
	}
	if q.Do == "plan" && p.Name != q.Name {
		return other
	}
	for i, s := range p.Steps {
		if s.Name != q.Steps[i].Name || s.Look != (q.Steps[i].Do == "look") {
			return other
		}
	}
	return nil
}

// NotBegun is the error of a yes after which nothing was changed. After any other
// one it is not known how the repair ended.
type NotBegun struct{ Why error }

func (n NotBegun) Error() string { return n.Why.Error() }

// Yes carries the plan out. Call it from the finger of a person on "yes" and
// from nowhere else, least of all from what a model has written. One plan can be
// carried out once.
func (p *Plan) Yes(step func(percent int, line string)) (link.Done, error) {
	if p.answered.Swap(true) {
		return link.Done{}, errAnswered
	}
	v, parts := p.v, 0
	if v.rec.note(entry{What: "yes", Name: p.Name}) != nil { // nothing is done that cannot be written down
		p.work.ended(p, false)
		return link.Done{}, NotBegun{errors.New("the record of this visit is full or cannot be written")}
	}
	a, err := v.ask(link.Ask{Do: "yes", Plan: p.ID}, step, func(a link.Answer) {
		if parts++; a.Done == nil || parts > len(p.Steps) {
			return
		}
		if a.Done.Name = p.Steps[parts-1].Name; p.Steps[parts-1].Look {
			a.Done.Name = "look"
		}
		if a.Done.Record > 0 { // written down at once: the cable may go before the last step
			v.keep(*a.Done, p)
		} else if a.Done.Check != nil {
			v.see(*a.Done.Check)
		}
		if p.Each != nil {
			p.Each(*a.Done)
		}
	})
	if err == nil && a.Done == nil {
		err = errors.New("an answer without a result")
	}
	p.work.ended(p, err == nil && a.Done.State == link.Good)
	if err != nil {
		v.rec.note(entry{What: "done", Name: p.Name, Why: err.Error()})
		if err != errGone && a.Why != link.NotSent && a.Why != "" {
			err = NotBegun{err}
		} else {
			d := link.Done{Name: p.Name, State: link.Bad, Lines: []string{"I do not know how it ended. The computer finishes by itself what it has begun."}}
			if p.Script != nil {
				d.Script = p.Script.Text
			}
			v.book.Lock()
			d.Record = len(v.did) + 1
			v.did = append(v.did, d)
			v.book.Unlock()
		}
		return link.Done{}, err
	}
	d := *a.Done
	d.Name = p.Name
	if len(p.Steps) > 0 {
		v.rec.note(entry{What: "done", Name: p.Name, State: d.State, Lines: d.Lines})
		return d, nil
	}
	return v.keep(d, p), nil
}

// keep books one thing that was done
func (v *Visit) keep(d link.Done, p *Plan) link.Done {
	if p.Script != nil {
		d.Script = p.Script.Text
	}
	v.rec.note(entry{What: "done", Name: d.Name, State: d.State, Lines: d.Lines, Back: d.Back, Number: d.Record, Output: d.Output})
	v.book.Lock()
	if p.Script != nil && p.Script.Undo != "" && d.Undo {
		s := *p.Script
		s.Text, s.Undo = s.Undo, ""
		v.back[d.Record] = s
	}
	for i := range v.did {
		if o := &v.did[i]; d.Name == "undo" && d.State == link.Good && strconv.Itoa(o.Record) == p.with["record"] {
			o.Undo, o.Back = false, fmt.Sprintf("Taken back with number %d.", d.Record)
			delete(v.back, o.Record)
		}
	}
	v.did = append(v.did, d)
	v.book.Unlock()
	if d.Check != nil {
		v.see(*d.Check)
	}
	return d
}

// No is worth a line in the record as well.
func (p *Plan) No() {
	if p.answered.Swap(true) {
		return
	}
	p.v.rec.note(entry{What: "no", Name: p.Name})
	p.work.ended(p, false)
}

// Did is what was done in this visit, the oldest first. Undo is set where "undo"
// with its number can still take it back.
func (v *Visit) Did() []link.Done {
	v.book.Lock()
	defer v.book.Unlock()
	return slices.Clone(v.did)
}

// Report is the whole visit in words, for a person.
func (v *Visit) Report() string {
	v.book.Lock()
	defer v.book.Unlock()
	return link.Report(v.at, v.look, v.did)
}

// End says goodbye. The helper then ends and clears up.
func (v *Visit) End() {
	v.rec.note(entry{What: "end"})
	v.l.Send(link.Ask{Do: "end"})
	select {
	case <-v.gone:
	case <-time.After(3 * time.Second):
	}
	v.l.Close()
}
