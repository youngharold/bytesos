// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func earsOf(t *testing.T, script string) *Screen {
	p := filepath.Join(t.TempDir(), "listen")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &Screen{conf: Config{Listen: &Ears{Program: p}}, way: []visit{{page: "home"}, {page: "ask"}, {page: "words"}}}
}

// next takes news until it is over, and gives the signs on the way
func next(t *testing.T, s *Screen) (signs []string) {
	for s.ears != nil {
		select {
		case h := <-s.ear():
			if !h.over {
				signs = append(signs, h.sign)
			}
			s.hears(h)
		case <-time.After(10 * time.Second):
			t.Fatal("no end")
		}
	}
	return
}

func TestSpeak(t *testing.T) {
	s := earsOf(t, "echo ready >&3; echo speech >&3; sleep 0.2; echo Which computers are on; sleep 0.2")
	s.speak()
	if got := strings.Join(next(t, s), " "); got != "ready speech" {
		t.Errorf("signs: %q", got)
	}
	if s.typed != "Which computers are on" || s.deaf != "" {
		t.Errorf("%q %q", s.typed, s.deaf)
	}
	s.speak()
	next(t, s)
	if s.typed != "Which computers are on Which computers are on" {
		t.Errorf("a second sentence: %q", s.typed)
	}
	s.typed = strings.Repeat("ä", mostTyped/2)
	s.speak()
	if next(t, s); len(s.typed) > mostTyped {
		t.Error("too long: ", len(s.typed))
	}
}

func TestNobodySpeaks(t *testing.T) {
	for script, want := range map[string]string{
		"echo ready >&3; exit 3": "I heard nobody. Tap and try again",
		"exit 1":                 "The microphone does not work",
		"exit 4":                 "The microphone does not work",
		"printf '\\033[2J\\n'":   "",
		"head -c 9000 /dev/zero": "The microphone does not work",
	} {
		s := earsOf(t, script)
		s.speak()
		next(t, s)
		if script[0] != 'p' && script[0] != 'h' && (s.deaf != want || s.typed != "") {
			t.Errorf("%s: %q %q", script, s.deaf, s.typed)
		}
		if strings.ContainsAny(s.typed, "\033\x00") {
			t.Errorf("%s: %q", script, s.typed)
		}
	}
	s := earsOf(t, "")
	s.conf.Listen.Program = "/nowhere"
	if s.speak(); s.ears != nil || s.deaf == "" {
		t.Error("a program that is not there")
	}
}

// Whoever taps again, or leaves the page, takes the microphone away at once.
func TestQuiet(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	ready := gone + "-not-yet"
	// Like the real one, it ends its own programs too: a signal to all can miss one that is just starting
	s := earsOf(t, "trap 'kill $(jobs -p); echo >"+gone+"' EXIT\ntrap 'exit 1' TERM\nsleep 60 | sleep 60 &\necho >"+ready+"\nwait $!")
	s.speak()
	for range 200 { // a busy computer takes its time
		if _, err := os.Stat(ready); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if s.ears == nil {
		t.Fatal("it does not listen")
	}
	h := s.ears
	s.speak()
	if s.ears != nil || s.ear() != nil {
		t.Fatal("it still listens")
	}
	select {
	case n := <-h.news:
		if !n.over || n.text != "" {
			t.Errorf("%+v", n)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the program does not end")
	}
	if _, err := os.Stat(gone); err != nil {
		t.Error("it could not clean up: ", err)
	}
	s.speak()
	s.back()
	if s.tendEars(); s.ears != nil {
		t.Error("it listens on another page")
	}
}

// A finger on Ask when the text arrives must not send words that nobody has read.
func TestHeardUnderAFinger(t *testing.T) {
	c, err := newCanvas(1440, 2560, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	s := earsOf(t, "")
	s.question = make(chan string, 1)
	s.conf.Agent = &Agent{}
	s.typed, s.ears = "old words", &hearing{stop: func() {}}
	s.draw(c)
	ask := s.places[len(s.places)-1].rect
	x, y := ask.x+ask.w/2, ask.y+ask.h/2
	s.hold(x, y)
	if s.pressed == nil {
		t.Fatal("this is not the key")
	}
	s.hears(heard{text: "something nobody has read", over: true})
	s.draw(c)
	s.release(x, y)
	if len(s.question) > 0 || !s.asking.IsZero() || s.typed != "old words something nobody has read" {
		t.Fatalf("sent: %q %q", s.asked, s.typed)
	}
	if !time.Now().Before(s.calm) {
		t.Error("a tap right after it would count")
	}
	s.hold(x, y)
	s.release(x, y)
	if s.asked != "old words something nobody has read" {
		t.Errorf("and later it does not ask: %q", s.asked)
	}
}

// A finger on Stop when it ends by itself must not switch the microphone on again.
func TestStopAtTheEnd(t *testing.T) {
	c, err := newCanvas(1440, 2560, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]heard{"nobody spoke": {over: true}, "no sound": {over: true, err: errors.New("x")}} {
		s := earsOf(t, "sleep 5")
		s.ears = &hearing{stop: func() {}}
		s.draw(c)
		var stop rect
		for _, p := range s.places {
			if p.y < 230 && p.x > 1440/2 {
				stop = p.rect
			}
		}
		x, y := stop.x+stop.w/2, stop.y+stop.h/2
		s.hold(x, y)
		if s.pressed == nil {
			t.Fatal("this is not the sign")
		}
		s.hears(h)
		s.draw(c)
		s.release(x, y)
		if s.ears != nil {
			s.quiet()
			t.Error(name, ": it listens again")
		}
		if !time.Now().Before(s.calm) {
			t.Error(name, ": a tap right after it would count")
		}
	}
}

// More news than anybody takes must not keep the program from ending.
func TestTooManySigns(t *testing.T) {
	s := earsOf(t, "for i in 1 2 3 4 5 6 7 8 9 0 1 2 3 4 5 6 7 8 9 0; do echo speech >&3; done; echo words")
	s.speak()
	h := s.ears
	time.Sleep(500 * time.Millisecond)
	for {
		select {
		case n := <-h.news:
			if n.over {
				if n.text != "words" {
					t.Errorf("%+v", n)
				}
				return
			}
		case <-time.After(5 * time.Second):
			t.Fatal("no end")
		}
	}
}
