// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"bytesos/door"
	"bytesos/programs/keep"
)

// A small program of this device can go to the computer on its cable, when a person has let
// home in there, and to the computers that got BytesOS from it. What it remembers stays here.

type giving struct {
	name string // which one
	to   string // which computer
	call string // and what it is called, "The computer" for the one on the cable
	mine bool   // it is one of those that got BytesOS from here
	busy bool
	say  string // how it is, or what came of it
	bad  bool
	seen bool // somebody has had what came of it before them
}

const mostGiving = 5 * time.Minute // an old computer takes its time to try one

// give returns the name that the program has there
func (w *Way) give(l keep.Program) (string, error) {
	w.mu.Lock()
	c := w.inside
	w.mu.Unlock()
	if c == nil {
		return "", errors.New("the door to it is closed")
	}
	return w.giveOver(c, l, "")
}

// giveMine is the same for one that answers in the network of the house
func (w *Way) giveMine(l keep.Program, name, label, at string) (string, error) {
	c, err := w.to(func() string { return at }, door.Known(name))
	if err != nil {
		return "", err
	}
	defer c.CloseIdleConnections()
	return w.giveOver(c, l, label+", "+name+",")
}

func (w *Way) giveOver(c *http.Client, l keep.Program, whom string) (string, error) {
	b, err := l.Sent()
	if err != nil {
		return "", err
	}
	if whom == "" {
		whom = "it"
	}
	if w.note("this device gives "+whom+" a small program") != nil {
		return "", errors.New("this device cannot write that down, so it does not do it")
	}
	ctx, end := context.WithTimeout(context.Background(), mostGiving)
	defer end()
	r, err := http.NewRequestWithContext(ctx, http.MethodPut, "https://plug/program", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	res, err := c.Do(r)
	if err != nil {
		log.Print("a program for the computer: ", err)
		return "", errors.New("it does not answer")
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(res.Body, 500))
	said := strings.TrimSpace(printable(string(answer)))
	switch {
	case err != nil:
		return "", errors.New("it has not finished its answer")
	case res.StatusCode == http.StatusNotFound || res.StatusCode == http.StatusForbidden:
		return "", errors.New("its BytesOS is an older one, which takes no programs")
	case said == "":
		return "", errors.New("it gives no answer")
	case res.StatusCode != http.StatusOK:
		return "", errors.New("it says: " + said)
	}
	return said, nil
}

// is says whether this computer is the one on the cable now
func (w *Way) is(who string) bool {
	_, now, open := w.state()
	return open && now == who
}

// gives says whether there is a computer that a program can go to
func (s *Screen) gives() bool {
	if s.pc != nil || s.shelf == nil {
		return false
	}
	_, _, open := s.door.state()
	return open
}

// mayGive says whether a program could go anywhere from here
func (s *Screen) mayGive() bool {
	return s.gives() || s.pc == nil && s.shelf != nil && s.door != nil && len(s.ours()) > 0
}

// given says whether what came of it can still be told: a computer on the cable may be another one now
func (s *Screen) given(name string) bool {
	g := s.giving
	return g.name == name && (g.mine || s.gives() && s.door.is(g.to))
}

// toPage asks which computer shall get the program
func (s *Screen) toPage(c *canvas, v *visit) {
	type goal struct {
		label, say, since string
		k                 rgb
		do                func(*Screen)
	}
	name := v.check
	var all []goal
	_, who, _ := s.door.state()
	if s.gives() {
		all = append(all, goal{"The computer on my cable", "here", "It runs BytesOS from me", paint["ok"], func(s *Screen) { s.back(); s.giveProgram(name) }})
	}
	ours := s.ours()
	for i := range ours {
		m := ours[len(ours)-1-i] // the newest one first
		say, k := s.how(m)
		g := goal{label: m.Label, say: say, k: k, since: "BytesOS since " + time.Unix(m.Since, 0).Format("Jan 2, 2006")}
		if _, on := s.fleet.seen[m.Name]; on && s.fleet.goes[m.Name].IsZero() {
			g.do = func(s *Screen) { s.back(); s.giveMine(name, m) }
		}
		if s.gives() && m.Name == who { // it is the first one already
			continue
		}
		all = append(all, g)
	}
	y := s.head(c, "Send it where?", c.cut("body", name, 700), grey) + 24
	const high = 170
	most := (c.h - margin/2 - y) / high
	if len(all) > most {
		most--
	}
	if v.shift >= len(all) {
		v.shift = 0
	}
	to := min(len(all), v.shift+most)
	for i := v.shift; i < to; i++ {
		g, r, ink := all[i], rect{margin, y + (i-v.shift)*high, c.w - 2*margin, high}, grey
		if g.do != nil {
			ink = white
			s.touchable(c, r, g.do)
			s.places[len(s.places)-1].say = g.label
		}
		c.right("body", r.x+r.w-20, r.y+84, g.k, g.say)
		c.text("body", r.x+20, r.y+84, ink, c.cut("body", g.label, r.w-90-c.width("body", g.say)))
		c.text("small", r.x+20, r.y+138, grey, g.since)
		c.fill(rect{r.x, r.y + r.h - 2, r.w, 2}, faint)
	}
	if to < len(all) || v.shift > 0 {
		r := rect{margin, y + most*high, c.w - 2*margin, high}
		s.touchable(c, r, func(s *Screen) { s.turnPage(to, len(all)) })
		s.places[len(s.places)-1].say = "More"
		c.text("body", r.x+20, r.y+104, accent, fmt.Sprintf("More (%d of %d)", to, len(all)))
	}
}

func (s *Screen) giveProgram(name string) {
	_, to, _ := s.door.state()
	s.giveTo(name, giving{to: to, call: "The computer"}, func(l keep.Program) (string, error) { return s.door.give(l) })
}

func (s *Screen) giveMine(name string, m mine) {
	at, on := s.fleet.seen[m.Name]
	if !on {
		return
	}
	s.giveTo(name, giving{to: m.Name, call: m.Label, mine: true}, func(l keep.Program) (string, error) { return s.door.giveMine(l, m.Name, m.Label, at.at) })
}

func (s *Screen) giveTo(name string, g giving, give func(keep.Program) (string, error)) {
	l, ok := s.shelf.all.Get(name)
	if !ok || s.giving.busy {
		return
	}
	on := g.call
	if !g.mine {
		on = "the computer"
	}
	s.giving = giving{name: name, to: g.to, mine: g.mine, busy: true, say: g.call + " tries it. That can take an old one some minutes. What the program remembers stays here."}
	go func() {
		there, err := give(l)
		s.shelf.tells <- func(s *Screen) bool {
			g := giving{name: name, to: g.to, call: g.call, mine: g.mine, say: "It is on " + on + " now, in the list of its programs."}
			if err != nil {
				g.say, g.bad = plain.Replace(g.call+" has not taken it: "+strings.TrimRight(err.Error(), ". ")+"."), true
			} else if there != name {
				g.say = "It is on " + on + " now, and is called \"" + plain.Replace(there) + "\" there."
			}
			s.giving = g
			return s.at().page == "about" // on another page it waits, and the screen need not wake
		}
	}()
}
