// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"bytesos/programs/keep"
)

// A small program of this device can go to the computer on its cable, when a person has let
// home in there. What it remembers stays here.

type giving struct {
	name string // which one
	to   string // which computer
	busy bool
	say  string // how it is, or what came of it
	bad  bool
	seen bool // somebody has had what came of it before them
}

const mostGiving = 5 * time.Minute // an old computer takes its time to try one

// give returns the name that the program has there
func (w *Way) give(l keep.Program) (string, error) {
	b, err := l.Sent()
	if err != nil {
		return "", err
	}
	w.mu.Lock()
	c := w.inside
	w.mu.Unlock()
	if c == nil {
		return "", errors.New("the door to it is closed")
	}
	if w.note("this device gives it a small program") != nil {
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
	case res.StatusCode == http.StatusNotFound:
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

func (s *Screen) giveProgram(name string) {
	l, ok := s.shelf.all.Get(name)
	if !ok || s.giving.busy {
		return
	}
	_, to, _ := s.door.state()
	s.giving = giving{name: name, to: to, busy: true, say: "The computer tries it. That can take an old one some minutes. What the program remembers stays here."}
	go func() {
		there, err := s.door.give(l)
		s.shelf.tells <- func(s *Screen) bool {
			g := giving{name: name, to: to, say: "It is on the computer now, in the list of its programs."}
			if err != nil {
				g.say, g.bad = plain.Replace("The computer has not taken it: "+strings.TrimRight(err.Error(), ". ")+"."), true
			} else if there != name {
				g.say = "It is on the computer now, and is called \"" + plain.Replace(there) + "\" there."
			}
			s.giving = g
			return s.at().page == "about" // on another page it waits, and the screen need not wake
		}
	}()
}
