// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"bytesos/cable"
)

// How far a computer has come that starts from this phone. It says nothing itself before BytesOS
// runs there, but it reads: first the beginning of the drive, then the start program, its menu, the
// kernel and the system. What it has read lies in the phone's memory for a moment, and the kernel
// tells which parts of a file are there (mincore). They are thrown out again each time, so
// that the next look shows only what is new. So a person learns where it stopped.

const (
	farNothing = iota
	farLooked  // every system looks at the beginning of a new drive
	farHalf    // all of the start program, and nothing after it. An old Linux reads as much to find out what it is
	farMenu    // the start program runs
	farLoads   // the kernel and the system
	farLoaded
)

type howFar struct {
	stage   int
	percent int       // of the kernel and the system
	began   time.Time // when it began with them
	at      time.Time // the last time that it read anything
	anew    time.Time // it was switched on once more
}

func (h howFar) String() string {
	return [...]string{"has read nothing", "has looked at the drive", "has read the start program", "has read the menu", "loads BytesOS", "has loaded BytesOS"}[h.stage]
}

// left is how long the rest of it will take. Zero is: nobody knows
func (h howFar) left(now time.Time) time.Duration {
	if h.stage != farLoads || h.percent < 5 || now.Sub(h.began) < 5*time.Second {
		return 0
	}
	return now.Sub(h.began) * time.Duration(100-h.percent) / time.Duration(h.percent)
}

// stretch is some pages of the drive, one after the other
type stretch struct{ from, to int }

func count(all []stretch, in []bool) (there, of int) {
	for _, a := range all {
		of += a.to - a.from
		for _, yes := range in[a.from:a.to] {
			if yes {
				there++
			}
		}
	}
	return
}

type trail struct {
	first       [][]stretch // the start program for old computers, and the one for newer ones
	menu, big   []stretch
	last        int    // the page that is read last of all
	ours        []bool // the pages of all these. The kernel reads some around them too, not always the same
	seen, again []bool
	news        time.Time // the last time that it read what it had not read before
	againAt     time.Time
	far         howFar
}

// newTrail finds out where everything lies on the drive
func newTrail(img string, page int) (*trail, error) {
	f, err := os.Open(img)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	is, err := f.Stat()
	if err != nil {
		return nil, err
	}
	pages := func(all []cable.Span) (list []stretch) {
		for _, a := range all {
			list = append(list, stretch{int(a.From) / page, (int(a.To) + page - 1) / page})
		}
		return
	}
	t := &trail{}
	core, err := cable.Beginning(f)
	if err != nil {
		return nil, err
	}
	t.first = append(t.first, pages([]cable.Span{core}))
	for _, name := range []string{"EFI/BOOT/BOOTX64.EFI", "EFI/debian/grub.cfg", "plug/kernel", "plug/system"} {
		at, err := cable.Where(f, name)
		if err != nil {
			return nil, err
		}
		switch filepath.Base(name) {
		case "BOOTX64.EFI":
			t.first = append(t.first, pages(at))
		case "grub.cfg":
			t.menu = pages(at)
		default:
			t.big = append(t.big, pages(at)...)
		}
	}
	n := (int(is.Size()) + page - 1) / page
	t.ours = make([]bool, n)
	for _, all := range append(slices.Clone(t.first), t.menu, t.big) {
		for _, a := range all {
			if a.from < 0 || a.to > n || a.from >= a.to {
				return nil, errors.New("a file lies behind the end of the drive")
			}
			for i := a.from; i < a.to; i++ {
				t.ours[i] = true
			}
		}
	}
	if len(t.big) == 0 {
		return nil, errors.New("there is no system on the drive")
	}
	t.last = t.big[len(t.big)-1].to - 1
	t.seen, t.again = make([]bool, n), make([]bool, n)
	return t, nil
}

func nearly(all []stretch, in []bool) bool {
	there, of := count(all, in)
	return there*10 >= of*9
}

// look takes what lies in the memory now: one byte for each page, of which the lowest bit counts
func (t *trail) look(in []byte, now time.Time) {
	any, news := false, false
	if len(in) != len(t.seen) {
		return
	}
	for i, b := range in {
		if b&1 != 0 {
			any, news = true, news || t.ours[i] && !t.seen[i]
			t.seen[i] = true
		}
	}
	if !any {
		return
	}
	if news {
		t.news = now
	}
	// A computer that was switched on again reads the same start program once more, after a pause: until
	// then it was busy with itself. The start program looks around at the beginning of the drive too,
	// but at once. If somebody is faster than that, nothing is lost: it goes on where it was
	if t.far.stage >= farMenu && now.Sub(t.news) >= farPause {
		if now.Sub(t.againAt) > 20*time.Second {
			clear(t.again)
			t.againAt = now
		}
		one := t.first[0]
		if nearly(t.first[1], t.seen) {
			one = t.first[1]
		}
		for _, a := range one {
			for i := a.from; i < a.to; i++ {
				t.again[i] = t.again[i] || in[i]&1 != 0
			}
		}
		if nearly(one, t.again) {
			for i, b := range in { // the menu may have come in the same second
				t.seen[i] = t.again[i] || b&1 != 0
			}
			clear(t.again)
			t.far, t.news = howFar{anew: now}, now
		}
	}
	h := &t.far
	h.at = now
	there, of := count(t.big, t.seen)
	menu, _ := count(t.menu, t.seen)
	begun := nearly(t.first[0], t.seen) || nearly(t.first[1], t.seen)
	switch {
	case begun && (there*100 >= of*99 || there*10 >= of*9 && t.seen[t.last]): // when the memory is short, some pages are gone before anybody looks
		h.stage, h.percent = farLoaded, 100
	case begun && menu > 0 && there*100 >= of:
		if h.stage < farLoads {
			h.began = now
		}
		h.stage, h.percent = farLoads, there*100/of
	case begun && menu > 0:
		h.stage = max(h.stage, farMenu)
	case begun:
		h.stage = max(h.stage, farHalf)
	default:
		h.stage = max(h.stage, farLooked)
	}
}

// follower looks at the drive once a second, for as long as this phone is one
type follower struct {
	end  chan struct{}
	far  atomic.Pointer[howFar]
	anew atomic.Bool
}

const (
	theDrive = "data/plug/drive.img" // what the computer reads
	itsFiles = "data/plug/plug.img"  // the same without the empty end. Reading here disturbs nothing
)

func follow(root string, each time.Duration) *follower {
	f := &follower{end: make(chan struct{})}
	go func() {
		t, err := newTrail(filepath.Join(root, itsFiles), os.Getpagesize())
		if err != nil {
			log.Print("I cannot tell how far a computer comes: ", err)
			return
		}
		d, err := openDrive(filepath.Join(root, theDrive), len(t.seen)*os.Getpagesize())
		if err != nil {
			log.Print("I cannot tell how far a computer comes: ", err)
			return
		}
		defer d.close()
		was, tick := howFar{}, time.NewTicker(each)
		defer tick.Stop()
		for {
			select {
			case <-f.end:
				return
			case now := <-tick.C:
				in, err := d.look()
				if err != nil {
					log.Print("I cannot tell any more how far the computer is: ", err)
					f.far.Store(nil)
					return
				}
				if f.anew.Swap(false) {
					if clear(t.seen); now.Sub(t.againAt) < 20*time.Second {
						copy(t.seen, t.again) // the beginning of the next start
					}
					clear(t.again)
					t.far = howFar{}
				}
				t.look(in, now)
				h := t.far
				if h.stage != was.stage {
					log.Print("the computer on the cable ", h)
				}
				was = h
				f.far.Store(&h)
			}
		}
	}()
	return f
}

// tendHowFar asks the follower, and lets it go when this phone is no drive any more
func (s *Screen) tendHowFar() {
	switch {
	case s.plug.Card == "" && s.follower != nil:
		close(s.follower.end)
		s.follower, s.howFar = nil, howFar{}
	case s.plug.Card != "" && s.follower == nil:
		s.follower = follow(s.root, time.Second)
	case s.plug.Card != "":
		s.howFar = howFar{}
		if h := s.follower.far.Load(); h != nil {
			s.howFar = *h
		}
	}
}

// farAnew: somebody starts the computer once more, or it has said itself how far it is
func (s *Screen) farAnew() {
	if s.howFar = (howFar{}); s.follower != nil {
		s.follower.anew.Store(true)
		s.follower.far.Store(nil)
	}
}

// farSays is one line for the top of the page and for the start page
func (s *Screen) farSays() string {
	switch h := s.howFar; h.stage {
	case farLooked, farHalf:
		return "it looked at me"
	case farMenu:
		return "it starts from me"
	case farLoads:
		return fmt.Sprintf("it loads: %d %%", h.percent)
	case farLoaded:
		return "all is loaded"
	}
	if s.plug.Heard {
		return "a computer sees me"
	}
	return "nobody on the cable"
}

const (
	farPause  = 4 * time.Second  // no computer is off and on again before that
	farQuiet  = 20 * time.Second // nothing more is read: it has stopped
	farSilent = 3 * time.Minute  // so long an old computer may take to unpack and begin
)

// howFarPage is there while the computer starts from this phone, in place of what to do for that
func (s *Screen) howFarPage(c *canvas, y *int, write func(rgb, string)) {
	h, quiet := s.howFar, s.now.Sub(s.howFar.at)
	wide := c.w - 2*margin
	c.fill(rect{margin, *y - 40, wide, 12}, faint)
	c.fill(rect{margin, *y - 40, wide * h.percent / 100, 12}, accent)
	c.text("big", margin-4, *y+130, white, fmt.Sprintf("%d %%", h.percent))
	*y += 250
	switch {
	case h.stage == farLoaded && quiet < farSilent:
		write(white, "It has all of BytesOS and is starting it. An old computer takes a minute or two for that.")
	case h.stage == farLoaded:
		write(white, "It has all of BytesOS, but it does not talk to me. What does its own screen say?")
		write(grey, "If BytesOS is on its screen, all is well. If the screen is dark or stands still, switch it off, wait five seconds and try once more.")
	case h.stage == farMenu && quiet < farQuiet:
		write(white, "My start program runs. Next it loads BytesOS.")
	case h.stage == farMenu:
		write(white, "My start program runs there, but it loads nothing. Its screen should say why. Very old computers have a 32-bit processor, and BytesOS needs one with 64.")
	case quiet < farQuiet:
		write(white, "It loads BytesOS from me. Leave the cable in.")
		if d := h.left(s.now); d > time.Minute {
			write(grey, fmt.Sprintf("About %d minutes to go. A port at the back is often faster.", int(d.Round(time.Minute).Minutes())))
		}
	default:
		write(paint["down"], fmt.Sprintf("It stopped after %d %%.", h.percent))
		write(white, "Switch it off, wait five seconds, and try another of its USB ports or another cable.")
	}
}

// farStopped: nothing goes on there, so somebody will want to try once more
func (s *Screen) farStopped() bool {
	return s.now.Sub(s.howFar.at) >= farQuiet
}

// farHint is for a computer that has looked at the drive and started something else
func (s *Screen) farHint() string {
	if h := s.howFar; (h.stage == farLooked || h.stage == farHalf) && s.now.Sub(h.at) >= farQuiet && s.now.Sub(h.at) < 10*time.Minute {
		return "It looked at my drive but did not start from it. Perhaps it waits in its start menu, but most likely its old system has started. Then switch it off and try once more."
	}
	return ""
}
