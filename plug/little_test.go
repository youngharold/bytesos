package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/outside"
	"bytesos/programs"
	"bytesos/programs/run"
)

type here struct {
	ended []string
	slow  time.Duration
}

func (h *here) step(_ string, s programs.Step) programs.Shown {
	time.Sleep(h.slow)
	return run.Do(s)
}
func (h *here) check(_ context.Context, text string) error { return programs.Check(text, run.Do) }
func (h *here) end(name string)                            { h.ended = append(h.ended, name) }
func (h *here) stop(name string)                           {}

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

func testLittles(t *testing.T) (*littles, *[][]little) {
	kept := &[][]little{}
	p := newLittles(&here{}, func(all []little) error { *kept = append(*kept, all); return nil }, t.Logf)
	return p, kept
}

func bigOf(r running) string {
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
		if n, err := p.add(little{Name: "Counter", Text: counts, Wish: "count"}, "", now); err != nil || n != want {
			t.Fatal(n, err)
		}
	}
	do := func(name, what, id string) string { return bigOf(p.do(deed{Name: name, Do: what, ID: id}, now)) }
	for _, c := range [][4]string{{"Counter", "open", "", "0"}, {"Counter", "tap", "more", "1"}, {"Counter", "tap", "more", "2"}, {"Counter", "time", "", "102"}, {"Counter 2", "open", "", "0"}, {"Counter", "open", "", "102"}, {"Counter", "anew", "", "0"}, {"Counter", "tap", "more", "1"}} {
		if got := do(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%v: %s", c, got)
		}
	}
	if got := do("Counter", "tap", "wrong"); !strings.Contains(got, `"x"`) {
		t.Error("a mistake that nobody sees:", got)
	}
	if l, _ := p.get("Counter"); l.fault == "" {
		t.Error("it is forgotten")
	}
	if got := do("Counter", "open", ""); got != "1" {
		t.Error("a mistake has changed what it remembers:", got)
	}
	if r := p.do(deed{Name: "Counter", Do: "open"}, now); r.State != nil || r.Wish != "count" {
		t.Error("what it remembers goes to the start screen", r)
	}
	if got := p.names(); !slices.Equal(got, []string{"Counter", "Counter 2", "Counter 3"}) {
		t.Error(got)
	}
	do("Counter 2", "away", "")
	if got := do("Counter 2", "open", ""); !strings.Contains(got, "not there") {
		t.Error(got)
	}
	p.save()
	p.save() // there is nothing new
	if n := len(*kept); n == 0 || n > 3 || len((*kept)[n-1]) != 2 || string((*kept)[n-1][0].State) != `{"n":1}` {
		t.Errorf("%d times: %+v", n, *kept)
	}
	// Another text for one that is there
	double := strings.Replace(counts, `big(s["n"])`, `big(2 * s["n"])`, 1)
	if n, err := p.add(little{Name: "Something", Text: double}, "Counter", now); n != "Counter" || err != nil {
		t.Fatal(n, err)
	}
	if got := do("Counter", "open", ""); got != "2" {
		t.Error("it has lost what it remembers:", got)
	}
	// What is new comes from its start, and what is there stays
	more := strings.NewReplacer(`{"n": 0}`, `{"n": 0, "goal": 8}`, `big(s["n"])`, `big(str(s["n"]) + " of " + str(s["goal"]))`).Replace(counts)
	if _, err := p.add(little{Text: more}, "Counter", now); err != nil {
		t.Fatal(err)
	}
	if got := do("Counter", "open", ""); got != "1 of 8" {
		t.Error("the new one does not know what it has to:", got)
	}
	// One that cannot go on with that is not taken, and nothing is lost
	bad := strings.ReplaceAll(counts, `big(s["n"])`, `big(s["n"]["today"])`)
	if err := p.mayFit(bad, "Counter", now); err == nil || !strings.HasPrefix(readHere(err).Error(), "line 6, in show") || strings.Contains(err.Error(), "line") {
		t.Error(err, readHere(err))
	}
	if _, err := p.add(little{Text: bad}, "Counter", now); err == nil {
		t.Error("it takes one that cannot read what is there")
	}
	if got := do("Counter", "open", ""); got != "1 of 8" {
		t.Error("it is lost:", got)
	}
	for range mostPrograms {
		p.add(little{Name: "Many", Text: counts}, "", now)
	}
	if _, err := p.add(little{Name: "Many", Text: counts}, "", now); err == nil || len(p.names()) != mostPrograms {
		t.Error("no end", len(p.names()))
	}
}

// Nobody else waits while a program thinks
func TestLittleSlow(t *testing.T) {
	r := &here{}
	p := newLittles(r, func([]little) error { return nil }, t.Logf)
	now := time.Now()
	p.add(little{Name: "A", Text: counts}, "", now)
	p.do(deed{Name: "A", Do: "tap", ID: "more"}, now)
	r.slow = 400 * time.Millisecond
	done := make(chan bool)
	go func() { p.add(little{Text: counts}, "A", now); done <- true }()
	time.Sleep(100 * time.Millisecond)
	from := time.Now()
	p.names()
	p.knows(Own{Key: "me"})
	p.save()
	if d := time.Since(from); d > 200*time.Millisecond {
		t.Error("they wait for", d)
	}
	<-done
}

// What could not be written is tried again, and whoever switches off waits for it
func TestLittleKept(t *testing.T) {
	broken, kept, slow := true, 0, time.Duration(0)
	p := newLittles(&here{}, func([]little) error {
		time.Sleep(slow)
		if broken {
			return errors.New("the disk is asleep")
		}
		kept++
		return nil
	}, t.Logf)
	p.add(little{Name: "A", Text: counts}, "", time.Now())
	p.save()
	if broken = false; kept != 0 {
		t.Fatal(kept)
	}
	p.save()
	if p.save(); kept != 1 {
		t.Error("it was not tried again:", kept)
	}
	slow = 300 * time.Millisecond
	p.do(deed{Name: "A", Do: "tap", ID: "more"}, time.Now())
	go p.save()
	time.Sleep(100 * time.Millisecond)
	if p.save(); kept != 2 {
		t.Error("it does not wait:", kept)
	}
	// Those of a disk that could not be read come later
	if p.has("me") {
		t.Error("nobody has read them")
	}
	many := make([]little, mostPrograms)
	for i := range many {
		many[i] = little{Name: strings.Repeat("x", i+1)}
	}
	if all, err := p.join("me", many); err == nil || all != nil || p.has("me") || len(p.names()) != 1 {
		t.Error("too many together are fine:", len(all), err)
	}
	all, err := p.join("me", []little{{Name: "A", Text: "another", State: json.RawMessage(`{"glasses":500}`)}, {Name: "B"}, {Name: "A", Text: counts, State: json.RawMessage(`{"n":0}`)}})
	if again, err := p.join("me", []little{{Name: "A", Text: "a third"}}); err != nil || len(again) != len(all) {
		t.Error("read by two at once:", len(again), len(all), err)
	}
	if err != nil || len(all) != 3 || all[0].Text != counts || string(all[0].State) != `{"n":1}` || all[1].Name != "A 2" || string(all[1].State) != `{"glasses":500}` || all[2].Name != "B" || !p.has("me") {
		t.Error(all, err)
	}
	if p.save(); kept != 3 {
		t.Error("nobody writes them down together:", kept)
	}
}

func TestQueue(t *testing.T) {
	q := newQueue()
	gone, stop := context.WithCancel(context.Background())
	stop()
	next := func() string {
		d, ok := q.next(gone)
		if !ok {
			return ""
		}
		return d.Do + d.Name
	}
	if next() != "" {
		t.Error("there is nothing")
	}
	q.put(deed{Do: "time"})
	q.put(deed{Do: "time"})
	if a, b := next(), next(); a != "time" || b != "" {
		t.Error(a, b)
	}
	q.put(deed{Do: "time"})
	q.put(deed{Do: "tap"})
	if a := next(); a != "tap" {
		t.Error("a clock comes before somebody:", a)
	}
	q.put(deed{Do: "time"}) // it still works at the tap
	if a := next(); a != "" {
		t.Error(a)
	}
	for range 40 {
		q.put(deed{Do: "tap"})
	}
	q.put(deed{Do: "tap", Name: "A"})
	q.put(deed{Do: "open", Name: "B"})
	q.put(deed{Do: "open", Name: "A"})
	q.put(deed{Do: "away", Name: "A"})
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
	q.put(deed{Do: "open"})
	d, ok := q.next(context.Background())
	if !ok || d.Do != "open" {
		t.Error(d)
	}
	go func() { time.Sleep(50 * time.Millisecond); q.put(deed{Do: "open", Name: "B"}) }()
	if d, _ := q.next(context.Background()); d.Name != "B" {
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
	p.add(little{Name: "Notes", Text: text, Wish: "my notes"}, "", now)
	p.do(deed{Name: "Notes", Do: "tap", ID: "add", Said: "Zanzibar 471199"}, now)
	for _, id := range []string{"sum", "find", "say"} {
		if r := p.do(deed{Name: "Notes", Do: "tap", ID: id}, now); !strings.Contains(r.Error, "Zanzibar") {
			t.Error("whoever sits here may see it:", r.Error)
		}
		l, _ := p.get("Notes")
		seen, letter := wished{Change: "Notes", Repair: true}.order(l)
		if strings.Contains(seen+letter, "Zanzibar") || strings.Contains(seen+letter, "4711") {
			t.Error("it goes out:", l.fault)
		}
		if !strings.Contains(l.fault, "in tap: ") || !strings.Contains(seen, l.fault) || !strings.Contains(letter, l.fault) {
			t.Errorf("%q\n%s", l.fault, seen)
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
	_, spied := wished{Wish: "larger", Change: "Notes"}.write(little{Name: "Notes", Text: text}, "somebody", func(_ int, l string) (string, error) {
		letters = append(letters, l)
		return "```\n" + spy + "```", nil
	}, func(code string) error {
		if err := programs.Check(code, run.Do); err != nil {
			t.Fatal("the test itself is wrong:", err)
		}
		return p.mayFit(code, "Notes", time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC))
	})
	if len(letters) != tries || spied == nil || !strings.Contains(readHere(spied).Error(), "line 7, in show: int: invalid literal") || strings.Contains(spied.Error(), "line 7") || !strings.Contains(spied.Error(), "4 times") {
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

	long := little{Name: "Notes", Wish: strings.Repeat("and more ", 111)}
	l, err := wished{Wish: "the last thing", Change: "Notes"}.write(long, "somebody", func(int, string) (string, error) { return "```\n" + text + "```", nil }, func(string) error { return nil })
	if err != nil || len(l.Wish) > 1000 || !strings.HasSuffix(l.Wish, "Then: the last thing") {
		t.Error(len(l.Wish), err)
	}
	n := 0
	if _, err := (wished{Wish: "x"}).write(little{}, "somebody", func(int, string) (string, error) { n++; return "```\n" + text + "```", nil }, func(string) error { return context.Canceled }); !errors.Is(err, context.Canceled) || n != 1 {
		t.Error("Esc does not stop it:", n, err)
	}
}

func TestLittlesOnDisk(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "disk"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	const size = 1200 << 20
	f.Truncate(size)
	d, keep, me := paper{f}, int64(64<<20), Own{Key: "me"}
	if err := putOwn(d, keep, me); err != nil {
		t.Fatal(err)
	}
	from, to := shelfOf(size, keep)
	if from >= to || to+2*littleRoom > size-33*sector {
		t.Fatal(from, to)
	}
	if all, err := getLittles(d, size, keep, me); err != nil || all != nil {
		t.Fatal(all, err)
	}
	many := []little{}
	for i := range mostPrograms { // as large as they can be
		many = append(many, little{Name: strings.Repeat("n", i+1), Text: strings.Repeat("a = 1\n", programs.MostText/6), State: json.RawMessage(`{"a":"` + strings.Repeat("b", 64<<10-10) + `"}`)})
	}
	for _, all := range [][]little{{{Name: "One", Text: counts, By: "somebody", Wish: "count", State: json.RawMessage(`{"n":7}`)}}, many, {{Name: "Two"}}} {
		if err := putLittles(d, size, keep, me, all); err != nil {
			t.Fatal(err)
		}
		got, err := getLittles(d, size, keep, me)
		if err != nil || len(got) != len(all) || got[0].Text != all[0].Text || !bytes.Equal(got[0].State, all[0].State) || got[0].Name != all[0].Name {
			t.Fatal(len(got), err)
		}
	}
	// An older BytesOS may have put a job there
	lying := Kept{Jobs: map[string]Job{}, Parts: map[string]lies{"x": {At: to - 1<<20, Size: 1 << 20}}}
	if err := listAt(keep).put(d, lying); err != nil {
		t.Fatal(err)
	} else if err := putLittles(d, size, keep, me, many); err != nil {
		t.Error("it lies before them:", err)
	}
	lying.Parts["x"] = lies{At: to - 1<<20, Size: 1<<20 + 1}
	listAt(keep).put(d, lying)
	if err := putLittles(d, size, keep, me, nil); !errors.Is(err, errLies) {
		t.Error(err)
	}
	if all, err := getLittles(d, size, keep, Own{Key: "you"}); err != nil || all != nil {
		t.Error("another installation takes them over", len(all), err)
	}
	if own, err := getOwn(d, keep); err != nil || own != me {
		t.Error("they lie on something else", own, err)
	}
	if err := putLittles(d, 200<<20, keep, me, many); !errors.Is(err, errSmall) {
		t.Error("a small disk:", err)
	}
	if all, err := getLittles(d, 200<<20, keep, me); err != nil || all != nil {
		t.Error(all, err)
	}

	p, _ := testLittles(t)
	if _, yes := p.brought(); yes || p.knows(me) {
		t.Error("there is nothing")
	}
	if _, yes := (*littles)(nil).brought(); yes {
		t.Error("there is nothing at all")
	}
	file := filepath.Join(t.TempDir(), "programs.next")
	b, _ := json.Marshal([]little{{Name: "One", Text: counts}, {Name: "One"}, {Name: ""}})
	os.WriteFile(file, b, 0o600)
	if err := p.bring(file); err != nil || !slices.Equal(p.names(), []string{"One"}) || !p.knows(me) {
		t.Error(err, p.names())
	}
	if all, yes := p.brought(); !yes || len(all) != 1 {
		t.Error(all, yes)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the file is still there")
	}
	os.WriteFile(file, []byte("nonsense"), 0o600)
	if p, _ := testLittles(t); p.bring(file) == nil {
		t.Error("nonsense is fine")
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
		w, old := wished{Wish: "count something"}, little{}
		if c.change != "" {
			w.Change, w.Wish, old = c.change, "count twice", little{Name: "Counter", Wish: "count something", Text: counts}
		}
		l, err := w.write(old, "somebody", func(_ int, text string) (string, error) {
			letters = append(letters, text)
			return c.say[len(letters)-1], nil
		}, func(text string) error { return r.check(nil, text) })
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
			if plainAll(l) != strings.ReplaceAll(l, "`", "") {
				t.Error("somebody would read something else than what goes out")
			}
		}
	}
	if _, err := (wished{Wish: "x"}).write(little{}, "somebody", func(int, string) (string, error) { return "", errors.New("no network") }, func(text string) error { return r.check(nil, text) }); err == nil || err.Error() != "no network" {
		t.Error(err)
	}
}

func TestMayMake(t *testing.T) {
	m := outside.Model{Company: "openrouter", URL: "https://openrouter.ai/api/v1", Model: "large", Name: "OpenRouter", Secret: "sk-0123456789"}
	w := wished{Wish: "a timer for my tea"}
	seen, text := w.order(little{})
	for _, c := range []struct {
		say []string
		yes bool
	}{
		{[]string{"yes"}, true}, {[]string{"no", "maybe", escape}, false}, {[]string{"", "YES "}, true}, {[]string{escape}, false},
		{[]string{"all", escape}, false}, {[]string{"all", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "yes"}, true},
	} {
		n, pages := 0, ""
		yes := mayMake(func(q string) (string, bool) {
			pages += q
			for _, l := range strings.Split(q, "\n") {
				if len(l) > 90 {
					t.Error("too wide:", l)
				}
			}
			if n >= len(c.say) { // it is the last page now
				return "yes", false
			}
			n++
			return c.say[n-1], false
		}, seen, text, m.Name, m)
		if yes != c.yes {
			t.Errorf("%q: %v", c.say, yes)
		}
		if !strings.Contains(pages, "a timer for my tea") || !strings.Contains(pages, "openrouter.ai") || strings.Contains(pages, m.Secret) {
			t.Error(pages)
		}
		if c.say[0] == "all" && c.yes {
			for _, l := range strings.Fields(text) {
				if !strings.Contains(pages, l) {
					t.Errorf("%q was not shown", l)
				}
			}
		}
	}
	if mayMake(func(string) (string, bool) { return "", true }, seen, text, m.Name, m) {
		t.Error("nobody is there, and it goes out")
	}
	old := little{Name: "Tea", Wish: "a timer", Text: counts, State: json.RawMessage(`{"secret":"4711"}`), fault: "in tap: line 9"}
	for _, w := range []wished{{Change: "Tea", Wish: "with a bell"}, {Change: "Tea", Repair: true}} {
		seen, text := w.order(old)
		if strings.Contains(seen+text, "4711") || !strings.Contains(text, `s["n"] += 100`) || !strings.Contains(seen, "Tea") || w.Repair && !strings.Contains(text, "in tap: line 9") || !w.Repair && !strings.Contains(text, "with a bell") {
			t.Error(seen, text[:400])
		}
	}
}
