// SPDX-License-Identifier: GPL-2.0-only
//go:build !linux

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The whole program: it proves itself while it runs, and ends when home wants that and nobody
// touches it any more
func TestLiveAir(t *testing.T) {
	hurried(t, 100*time.Millisecond, time.Hour, time.Second)
	a, b := proven, unused
	proven, unused = 700*time.Millisecond, 900*time.Millisecond
	t.Cleanup(func() { proven, unused = a, b })
	p := airPhoneOf(t, true, "")
	p.s.air.server.Close() // the program opens its own
	was, ended := endSelf, make(chan time.Time, 1)
	endSelf = func() { ended <- time.Now() }
	t.Cleanup(func() { endSelf = was })
	mine, next := aStart(newBuilt, "runs"), aStart(newBuilt+60, "next")
	t.Setenv(fromHome, sumOf(mine))
	p.put("data/new/start", string(mine))
	l := &living{touches: make(chan finger), turns: make(chan string), power: make(chan bool)}
	l.now.Store(&look{})
	s := newScreen(p.root, Config{Name: "Test", House: "http://127.0.0.1:1/", Rest: 3600, Updates: true, Door: p.s.conf.Door})
	c, _ := newCanvas(360, 640, topLeft)
	d := &panel{w: 360, h: 640, old: make([]uint32, 360*640), seen: func(*canvas, [][2]int) {}}
	over := make(chan bool)
	l0 := newLoopback(t, p)
	defer l0.Close()
	go func() {
		run(s, d, c, l.touches, l.turns, l.power)
		close(over)
	}()
	p.state() // home has seen it
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if b, _ := os.ReadFile(filepath.Join(p.root, "data/new/start.good")); string(b) == sumOf(mine)+"\n" {
			break
		}
		if time.Now().After(end) {
			t.Fatal("it does not prove itself")
		}
	}
	p.want(200, "it is there")(p.give("start", next, newBuilt+60))
	l.touches <- finger{kind: "down", x: 5, y: 5}
	l.touches <- finger{kind: "up", x: 5, y: 5}
	from := time.Now()
	p.want(200, "I will")(p.ask(p.home, "POST", "/use", nil, nil))
	if n := p.state(); !n.FromHome || !n.Confirmed || !n.Wanted || n.New != newBuilt+60 {
		t.Errorf("%+v", n)
	}
	select {
	case at := <-ended:
		if at.Sub(from) < unused/2 {
			t.Error("somebody was using it: ", at.Sub(from))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("it does not end")
	}
	<-over
	if !strings.Contains(p.record(), "has run for five minutes") {
		t.Error(p.record())
	}
}

// One from home that hangs ends itself, and the built-in one does not
func TestLiveHang(t *testing.T) {
	hurried(t, 100*time.Millisecond, time.Hour, time.Second)
	was, before := endSelf, stuck
	stuck = time.Second
	t.Cleanup(func() { endSelf, stuck = was, before })
	for _, sum := range []string{"", sumOf(aStart(newBuilt, "runs"))} {
		p := airPhoneOf(t, true, "")
		p.s.air.server.Close()
		ended, hangs, enough := make(chan time.Time, 9), make(chan bool), make(chan bool)
		endSelf = func() { ended <- time.Now() }
		t.Setenv(fromHome, sum)
		l := &living{touches: make(chan finger), turns: make(chan string), power: make(chan bool)}
		s := newScreen(p.root, Config{Name: "Test", House: "http://127.0.0.1:1/", Rest: 3600, Updates: true, Door: p.s.conf.Door})
		c, _ := newCanvas(360, 640, topLeft)
		stop := false
		d := &panel{w: 360, h: 640, old: make([]uint32, 360*640), seen: func(*canvas, [][2]int) {
			select {
			case <-hangs: // the driver of the screen never comes back
				if !stop {
					stop = true
					<-enough
				}
			default:
			}
		}}
		l0 := newLoopback(t, p)
		over := make(chan bool)
		go func() {
			run(s, d, c, l.touches, l.turns, l.power)
			close(over)
		}()
		select {
		case <-ended:
			t.Error("it runs, and is ended")
		case <-time.After(2500 * time.Millisecond):
		}
		close(hangs)
		pressed := make(chan bool)
		go func() { // a finger, so that there is something to draw
			defer close(pressed)
			for range 2 {
				select {
				case l.touches <- finger{kind: "down", x: 5, y: 5}:
				case <-enough:
				}
			}
		}()
		select {
		case <-ended:
			if sum == "" {
				t.Error("the built-in one has job-start only for its ends")
			}
		case <-time.After(3 * time.Second):
			if sum != "" {
				t.Error("it hangs for ever")
			}
		}
		close(enough)
		<-pressed
		close(l.touches)
		<-over
		l0.Close()
	}
}
