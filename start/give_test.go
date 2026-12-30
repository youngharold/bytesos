package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/door"
	"bytesos/programs"
	"bytesos/programs/keep"
)

type theComputer func(r *http.Request) (*http.Response, error)

func (f theComputer) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func giver(t *testing.T, answer http.HandlerFunc) *Screen {
	s := sample(false)
	s.shelf = &shelf{all: keep.New(noRoom{}, func([]keep.Program) error { return nil }, t.Logf), tells: make(chan func(*Screen) bool, 8)}
	l := keep.Program{Name: "Water", Text: water, Wish: "How many glasses of water I drink, with a goal of eight a day", By: "AI on the server", State: json.RawMessage(`{"glasses":5}`)}
	if _, err := s.shelf.all.Add(context.Background(), l, "", s.now); err != nil {
		t.Fatal(err)
	}
	s.door = &Way{record: filepath.Join(t.TempDir(), "record.txt"), stop: func() {}, inside: &http.Client{Transport: theComputer(func(r *http.Request) (*http.Response, error) {
		if answer == nil {
			return nil, errors.New("no route")
		}
		w := httptest.NewRecorder()
		answer(w, r)
		return w.Result(), nil
	})}}
	s.little = little{name: "Water", now: &Running{Name: "Water", Wish: l.Wish, By: l.By, Shown: programs.Shown{Page: []programs.Line{{Kind: "title", Text: "Water"}}}}}
	s.way = []visit{{page: "home"}, {page: "programs"}, {page: "program"}, {page: "about"}}
	return s
}

func TestGive(t *testing.T) {
	var got []string
	good := func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.String()+" "+string(b))
		io.WriteString(w, "Water\n")
	}
	for _, one := range []struct {
		name   string
		answer http.HandlerFunc
		say    string
		bad    bool
	}{
		{"good", good, "It is on the computer now, in the list of its programs.", false},
		{"another name", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "Water 2\x1b\n") }, "It is on the computer now, and is called \"Water 2\" there.", false},
		{"older", http.NotFound, "The computer has not taken it: its BytesOS is an older one, which takes no programs.", true},
		{"full", func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "there are 30 programs already. Take one away first", 422)
		}, "The computer has not taken it: it says: there are 30 programs already. Take one away first.", true},
		{"elsewhere", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(302) }, "The computer has not taken it: it gives no answer.", true},
		{"silent", func(w http.ResponseWriter, r *http.Request) {}, "The computer has not taken it: it gives no answer.", true},
		{"gone", nil, "The computer has not taken it: it does not answer.", true},
	} {
		s := giver(t, one.answer)
		if !s.gives() {
			t.Fatal("there is no computer to send it to")
		}
		s.giveProgram("Water")
		if !s.giving.busy {
			t.Fatal("it does not begin")
		}
		s.giveProgram("Water") // once is enough
		if !(<-s.shelf.tells)(s) || s.giving.busy || s.giving.say != one.say || s.giving.bad != one.bad {
			t.Errorf("%s: %+v", one.name, s.giving)
		}
		if b, _ := os.ReadFile(s.door.record); !strings.Contains(string(b), "this device gives it a small program") || strings.Contains(string(b), "Water") {
			t.Errorf("%s: the record says %q", one.name, b)
		}
	}
	if len(got) != 1 || !strings.HasPrefix(got[0], "PUT https://plug/program {") || strings.Contains(got[0], "glasses\\\":5") || strings.Contains(got[0], `"state"`) {
		t.Errorf("%q", got)
	}
	s := giver(t, good)
	s.giveProgram("Nothing")
	if s.giving.busy {
		t.Error("it sends what is not there")
	}
	s.door.stop, s.door.inside = nil, nil
	if s.gives() {
		t.Error("it sends through a closed door")
	}
	if _, err := s.door.give(keep.Program{Text: "x"}); err == nil {
		t.Error("the door was closed meanwhile, and it is there")
	}
	if s = sample(false); s.gives() {
		t.Error("without any programs")
	}
}

// The page, to look at: PICTURES=folder go test -run GivePages
func TestGivePages(t *testing.T) {
	dir := os.Getenv("PICTURES")
	for _, turn := range []int{topLeft, upright} {
		c, err := newCanvas(1440, 2560, turn)
		if err != nil {
			t.Fatal(err)
		}
		s := giver(t, nil)
		for _, one := range []struct {
			name string
			g    giving
		}{{"give", giving{}}, {"give-busy", giving{name: "Water", busy: true, say: "The computer tries it. That can take an old one some minutes. What the program remembers stays here."}}, {"give-there", giving{name: "Water", say: "It is on the computer now, and is called \"Water 2\" there."}},
			{"give-bad", giving{name: "Water", bad: true, say: "The computer has not taken it: it says: " + strings.Repeat("line 47, in tap: list index: got float, want int ", 6)}}} {
			s.giving = one.g
			s.draw(c)
			if dir != "" {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d.png", one.name, turn)))
				if err != nil {
					t.Fatal(err)
				}
				png.Encode(f, c.picture())
				f.Close()
			}
			rows := 0
			for _, p := range s.places {
				if p.x < -40 || p.y < 0 || p.x+p.w > c.w+40 || p.y+p.h > c.h+40 {
					t.Errorf("%s: %v is outside", one.name, p.rect)
				}
				rows++
			}
			if want := 5; one.g.busy && rows != want-1 || !one.g.busy && rows != want { // back, and four things to do
				t.Errorf("%s: %d places", one.name, rows)
			}
		}
	}
}

// What came of it belongs to one computer, and to the last time
func TestGiveOld(t *testing.T) {
	s := giver(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "Water\n") })
	s.door.computer = "one"
	s.giveProgram("Water")
	(<-s.shelf.tells)(s)
	c, _ := newCanvas(1440, 2560, topLeft)
	before := func() []byte { s.draw(c); var b bytes.Buffer; png.Encode(&b, c.picture()); return b.Bytes() }
	there := before()
	s.door.computer = "two"
	other := before()
	s.giving = giving{}
	if bytes.Equal(there, other) || !bytes.Equal(other, before()) {
		t.Error("the next computer is said to have it")
	}
	dots := func() {
		s.draw(c)
		for _, p := range s.places {
			if p.x > c.w-400 && p.y < 200 {
				p.do(s)
				break
			}
		}
		if s.at().page != "about" {
			t.Fatal(s.at())
		}
	}
	s.back()
	s.door.computer = "one"
	s.giveProgram("Water")
	if (<-s.shelf.tells)(s) {
		t.Error("the screen wakes for what is on another page")
	}
	if dots(); s.giving.say == "" {
		t.Error("nobody has read it, and it is gone")
	}
	s.draw(c)
	s.back()
	if dots(); s.giving != (giving{}) {
		t.Error("it is still there: ", s.giving)
	}
}

// waterOn puts the program on that device, and opens what somebody can do with it
func waterOn(t *testing.T, s *Screen) {
	s.shelf = &shelf{all: keep.New(noRoom{}, func([]keep.Program) error { return nil }, t.Logf), tells: make(chan func(*Screen) bool, 8)}
	l := keep.Program{Name: "Water", Text: water, Wish: "How many glasses of water I drink", By: "AI on the server", State: json.RawMessage(`{"glasses":5}`)}
	if _, err := s.shelf.all.Add(context.Background(), l, "", s.now); err != nil {
		t.Fatal(err)
	}
	s.little = little{name: "Water", now: &Running{Name: "Water", Wish: l.Wish, By: l.By}}
	s.way = []visit{{page: "home"}, {page: "programs"}, {page: "program"}, {page: "about"}}
}

// A computer that got BytesOS from this device takes a program over the network of the house
func TestGiveMine(t *testing.T) {
	c, err := newCanvas(1440, 2560, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	s, found := ourPhone(t)
	waterOn(t, s)
	s.draw(c)
	if s.mayGive() || strings.Contains(newWords(s, c), "Send it") {
		t.Fatal("there is no computer to send it to")
	}
	code, said, got := 200, "Water 2\x1b", ""
	n, at := oneThat(t, door.Public(s.door.key), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/report" {
			w.Write((&blank{}).report())
			return
		}
		b, _ := io.ReadAll(r.Body)
		got = r.Method + " " + r.URL.String() + " " + string(b)
		w.WriteHeader(code)
		io.WriteString(w, said)
	})
	off := aName(9)
	s.remember(mine{Name: off, Label: "Old laptop", Off: true})
	s.remember(mine{Name: n, Label: "Kitchen laptop"})
	found[n] = []string{at}
	send := func() string {
		t.Helper()
		s.press(t, c, "Send it to a computer")
		s.fleet.asked = time.Time{}
		s.tendOurs()
		s.asksAll(t)
		p := newWords(s, c)
		if !strings.Contains(p, "Kitchen laptop") || !strings.Contains(p, "here") || !strings.Contains(p, "Old laptop") || !strings.Contains(p, "off") || strings.Contains(p, "on my cable") {
			t.Fatal(p)
		}
		for _, p := range s.places {
			if p.say == "Old laptop" {
				t.Error("one that is off can be pressed")
			}
		}
		if dir := os.Getenv("PICTURES"); dir != "" {
			save(t, c, filepath.Join(dir, "to.png"))
		}
		s.press(t, c, "Kitchen laptop")
		if s.at().page != "about" || !s.giving.busy || !strings.Contains(newWords(s, c), "Kitchen laptop tries it") {
			t.Fatal(s.at(), s.giving)
		}
		(<-s.shelf.tells)(s)
		return newWords(s, c)
	}
	if p := send(); !strings.Contains(p, `It is on Kitchen laptop now, and is called "Water 2" there`) || !strings.HasPrefix(got, "PUT /program {") || strings.Contains(got, "glasses\\\":5") || strings.Contains(got, `"state"`) {
		t.Error(p, got)
	}
	code, said = 403, "only its home may do that" // the version before this one
	if b, _ := os.ReadFile(s.door.record); !strings.Contains(string(b), "this device gives Kitchen laptop, "+n+", a small program") {
		t.Errorf("the record says %q", b)
	}
	if p := send(); !strings.Contains(p, "Kitchen laptop has not taken it: its BytesOS is an older one") {
		t.Error(p)
	}
	code, said = 422, "there are 30 programs already"
	if p := send(); !strings.Contains(p, "it says: there are 30 programs already") {
		t.Error(p)
	}
	// What came of it is not told on the page of another program
	s.little.name = "Tea"
	if s.given("Tea") || !s.given("Water") {
		t.Error("it belongs to another program")
	}
	s.little.name = "Water"
	delete(s.fleet.seen, n) // it has gone between the look and the press
	s.giving = giving{}
	if s.giveMine("Water", mine{Name: n}); s.giving.busy {
		t.Error("it sends to one that is not there")
	}
}

// With one on the cable, too, both are on the page, and no line is outside
func TestGiveWhere(t *testing.T) {
	for _, turn := range []int{topLeft, upright} {
		c, _ := newCanvas(1440, 2560, turn)
		s := giver(t, nil)
		for i := range 40 {
			s.fleet.all = append(s.fleet.all, mine{Name: aName(byte(i)), Label: fmt.Sprintf("Computer %d with a name that is much too long for one line of this page, however wide it may be", i)})
		}
		s.fleet.read, s.way = true, append(s.way, visit{page: "to", check: "Water"})
		if p := newWords(s, c); !strings.Contains(p, "The computer on my cable") || !strings.Contains(p, "More (") {
			t.Error(p)
		}
		for _, p := range s.places {
			if p.x < -40 || p.y < 0 || p.x+p.w > c.w+40 || p.y+p.h > c.h+40 {
				t.Errorf("%v is outside", p.rect)
			}
		}
		if dir := os.Getenv("PICTURES"); dir != "" {
			save(t, c, filepath.Join(dir, fmt.Sprintf("where-%d.png", turn)))
		}
		s.press(t, c, "More")
		if p := newWords(s, c); strings.Contains(p, "on my cable") {
			t.Error(p)
		}
	}
}
