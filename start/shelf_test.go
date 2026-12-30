// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/outside"
	"bytesos/programs"
	"bytesos/programs/keep"
	steps "bytesos/programs/run"
)

type noRoom struct{}

func (noRoom) Step(_ string, s programs.Step) programs.Shown { return steps.Do(s) }
func (noRoom) Check(_ context.Context, text string) error    { return programs.Check(text, steps.Do) }
func (noRoom) End(string)                                    {}
func (noRoom) Stop(string)                                   {}

const water = `# Water
def start():
    return {"n": 0}

def show(s):
    return [title("Water"), big(s["n"]), button("One more", "more"), field("A note", "note")]

def tap(s, id, said):
    if id == "note":
        s["n"] += len(said)
    else:
        s["n"] += 1
`

// aPhone has programs, and does what the main loop would do with their news
type aPhone struct {
	*testing.T
	*Screen
	c    *canvas
	woke int
}

func phoneOf(t *testing.T, dir, home string) *aPhone {
	c, err := newCanvas(1440, 2560, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	p := &aPhone{t, &Screen{root: t.TempDir(), now: time.Now(), way: []visit{{page: "home"}}, question: make(chan string, 1), outgoing: make(chan string, 1)}, c, 0}
	if home != "" {
		p.conf.Agent = &Agent{URL: home + "/v1", Model: "large", Name: "the server", Questions: questions}
	}
	if p.shelf, err = newShelf(dir, noRoom{}); err != nil {
		t.Fatal(err)
	}
	p.draw(c)
	return p
}

func (p *aPhone) wait(what string, ready func() bool) {
	p.Helper()
	for end := time.After(20 * time.Second); !ready(); {
		select {
		case r := <-p.shelf.results():
			p.arrived(&r)
		case f := <-p.shelf.news():
			if f(p.Screen) {
				p.woke++
			}
		case <-end:
			p.Fatalf("%s: page %q, %+v", what, p.at().page, p.making)
		}
		p.now = time.Now()
		p.draw(p.c)
	}
}

// tap touches the thing that was drawn with this name, or the last one
func (p *aPhone) tap(id string) {
	p.Helper()
	p.draw(p.c)
	for _, o := range p.places {
		if o.id == id {
			o.do(p.Screen)
			p.draw(p.c)
			return
		}
	}
	p.Fatalf("no %q on page %q", id, p.at().page)
}

func (p *aPhone) number() string {
	if r := p.little.now; r != nil {
		for _, l := range r.Page {
			if l.Kind == "big" {
				return l.Text
			}
		}
		return r.Error
	}
	return ""
}

func homeOf(t *testing.T, say func(n int, text string) (int, string)) *httptest.Server {
	n := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var o struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		if json.Unmarshal(b, &o) != nil || o.Model != "large" || len(o.Messages) != 1 {
			t.Errorf("%s", b)
			return
		}
		n++
		status, text := say(n, o.Messages[0].Content)
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": text}}}})
	}))
	t.Cleanup(s.Close)
	return s
}

// From a wish to a program that is used, changed, closed, and there again after a restart
func TestProgramOnAPhone(t *testing.T) {
	letters := []string{}
	home := homeOf(t, func(n int, text string) (int, string) {
		letters = append(letters, text)
		switch n {
		case 1:
			return 200, "```python\n" + strings.Replace(water, "big(", "bigg(", 1) + "```"
		case 2:
			return 200, "Here it is:\n```python\n" + water + "```"
		}
		return 200, "```python\n" + strings.Replace(water, `+= 1`, `+= 10`, 1) + "```"
	})
	dir := filepath.Join(t.TempDir(), "programs")
	p := phoneOf(t, dir, home.URL)
	p.open(visit{page: "programs"})
	p.open(visit{page: "words", group: "make"})
	p.typed = "how many glasses of water I drink"
	p.askTyped()
	if p.at().page != "making" || !p.making.busy() || p.typed != "" {
		t.Fatal(p.at().page, p.making)
	}
	p.wait("the first program", func() bool { return p.at().page == "program" && p.number() == "0" })
	if len(letters) != 2 || !strings.Contains(letters[0], "how many glasses") || !strings.Contains(letters[1], "bigg") || p.making != nil {
		t.Fatal(len(letters), p.making)
	}
	p.tap("tap:more")
	p.tap("tap:more")
	p.wait("two taps", func() bool { return p.number() == "2" })
	p.tap("field:note")
	if p.at().page != "words" {
		t.Fatal(p.at().page)
	}
	p.typed = "secret"
	p.askTyped()
	p.wait("a field", func() bool { return p.at().page == "program" && p.number() == "8" })
	// While it rests, nothing opens. A change comes home when nobody looks, and wakes it
	p.open(visit{page: "about"})
	p.open(visit{page: "words", group: "make", check: "Water"})
	p.typed = "ten at once"
	p.askTyped()
	p.way = p.way[:1]
	p.wait("the change", func() bool { return p.at().page == "program" && p.number() == "8" })
	if len(letters) != 3 || strings.Contains(strings.Join(letters, ""), "secret") || !strings.Contains(letters[2], "ten at once") {
		t.Error("letters:", len(letters))
	}
	p.tap("tap:more")
	p.wait("the changed one", func() bool { return p.number() == "18" })
	p.shelf.all.Save()
	if i, err := os.Stat(filepath.Join(dir, programFile)); err != nil || i.Mode().Perm() != 0o600 {
		t.Error(i, err)
	}

	q := phoneOf(t, dir, home.URL)
	if !slices.Equal(q.programNames(), []string{"Water"}) {
		t.Fatal(q.programNames())
	}
	q.open(visit{page: "programs"})
	q.openProgram("Water")
	q.wait("after a restart", func() bool { return q.number() == "18" })
	q.open(visit{page: "about"})
	q.open(visit{page: "away", group: "anew"})
	q.draw(q.c)
	q.places[1].do(q.Screen)
	q.wait("anew", func() bool { return q.number() == "0" })
	q.open(visit{page: "about"})
	q.open(visit{page: "away"})
	q.draw(q.c)
	q.places[1].do(q.Screen)
	q.wait("away", func() bool { return len(q.programNames()) == 0 })
	q.shelf.all.Save()
	if b, _ := os.ReadFile(filepath.Join(dir, programFile)); strings.Contains(string(b), "Water") {
		t.Errorf("%s", b)
	}
}

// The AI at home is away, and the one of a company is asked, but only after a yes
func TestProgramFromAfar(t *testing.T) {
	off := httptest.NewServer(nil)
	off.Close()
	far := 0
	company := homeOf(t, func(int, string) (int, string) { far++; return 200, "```python\n" + water + "```" })
	p := phoneOf(t, t.TempDir(), off.URL)
	p.conf.Outside = &outside.Model{Name: "Somebody", URL: company.URL + "/v1", Model: "large"}
	if err := p.conf.Outside.Ready(); err != nil {
		t.Fatal(err)
	}
	p.tell("make", keep.Wish{Wish: "count my water"})
	p.wait("no answer", func() bool { return !p.making.busy() })
	if p.woke != 1 || !strings.Contains(p.making.why, "does not answer") || far != 0 {
		t.Fatal(p.woke, p.making.why, far)
	}
	p.places[len(p.places)-1].do(p.Screen)
	p.draw(p.c)
	if p.at().page != "may" {
		t.Fatal(p.at().page)
	}
	if seen, text := p.making.want.Order(p.making.old); !strings.Contains(seen, "count my water") || !strings.Contains(text, "count my water") {
		t.Error(seen)
	}
	// Every word of it, and only its last page can send
	pages := 0
	p.places[len(p.places)-1].do(p.Screen)
	for p.making.full {
		p.draw(p.c)
		if pages++; pages > 200 {
			t.Fatal("no end")
		}
		before, shift := *p.at(), p.at().shift
		var next func(*Screen)
		for _, o := range p.places {
			if o.rect == slot(p.c, turn) {
				next = o.do
			}
		}
		if next == nil {
			break
		}
		for _, o := range p.places {
			if o.rect == slot(p.c, yes) && shift == 0 {
				t.Fatal("it can be sent before it was read")
			}
		}
		if next(p.Screen); *p.at() == before || p.at().shift == 0 {
			break
		}
	}
	if pages < 3 || far != 0 {
		t.Error(pages, far)
	}
	p.making.full, p.at().shift = false, 0
	p.draw(p.c)
	sent := false
	for _, o := range p.places {
		if o.rect == slot(p.c, yes) {
			o.do(p.Screen)
			sent = true
			break
		}
	}
	if !sent {
		t.Fatal("no way to send it")
	}
	p.wait("the company's", func() bool { return p.at().page == "program" && p.number() == "0" })
	if l, _ := p.shelf.all.Get("Water"); far != 1 || l.By != "Somebody" {
		t.Error(far, l.By)
	}
}

func TestStopWriting(t *testing.T) {
	hold := make(chan bool)
	home := homeOf(t, func(int, string) (int, string) { <-hold; return 200, "```python\n" + water + "```" })
	defer close(hold)
	p := phoneOf(t, t.TempDir(), home.URL)
	p.tell("make", keep.Wish{Wish: "count my water"})
	time.Sleep(200 * time.Millisecond)
	p.tell("make", keep.Wish{Wish: "another one"}) // one after the other
	if p.draw(p.c); p.making.want.Wish != "count my water" {
		t.Error("two at once")
	}
	p.places[len(p.places)-1].do(p.Screen)
	if p.making != nil || p.at().page != "programs" {
		t.Fatal(p.making, p.at().page)
	}
	for end := time.After(time.Second); ; {
		select {
		case f := <-p.shelf.news():
			f(p.Screen)
			continue
		case <-end:
		}
		break
	}
	if len(p.programNames()) > 0 || p.making != nil {
		t.Error("it came anyway", p.programNames())
	}
}

// What cannot be read is not written over
func TestBrokenShelf(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, programFile), []byte(`[{"name":"Wat`), 0o600)
	p := phoneOf(t, dir, "")
	if len(p.programNames()) > 0 {
		t.Error(p.programNames())
	}
	p.shelf.all.Add(context.Background(), keep.Program{Name: "New", Text: water}, "", time.Now())
	p.shelf.all.Save()
	all, _ := filepath.Glob(filepath.Join(dir, "broken-*.json"))
	if len(all) != 1 {
		t.Fatal(all)
	}
	if b, _ := os.ReadFile(all[0]); string(b) != `[{"name":"Wat` {
		t.Errorf("%s", b)
	}
	if h, err := newShelf(dir, nil); h != nil || err == nil {
		t.Error("programs without a room")
	}
	if n := (*shelf)(nil).names(); n != nil {
		t.Error(n)
	}
	// Without an AI that can write there is no way to wish for one
	if p.open(visit{page: "programs"}); p.conf.writes() {
		t.Error("who writes it?")
	}
	p.draw(p.c)
	if n := len(p.places); n != 3 { // back, a ready one, and the program
		t.Error(n)
	}
}

// The pages for a phone, to look at: PICTURES=folder go test -run ShelfPages
func TestShelfPages(t *testing.T) {
	dir := os.Getenv("PICTURES")
	for _, turn := range []int{topLeft, upright} {
		c, err := newCanvas(1440, 2560, turn)
		if err != nil {
			t.Fatal(err)
		}
		s := sample(false)
		s.plug.Ready, s.helper.Ready = true, true
		s.shelf = &shelf{all: keep.New(noRoom{}, func([]keep.Program) error { return nil }, t.Logf)}
		s.conf.Outside = &outside.Model{Name: "OpenRouter", Company: "openrouter", URL: "https://openrouter.ai/api/v1", Model: "large-model"}
		for _, n := range []string{"Water", "Egg timer", "Chess clock"} {
			s.shelf.all.Add(context.Background(), keep.Program{Name: n, Text: water, Wish: "x"}, "", s.now)
		}
		want := keep.Wish{Wish: "How many glasses of water I drink, with a goal of eight a day"}
		show := func(name string) {
			s.draw(c)
			if dir != "" {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d.png", name, turn)))
				if err != nil {
					t.Fatal(err)
				}
				png.Encode(f, c.picture())
				f.Close()
			}
			for _, p := range s.places {
				if p.x < -40 || p.y < 0 || p.x+p.w > c.w+40 || p.y+p.h > c.h+40 {
					t.Errorf("%s: %v is outside", name, p.rect)
				}
			}
		}
		show("home")
		s.way = []visit{{page: "home"}, {page: "programs"}}
		show("programs")
		s.making = &making{want: want, who: "The AI on the server", try: 1, from: s.now.Add(-43 * time.Second), stop: func() {}}
		show("programs-busy")
		s.way = append(s.way, visit{page: "making"})
		show("making")
		s.making.try = 2
		show("making-again")
		s.making.test = true
		show("making-test")
		s.making.stop, s.making.why = nil, "The AI on the server does not answer. Is it switched on, and is this device at home?"
		show("making-failed")
		s.way = append(s.way, visit{page: "may"})
		show("may")
		s.making.full = true
		show("may-full")
	}
}

func (p *aPhone) corner() {
	p.Helper()
	p.draw(p.c)
	for _, o := range p.places {
		if o.rect.y == 0 && o.rect.x+o.rect.w == p.c.w {
			o.do(p.Screen)
			p.draw(p.c)
			return
		}
	}
	p.Fatalf("nothing in the corner of page %q", p.at().page)
}

// A wish that nobody could fulfil can be forgotten, also when only a company could
func TestForget(t *testing.T) {
	off := httptest.NewServer(nil)
	off.Close()
	p := phoneOf(t, t.TempDir(), off.URL)
	p.tell("make", keep.Wish{Wish: "count my water"})
	p.wait("no answer", func() bool { return !p.making.busy() })
	p.corner()
	if p.making != nil || p.at().page != "programs" {
		t.Fatal(p.making, p.at().page)
	}
	p.conf.Agent, p.conf.Outside = nil, &outside.Model{Name: "Somebody", URL: off.URL + "/v1", Model: "large"}
	p.tell("make", keep.Wish{Wish: "count my water"})
	p.draw(p.c)
	if p.at().page != "may" {
		t.Fatal(p.at().page)
	}
	// Enter lay where its button is
	p.drawnNow()
	if d := time.Until(p.calm); d < 1500*time.Millisecond {
		t.Error("a second touch could send it", d)
	}
	p.back()
	if p.draw(p.c); p.at().page != "making" {
		t.Fatal(p.at().page)
	}
	p.corner()
	if p.making != nil || p.at().page != "programs" {
		t.Error(p.making, p.at().page)
	}
}

// A program that is taken away while an AI changes it stays away
func TestAwayMeanwhile(t *testing.T) {
	hold := make(chan bool)
	home := homeOf(t, func(int, string) (int, string) { <-hold; return 200, "```python\n" + water + "```" })
	p := phoneOf(t, t.TempDir(), home.URL)
	p.shelf.all.Add(context.Background(), keep.Program{Name: "Water", Text: water, Wish: "w"}, "", time.Now())
	p.tell("make", keep.Wish{Change: "Water", Wish: "larger"})
	if !p.making.busy() {
		t.Fatal("nobody writes")
	}
	p.tell("program", keep.Deed{Name: "Water", Do: "away"})
	close(hold)
	for end := time.After(time.Second); ; {
		select {
		case f := <-p.shelf.news():
			f(p.Screen)
			continue
		case r := <-p.shelf.results():
			p.arrived(&r)
			continue
		case <-end:
		}
		break
	}
	if p.making != nil || len(p.programNames()) > 0 {
		t.Error("it came back", p.making, p.programNames())
	}
}
