// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A number that somebody has to know before they can do anything here. It is for children and
// guests, who find the device lying around. Whoever has a cable, a computer and some time gets in
// without it: see docs/lock.md.

const (
	lockFile  = kept + "/lock.json"
	fewDigits = 4
	mostTimes = 4 // wrong ones, before it takes time
	mostDigit = 12
)

var (
	knocks     = 20 * time.Second // so long the keys stay over a display that shows another computer
	displayFor = 10 * time.Minute // so long such a display stays on, and open, without a finger
)

type lock struct {
	Salt  []byte `json:"salt"`
	Hash  []byte `json:"hash"`
	Wrong int    `json:"wrong,omitempty"` // so many since the last right one, also over a restart

	until time.Time
}

// pad is what is typed on the keys for it
type pad struct {
	why    string // nothing to get in; or old, new, again
	then   string // after the old one: new, or away
	first  string
	digits string
	say    string
}

func hashOf(digits string, salt []byte) []byte {
	b, _ := pbkdf2.Key(sha256.New, digits, salt, 100_000, 32) // it fails only for lengths that make no sense
	return b
}

// pause is how long nobody can try after so many wrong ones
func pause(wrong int) time.Duration {
	if wrong <= mostTimes {
		return 0
	}
	return min(30*time.Second<<min(wrong-mostTimes-1, 10), 5*time.Minute)
}

func waiting(d time.Duration) string {
	if n := int(d.Seconds() + .99); n < 60 {
		return fmt.Sprintf("Wait %d seconds.", max(n, 2))
	} else if n > 60 {
		return fmt.Sprintf("Wait %d minutes.", (n+59)/60)
	}
	return "Wait a minute."
}

// readLock looks once, as soon as the storage is there
func (s *Screen) readLock() {
	name := filepath.Join(s.root, lockFile)
	if _, err := os.Stat(filepath.Dir(name)); err != nil || s.lockRead {
		return
	}
	b, err := os.ReadFile(name)
	if s.lockRead = err == nil || errors.Is(err, fs.ErrNotExist); err != nil && s.lockRead {
		return
	}
	l := &lock{}
	if err == nil {
		err = json.Unmarshal(b, l)
	}
	if err != nil || !l.whole() { // no number is right until it can be read, and the cable helps
		log.Print("the lock cannot be read: ", err)
		l = &lock{}
	}
	l.until = time.Now().Add(pause(l.Wrong)) // a restart is no way around it
	s.lock = l
	s.lockNow()
}

func (l *lock) whole() bool { return len(l.Salt) > 0 && len(l.Hash) == 32 }

// lockNow does nothing without a number. Whatever somebody was typing is gone.
func (s *Screen) lockNow() {
	s.locked, s.pad, s.touched = s.lock != nil, pad{}, time.Time{}
}

func (s *Screen) writeLock(l *lock) bool {
	b, err := json.Marshal(l)
	if err == nil {
		err = writeSafely(filepath.Join(s.root, lockFile), append(b, '\n'))
	}
	if err != nil {
		log.Print("the lock: ", err)
	}
	return err == nil
}

// opens checks a number, and counts the wrong ones
func (s *Screen) opens(digits string) bool {
	l := s.lock
	if !l.whole() { // it may still be good on the storage, so nothing is written over it
		s.pad.say = "The lock is damaged."
		return false
	}
	if wait := time.Until(l.until); wait > 0 {
		s.pad.say = waiting(wait)
		return false
	}
	l.Wrong++ // before it is checked: pulling the plug does not help either
	if s.writeLock(l); subtle.ConstantTimeCompare(hashOf(digits, l.Salt), l.Hash) == 1 {
		l.Wrong = 0
		s.writeLock(l)
		return true
	}
	s.pad.say = "That is not it."
	if wait := pause(l.Wrong); wait > 0 {
		l.until = time.Now().Add(wait)
		s.pad.say = "No. " + waiting(wait)
	}
	return false
}

func (s *Screen) padKey(k string) {
	p := &s.pad
	p.say = ""
	s.touched = time.Now()
	switch k {
	case "Del":
		p.digits = p.digits[:max(0, len(p.digits)-1)]
	case "OK":
		s.padDone()
	default:
		if len(p.digits) < mostDigit {
			p.digits += k
		}
	}
}

func (s *Screen) padDone() {
	p := &s.pad
	digits := p.digits
	if digits == "" {
		return
	}
	p.digits = ""
	if s.locked {
		p.why = ""
	}
	switch p.why {
	case "":
		if s.lock == nil || s.opens(digits) {
			s.locked, s.pad = false, pad{}
		}
	case "old":
		switch {
		case !s.opens(digits):
		case p.then == "away":
			if err := os.Remove(filepath.Join(s.root, lockFile)); err != nil {
				p.say = "That could not be saved."
				return
			}
			s.lock, s.pad = nil, pad{}
			s.back()
		default:
			*p = pad{why: "new"}
		}
	case "new":
		if len(digits) < fewDigits {
			p.say = "At least four digits."
			return
		}
		*p = pad{why: "again", first: digits}
	case "again":
		if digits != p.first {
			*p = pad{why: "new", say: "Two different ones."}
			return
		}
		l := &lock{Salt: make([]byte, 16)}
		rand.Read(l.Salt)
		if l.Hash = hashOf(digits, l.Salt); !s.writeLock(l) {
			*p = pad{why: "new", say: "That could not be saved."}
			return
		}
		s.lock, s.pad = l, pad{}
		s.back()
	}
}

// shut says whether the keys of the lock are all there is. A display goes on showing the other
// computer until somebody touches it. Switching the device off needs no number: its button can do that anyway.
func (s *Screen) shut() bool {
	if !s.locked || s.resting || s.at().page == "off" {
		return false
	}
	return !(s.keptView() && s.at().page == "view" && s.window.seen()) || s.now.Sub(s.touched) < knocks
}

func (s *Screen) lockPage(c *canvas) {
	v, title := s.at(), "Lock"
	if v.group == "" { // whether there is one
		y := s.head(c, title, "", grey) + 100
		say := "A number that somebody has to know before they can do anything here. The clock can still be seen, and whether all is well."
		if s.lock != nil {
			say = "It is locked whenever the screen rests."
		}
		for _, t := range []string{say, "It keeps children and guests out, but nobody who comes with a cable and a computer. So take no number that opens something else."} {
			for _, l := range c.lines("body", t, c.w-2*margin, 5) {
				c.text("body", margin, y, grey, l)
				y += 76
			}
			y += 30
		}
		ask := func(why, then string) func(*Screen) {
			return func(s *Screen) { s.pad = pad{why: why, then: then}; s.open(visit{page: "lock", group: "keys"}) }
		}
		w := min(760, (c.w-2*margin-40)/2)
		if s.lock == nil {
			s.choice(c, rect{margin, y + 20, w, 180}, "Set a number", false, ask("new", ""))
			return
		}
		s.choice(c, rect{margin, y + 20, w, 180}, "Change it", false, ask("old", "new"))
		s.choice(c, rect{margin + w + 40, y + 20, w, 180}, "Take it away", false, ask("old", "away"))
		return
	}
	title = map[string]string{"old": "The number now", "new": "The new number", "again": "Once more"}[s.pad.why]
	y := s.head(c, title, "", grey)
	s.padKeys(c, rect{margin, y + 30, c.w - 2*margin, c.h - y - 60})
}

// shutPage is what somebody sees who has not typed the number yet
func (s *Screen) shutPage(c *canvas) {
	keys := rect{c.w * 52 / 100, margin / 2, c.w*48/100 - margin, c.h - margin}
	if c.w < c.h {
		keys = rect{margin, c.h * 42 / 100, c.w - 2*margin, c.h*58/100 - margin/2}
	}
	y := 170
	if knows(s.now) {
		c.text("body", margin, y, grey, s.now.Format("Monday, January 2"))
		end := c.text("clock", margin-18, y+360, white, s.now.Format("3:04"))
		c.right("body", end-18, y, grey, s.now.Format("PM"))
	}
	say, k := s.summary()
	for i, l := range c.lines("title", say, c.w*44/100, 2) {
		c.text("title", margin, y+560+i*106, k, l)
	}
	if v := s.at(); v.page == "program" { // a program has come up by itself
		c.text("body", margin, y+800, white, c.cut("body", v.check, c.w*44/100))
	}
	s.padKeys(c, keys)
}

func (s *Screen) padKeys(c *canvas, r rect) {
	p := &s.pad
	say, k := strings.Repeat("* ", len(p.digits)), white
	if p.say != "" && p.digits == "" {
		say, k = p.say, paint["slow"]
	} else if p.digits == "" {
		say, k = "The number", grey
	}
	say = strings.TrimSpace(say)
	wide := min(r.w, 960)
	x, top := r.x+(r.w-wide)/2, 130
	c.text("title", x+(wide-c.width("title", say))/2, r.y+100, k, c.cut("title", say, wide))
	const gap = 14
	w, h := wide/3, min(270, (r.h-top)/4)
	for i, n := range []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "Del", "0", "OK"} {
		b := rect{x + i%3*w, r.y + top + i/3*h, w, h}
		s.touchable(c, b, func(s *Screen) { s.padKey(n) })
		s.places[len(s.places)-1].say = n
		in := keyGrey
		switch {
		case s.pressed != nil && *s.pressed == b:
			in = accent
		case n == "OK" && len(p.digits) >= fewDigits:
			in = keyLoud
		}
		c.fill(rect{b.x + gap/2, b.y + gap/2, b.w - gap, b.h - gap}, in)
		c.text("title", b.x+(b.w-c.width("title", n))/2, b.y+h/2+32, white, n)
	}
}
