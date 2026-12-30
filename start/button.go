// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"encoding/binary"
	"log"
	"os"
	"time"
)

// The button at the side does what everybody expects of it: a short press puts the screen to
// rest or wakes it, and whoever holds it is asked whether to switch off. Holding it for ten
// seconds is no matter of ours, there the power chip starts the device anew.

const (
	keyPower  = 116
	longPress = time.Second
)

// presses reads the button from the kernel's events: true when it goes down
func presses(b []byte) (all []bool) {
	for ; len(b) >= eventSize; b = b[eventSize:] {
		kind, code, v := binary.LittleEndian.Uint16(b[16:]), binary.LittleEndian.Uint16(b[18:]), binary.LittleEndian.Uint32(b[20:])
		if kind == evKey && code == keyPower && v < 2 { // 2 says that it is still held
			all = append(all, v == 1)
		}
	}
	return
}

type button struct {
	since time.Time // it is down
	used  bool      // it has done something already
}

func (b *button) take(s *Screen, down bool, now time.Time) {
	switch {
	case down:
		b.since, b.used = now, s.resting
		s.resting, s.dark = false, false
	case !b.since.IsZero():
		if !b.used {
			s.dark = true
			s.sleep()
		}
		b.since = time.Time{}
	}
}

// long is when it has been held for long, and nothing while nobody holds it
func (b *button) long(now time.Time) <-chan time.Time {
	if b.since.IsZero() || b.since.Add(longPress).Before(now.Add(-time.Minute)) {
		return nil
	}
	return alarm(b.since.Add(longPress))
}

func (b *button) held(s *Screen) {
	b.since = time.Time{}
	s.resting = false
	s.way = append(s.way[:1], visit{page: "off"})
}

const (
	please  = "/tmp/please"    // read by the first program of the device
	mostOff = 40 * time.Second // then it has not worked
)

// careful: the device has started badly three times in a row, and left most things out this time.
// at-home of Second Shift does that, and tries everything again later
const careful = "/tmp/careful"

func (s *Screen) isCareful() bool {
	_, err := os.Stat(s.root + careful)
	return err == nil
}

func (s *Screen) carefulPage(c *canvas) {
	y := s.head(c, "A careful start", "", grey) + 130
	for _, t := range c.lines("title", "I started badly three times in a row. So now only the screen, the battery and the cable work, without Wi-Fi. After an hour or more I try everything again by myself.", c.w-2*margin, 9) {
		c.text("title", margin, y, white, t)
		y += 110
	}
	wide := min(860, (c.w-2*margin-40)/2)
	s.choice(c, rect{margin, y + 20, wide, 180}, "Stay like this", false, func(s *Screen) { s.back() })
	s.choice(c, rect{margin + wide + 40, y + 20, wide, 180}, "Start everything", false, func(s *Screen) {
		s.way = append(s.way[:1], visit{page: "off"}) // it says there how that goes
		s.leave("again", "Starting again...")
	})
}

type leaving struct {
	say string
	at  time.Time
}

func (s *Screen) leave(how, say string) {
	s.air.leaves()
	p := s.root + please
	err := os.WriteFile(p+".new", []byte(how+"\n"), 0o600)
	if err == nil {
		err = os.Rename(p+".new", p)
	}
	if s.leaving = (leaving{say, s.now}); err != nil {
		log.Print("switching off: ", err)
		s.leaving.at = time.Time{}
	}
}

func (s *Screen) offPage(c *canvas) {
	if s.leaving.say != "" && s.now.Sub(s.leaving.at) < mostOff {
		c.text("title", margin, c.h/2, white, s.leaving.say)
		c.text("body", margin, c.h/2+90, grey, "This takes some seconds.")
		return
	}
	y := s.head(c, "Switch off?", "", grey) + 130
	type answer struct {
		say string
		do  func(*Screen)
	}
	say := "Everything that is saved stays. The button at the side switches me on again."
	// What does nothing comes first, where a finger may still be from the page before
	all := []answer{{"Stay on", func(s *Screen) { s.back() }},
		{"Start again", func(s *Screen) { s.leave("again", "Starting again...") }},
		{"Switch off", func(s *Screen) { s.leave("off", "Switching off...") }}}
	switch {
	case s.leaving.say != "":
		say = "That did not work. Hold the button at the side for ten seconds, then I start again."
	case s.plug.Card != "":
		say = "I am the start drive of a computer just now. Without me it would stop."
		all = []answer{all[0], {"Show it", func(s *Screen) { s.way = append(s.way[:1], visit{page: "plug"}) }}}
	case s.helper.Card != "":
		say = "I am helping a computer just now. Without me that ends."
	case s.making.busy():
		say = "The AI is still writing your program. That would be lost."
	case s.plug.Power:
		say = "On the cable I may start again by myself."
	}
	for _, t := range c.lines("title", say, c.w-2*margin, 4) {
		c.text("title", margin, y, white, t)
		y += 110
	}
	wide := min(660, (c.w-2*margin-40*(len(all)-1))/len(all))
	for i, a := range all {
		s.choice(c, rect{margin + i*(wide+40), y + 20, wide, 180}, a.say, false, a.do)
	}
}
