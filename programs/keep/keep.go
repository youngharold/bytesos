// SPDX-License-Identifier: GPL-2.0-only

// Package keep has the small programs that somebody owns, and what they remember. It says
// which one gets the next step, writes a letter for a new one, and hands all of them to
// whoever can write them down. Where that is, and where a step runs, others know.
package keep

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"bytesos/programs"
	"bytesos/programs/ready"
)

type Program struct {
	Name  string          `json:"name"`
	Wish  string          `json:"wish"`
	By    string          `json:"by"`
	Text  string          `json:"text"`
	State json.RawMessage `json:"state,omitempty"`

	Fault string `json:"-"` // its last mistake
}

const (
	Most      = 30              // more of them nobody finds again
	Room      = 4<<20 - 64<<10  // bytes for all of them together, as Written makes them
	soonKept  = 5 * time.Second // after somebody has pressed something
	laterKept = time.Minute     // when only the time has passed
)

// Written is how they lie on a disk. Without it Go writes six bytes for each < and > in a program.
func Written(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

var errRoom = errors.New("there is no room left to keep it. Take another one away first")

// fit says whether there is room for all of them, also when each remembers as much as it may. They
// are written together, so with one too many not a single one could be kept.
func fit(all []Program) bool {
	n := 0
	for _, l := range all {
		l.State = nil
		b, err := Written(l)
		if err != nil {
			return false
		}
		n += len(b) + programs.MostState
	}
	return n <= Room
}

// runner does one step of a program, or checks one that is new
type Runner interface {
	Step(name string, s programs.Step) programs.Shown
	Check(ctx context.Context, text string) error
	End(name string)
	Stop(name string) // now, also in the middle of a step
}

type Programs struct {
	run  Runner
	keep func(all []Program) error
	say  func(format string, a ...any)

	one     sync.Mutex // step after the other
	writing sync.Mutex // on the disk, one after the other

	mu    sync.Mutex
	of    string // the installation that they belong to
	stick bool   // they are only in the memory
	all   []Program
	due   *time.Timer
	at    time.Time
	fails int // how often it could not be written since the last time that it could
}

func New(run Runner, keep func([]Program) error, say func(string, ...any)) *Programs {
	return &Programs{run: run, keep: keep, say: say}
}

func (p *Programs) Names() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []string{}
	for _, l := range p.all {
		out = append(out, l.Name)
	}
	return out
}

func (p *Programs) Get(name string) (Program, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := p.find(name); i >= 0 {
		return p.all[i], true
	}
	return Program{}, false
}

// Stop ends the step that this one is in, however long it still wants to go on
func (p *Programs) Stop(name string) { p.run.Stop(name) }

// find needs p.mu
func (p *Programs) find(name string) int {
	return slices.IndexFunc(p.all, func(l Program) bool { return l.Name == name })
}

// Deed is what somebody at the start screen does with one, see ../start/little.go
type Deed struct {
	Name string `json:"name"`
	Do   string `json:"do"`
	ID   string `json:"id"`
	Said string `json:"said"`

	Fresh bool `json:"-"` // it has just been made
}

// queue has what somebody wants of the programs, one after the other. The clock of a program
// waits for nobody and nobody waits for it: it is dropped as soon as there is something else.
type Queue struct {
	mu   sync.Mutex
	all  []Deed
	busy bool
	ring chan struct{}
}

func NewQueue() *Queue { return &Queue{ring: make(chan struct{}, 1)} }

func (q *Queue) Put(d Deed) {
	q.mu.Lock()
	defer q.mu.Unlock()
	switch {
	case d.Do == "time" && (q.busy || len(q.all) > 0), d.Do == "tap" && len(q.all) >= 16, len(q.all) >= 64: // nobody presses so fast
		return
	}
	q.all = append(slices.DeleteFunc(q.all, func(o Deed) bool { return o.Do == "time" || d.Do == "away" && o.Name == d.Name }), d)
	select {
	case q.ring <- struct{}{}:
	default:
	}
}

// next waits for one. The one before it is done then.
func (q *Queue) Next(ctx context.Context) (Deed, bool) {
	for {
		q.mu.Lock()
		if q.busy = len(q.all) > 0; q.busy {
			d := q.all[0]
			q.all = slices.Delete(q.all, 0, 1)
			q.mu.Unlock()
			return d, true
		}
		q.mu.Unlock()
		select {
		case <-q.ring:
		case <-ctx.Done():
			return Deed{}, false
		}
	}
}

// running is what the start screen gets to know
type Running struct {
	Name    string `json:"name"`
	By      string `json:"by"`
	Wish    string `json:"wish"`
	New     bool   `json:"new,omitempty"`     // it has just been made, and opens by itself
	Refused bool   `json:"refused,omitempty"` // a ready one that could not be taken
	programs.Shown
}

// do does it. What a program remembers changes only when the step has worked.
func (p *Programs) Do(d Deed, now time.Time) Running {
	if d.Do == "ready" {
		name, err := p.take(d.Name, now)
		if err != nil {
			return Running{Name: d.Name, Refused: true, Shown: programs.Shown{Error: err.Error(), Ours: true}}
		}
		d = Deed{Name: name, Do: "open", Fresh: true}
	}
	p.one.Lock()
	defer p.one.Unlock()
	l, ok := p.Get(d.Name)
	r := Running{Name: d.Name, By: l.By, Wish: l.Wish, New: d.Fresh}
	if !ok {
		r.Error = "It is not there any more."
		return r
	}
	s := programs.Step{Text: l.Text, State: l.State, Now: now, Seed: rand.Uint64()}
	switch d.Do {
	case "tap":
		s.Do, s.ID, s.Said = "tap", d.ID, d.Said
	case "time":
		s.Do = "time"
	case "anew":
		s.State = nil
	case "away":
		p.away(d.Name)
		return r
	}
	r.Shown = p.run.Step(d.Name, s)
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.find(d.Name)
	if i < 0 {
		return r
	}
	if r.Ours { // nothing is known about the program
		return r
	}
	if p.all[i].Fault = programs.Bare(r.Error, l.Text); r.Error == "" {
		if !bytes.Equal(p.all[i].State, r.State) {
			p.all[i].State = r.State
			p.later(map[bool]time.Duration{true: laterKept, false: soonKept}[d.Do == "time"])
		}
		if d.Do == "open" && i > 0 { // the one that was used last comes first
			l := p.all[i]
			p.all = slices.Insert(slices.Delete(p.all, i, i+1), 0, l)
		}
	}
	r.State = nil // that is nobody else's business
	return r
}

// take makes one of the ready ones the owner's own, or finds that it is there already
func (p *Programs) take(name string, now time.Time) (string, error) {
	for _, o := range ready.All() {
		if o.Name != name {
			continue
		}
		if mine, ok := p.Same(o.Text); ok {
			return mine, nil
		}
		return p.Add(context.Background(), Program{Name: o.Name, Wish: o.Wish, By: "BytesOS", Text: o.Text}, "", now)
	}
	return "", errors.New("there is none of this name")
}

func (p *Programs) away(name string) {
	p.run.End(name)
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := p.find(name); i >= 0 {
		p.all = slices.Delete(p.all, i, i+1)
		p.later(0)
	}
}

// unfit says that a new text cannot go on with what the old one remembers. The words of that
// mistake are for whoever sits here. An AI and the log, which home can read, only hear that it
// is so: the mistake comes from a text that ran with things that are nobody else's business.
type unfit struct{ here, told string }

func (u unfit) Error() string {
	if u.told != "" {
		return u.told
	}
	return "show(s) or start() fails with what the program remembers from before. A name can be missing there, or something in a list, or it is of another kind"
}

// NotIts is a mistake of ours, for example when there is no room to run it in. No AI can
// repair that, so nobody asks one.
type NotIts struct{ Err error }

func (n NotIts) Error() string { return n.Err.Error() }
func (n NotIts) Unwrap() error { return n.Err }

// ReadHere is a mistake as somebody at this computer may read it
func ReadHere(err error) error {
	if u := (unfit{}); errors.As(err, &u) {
		return errors.New(u.here)
	}
	return err
}

// fits asks whether this text can go on with what the one with this name remembers, and
// returns that. It needs p.one.
func (p *Programs) fits(text, name string, now time.Time) (json.RawMessage, error) {
	old, ok := p.Get(name)
	if !ok || len(old.State) == 0 {
		return nil, nil
	}
	p.run.End(name)
	defer p.run.End(name)
	s := p.run.Step(name, programs.Step{Text: text, State: old.State, Do: "change", Now: now})
	if s.Ours {
		return nil, NotIts{errors.New(s.Error)}
	}
	if s.Error != "" {
		return nil, unfit{here: s.Error + " (with what the program remembers from before)"}
	}
	return s.State, nil
}

func (p *Programs) MayFit(text, name string, now time.Time) error {
	p.one.Lock()
	defer p.one.Unlock()
	_, err := p.fits(text, name, now)
	return err
}

var errAway = errors.New("it has been taken away meanwhile")

// Add takes a new one, or another text for the one with this name. It returns its name.
// Until the last moment somebody can still stop it.
func (p *Programs) Add(ctx context.Context, l Program, instead string, now time.Time) (string, error) {
	p.one.Lock()
	defer p.one.Unlock()
	if _, there := p.Get(instead); instead != "" && there {
		var err error
		if l.State, err = p.fits(l.Text, instead, now); err != nil { // the old one stays, and all that it knows
			return "", err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if i := p.find(instead); instead != "" && i < 0 {
		return "", errAway
	} else if instead != "" {
		l.Name = instead
		next := slices.Insert(slices.Delete(slices.Clone(p.all), i, i+1), 0, l)
		if !fit(next) {
			return "", errRoom
		}
		p.all = next
		p.later(0)
		return l.Name, nil
	}
	if len(p.all) >= Most {
		return "", fmt.Errorf("there are %d programs already. Take one away first", len(p.all))
	}
	p.number(&l)
	next := slices.Insert(slices.Clone(p.all), 0, l)
	if !fit(next) {
		return "", errRoom
	}
	p.all = next
	p.later(0)
	return l.Name, nil
}

// later writes them down after this time, or earlier when that was the plan. It needs p.mu.
func (p *Programs) later(wait time.Duration) {
	at := time.Now().Add(wait)
	if p.due != nil {
		if !at.Before(p.at) {
			return
		}
		p.due.Stop()
	}
	p.at = at
	p.due = time.AfterFunc(wait, func() { p.Save() })
}

// save writes them down now, if there is something new. If that is happening already, it waits.
func (p *Programs) Save() {
	p.writing.Lock()
	defer p.writing.Unlock()
	p.mu.Lock()
	if p.due == nil {
		p.mu.Unlock()
		return
	}
	p.due.Stop()
	p.due = nil
	all := slices.Clone(p.all)
	p.mu.Unlock()
	err := p.keep(all)
	p.mu.Lock()
	defer p.mu.Unlock()
	if err == nil {
		p.fails = 0
		return
	}
	p.fails++
	p.say("the programs: %v", err)
	p.later(time.Minute << min(p.fails-1, 6))
}

// Where they are, like the stronger AI in far.go

func (p *Programs) Knows(of string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.of == of || p.stick
}

// has says whether those of this very installation are here
func (p *Programs) Has(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.of == key
}

// Unsaved says whether they could not be written down the last time
func (p *Programs) Unsaved() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fails > 0
}

func (p *Programs) Load(of string, all []Program) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.of, p.all = of, all
}

func (p *Programs) Belong(of string, stick bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.of, p.stick = of, stick
}

// join takes those of an installation, which come behind the ones that are here already.
// Nothing gets lost: another one with the same name gets a number, and when there are too many
// together, it takes none, and nobody writes over them.
func (p *Programs) Join(of string, found []Program) ([]Program, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if of != "" && p.of == of { // somebody else has just done it
		return slices.Clone(p.all), nil
	}
	was := p.all
	p.all = slices.Clone(p.all)
	for _, l := range found {
		if i := p.find(l.Name); i >= 0 && p.all[i].Text == l.Text { // the same one, and here it is newer
			continue
		}
		p.number(&l)
		p.all = append(p.all, l)
	}
	if n := len(p.all); n > Most || !fit(p.all) {
		p.all = was
		return nil, fmt.Errorf("on its disk are more programs, and %d together are too many. Take some away here", n)
	}
	if p.of, p.stick = of, false; len(was) > 0 {
		p.later(0)
	}
	return slices.Clone(p.all), nil
}

// number gives it a name that is free. It needs p.mu.
func (p *Programs) number(l *Program) {
	for name, n := l.Name, 2; p.find(l.Name) >= 0; n++ {
		l.Name = fmt.Sprintf("%s %d", name, n)
	}
}

// brought are those that an installation should take along
func (p *Programs) Brought() (all []Program, yes bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.all), p.stick && len(p.all) > 0
}

// bring takes those that the system before this one had. The file goes away.
func (p *Programs) Bring(file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil // there is none
	}
	os.Remove(file)
	var all []Program
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	p.Load("", Good(all))
	p.Belong("", len(all) > 0)
	return nil
}

// good are those that can be shown
func Good(all []Program) (out []Program) {
	seen := map[string]bool{}
	for _, l := range all {
		if l.Name == "" || seen[l.Name] || len(l.Name) > 60 || len(l.Text) > programs.MostText || len(out) == Most {
			continue
		}
		seen[l.Name] = true
		out = append(out, l)
	}
	return
}

// Wish is what somebody has typed at the start screen
type Wish struct {
	Wish   string    `json:"wish"`
	Change string    `json:"change"` // the program that should be different
	Repair bool      `json:"repair"` // because it has made a mistake
	At     time.Time `json:"-"`
}

const Tries = 4 // then an AI has had enough of them

// needs is all that somebody has said about it
func (w Wish) needs(old Program) string {
	switch {
	case w.Repair:
		return old.Wish
	case w.Change != "":
		return old.Wish + "\nWhat should be different now: " + w.Wish
	}
	return w.Wish
}

// order is the letter for this wish, as far as somebody has to see it, and all of it
func (w Wish) Order(old Program) (seen, text string) {
	seen = "What you need: " + w.Wish
	switch {
	case w.Repair:
		seen = "The program \"" + old.Name + "\" has made a mistake and should be repaired. What you needed: " + some(old.Wish) +
			"\nWith it goes the program, and this mistake: " + old.Fault + "\nThe mistake can hold small pieces of what the program remembers. Everything else that it remembers stays here."
		return seen, programs.Letter(w.needs(old), old.Text, old.Fault)
	case w.Change != "":
		seen = "The program \"" + old.Name + "\" should be different: " + w.Wish + "\nWhat you needed until now: " + some(old.Wish) +
			"\nWith it goes the program. What it remembers stays here."
		return seen, programs.Letter(w.needs(old), old.Text, "")
	}
	return seen, programs.Letter(w.needs(old), "", "")
}

// some is the beginning of a long text
func some(s string) string {
	if len(s) > 160 {
		return s[:160] + "..."
	}
	return s
}

// write lets an AI write until the program works. ask sends one letter and brings the answer.
func (w Wish) Write(old Program, by string, ask func(try int, text string) (string, error), check func(text string) error) (Program, error) {
	_, text := w.Order(old)
	wish := cmp.Or(w.Wish, old.Wish)
	if w.Change != "" && !w.Repair {
		wish = strings.TrimSpace(old.Wish + ". Then: " + w.Wish)
		if r := []rune(wish); len(r) > 1000 { // the first words and the last ones say the most
			wish = string(r[:400]) + " ... " + string(r[len(r)-590:])
		}
	}
	for try := 1; ; try++ {
		answer, err := ask(try, text)
		if err != nil {
			return Program{}, err
		}
		code, err := programs.Code(answer)
		if err == nil {
			err = check(code)
		}
		if ours := (NotIts{}); errors.Is(err, context.Canceled) || errors.As(err, &ours) { // somebody has had enough, or it is not its fault
			return Program{}, err
		}
		if err == nil {
			return Program{Name: programs.Name(code, wish), Wish: wish, By: by, Text: code}, nil
		}
		if try == Tries {
			enough := func(err error) string {
				return fmt.Sprintf("%s has tried it %d times, and there is still a mistake in it: %s. Say it in other words, or in smaller steps", by, Tries, strings.TrimRight(oneLine(err.Error()), ". "))
			}
			return Program{}, unfit{here: enough(ReadHere(err)), told: enough(err)}
		}
		text = programs.Letter(w.needs(old), cmp.Or(code, old.Text), programs.Short(err.Error()))
	}
}

// oneLine is the beginning of a mistake, for a page that has more to say
func oneLine(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	return string(r[:min(len(r), 58)])
}
