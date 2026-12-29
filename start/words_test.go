// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"strings"
	"testing"
	"time"
)

// Somebody writes a question with nothing but a finger, on the phone and on a computer.
func TestWords(t *testing.T) {
	for _, on := range []string{"phone", "computer"} {
		s := sample(false)
		s.question = make(chan string, 1)
		c, _ := newCanvas(1440, 2560, topLeft)
		if on == "computer" {
			s = pcScreen("home")
			c, _ = newCanvas(2560, 1600, upright)
		}
		s.open(visit{page: "ask"})
		tap := func(p place) {
			t.Helper()
			s.hold(p.x+p.w/2, p.y+p.h/2)
			s.draw(c)
			s.release(p.x+p.w/2, p.y+p.h/2)
			s.draw(c)
		}
		s.draw(c)
		if s.places[1].say != "" || s.places[1].y < s.places[len(s.places)-1].y {
			t.Error("Enter means the first question, and the own words come last")
		}
		tap(s.places[len(s.places)-1])
		if s.at().page != "words" {
			t.Fatal(on, s.at().page)
		}
		press := func(names ...string) {
			t.Helper()
			for _, n := range names {
				i := 1 // after the way back
				for _, row := range keyRows(s.big, false, "Ask") {
					for _, k := range row {
						if k.name == n {
							tap(s.places[i])
							n = ""
						}
						i++
					}
				}
				if n != "" {
					t.Fatalf("%s: there is no key %q", on, n)
				}
			}
		}
		press("Ask")
		if s.at().page != "words" || s.asked != "" {
			t.Error(on, "asks nothing")
		}
		press("ABC", "I", "s", "Space", "i", "t", "Space", "o", "f", "f", "f", "Del", "?")
		if s.typed != "Is it off?" {
			t.Errorf("%s: %q", on, s.typed)
		}
		tap(s.places[0]) // back, and it is still there
		if s.at().page != "ask" || s.typed != "Is it off?" {
			t.Error(on, s.at().page, s.typed)
		}
		tap(s.places[len(s.places)-1])
		press("Space", "Ask")
		if s.at().page != "ask" || s.asked != "Is it off?" || s.typed != "" || s.asking.IsZero() {
			t.Error(on, s.at().page, s.asked, s.typed)
		}
		select {
		case q := <-s.question:
			if q != "Is it off?" {
				t.Error(on, q)
			}
		default:
			t.Error(on, "nobody was asked")
		}
		s.asking = time.Time{}
		if s.again(); s.typed != "" || s.asked != "" {
			t.Error(on, "again")
		}
		s.open(visit{page: "words"})
		s.typed = strings.Repeat("a", mostTyped)
		if s.draw(c); len(s.places) != 1+45 {
			t.Error(len(s.places))
		}
		if press("b"); len(s.typed) != mostTyped {
			t.Error(on, "it grows for ever")
		}
	}
}

// A real keyboard works on that page as well
func TestWordsByKeyboard(t *testing.T) {
	s := pcScreen("ask")
	s.open(visit{page: "words"})
	c, _ := newCanvas(2560, 1600, upright)
	for i, k := range []string{"enter", "erase", "h", "o", "erase", "i", "r", "enter"} {
		s.now = s.now.Add(time.Second)
		s.draw(c)
		if s.at().page != "words" {
			t.Fatal(i, k, s.at().page)
		}
		s.stroke(k)
	}
	if s.asked != "hir" || s.at().page != "ask" || s.typed != "" {
		t.Error(s.asked, s.at().page, s.typed)
	}
	s = pcScreen("ask")
	s.open(visit{page: "words"})
	for _, k := range []string{"o", "down", "enter"} { // the arrows choose no key
		s.now = s.now.Add(time.Second)
		s.draw(c)
		was := s.pc.focus
		if s.stroke(k); k == "down" && s.pc.focus != was {
			t.Error("focus", s.pc.focus)
		}
	}
	if s.asked != "o" {
		t.Error(s.asked)
	}
	s = pcScreen("ask")
	s.open(visit{page: "words"})
	for _, want := range []string{"x", "x", ""} {
		s.now = s.now.Add(time.Second)
		if s.draw(c); s.typed == "" {
			s.stroke("x")
		} else {
			s.stroke("back")
		}
		if s.typed != want {
			t.Errorf("%q, want %q", s.typed, want)
		}
	}
}

// No labels that stick out, on any screen
func TestKeyLabels(t *testing.T) {
	for _, size := range append(sizes, [2]int{1440, 2560}, [2]int{2560, 1080}, [2]int{800, 1280}) {
		w, h := sheetFor(size[0], size[1])
		c, _ := newCanvas(w, h, upright)
		one := (c.w - 120) / 10
		for _, big := range []bool{false, true} {
			for _, row := range keyRows(big, false, "Ask") {
				all := 0
				for _, k := range row {
					all += k.wide
					style := "title"
					if len(k.name) > 1 {
						style = "small"
					}
					if c.width(style, k.name) > k.wide*one-14 {
						t.Errorf("%v: %s", size, k.name)
					}
				}
				if all != 10 {
					t.Error(row)
				}
			}
		}
	}
}

// The second of two quick taps does not press what the next page has there
func TestCalm(t *testing.T) {
	s := sample(false)
	s.drawnNow()
	s.calm = time.Time{}
	if s.drawnNow(); !s.calm.IsZero() {
		t.Error("the same page")
	}
	s.open(visit{page: "ask"})
	if s.drawnNow(); time.Until(s.calm) < 400*time.Millisecond {
		t.Error("another page")
	}
	s.open(visit{page: "send"})
	if s.drawnNow(); time.Until(s.calm) < 1900*time.Millisecond {
		t.Error("the page that sends something")
	}
}

// Two fingers write, and press nothing else
func TestMayTwo(t *testing.T) {
	s := pcScreen("ask")
	c, _ := newCanvas(2560, 1600, upright)
	if s.draw(c); s.mayTwo() {
		t.Error("on the page before")
	}
	s.open(visit{page: "words"})
	if s.draw(c); !s.mayTwo() {
		t.Error("they cannot write")
	}
	if s.hold(100, 100); s.mayTwo() {
		t.Error("they go back")
	}
}
