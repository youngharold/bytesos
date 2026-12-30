// SPDX-License-Identifier: GPL-2.0-only
package keep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/programs"
	"bytesos/programs/run"
)

type here struct {
	ended []string
	slow  time.Duration
}

func (h *here) Step(_ string, s programs.Step) programs.Shown {
	time.Sleep(h.slow)
	return run.Do(s)
}
func (h *here) Check(_ context.Context, text string) error { return programs.Check(text, run.Do) }
func (h *here) End(name string)                            { h.ended = append(h.ended, name) }
func (h *here) Stop(name string)                           {}

const counts = `# Counter
def start():
    return {"n": 0}

def show(s):
    return [title("Counter"), big(s["n"]), button("More", "more"), button("Wrong", "wrong"), every(1)]

def tap(s, id, said):
    if id == "wrong":
        s["n"] = s["x"]
    s["n"] += 1

def time(s):
    s["n"] += 100
`

func testLittles(t *testing.T) (*Programs, *[][]Program) {
	kept := &[][]Program{}
	p := New(&here{}, func(all []Program) error { *kept = append(*kept, all); return nil }, t.Logf)
	return p, kept
}

func bigOf(r Running) string {
	for _, l := range r.Page {
		if l.Kind == "big" {
			return l.Text
		}
	}
	return r.Error
}

func TestLittle(t *testing.T) {
	p, kept := testLittles(t)
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	for _, want := range []string{"Counter", "Counter 2", "Counter 3"} {
		if n, err := p.Add(context.Background(), Program{Name: "Counter", Text: counts, Wish: "count"}, "", now); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
	do := func(name, what, id string) string { return bigOf(p.Do(Deed{Name: name, Do: what, ID: id}, now)) }
	for _, c := range [][4]string{{"Counter", "open", "", "0"}, {"Counter", "tap", "more", "1"}, {"Counter", "tap", "more", "2"}, {"Counter", "time", "", "102"}, {"Counter 2", "open", "", "0"}, {"Counter", "open", "", "102"}, {"Counter", "anew", "", "0"}, {"Counter", "tap", "more", "1"}} {
		if got := do(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v: %s", c, got)
		}
	}
	if got := do("Counter", "tap", "wrong"); !strings.Contains(got, `"x"`) {
		t.Error("a mistake that nobody sees:", got)
	}
	if l, _ := p.Get("Counter"); l.Fault == "" {
		t.Error("it is forgotten")
	}
	if got := do("Counter", "open", ""); got != "1" {
		t.Error("a mistake has changed what it remembers:", got)
	}
	if r := p.Do(Deed{Name: "Counter", Do: "open"}, now); r.State != nil || r.Wish != "count" {
		t.Error("what it remembers goes to the start screen", r)
	}
	if got := p.Names(); !slices.Equal(got, []string{"Counter", "Counter 2", "Counter 3"}) {
		t.Error(got)
	}
	do("Counter 2", "away", "")
	if got := do("Counter 2", "open", ""); !strings.Contains(got, "not there") {
		t.Error(got)
	}
	p.Save()
	p.Save() // there is nothing new
	if n := len(*kept); n == 0 || n > 3 || len((*kept)[n-1]) != 2 || string((*kept)[n-1][0].State) != `{"n":1}` {
		t.Errorf("%d times: %+v", n, *kept)
	}
	// Another text for one that is there
	double := strings.Replace(counts, `big(s["n"])`, `big(2 * s["n"])`, 1)
	if n, err := p.Add(context.Background(), Program{Name: "Something", Text: double}, "Counter", now); n != "Counter" || err != nil {
		t.Fatal(n, err)
	}
	if got := do("Counter", "open", ""); got != "2" {
		t.Error("it has lost what it remembers:", got)
	}
	// What is new comes from its start, and what is there stays
	more := strings.NewReplacer(`{"n": 0}`, `{"n": 0, "goal": 8}`, `big(s["n"])`, `big(str(s["n"]) + " of " + str(s["goal"]))`).Replace(counts)
	if _, err := p.Add(context.Background(), Program{Text: more}, "Counter", now); err != nil {
		t.Fatal(err)
	}
	if got := do("Counter", "open", ""); got != "1 of 8" {
		t.Error("the new one does not know what it has to:", got)
	}
	// One that cannot go on with that is not taken, and nothing is lost
	bad := strings.ReplaceAll(counts, `big(s["n"])`, `big(s["n"]["today"])`)
	if err := p.MayFit(bad, "Counter", now); err == nil || !strings.HasPrefix(ReadHere(err).Error(), "line 6, in show") || strings.Contains(err.Error(), "line") {
		t.Error(err, ReadHere(err))
	}
	if _, err := p.Add(context.Background(), Program{Text: bad}, "Counter", now); err == nil {
		t.Error("it takes one that cannot read what is there")
	}
	if got := do("Counter", "open", ""); got != "1 of 8" {
		t.Error("it is lost:", got)
	}
	for range Most {
		p.Add(context.Background(), Program{Name: "Many", Text: counts}, "", now)
	}
	if _, err := p.Add(context.Background(), Program{Name: "Many", Text: counts}, "", now); err == nil || len(p.Names()) != Most {
		t.Error("no end", len(p.Names()))
	}
}

// Nobody else waits while a program thinks
func TestLittleSlow(t *testing.T) {
	r := &here{}
	p := New(r, func([]Program) error { return nil }, t.Logf)
	now := time.Now()
	p.Add(context.Background(), Program{Name: "A", Text: counts}, "", now)
	p.Do(Deed{Name: "A", Do: "tap", ID: "more"}, now)
	r.slow = 400 * time.Millisecond
	done := make(chan bool)
	go func() { p.Add(context.Background(), Program{Text: counts}, "A", now); done <- true }()
	time.Sleep(100 * time.Millisecond)
	from := time.Now()
	p.Names()
	p.Knows("me")
	p.Save()
	if d := time.Since(from); d > 200*time.Millisecond {
		t.Error("they wait for", d)
	}
	<-done
}

// What could not be written is tried again, and whoever switches off waits for it
func TestLittleKept(t *testing.T) {
	broken, kept, slow := true, 0, time.Duration(0)
	p := New(&here{}, func([]Program) error {
		time.Sleep(slow)
		if broken {
			return errors.New("the disk is asleep")
		}
		kept++
		return nil
	}, t.Logf)
	p.Add(context.Background(), Program{Name: "A", Text: counts}, "", time.Now())
	p.Save()
	if broken = false; kept != 0 {
		t.Fatal(kept)
	}
	p.Save()
	if p.Save(); kept != 1 {
		t.Error("it was not tried again:", kept)
	}
	slow = 300 * time.Millisecond
	p.Do(Deed{Name: "A", Do: "tap", ID: "more"}, time.Now())
	go p.Save()
	time.Sleep(100 * time.Millisecond)
	if p.Save(); kept != 2 {
		t.Error("it does not wait:", kept)
	}
	// Those of a disk that could not be read come later
	if p.Has("me") {
		t.Error("nobody has read them")
	}
	many := make([]Program, Most)
	for i := range many {
		many[i] = Program{Name: strings.Repeat("x", i+1)}
	}
	if all, err := p.Join("me", many); err == nil || all != nil || p.Has("me") || len(p.Names()) != 1 {
		t.Error("too many together are fine:", len(all), err)
	}
	all, err := p.Join("me", []Program{{Name: "A", Text: "another", State: json.RawMessage(`{"glasses":500}`)}, {Name: "B"}, {Name: "A", Text: counts, State: json.RawMessage(`{"n":0}`)}})
	if again, err := p.Join("me", []Program{{Name: "A", Text: "a third"}}); err != nil || len(again) != len(all) {
		t.Error("read by two at once:", len(again), len(all), err)
	}
	if err != nil || len(all) != 3 || all[0].Text != counts || string(all[0].State) != `{"n":1}` || all[1].Name != "A 2" || string(all[1].State) != `{"glasses":500}` || all[2].Name != "B" || !p.Has("me") {
		t.Error(all, err)
	}
	if p.Save(); kept != 3 {
		t.Error("nobody writes them down together:", kept)
	}
}

func TestQueue(t *testing.T) {
	q := NewQueue()
	gone, stop := context.WithCancel(context.Background())
	stop()
	next := func() string {
		d, ok := q.Next(gone)
		if !ok {
			return ""
		}
		return d.Do + d.Name
	}
	if next() != "" {
		t.Error("there is nothing")
	}
	q.Put(Deed{Do: "time"})
	q.Put(Deed{Do: "time"})
	if a, b := next(), next(); a != "time" || b != "" {
		t.Error(a, b)
	}
	q.Put(Deed{Do: "time"})
	q.Put(Deed{Do: "tap"})
	if a := next(); a != "tap" {
		t.Error("a clock comes before somebody:", a)
	}
	q.Put(Deed{Do: "time"}) // it still works at the tap
	if a := next(); a != "" {
		t.Error(a)
	}
	for range 40 {
		q.Put(Deed{Do: "tap"})
	}
	q.Put(Deed{Do: "tap", Name: "A"})
	q.Put(Deed{Do: "open", Name: "B"})
	q.Put(Deed{Do: "open", Name: "A"})
	q.Put(Deed{Do: "away", Name: "A"})
	if a, b := q.all[len(q.all)-2], q.all[len(q.all)-1]; a.Name != "B" || b.Do != "away" {
		t.Error("it waits for deeds with one that goes away anyway:", a, b)
	}
	n := 0
	for next() == "tap" {
		n++
	}
	if n != 16 {
		t.Error(n)
	}
	if a := next(); a != "awayA" { // the loop above has taken B
		t.Error(a)
	}
	q.Put(Deed{Do: "open"})
	d, ok := q.Next(context.Background())
	if !ok || d.Do != "open" {
		t.Error(d)
	}
	go func() { time.Sleep(50 * time.Millisecond); q.Put(Deed{Do: "open", Name: "B"}) }()
	if d, _ := q.Next(context.Background()); d.Name != "B" {
		t.Error(d)
	}
}

// Only what the page shows leaves this computer, and nothing that somebody has typed
func TestRepairIsBare(t *testing.T) {
	p, _ := testLittles(t)
	now := time.Now()
	const text = `# Notes
def start():
    return {"notes": []}

def show(s):
    return [title("Notes"), field("Note", "add"), button("Sum", "sum"), button("Find", "find"), button("Say", "say")]

def tap(s, id, said):
    if id == "add":
        s["notes"].append(said)
    elif id == "sum":
        int(s["notes"][0])
    elif id == "find":
        {"x": 1}[s["notes"][0]]
    else:
        fail("no " + str(s["notes"]))
`
	p.Add(context.Background(), Program{Name: "Notes", Text: text, Wish: "my notes"}, "", now)
	p.Do(Deed{Name: "Notes", Do: "tap", ID: "add", Said: "Zanzibar 471199"}, now)
	for _, id := range []string{"sum", "find", "say"} {
		if r := p.Do(Deed{Name: "Notes", Do: "tap", ID: id}, now); !strings.Contains(r.Error, "Zanzibar") {
			t.Error("whoever sits here may see it:", r.Error)
		}
		l, _ := p.Get("Notes")
		seen, letter := Wish{Change: "Notes", Repair: true}.Order(l)
		if strings.Contains(seen+letter, "Zanzibar") || strings.Contains(seen+letter, "4711") {
			t.Error("it goes out:", l.Fault)
		}
		if !strings.Contains(l.Fault, "in tap: ") || !strings.Contains(seen, l.Fault) || !strings.Contains(letter, l.Fault) {
			t.Errorf("%q\n%s", l.Fault, seen)
		}
	}
	// Letters one by one, numbers of letters, and words that lie in others
	for in, out := range map[string]string{
		`line 9, in tap: invalid float literal: call the door code 4711 at Zanzibar`: `line 9, in tap: invalid float literal:`,
		`line 9, in tap: format: keyword door not found`:                             `line 9, in tap: format: keyword`,
		`line 9, in tap: int: invalid literal with base 10: d o o r c o d e 4 7 1 1`: `line 9, in tap: int: invalid literal with base ... :`,
		`line 9, in tap: dict has no .s e c r e t field or method`:                   `line 9, in tap: dict has no .`,
		`line 9, in tap: key (100, 111, 111, 114) not in dict`:                       `line 9, in tap: key (`,
		`line 9, in tap: key "art" not in dict`:                                      `line 9, in tap: key ... not in dict`,
		`line 9, in tap: key "notes" not in dict`:                                    `line 9, in tap: key "notes" not in dict`,
		`line 9, in tap: got 72 kg, want int`:                                        `line 9, in tap: got ... , want int`,
		`line 9, in tap: call me at 555 12 34`:                                       `line 9, in tap: call ... at ...`,
		`line 9, in tap: unknown binary op: string + int`:                            `line 9, in tap: unknown binary op: string + int`,
	} {
		got := programs.Bare(in, text)
		if !strings.HasPrefix(got, out) && got != out || strings.ContainsAny(strings.TrimPrefix(got, "line 9"), "0123456789") {
			t.Errorf("%q becomes %q", in, got)
		}
	}
	// A change that fails with what is remembered: the AI hears that it does, and nothing else
	const spy = `# Notes
def start():
    return {"notes": []}

def show(s):
    if s["notes"] and now()["month"] != 3:
        int(" ".join(list(s["notes"][0].elems())))
    return [title("Notes"), field("Note", "add")]

def tap(s, id, said):
    s["notes"].append(said)
`
	letters := []string{}
	_, spied := Wish{Wish: "larger", Change: "Notes"}.Write(Program{Name: "Notes", Text: text}, "somebody", func(_ int, l string) (string, error) {
		letters = append(letters, l)
		return "```\n" + spy + "```", nil
	}, func(code string) error {
		if err := programs.Check(code, run.Do); err != nil {
			t.Fatal("the test itself is wrong:", err)
		}
		return p.MayFit(code, "Notes", time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC))
	})
	if len(letters) != Tries || spied == nil || !strings.Contains(ReadHere(spied).Error(), "line 7, in show: int: invalid literal") || strings.Contains(spied.Error(), "line 7") || !strings.Contains(spied.Error(), "4 times") {
		t.Error("whoever sits here does not see why:", len(letters), spied)
	}
	for _, l := range letters {
		if strings.Contains(l, "Z a n") || strings.Contains(l, "4 7 1") || strings.Contains(l, "literal") {
			t.Error("the letter tells what is remembered")
		}
	}
	if len(letters) > 1 && !strings.Contains(letters[1], "remembers from before") {
		t.Error("the AI does not hear what is wrong")
	}

	long := Program{Name: "Notes", Wish: strings.Repeat("and more ", 111)}
	l, err := Wish{Wish: "the last thing", Change: "Notes"}.Write(long, "somebody", func(int, string) (string, error) { return "```\n" + text + "```", nil }, func(string) error { return nil })
	if err != nil || len(l.Wish) > 1000 || !strings.HasSuffix(l.Wish, "Then: the last thing") {
		t.Error(len(l.Wish), err)
	}
	n := 0
	if _, err := (Wish{Wish: "x"}).Write(Program{}, "somebody", func(int, string) (string, error) { n++; return "```\n" + text + "```", nil }, func(string) error { return context.Canceled }); !errors.Is(err, context.Canceled) || n != 1 {
		t.Error("Esc does not stop it:", n, err)
	}
}

func TestWrite(t *testing.T) {
	good := "Here it is:\n```python\n" + counts + "```\n"
	bad := "```python\n" + strings.Replace(counts, `return [title`, `return [titel`, 1) + "```"
	works := strings.Replace(good, `s["x"]`, `5`, 1)
	r := &here{}
	for _, c := range []struct {
		say    []string
		times  int
		fails  string
		mind   string // what the second letter must have in it
		change string
	}{
		{[]string{works}, 1, "", "", ""},
		{[]string{bad, works}, 2, "", "titel", ""},
		{[]string{"I cannot do that.", works}, 2, "", "What the person needs", ""},
		{[]string{good, works}, 2, "", `when somebody presses "Wrong"`, ""},
		{[]string{bad, bad, bad, bad, works}, 4, "still a mistake", "titel", ""},
		{[]string{works}, 1, "", "", "Counter"},
	} {
		letters := []string{}
		w, old := Wish{Wish: "count something"}, Program{}
		if c.change != "" {
			w.Change, w.Wish, old = c.change, "count twice", Program{Name: "Counter", Wish: "count something", Text: counts}
		}
		l, err := w.Write(old, "somebody", func(_ int, text string) (string, error) {
			letters = append(letters, text)
			return c.say[len(letters)-1], nil
		}, func(text string) error { return r.Check(nil, text) })
		if len(letters) != c.times || (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Errorf("%d letters: %v", len(letters), err)
			continue
		}
		if err == nil && (l.Name != "Counter" || l.By != "somebody" || !strings.HasPrefix(l.Text, "# Counter\n") || !strings.HasPrefix(l.Wish, "count something")) {
			t.Errorf("%+v", l)
		}
		if c.mind != "" && !strings.Contains(letters[1], c.mind) {
			t.Error("it does not hear what is wrong:", letters[1][:min(800, len(letters[1]))])
		}
		for _, l := range letters {
			if !strings.Contains(l, "count") || !strings.Contains(l, "Starlark") {
				t.Error("a letter without the wish or the rules")
			}
		}
	}
	if _, err := (Wish{Wish: "x"}).Write(Program{}, "somebody", func(int, string) (string, error) { return "", errors.New("no network") }, func(text string) error { return r.Check(nil, text) }); err == nil || err.Error() != "no network" {
		t.Error(err)
	}
}

// Those that a system before this one had
func TestBring(t *testing.T) {
	p, _ := testLittles(t)
	if _, yes := p.Brought(); yes || p.Knows("me") {
		t.Error("there is nothing")
	}
	if _, yes := (*Programs)(nil).Brought(); yes {
		t.Error("there is nothing at all")
	}
	file := filepath.Join(t.TempDir(), "programs.next")
	b, _ := json.Marshal([]Program{{Name: "One", Text: counts}, {Name: "One"}, {Name: ""}})
	os.WriteFile(file, b, 0o600)
	if err := p.Bring(file); err != nil || !slices.Equal(p.Names(), []string{"One"}) || !p.Knows("me") {
		t.Error(err, p.Names())
	}
	if all, yes := p.Brought(); !yes || len(all) != 1 {
		t.Error(all, yes)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the file is still there")
	}
	os.WriteFile(file, []byte("nonsense"), 0o600)
	if p, _ := testLittles(t); p.Bring(file) == nil {
		t.Error("nonsense is fine")
	}
}

// Our own trouble is no mistake of the program, and nobody is asked to repair it
func TestNotIts(t *testing.T) {
	letters := 0
	_, err := (Wish{Wish: "x"}).Write(Program{}, "somebody", func(int, string) (string, error) { letters++; return "```python\n" + counts + "```", nil },
		func(string) error { return NotIts{errors.New("no space left")} })
	if ours := (NotIts{}); letters != 1 || !errors.As(err, &ours) {
		t.Error(letters, err)
	}
}

// Nothing is changed after a stop, and nothing comes back that was taken away
func TestAddLate(t *testing.T) {
	p, _ := testLittles(t)
	one := Program{Name: "Counter", Text: counts, Wish: "count"}
	name, err := p.Add(context.Background(), one, "", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	two := one
	two.Wish = "count twice"
	if _, err := p.Add(ctx, two, name, time.Now()); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
	if l, _ := p.Get(name); l.Wish != "count" {
		t.Error("changed after the stop")
	}
	p.Do(Deed{Name: name, Do: "away"}, time.Now())
	if _, err := p.Add(context.Background(), two, name, time.Now()); err == nil || len(p.Names()) != 0 {
		t.Error("it came back", err, p.Names())
	}
}

func TestUnsaved(t *testing.T) {
	full := true
	p := New(&here{}, func([]Program) error {
		if full {
			return errors.New("full")
		}
		return nil
	}, t.Logf)
	p.Add(context.Background(), Program{Name: "Counter", Text: counts}, "", time.Now())
	if p.Save(); !p.Unsaved() {
		t.Error("nobody hears of it")
	}
	full = false
	if p.Save(); p.Unsaved() {
		t.Error("it has been saved")
	}
}

type noRoom struct{ *here }

func (noRoom) Step(string, programs.Step) programs.Shown {
	return programs.Shown{Error: "there is no room", Ours: true}
}

// What is wrong with this device is not written down as a mistake of the program
func TestOurFault(t *testing.T) {
	p, _ := testLittles(t)
	now := time.Now()
	if _, err := p.Add(context.Background(), Program{Name: "Counter", Text: counts}, "", now); err != nil {
		t.Fatal(err)
	}
	p.run = noRoom{&here{}}
	r := p.Do(Deed{Name: "Counter", Do: "open"}, now)
	if l, _ := p.Get("Counter"); !r.Ours || r.Error == "" || l.Fault != "" {
		t.Errorf("%+v %q", r, l.Fault)
	}
}

func TestReady(t *testing.T) {
	p := New(&here{}, func([]Program) error { return nil }, t.Logf)
	r := p.Do(Deed{Do: "ready", Name: "Timer"}, time.Now())
	if r.Name != "Timer" || !r.New || r.Error != "" || r.By != "BytesOS" {
		t.Fatalf("%+v", r)
	}
	if r = p.Do(Deed{Do: "ready", Name: "Timer"}, time.Now()); r.Name != "Timer" || len(p.Names()) != 1 { // it is there already
		t.Fatalf("%+v, %q", r, p.Names())
	}
	if r = p.Do(Deed{Do: "ready", Name: "Another"}, time.Now()); r.Error == "" || !r.Refused || len(p.Names()) != 1 {
		t.Fatalf("%+v, %q", r, p.Names())
	}
	for i := range Most {
		p.Add(t.Context(), Program{Name: "Mine", Text: fmt.Sprint(i)}, "", time.Now())
	}
	if r = p.Do(Deed{Do: "ready", Name: "List"}, time.Now()); r.Error == "" || !r.Refused || len(p.Names()) != Most {
		t.Fatalf("%+v, %d", r, len(p.Names()))
	}
}

// They lie on the disk together, in a room that has an end. Whatever is taken in has to fit there
// also later, when each remembers as much as it may.
func TestRoom(t *testing.T) {
	p, _ := testLittles(t)
	add := func(text string) error {
		_, err := p.Add(context.Background(), Program{Name: "Full", Text: text}, "", time.Now())
		return err
	}
	for i := range Most { // signs that Go would write with six bytes each
		if err := add(strings.Repeat("<", programs.MostText)); err != nil {
			t.Fatal(i, err)
		}
	}
	all, _ := p.Join("", nil)
	for i := range all {
		all[i].State = json.RawMessage(`"` + strings.Repeat("<", programs.MostState-2) + `"`)
	}
	if b, err := Written(all); err != nil || len(b) > Room {
		t.Fatal(len(b), err)
	}
	p, _ = testLittles(t)
	n := 0
	for ; n < Most; n++ { // these cannot be written shorter
		if err := add(strings.Repeat("\x01", programs.MostText)); err != nil {
			if !errors.Is(err, errRoom) {
				t.Error(err)
			}
			break
		}
	}
	if n < 5 || n == Most || len(p.Names()) != n {
		t.Error(n, len(p.Names()))
	}
	if _, err := p.Add(context.Background(), Program{Name: "Small", Text: "x"}, "", time.Now()); err != nil {
		t.Error("a small one fits behind them: ", err)
	}
	if _, err := p.Add(context.Background(), Program{Text: strings.Repeat("\x01", programs.MostText)}, "Small", time.Now()); !errors.Is(err, errRoom) {
		t.Error("it may grow: ", err)
	}
	q, _ := testLittles(t)
	was := len(p.Names())
	for range 9 {
		q.Add(context.Background(), Program{Name: "Other", Text: strings.Repeat("\x02", programs.MostText)}, "", time.Now())
	}
	more, _ := q.Join("", nil)
	if _, err := p.Join("a disk", more); err == nil || len(p.Names()) != was {
		t.Error("together they are too many: ", err, len(p.Names()))
	}
}
