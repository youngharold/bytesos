// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/programs"
	"bytesos/programs/keep"
)

// Whoever waits for a timer wants to see that it is over
func TestArrived(t *testing.T) {
	s := sample(false)
	came := func(r Running, opened, ended bool) {
		t.Helper()
		if o, e := s.arrived(&r); o != opened || e != ended {
			t.Errorf("%+v: opened %v, ended %v", r, o, e)
		}
	}
	tick := programs.Shown{Every: 1}
	came(Running{Name: "Tea", New: true, Shown: tick}, true, false)
	came(Running{Name: "Tea", Shown: tick}, false, false)
	came(Running{Name: "Other", New: true, Shown: tick}, false, false) // it does not take the screen away
	if s.little.name != "Tea" {
		t.Error(s.little.name)
	}
	came(Running{Name: "Tea"}, false, true) // Ready!
	came(Running{Name: "Tea"}, false, false)
	came(Running{Name: "Tea", Shown: tick}, false, false)
	came(Running{Name: "Tea", Shown: programs.Shown{Error: "no"}}, false, true)
	came(Running{Name: "Tea", Shown: tick}, false, false)
	s.back()
	came(Running{Name: "Tea"}, false, false) // nobody is looking
}

func says(s *Screen) (all string) {
	c := &canvas{}
	c, _ = newCanvas(1440, 2560, 1)
	s.draw(c)
	for _, p := range s.places {
		all += p.say + "|"
	}
	return all
}

func TestWhoseMistake(t *testing.T) {
	s := sample(false)
	s.arrived(&Running{Name: "Tea", New: true, Shown: programs.Shown{Error: "it fails"}})
	if a := says(s); !strings.Contains(a, "Let the AI repair it") || strings.Contains(a, "Try again") {
		t.Error(a)
	}
	s.making = &making{want: keep.Wish{Wish: "x"}, stop: func() {}}
	if a := says(s); strings.Contains(a, "repair") {
		t.Error("two at once:", a)
	}
	s.making = nil
	s.arrived(&Running{Name: "Tea", Shown: programs.Shown{Error: "there is no room", Ours: true}})
	if a := says(s); strings.Contains(a, "repair") || !strings.Contains(a, "Try again") {
		t.Error(a)
	}
}

func TestOutliveLog(t *testing.T) {
	if f := os.Getenv("OUTLIVE"); f != "" {
		outliveLog()
		io.ReadAll(os.Stdin) // until the log is gone
		os.Stdout.WriteString("x")
		os.Stderr.WriteString("x")
		time.Sleep(50 * time.Millisecond)
		os.WriteFile(f, nil, 0o600)
		os.Exit(0)
	}
	f := filepath.Join(t.TempDir(), "saved")
	c := exec.Command(os.Args[0], "-test.run=^TestOutliveLog$")
	c.Env = append(os.Environ(), "OUTLIVE="+f)
	in, _ := c.StdinPipe()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	c.Stdout, c.Stderr = w, w
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	r.Close()
	in.Close()
	if err := c.Wait(); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(f); err != nil {
		t.Error("it ends with its log")
	}
}

// The screen stays on for a clock, and not for one that stands still
func TestMoves(t *testing.T) {
	s := sample(false)
	const rest = 2 * time.Minute
	page := func(say string, every float64, opened bool) {
		s.arrived(&Running{Name: "Tea", New: opened, Shown: programs.Shown{Every: every, Page: []programs.Line{{Kind: "big", Text: say}}}})
	}
	pass := func(d time.Duration, want bool) {
		t.Helper()
		if s.now = s.now.Add(d); s.moves(s.now, rest) != want {
			t.Error("after", d, "it is not", want)
		}
	}
	page("0:02", 1, true)
	pass(time.Second, true)
	page("0:01", 1, false)
	pass(time.Second, true)
	page("0:00", 1, false)
	for range 119 {
		pass(time.Second, true)
		page("0:00", 1, false)
	}
	pass(time.Second, false)
	page("17:05", 300, false) // one that looks every five minutes is no less a clock
	pass(5*time.Minute, true)
	page("17:10", 300, false)
	pass(9*time.Minute, true)
	pass(time.Minute, false)
	page("Ready!", 0, false)
	pass(time.Second, false)
}
