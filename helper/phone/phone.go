// Package phone is the phone's half of the helper: it waits for the computer on
// the cable, asks, shows, lets a person agree, and keeps the record. The start
// screen uses it. It needs nothing but Go. See docs/helper.md.
package phone

import (
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"
	"time"

	"bytesos/phone/link"
)

// Listen waits for the helper on the cable and nowhere else. card is the name of
// the phone's network card towards the computer.
func Listen(card string) (net.Listener, error) {
	i, err := net.InterfaceByName(card)
	if err != nil {
		return nil, err
	}
	all, err := i.Addrs()
	if err != nil {
		return nil, err
	}
	var l both
	for _, a := range all {
		n, ok := a.(*net.IPNet)
		if !ok || !n.IP.IsLinkLocalUnicast() {
			continue
		}
		if one, err := net.ListenTCP("tcp", &net.TCPAddr{IP: n.IP, Zone: zone(n.IP, i), Port: link.Port}); err == nil {
			l.all = append(l.all, one)
		}
	}
	if len(l.all) == 0 {
		return nil, errors.New(card + " has no address yet")
	}
	return l.start(), nil
}

func zone(ip net.IP, i *net.Interface) string {
	if ip.To4() != nil {
		return ""
	}
	return fmt.Sprint(i.Index) // a name may still mean the card from before
}

// both listens on the new and the old kind of address at once
type both struct {
	all  []net.Listener
	come chan net.Conn
	over chan bool
	once *sync.Once
}

func (b both) start() net.Listener {
	b.come, b.over, b.once = make(chan net.Conn), make(chan bool), new(sync.Once)
	for _, l := range b.all {
		go func() {
			defer b.Close() // the card is gone
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				select {
				case b.come <- c:
				case <-b.over:
					c.Close()
					return
				}
			}
		}()
	}
	return b
}

func (b both) Accept() (net.Conn, error) {
	select {
	case c := <-b.come:
		return c, nil
	case <-b.over:
		return nil, net.ErrClosed
	}
}

func (b both) Close() error {
	b.once.Do(func() {
		close(b.over)
		for _, l := range b.all {
			l.Close()
		}
	})
	return nil
}

func (b both) Addr() net.Addr { return b.all[0].Addr() }

// Visit is one computer on the cable, from the four digits to the goodbye. Its
// methods may be called from several places at once; they wait for each other.
type Visit struct {
	Code    string // four digits, the same as on the computer's screen
	Actions []link.Action

	l     *link.Link
	turn  sync.Mutex // one question at a time
	n     int
	reply chan link.Answer
	gone  chan bool // closed when the computer is gone

	book sync.Mutex
	rec  *Record
	look []link.Found
	did  []link.Done
	at   time.Time
}

// Meet makes a fresh key with the helper that has called. Show Code then, and
// call Same with what the person at the phone says.
func Meet(conn net.Conn, rec *Record) (*Visit, error) {
	l, err := link.Meet(conn, true)
	if err != nil {
		conn.Close()
		return nil, err
	}
	return &Visit{Code: l.Code, l: l, reply: make(chan link.Answer, 1), gone: make(chan bool), rec: rec, at: time.Now()}, nil
}

// Same waits until the people at both screens have compared the digits.
func (v *Visit) Same(ask func() bool) error {
	if err := v.l.Same(ask); err != nil {
		return err
	}
	go v.hear()
	go v.beat()
	a, err := v.ask(link.Ask{Do: "list"}, nil)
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
			close(v.gone)
			v.l.Close()
			return
		}
		if a.Kind != "still there" {
			a.Clean()
			select {
			case v.reply <- a:
			case <-time.After(link.Quiet): // nobody has asked
			}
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

func (v *Visit) ask(q link.Ask, step func(int, string)) (link.Answer, error) {
	v.turn.Lock()
	defer v.turn.Unlock()
	v.n++
	q.N = v.n
	if err := v.l.Send(q); err != nil {
		return link.Answer{}, errGone
	}
	for {
		select {
		case <-v.gone:
			return link.Answer{}, errGone
		case a := <-v.reply:
			switch {
			case a.N != q.N: // late, from something that was broken off
			case a.Kind == "step":
				if step != nil {
					step(a.Percent, a.Line)
				}
			case a.Why != "":
				return a, errors.New(a.Why)
			default:
				return a, nil
			}
		}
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
	a, err := v.ask(link.Ask{Do: "look", Name: name}, nil)
	if err == nil && a.Found == nil {
		err = errors.New("an answer without a finding")
	}
	if err != nil {
		v.rec.note(entry{What: "look", Name: name, Why: err.Error()})
		return link.Found{}, err
	}
	v.see(*a.Found)
	return *a.Found, nil
}

func (v *Visit) see(f link.Found) {
	v.book.Lock()
	defer v.book.Unlock()
	kept := f
	kept.Screen, kept.Items = nil, nil // the record holds nothing that is only for the screen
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

// Plan is what a repair would do. Nothing has happened yet.
type Plan struct {
	link.Plan
	v    *Visit
	with map[string]string
}

// Plan asks what a repair would do. with holds a value for each thing that the
// action wants to know.
func (v *Visit) Plan(name string, with map[string]string) (*Plan, error) {
	x := v.Action(name, true)
	if x == nil {
		return nil, errors.New("there is no such repair: " + link.Clean(name, 40))
	}
	a, err := v.ask(link.Ask{Do: "plan", Name: name, With: with}, nil)
	if err == nil && a.Plan == nil {
		err = errors.New("an answer without a plan")
	}
	if err != nil {
		v.rec.note(entry{What: "plan", Name: name, Why: err.Error()})
		return nil, err
	}
	v.rec.note(entry{What: "plan", Name: name, Lines: a.Plan.Lines})
	return &Plan{*a.Plan, v, with}, nil
}

// Yes carries the plan out. Call it from the finger of a person on "yes" and
// from nowhere else, least of all from what a model has written. One plan can be
// carried out once.
func (p *Plan) Yes(step func(percent int, line string)) (link.Done, error) {
	p.v.rec.note(entry{What: "yes", Name: p.Name})
	a, err := p.v.ask(link.Ask{Do: "yes", Plan: p.ID}, step)
	if err == nil && a.Done == nil {
		err = errors.New("an answer without a result")
	}
	if err != nil {
		p.v.rec.note(entry{What: "done", Name: p.Name, Why: err.Error()})
		if err == errGone || a.Why == link.NotSent || a.Why == "" { // everything else means that it was not begun
			p.v.book.Lock()
			p.v.did = append(p.v.did, link.Done{Record: len(p.v.did) + 1, Name: p.Name, State: link.Bad, Lines: []string{"I do not know how it ended. The computer finishes by itself what it has begun."}})
			p.v.book.Unlock()
		}
		return link.Done{}, err
	}
	d := *a.Done
	p.v.rec.note(entry{What: "done", Name: d.Name, State: d.State, Lines: d.Lines, Back: d.Back, Number: d.Record})
	p.v.book.Lock()
	for i := range p.v.did {
		if o := &p.v.did[i]; d.Name == "undo" && d.State == link.Good && fmt.Sprint(o.Record) == p.with["record"] {
			o.Undo, o.Back = false, fmt.Sprintf("Taken back with number %d.", d.Record)
		}
	}
	p.v.did = append(p.v.did, d)
	p.v.book.Unlock()
	if d.Check != nil {
		p.v.see(*d.Check)
	}
	return d, nil
}

// No is worth a line in the record as well.
func (p *Plan) No() { p.v.rec.note(entry{What: "no", Name: p.Name}) }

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
