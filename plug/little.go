package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"bytesos/outside"
	"bytesos/programs"
)

// Small programs that an AI has written for somebody here, see ../programs. The first
// program keeps them, and what they remember. Each step of one runs in a locked room, see
// little_linux.go. Only the start screen of this computer shows them, and nothing about
// them leaves it by itself.

type little struct {
	Name  string          `json:"name"`
	Wish  string          `json:"wish"`
	By    string          `json:"by"`
	Text  string          `json:"text"`
	State json.RawMessage `json:"state,omitempty"`

	fault string // its last mistake
}

const (
	littleRoom   = 4 << 20 // on the disk, for each of the two places
	mostPrograms = 30
	soonKept     = 5 * time.Second // after somebody has pressed something
	laterKept    = time.Minute     // when only the time has passed
)

// runner does one step of a program, or checks one that is new
type runner interface {
	step(name string, s programs.Step) programs.Shown
	check(ctx context.Context, text string) error
	end(name string)
	stop(name string) // now, also in the middle of a step
}

type littles struct {
	run  runner
	keep func(all []little) error
	say  func(format string, a ...any)

	one     sync.Mutex // step after the other
	writing sync.Mutex // on the disk, one after the other

	mu    sync.Mutex
	of    string // the installation that they belong to
	stick bool   // they are only in the memory
	all   []little
	due   *time.Timer
	at    time.Time
	fails int // how often it could not be written since the last time that it could
}

func newLittles(run runner, keep func([]little) error, say func(string, ...any)) *littles {
	return &littles{run: run, keep: keep, say: say}
}

func (p *littles) names() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := []string{}
	for _, l := range p.all {
		out = append(out, l.Name)
	}
	return out
}

func (p *littles) get(name string) (little, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := p.find(name); i >= 0 {
		return p.all[i], true
	}
	return little{}, false
}

// find needs p.mu
func (p *littles) find(name string) int {
	return slices.IndexFunc(p.all, func(l little) bool { return l.Name == name })
}

// deed is what somebody at the start screen does with one, see ../start/little.go
type deed struct {
	Name string `json:"name"`
	Do   string `json:"do"`
	ID   string `json:"id"`
	Said string `json:"said"`

	fresh bool // it has just been made
}

// queue has what somebody wants of the programs, one after the other. The clock of a program
// waits for nobody and nobody waits for it: it is dropped as soon as there is something else.
type queue struct {
	mu   sync.Mutex
	all  []deed
	busy bool
	ring chan struct{}
}

func newQueue() *queue { return &queue{ring: make(chan struct{}, 1)} }

func (q *queue) put(d deed) {
	q.mu.Lock()
	defer q.mu.Unlock()
	switch {
	case d.Do == "time" && (q.busy || len(q.all) > 0), d.Do == "tap" && len(q.all) >= 16, len(q.all) >= 64: // nobody presses so fast
		return
	}
	q.all = append(slices.DeleteFunc(q.all, func(o deed) bool { return o.Do == "time" || d.Do == "away" && o.Name == d.Name }), d)
	select {
	case q.ring <- struct{}{}:
	default:
	}
}

// next waits for one. The one before it is done then.
func (q *queue) next(ctx context.Context) (deed, bool) {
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
			return deed{}, false
		}
	}
}

// running is what the start screen gets to know
type running struct {
	Name string `json:"name"`
	By   string `json:"by"`
	Wish string `json:"wish"`
	New  bool   `json:"new,omitempty"` // it has just been made, and opens by itself
	programs.Shown
}

// do does it. What a program remembers changes only when the step has worked.
func (p *littles) do(d deed, now time.Time) running {
	p.one.Lock()
	defer p.one.Unlock()
	l, ok := p.get(d.Name)
	r := running{Name: d.Name, By: l.By, Wish: l.Wish, New: d.fresh}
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
	r.Shown = p.run.step(d.Name, s)
	p.mu.Lock()
	defer p.mu.Unlock()
	i := p.find(d.Name)
	if i < 0 {
		return r
	}
	if p.all[i].fault = programs.Bare(r.Error, l.Text); r.Error == "" {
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

func (p *littles) away(name string) {
	p.run.end(name)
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

// readHere is a mistake as somebody at this computer may read it
func readHere(err error) error {
	if u := (unfit{}); errors.As(err, &u) {
		return errors.New(u.here)
	}
	return err
}

// fits asks whether this text can go on with what the one with this name remembers, and
// returns that. It needs p.one.
func (p *littles) fits(text, name string, now time.Time) (json.RawMessage, error) {
	old, ok := p.get(name)
	if !ok || len(old.State) == 0 {
		return nil, nil
	}
	p.run.end(name)
	defer p.run.end(name)
	s := p.run.step(name, programs.Step{Text: text, State: old.State, Do: "change", Now: now})
	if s.Error != "" {
		return nil, unfit{here: s.Error + " (with what the program remembers from before)"}
	}
	return s.State, nil
}

func (p *littles) mayFit(text, name string, now time.Time) error {
	p.one.Lock()
	defer p.one.Unlock()
	_, err := p.fits(text, name, now)
	return err
}

// add takes a new one, or another text for the one with this name. It returns its name.
func (p *littles) add(l little, instead string, now time.Time) (string, error) {
	p.one.Lock()
	defer p.one.Unlock()
	if _, there := p.get(instead); instead != "" && there {
		var err error
		if l.State, err = p.fits(l.Text, instead, now); err != nil { // the old one stays, and all that it knows
			return "", err
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := p.find(instead); instead != "" && i >= 0 {
		l.Name = instead
		p.all = slices.Insert(slices.Delete(p.all, i, i+1), 0, l)
		p.later(0)
		return l.Name, nil
	}
	if len(p.all) >= mostPrograms {
		return "", fmt.Errorf("there are %d programs already. Take one away first", len(p.all))
	}
	p.number(&l)
	p.all = slices.Insert(p.all, 0, l)
	p.later(0)
	return l.Name, nil
}

// later writes them down after this time, or earlier when that was the plan. It needs p.mu.
func (p *littles) later(wait time.Duration) {
	at := time.Now().Add(wait)
	if p.due != nil {
		if !at.Before(p.at) {
			return
		}
		p.due.Stop()
	}
	p.at = at
	p.due = time.AfterFunc(wait, func() { p.save() })
}

// save writes them down now, if there is something new. If that is happening already, it waits.
func (p *littles) save() {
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

func (p *littles) knows(own Own) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.of == own.Key || p.stick
}

// has says whether those of this very installation are here
func (p *littles) has(key string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.of == key
}

func (p *littles) load(of string, all []little) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.of, p.all = of, all
}

func (p *littles) belong(of string, stick bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.of, p.stick = of, stick
}

// join takes those of an installation, which come behind the ones that are here already.
// Nothing gets lost: another one with the same name gets a number, and when there are too many
// together, it takes none, and nobody writes over them.
func (p *littles) join(of string, found []little) ([]little, error) {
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
	if n := len(p.all); n > mostPrograms {
		p.all = was
		return nil, fmt.Errorf("on its disk are more programs, and %d together are too many. Take some away here", n)
	}
	if p.of, p.stick = of, false; len(was) > 0 {
		p.later(0)
	}
	return slices.Clone(p.all), nil
}

// number gives it a name that is free. It needs p.mu.
func (p *littles) number(l *little) {
	for name, n := l.Name, 2; p.find(l.Name) >= 0; n++ {
		l.Name = fmt.Sprintf("%s %d", name, n)
	}
}

// brought are those that an installation should take along
func (p *littles) brought() (all []little, yes bool) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.all), p.stick && len(p.all) > 0
}

// bring takes those that the system before this one had. The file goes away.
func (p *littles) bring(file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil // there is none
	}
	os.Remove(file)
	var all []little
	if err := json.Unmarshal(b, &all); err != nil {
		return err
	}
	p.load("", good(all))
	p.belong("", len(all) > 0)
	return nil
}

// good are those that can be shown
func good(all []little) (out []little) {
	seen := map[string]bool{}
	for _, l := range all {
		if l.Name == "" || seen[l.Name] || len(l.Name) > 60 || len(l.Text) > programs.MostText || len(out) == mostPrograms {
			continue
		}
		seen[l.Name] = true
		out = append(out, l)
	}
	return
}

// On the disk they lie behind the shelf of the jobs, written in turns into two places

var littleMark = []byte("BytesOS programs")

var (
	errSmall = errors.New("its disk is too small to keep the programs")
	errLies  = errors.New("a job lies where the programs should be. Take a job away from its disk")
)

type keptLittles struct {
	Of  string   `json:"of"`
	All []little `json:"all"`
}

func littlesAt(size, keep int64) (record, error) {
	from, to := shelfOf(size, keep)
	if from >= to {
		return record{}, errSmall
	}
	return record{to, littleRoom, littleMark}, nil
}

func putLittles(d disk, size, keep int64, own Own, all []little) error {
	at, err := littlesAt(size, keep)
	if err != nil {
		return err
	}
	// An older BytesOS did not know that this room is taken
	if k, err := keptOn(d, size, keep); err != nil {
		return err
	} else {
		for _, l := range k.Parts {
			if l.At+l.Size > at.at {
				return errLies
			}
		}
	}
	for range 2 { // into both places, so that nothing is left of one that was taken away
		if err := at.put(d, keptLittles{own.mark(), all}); err != nil {
			return err
		}
	}
	return nil
}

func getLittles(d io.ReaderAt, size, keep int64, own Own) ([]little, error) {
	at, err := littlesAt(size, keep)
	if err != nil {
		return nil, nil
	}
	var k keptLittles
	if found, err := at.get(d, &k); err != nil || !found || k.Of != own.mark() {
		return nil, err
	}
	return good(k.All), nil
}

// wished is what somebody has typed at the start screen
type wished struct {
	Wish   string `json:"wish"`
	Change string `json:"change"` // the program that should be different
	Repair bool   `json:"repair"` // because it has made a mistake
	at     time.Time
}

const tries = 4 // then an AI has had enough of them

// needs is all that somebody has said about it
func (w wished) needs(old little) string {
	switch {
	case w.Repair:
		return old.Wish
	case w.Change != "":
		return old.Wish + "\nWhat should be different now: " + w.Wish
	}
	return w.Wish
}

// order is the letter for this wish, as far as somebody has to see it, and all of it
func (w wished) order(old little) (seen, text string) {
	seen = "What you need: " + w.Wish
	switch {
	case w.Repair:
		seen = "The program \"" + old.Name + "\" has made a mistake and should be repaired. What you needed: " + some(old.Wish) +
			"\nWith it goes the program, and this mistake: " + old.fault + "\nThe mistake can hold small pieces of what the program remembers. Everything else that it remembers stays here."
		return seen, programs.Letter(w.needs(old), old.Text, old.fault)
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

// mayMake asks whether this may go out. The rules are the same for everybody, so nobody has
// to read them. But everybody can.
func mayMake(ask func(question string) (answer string, gone bool), seen, text, name string, m outside.Model) bool {
	host := shown(m.Host())
	key := ""
	if m.Secret != "" {
		key = " Your key goes there too."
	}
	for {
		a, gone := ask(sheet("Shall "+short(name)+" write it?", seen,
			fmt.Sprintf("This goes to %s, for the model %s, with the rules for such programs. They are the same for everybody and say nothing about you or this computer.%s If the program has a mistake, it goes back there with that mistake, at most %d times.", host, shown(m.Model), key, tries-1),
			"Type yes and press Enter to send it. Type all to read every word of it first. Esc sends nothing."))
		switch {
		case a == escape || gone:
			return false
		case isYes(a, "yes"):
			return true
		case !isYes(a, "all"):
			continue
		}
		all := leaves(text)
		for i := 0; i < len(all); {
			a, gone := ask(maySend(name, host, m, all[i], i+1, len(all), false))
			switch {
			case a == escape || gone:
				return false
			case i < len(all)-1:
				i++
			case isYes(a, "yes"):
				return true
			default:
				i = 0
			}
		}
	}
}

// write lets an AI write until the program works. ask sends one letter and brings the answer.
func (w wished) write(old little, by string, ask func(try int, text string) (string, error), check func(text string) error) (little, error) {
	_, text := w.order(old)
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
			return little{}, err
		}
		code, err := programs.Code(answer)
		if err == nil {
			err = check(code)
		}
		if errors.Is(err, context.Canceled) { // somebody has had enough
			return little{}, err
		}
		if err == nil {
			return little{Name: programs.Name(code, wish), Wish: wish, By: by, Text: code}, nil
		}
		if try == tries {
			enough := func(err error) string {
				return fmt.Sprintf("%s has tried it %d times, and there is still a mistake in it: %s. Say it in other words, or in smaller steps", by, tries, strings.TrimRight(oneLine(err.Error()), ". "))
			}
			return little{}, unfit{here: enough(readHere(err)), told: enough(err)}
		}
		text = programs.Letter(w.needs(old), cmp.Or(code, old.Text), programs.Short(err.Error()))
	}
}
