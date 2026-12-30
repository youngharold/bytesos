// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"bytesos/programs/keep"
)

// Small programs on a device that is no computer. Here nobody else keeps them, so this does:
// in one file of a folder. A wish goes to the AI at home, like a question. When that one is
// stuck or away, the one of a company can write it, after a yes, see mayPage.

type shelf struct {
	all   *keep.Programs
	run   keep.Runner
	deeds *keep.Queue
	out   chan Running
	tells chan func(*Screen) (wake bool)
}

const (
	mostWriting = 20 * time.Minute // for one letter
	programFile = "programs.json"
)

func newShelf(dir string, run keep.Runner) (*shelf, error) {
	if run == nil {
		return nil, errors.New("no locked room for them on this device yet")
	}
	if err := stored(dir); err != nil {
		return nil, err
	}
	h := &shelf{run: run, deeds: keep.NewQueue(), out: make(chan Running, 1), tells: make(chan func(*Screen) bool, 8)}
	h.all = keep.New(run, func(all []keep.Program) error { return writeDown(dir, all) }, log.Printf)
	b, err := os.ReadFile(filepath.Join(dir, programFile))
	if err == nil {
		var all []keep.Program
		if err := json.Unmarshal(b, &all); err != nil { // nobody writes over what somebody may still want
			log.Print("the programs cannot be read: ", err)
			if err := os.Rename(filepath.Join(dir, programFile), filepath.Join(dir, fmt.Sprintf("broken-%d.json", time.Now().Unix()))); err != nil {
				return nil, err
			}
		}
		h.all.Load("", keep.Good(all))
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	go func() {
		for {
			d, ok := h.deeds.Next(context.Background())
			if !ok {
				return
			}
			if r := h.all.Do(d, time.Now()); d.Do != "away" {
				h.out <- r
			} else {
				h.tells <- func(*Screen) bool { return false } // the list is another one
			}
		}
	}()
	go func() { // what has just been pressed is not lost when the device is switched off
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGTERM)
		<-c
		h.all.Save()
		signal.Reset(syscall.SIGTERM)
		syscall.Kill(os.Getpid(), syscall.SIGTERM)
	}()
	return h, nil
}

// writeDown replaces the file in one step, so there is always a whole one
func writeDown(dir string, all []keep.Program) error {
	b, err := json.Marshal(all)
	if err != nil {
		return err
	}
	if err := stored(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, programFile+".new"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(dir, programFile)); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func (h *shelf) names() []string {
	if h == nil {
		return nil
	}
	return h.all.Names()
}

func (h *shelf) results() <-chan Running {
	if h == nil {
		return nil
	}
	return h.out
}

func (h *shelf) news() <-chan func(*Screen) bool {
	if h == nil {
		return nil
	}
	return h.tells
}

// take is what the first program does on a computer
func (h *shelf) take(s *Screen, what any) {
	if h == nil {
		return
	}
	switch w := what.(type) {
	case keep.Deed:
		if w.Do == "away" {
			h.all.Stop(w.Name)
			if m := s.making; m != nil && m.want.Change == w.Name {
				s.stopWriting()
			}
		}
		h.deeds.Put(w)
	case keep.Wish:
		s.wish(w)
	}
}

// making is a program that is being written
type making struct {
	want keep.Wish
	old  keep.Program // the one that it will replace
	far  bool         // a company writes it
	who  string
	from time.Time // when this part has begun
	try  int
	test bool // it is there, and is being tried
	why  string
	stop context.CancelFunc // nil when nobody is at it
	full bool               // on the page "may": every word
}

func (m *making) busy() bool { return m != nil && m.stop != nil }

func (m *making) title() string {
	if m.want.Repair {
		return "Repair " + m.want.Change
	}
	if m.want.Change != "" {
		return "Change " + m.want.Change
	}
	return "A new program"
}

// writes says whether there is an AI that is large enough
func (c *Config) writes() bool { return c.Agent != nil || c.Outside != nil }

func (s *Screen) wish(w keep.Wish) {
	s.way = append(s.way[:1], visit{page: "programs"}, visit{page: "making"})
	if s.making.busy() { // one after the other
		return
	}
	old := keep.Program{}
	if w.Change != "" {
		var ok bool
		if old, ok = s.shelf.all.Get(w.Change); !ok || w.Repair && old.Fault == "" {
			s.back()
			return
		}
	}
	s.making = &making{want: w, old: old}
	if s.conf.Agent != nil {
		s.letWrite(false)
	} else if s.conf.Outside != nil {
		s.open(visit{page: "may"})
	}
}

// letWrite sends the letter, and again with the mistake when there is one
func (s *Screen) letWrite(far bool) {
	m, h := s.making, s.shelf
	if m == nil || m.busy() || far && s.conf.Outside == nil || !far && s.conf.Agent == nil {
		return
	}
	ask := s.conf.Outside.Ask
	if m.far, m.who = far, ""; far {
		m.who = s.conf.Outside.Name
	} else {
		a := s.conf.Agent
		m.who = "The AI on " + a.Name
		who := m.who
		ask = func(ctx context.Context, text string) (string, error) {
			t, err := a.talk(ctx, map[string]any{"max_tokens": 16000, "messages": []map[string]string{{"role": "user", "content": text}}}, nil)
			if err != nil && ctx.Err() == nil {
				log.Print("a program: ", err)
				err = errors.New(who + " does not answer. Is it switched on, and is this device at home?")
			}
			return t, err
		}
	}
	ctx, stop := context.WithCancel(context.Background())
	m.stop, m.why, m.try, m.test, m.from = stop, "", 1, false, s.now
	want, old, who := m.want, m.old, m.who
	part := func(try int, test bool) {
		h.tells <- func(*Screen) bool {
			if try > 0 {
				m.try = try
			}
			m.test, m.from = test, time.Now()
			return false
		}
	}
	go func() {
		defer stop()
		l, err := want.Write(old, strings.TrimPrefix(who, "The "), func(try int, text string) (string, error) {
			part(try, false)
			ctx, stop := context.WithTimeout(ctx, mostWriting)
			defer stop()
			t, err := ask(ctx, text)
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				err = errors.New(who + " has not finished in 20 minutes")
			}
			return t, err
		}, func(text string) error {
			part(0, true)
			if err := h.run.Check(ctx, text); err != nil {
				return err
			}
			return h.all.MayFit(text, want.Change, time.Now())
		})
		name := ""
		if err == nil {
			err = ctx.Err()
		}
		if err == nil {
			name, err = h.all.Add(ctx, l, want.Change, time.Now())
		}
		h.tells <- func(s *Screen) bool {
			if s.making != m { // somebody has stopped it
				return false
			}
			if err == nil {
				s.making = nil
				h.deeds.Put(keep.Deed{Name: name, Do: "open", Fresh: true})
				return false
			}
			log.Print("a program: ", err)
			m.stop, m.why = nil, plain.Replace(keep.ReadHere(err).Error())
			return true
		}
	}()
}

func (s *Screen) stopWriting() {
	if s.making.busy() {
		s.making.stop()
	}
	s.making = nil
	if p := s.at().page; p == "making" || p == "may" {
		s.back()
	}
}

func (s *Screen) programsRow(c *canvas, r rect) {
	mid := r.y + r.h/2
	c.text("title", r.x+40, mid-16, white, "Programs")
	all := s.programNames()
	say, small := "", "Say what you need, and an AI writes it"
	if s.pc == nil && !s.conf.writes() {
		small = "A timer, a list, a calculator, a game"
	}
	switch {
	case s.making.busy():
		say = "writing…"
	case s.making != nil:
		say = "stuck"
	case len(all) > 0:
		say = fmt.Sprint(len(all))
	}
	if len(all) > 0 {
		small = strings.Join(all[:min(len(all), 5)], "  ·  ")
	}
	c.right("body", r.x+r.w-40, mid-20, grey, c.cut("body", say, r.w-120-c.width("title", "Programs")))
	c.text("small", r.x+40, mid+76, grey, c.cut("small", small, r.w-80))
}

// makingPage is what somebody sees meanwhile. It also goes on when nobody looks.
func (s *Screen) makingPage(c *canvas) {
	m := s.making
	if m == nil {
		s.head(c, "Programs", "", grey)
		c.text("title", margin, 400, grey, "It is ready")
		return
	}
	right := ""
	if m.busy() {
		right = fmt.Sprintf("%d s", int(s.now.Sub(m.from).Seconds()))
	}
	k := grey
	if !m.busy() {
		right, k = "Forget it", accent
	}
	y := s.head(c, m.title(), right, k) + 120
	want := cmp.Or(m.want.Wish, m.old.Wish)
	if m.want.Repair {
		want = "It made a mistake, and should be repaired."
	}
	all := []part{{say: plain.Replace(want), k: grey}}
	if m.busy() {
		say := m.who + " writes it"
		switch {
		case m.test:
			say = "I try it, and press everything"
		case m.try > 1:
			say = "There was a mistake in it. " + m.who + " repairs it"
		}
		all = append(all, part{say: say + "…", k: accent, style: "title"},
			part{say: "This can take some minutes. It goes on when you leave this page, and opens when it is ready.", k: grey})
		s.paper(c, y, all)
		s.button(c, first, "Stop", false, (*Screen).stopWriting)
		return
	}
	if m.why == "" { // the letter has not been sent
		m.why = "Not sent yet"
	}
	s.paper(c, y, append(all, part{say: m.why, k: paint["slow"]}))
	s.touchable(c, rect{c.w - margin - c.width("body", right) - 120, 0, margin + c.width("body", right) + 120, 230}, (*Screen).stopWriting)
	c.right("body", c.w-margin, 166, accent, right) // once more, over the mark for a pressed place
	if s.conf.Agent != nil {
		s.button(c, first, "Try again", s.conf.Outside == nil, func(s *Screen) { s.letWrite(false) })
	}
	if o := s.conf.Outside; o != nil {
		s.button(c, other, "Ask "+o.Name, true, func(s *Screen) { s.open(visit{page: "may"}) })
	}
}

// mayPage asks before a wish leaves the house. The rules are the same for everybody, so
// nobody has to read them. But everybody can.
func (s *Screen) mayPage(c *canvas) {
	m, o := s.making, s.conf.Outside
	if m == nil || m.busy() || o == nil {
		s.back()
		s.draw(c)
		return
	}
	y := s.head(c, "Ask "+o.Name, "leaves your home", paint["slow"]) + 120
	seen, text := m.want.Order(m.old)
	all := []part{{style: "small", k: grey, say: "This goes to " + o.Host() + ", for its model " + o.Model + ". Besides that only your key does."}}
	if m.full {
		seen = text
	}
	for l := range strings.SplitSeq(seen, "\n") {
		all = append(all, part{say: plain.Replace(l)})
	}
	if !m.full {
		all = append(all, part{style: "small", k: grey, say: fmt.Sprintf("With it go the rules for such programs. They are the same for everybody and say nothing about you or this device. If the program has a mistake, it goes back there with that mistake, at most %d times.", keep.Tries-1)})
	}
	if s.paper(c, y, all) {
		s.button(c, yes, "Send it", true, func(s *Screen) {
			s.back()
			s.letWrite(true)
		})
	}
	say := "Read every word"
	if m.full {
		say = "Shorter"
	}
	s.button(c, first, say, false, func(s *Screen) {
		m.full = !m.full
		s.at().shift = 0
	})
}
