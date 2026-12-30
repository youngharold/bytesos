// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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
	farRuns // BytesOS runs there and says so, see ../cable/signs.go
)

type howFar struct {
	stage   int
	percent int       // of the kernel and the system
	began   time.Time // when it began with them
	from    int       // so many pages of them it had read before
	ends    time.Time // when it will have them, as far as anybody can tell
	at      time.Time // the last time that it read anything
	anew    time.Time // it was switched on once more
	loaded  time.Time // since then it has all of BytesOS
	chosen  bool      // it has read which way it goes, or must have

	heard  time.Time // the last sign, which is more than something that was read
	part   string    // a driver that is looking at its part of the computer now
	partAt time.Time // since then
	behind []string  // drivers that it has left behind, because they did not come back
	awake  bool      // it has tried all of them
	well   bool      // and has looked at itself
	good   bool      // and nothing happened to it after that
	now    cable.Way // how it has started
	next   cable.Way // and how it will the next time
	came   int       // so many drivers have come back
	off    time.Time // since then its USB port sleeps, as when a computer is switched off
}

func (h howFar) String() string {
	return [...]string{"has read nothing", "has looked at the drive", "has read the start program", "has read the menu", "loads BytesOS", "has loaded BytesOS", "runs BytesOS"}[h.stage]
}

// left is how long the rest of it will take. Zero is: nobody knows
func (h howFar) left(now time.Time) time.Duration {
	if h.stage != farLoads || h.ends.IsZero() {
		return 0
	}
	return max(h.ends.Sub(now), time.Second)
}

const farGap = 10 * time.Second

// loads is told how much it has of them. The end moves only a part of the way to each new guess, or
// the minutes on the screen would go up and down.
func (h *howFar) loads(there, of int, now time.Time) {
	percent, took, read := there*100/of, now.Sub(h.began), there-h.from
	if (percent > h.percent || h.ends.IsZero()) && read*25 >= of && took >= 5*time.Second {
		guess := now.Add(took * time.Duration(of-there) / time.Duration(read))
		if h.ends.IsZero() {
			h.ends = guess
		}
		h.ends = h.ends.Add(guess.Sub(h.ends) / 8)
	}
	h.percent = percent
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
	pause       time.Time // the last time that it read anything after a pause
	againAt     time.Time
	any         time.Time // the last time that it read anything
	start       time.Time // when this start had read its start program
	far         howFar
	drivers     []string
	came        map[int]bool // drivers that came back
	at          int          // the one that all wait for, or -1
	since       time.Time
	behind      []int // those that nobody waited for any longer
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
	if t.drivers, err = cable.Drivers(f); err != nil {
		log.Print("the drive has no list of drivers: ", err) // an older one. Then there are no signs either
	}
	t.came = map[int]bool{}
	t.fresh(howFar{})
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
	if now.Sub(t.any) >= farPause { // what was read before that was no part of this
		clear(t.again)
	}
	t.any = now
	if now.Sub(t.news) >= farPause { // it was busy with itself until now
		t.pause = now
	}
	if news {
		t.news = now
	}
	// A computer that was switched on again reads one of the start programs once more, after a pause: until
	// then it was busy with itself. Which one it was the last time nobody can tell: the memory likes to
	// fetch what lies beside it too. It can also read it twice, but then without a pause. If somebody
	// is faster than that, nothing is lost: it goes on where it was
	if t.far.stage >= farMenu && t.pause.After(t.start) && now.Sub(t.pause) < farPause {
		t.againAt = now
		for i, b := range in {
			t.again[i] = t.again[i] || b&1 != 0
		}
		if nearly(t.first[0], t.again) || nearly(t.first[1], t.again) {
			copy(t.seen, t.again) // the menu may have come in the same second
			clear(t.again)
			t.fresh(howFar{anew: now, now: t.far.now, next: t.far.next})
			t.news = now
		}
	}
	h := &t.far
	if gap := now.Sub(h.at); h.stage == farLoads && gap >= farGap { // it stood still, and that says nothing about how fast it reads
		h.began = h.began.Add(gap)
		if !h.ends.IsZero() {
			h.ends = h.ends.Add(gap)
		}
	}
	h.at = now
	there, of := count(t.big, t.seen)
	menu, _ := count(t.menu, t.seen)
	begun := nearly(t.first[0], t.seen) || nearly(t.first[1], t.seen)
	if begun && h.stage < farHalf {
		t.start = now
	}
	switch {
	case h.stage == farRuns:
	case begun && (there*100 >= of*99 || there*10 >= of*9 && t.seen[t.last]): // when the memory is short, some pages are gone before anybody looks
		if h.stage < farLoaded {
			h.loaded = now
		}
		h.stage, h.percent = farLoaded, 100
	case begun && (menu > 0 && there*100 >= of || there*10 >= of): // the menu is small, and can be gone too
		if h.stage < farLoads {
			h.began, h.ends, h.from = now, time.Time{}, there
		}
		h.stage = farLoads
		h.loads(there, of, now)
	case begun && menu > 0:
		h.stage = max(h.stage, farMenu)
	case begun:
		h.stage = max(h.stage, farHalf)
	default:
		h.stage = max(h.stage, farLooked)
	}
	h.chosen = h.chosen || h.stage >= farMenu && h.stage < farRuns
}

// signs takes what the computer says by reading certain places: one byte for each page of them.
// It says that it begins with a driver, and that this one came back. Now and then a word gets lost, so
// a driver counts as one that hangs only when all the others have really waited for it
func (t *trail) signs(in []byte, now time.Time) {
	h := &t.far
	step, over, begun := len(in)/cable.Signs, false, []int{}
	for i, b := range in {
		if b&1 == 0 || i%step != 0 {
			continue
		}
		h.stage, h.percent, h.at, h.heard = farRuns, 100, now, now
		n, done, driver := cable.DriverOf(i / step)
		switch {
		case driver && n >= len(t.drivers):
		case driver && done:
			t.came[n] = true
		case driver:
			begun = append(begun, n)
		case i/step == cable.SignAwake:
			h.awake, over = true, true
		case i/step == cable.SignSeen:
			h.well, over = true, true
		}
	}
	if !h.heard.Equal(now) {
		return
	}
	next := -1
	for _, n := range begun {
		if !t.came[n] { // else it came back within the same second, or its first word was late
			next = n
		}
	}
	if t.at >= 0 && (t.came[t.at] || over || next >= 0 && next != t.at) {
		if !t.came[t.at] && now.Sub(t.since) >= wayPart {
			t.behind = append(t.behind, t.at)
		}
		t.at = -1
	}
	if next >= 0 && t.at < 0 {
		t.at, t.since = next, now
	}
	h.part, h.partAt, h.behind, h.came, h.off = "", t.since, nil, len(t.came), time.Time{}
	if t.at >= 0 {
		h.part = t.drivers[t.at]
	}
	for _, n := range t.behind {
		if !t.came[n] { // else it was only very slow
			h.behind = append(h.behind, t.drivers[n])
		}
	}
}

// port takes whether the computer's USB port still works. One that hangs goes on with that, because nobody
// thinks about it there. While it unpacks everything, the port sleeps too, but it has power
func (t *trail) port(awake, power bool, now time.Time) {
	if h := &t.far; h.off.IsZero() && (h.stage == farRuns && !awake || h.stage >= farLoaded && !power) {
		h.off = now
	}
}

// fresh: the computer begins once more, or somebody wants to see it like that
func (t *trail) fresh(h howFar) {
	clear(t.came)
	t.far, t.at, t.behind = h, -1, nil
}

// place is where it is now. A start that ends at the same place as the one before has a reason for that
func (h howFar) place() string {
	switch {
	case h.stage < farRuns:
		return "silent"
	case h.part != "":
		return h.part
	}
	return fmt.Sprint("after ", h.came)
}

const (
	waySilent = 150 * time.Second // everything is loaded, and no sign comes. Old computers need a minute or two to unpack it
	wayPart   = 40 * time.Second  // so long the others have to wait for a driver before it counts as one that hangs
	wayStill  = 100 * time.Second // nothing at all goes on
)

// ways decides how the next start goes, before somebody switches the computer off and on. The way
// that a start takes is the one that stood on the drive when it read the menu. After that, the
// drive can say something else.
type ways struct {
	place string // where the last start ended that came to nothing
	fails int    // so many in a row ended there
	row   int    // and so many anywhere, all of them on the same way
	menu  bool   // this start has read which way it goes
	trust bool   // the last start went well, so silence can have another reason
	out   time.Time
	gone  bool
}

func (w *ways) went() { w.place, w.fails, w.row, w.trust = "", 0, 0, true }

// think gives the new next way. is: the computer talks over the cable, and says how it has started.
// Nothing here depends on what was decided a moment ago, so whatever gets better is taken back by itself
func (w *ways) think(h *howFar, is *cable.Way, now time.Time) {
	if h.stage < farMenu {
		w.menu = false
	} else if !w.menu {
		if w.menu = true; h.chosen { // else we were told to begin anew in the middle of it
			h.now = h.next
		}
	}
	if is == nil && h.stage < farLoaded { // it may be reading which way it goes
		return
	}
	h.next = h.now
	for _, d := range h.behind {
		h.next = h.next.Less(d)
	}
	if !h.off.IsZero() { // it does nothing now, and that has a simple reason
		now = h.off
	}
	if is != nil {
		h.good, h.well = true, h.well || h.stage >= farLoaded
		if is.Number > 0 { // an older BytesOS does not know it
			h.next = *is
		}
	}
	if h.good = h.good || h.well && now.Sub(h.heard) >= wayStill; h.good {
		w.went()
		return
	}
	fails := 0
	if h.place() == w.place {
		fails = w.fails
	}
	// A computer that falls over starts again faster than anybody looks. So what the start after this
	// one needs is written down as soon as this one comes to the place where the last one ended
	switch {
	case w.row >= 3: // it falls over here and there
		h.next = harder(h.next)
	case h.stage == farLoaded:
		if fails >= 2 || !w.trust && now.Sub(h.loaded) >= waySilent {
			h.next = harder(h.next)
		}
	case h.part != "":
		if fails >= 1 || now.Sub(h.partAt) >= wayStill {
			h.next = less(h.next, h.part)
		}
	case fails >= 2 || now.Sub(h.heard) >= wayStill:
		h.next = harder(h.next)
	}
}

// again is asked when the computer begins once more, with how far it had come before
func (w *ways) again(before howFar) {
	w.menu = false
	switch at := before.place(); {
	case before.stage < farLoaded || before.good: // switched off too early, which says nothing, or after all went well
		return
	case !before.next.Is(before.now): // it goes another way, and all is open again
		w.place, w.fails, w.row = "", 0, 0
	case at == w.place:
		w.fails, w.row = w.fails+1, w.row+1
	default: // a person may do that once too
		w.place, w.fails, w.row = at, 1, w.row+1
	}
	w.trust = false
}

// other says that the next computer is most likely another one: the cable leads nowhere for a while.
// Whoever carries the phone on does that at once when all went well, and else takes some time
func (w *ways) other(cable bool, now time.Time) bool {
	if cable {
		w.out, w.gone = time.Time{}, false
		return false
	}
	if w.out.IsZero() {
		w.out = now
	}
	most := 5 * time.Minute
	if w.trust {
		most = time.Minute
	}
	if w.gone || now.Sub(w.out) < most {
		return false
	}
	*w = ways{out: w.out, gone: true}
	return true
}

// less leaves out the driver where it hangs. When that is not possible, all of it goes another way
func less(w cable.Way, part string) cable.Way {
	if n := w.Less(part); !n.Is(w) {
		return n
	}
	return harder(w)
}

// harder is the next way. After the last one all begins again: it may be another computer by now
func harder(w cable.Way) cable.Way {
	if w.Number >= cable.Ways {
		return cable.Way{Number: 1}
	}
	w.Number++
	return w
}

// guide is the one that knows how far a computer has come and what its next start needs
type guide struct {
	of  *trail
	w   ways
	was howFar
}

// step is one look: at what was read of the system, and at the places for signs. anew: somebody has
// said that the computer starts once more. awake and power are about the USB port
func (g *guide) step(in, signs []byte, anew, awake, power bool, is *cable.Way, now time.Time) {
	t := g.of
	if other := g.w.other(power, now); anew || other {
		if clear(t.seen); now.Sub(t.againAt) < 20*time.Second && !other {
			copy(t.seen, t.again) // the beginning of the next start
		}
		clear(t.again)
		if !other { // it counts like a new start that we see
			g.w.again(t.far)
		}
		t.fresh(howFar{now: t.far.now, next: t.far.next})
		if other {
			t.far.next = cable.Way{Number: 1}
		}
	}
	if t.look(in, now); t.far.anew.After(g.was.anew) {
		g.w.again(g.was)
	}
	if signs != nil {
		t.signs(signs, now)
	}
	t.port(awake, power, now)
	g.w.think(&t.far, is, now)
	g.was = t.far
}

// follower looks at the drive once a second, for as long as this phone is one
type follower struct {
	end  chan struct{}
	far  atomic.Pointer[howFar]
	anew atomic.Bool
	is   atomic.Pointer[cable.Way] // the computer talks to us, and has started like this
	out  atomic.Bool               // the cable leads nowhere
	port atomic.Int64              // so often a computer has taken us, and one more. 0: nobody counts
}

const (
	theDrive = "data/plug/drive.img" // what the computer reads
	itsFiles = "data/plug/plug.img"  // the same without the empty end. Reading here disturbs nothing
)

func follow(root string, each time.Duration) *follower {
	f := &follower{end: make(chan struct{})}
	if runtime.GOOS == "linux" {
		f.port.Store(1)
		go watchPort(root, f.end, func() { f.port.Add(1) })
	}
	go func() {
		t, err := newTrail(filepath.Join(root, itsFiles), os.Getpagesize())
		if err != nil {
			log.Print("I cannot tell how far a computer comes: ", err)
			return
		}
		// What stands there may be from before this program began. This comes first: what is opened then
		// throws out what we have read ourselves
		at, way := int64(-1), cable.Way{Number: 1}
		if f, err := os.Open(filepath.Join(root, theDrive)); err == nil {
			if at, way, err = cable.WayAt(f); err != nil {
				log.Print("I cannot change how a computer starts: ", err)
				at, way = -1, cable.Way{Number: 1}
			}
			f.Close()
		}
		d, err := openDrive(filepath.Join(root, theDrive), 0, len(t.seen)*os.Getpagesize())
		if err != nil {
			log.Print("I cannot tell how far a computer comes: ", err)
			return
		}
		defer d.close()
		says, err := openDrive(filepath.Join(root, theDrive), cable.SignsAt, cable.Signs*cable.SignStep)
		if err != nil {
			log.Print("a computer cannot give me signs: ", err)
			at = -1
		} else {
			defer says.close()
		}
		t.far.now, t.far.next = way, way
		g, was, tick := guide{of: t}, farNothing, time.NewTicker(each)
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
				var signs []byte
				if says != nil {
					signs, _ = says.look()
				}
				g.step(in, signs, f.anew.Swap(false), port(root), !f.out.Load(), f.is.Load(), now)
				if at < 0 {
					t.far.next = way
				} else if !t.far.next.Is(way) {
					if err := putWay(filepath.Join(root, theDrive), at, t.far.next); err != nil {
						log.Print("I cannot change how the computer starts: ", err)
						at, t.far.next = -1, way
					} else {
						way = t.far.next
						log.Printf("the next start of the computer takes way %d, without %q", way.Number, way.Without)
					}
				}
				h := t.far
				if h.stage != was {
					log.Print("the computer on the cable ", h)
				}
				was = h.stage
				f.far.Store(&h)
			}
		}
	}()
	return f
}

// port says whether a computer keeps the USB port going. When nothing tells, it does
func port(root string) bool {
	is := func(pattern, bad string) bool {
		all, _ := filepath.Glob(filepath.Join(root, "sys/class/udc/*", pattern))
		for _, name := range all {
			if b, err := os.ReadFile(name); err == nil && strings.TrimSpace(string(b)) == bad {
				return true
			}
		}
		return false
	}
	return !is("state", "not attached") && !is("device/gadget.*/suspended", "1")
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
		var is *cable.Way
		if s.computer != nil {
			is = &cable.Way{Number: s.computer.Way, Without: s.computer.Without}
		}
		s.follower.is.Store(is)
		s.follower.out.Store(!s.plug.Power && !s.plug.Heard)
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

// farOnceMore: a person begins anew with the same computer, so it needs the same key. Not if it took
// none: then somebody has to press it on its own keyboard, and the page says so
func (s *Screen) farOnceMore() {
	s.farAnew()
	if k := s.keys; k.maker != "" && k.key != "" && !k.deaf && k.own == "" && !s.plug.Alone {
		s.pressKey(k.maker, k.key)
	}
}

// farOut: while it loads, it cannot do without the cable. Afterwards it has everything
func (s *Screen) farOut() bool {
	return (s.howFar.stage == farMenu || s.howFar.stage == farLoads) && s.keys.gone >= 2
}

// farSays is one line for the top of the page and for the start page
func (s *Screen) farSays() string {
	h := s.howFar
	switch {
	case s.farOut():
		return "nobody on the cable"
	case h.stage == farLoads && s.now.Sub(h.at) >= farQuiet:
		return fmt.Sprintf("it stopped at %d %%", h.percent)
	}
	switch h.stage {
	case farLooked, farHalf:
		return "it looked at me"
	case farMenu:
		return "it starts from me"
	case farLoads:
		return fmt.Sprintf("it loads: %d %%", h.percent)
	case farLoaded:
		return "all is loaded"
	case farRuns:
		return "BytesOS runs"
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

// howFarPage is there while the computer starts from this phone, in place of what to do for that.
// asks: it speaks of "Once more", so that button has to be there
func (s *Screen) howFarPage(c *canvas, y *int, say func(rgb, string)) (asks bool) {
	write := func(k rgb, t string) {
		asks = asks || strings.Contains(t, `"Once more"`)
		say(k, t)
	}
	h, quiet := s.howFar, s.now.Sub(s.howFar.at)
	switch h.stage {
	case farRuns:
		quiet = s.now.Sub(h.heard)
	case farLoaded: // that it reads a little now and then is no sign of life
		quiet = s.now.Sub(h.loaded)
	}
	wide := c.w - 2*margin
	c.fill(rect{margin, *y - 40, wide, 12}, faint)
	c.fill(rect{margin, *y - 40, wide * h.percent / 100, 12}, accent)
	c.text("big", margin-4, *y+130, white, fmt.Sprintf("%d %%", h.percent))
	*y += 250
	again := "Switch it off, wait five seconds, tap \"Once more\", and switch it on again."
	switch {
	case s.farOut():
		write(paint["down"], "The cable is out, or the computer is off.")
		write(white, "Switch it off, plug me in again, and tap \"Once more\" before you switch it on. If this happens again, another cable may help.")
	case h.stage == farRuns && h.well:
		write(white, "BytesOS runs there and has looked at the computer. Now it comes to me over the cable.")
		if quiet >= time.Minute {
			write(grey, "That takes long. Its own screen shows the same as I would.")
		}
	case h.stage == farRuns && h.part != "" && s.now.Sub(h.partAt) >= wayPart:
		write(white, "BytesOS runs there, but one part of the computer does not answer: "+h.part+".")
		switch {
		case slices.Contains(h.next.Without, h.part):
			write(white, again+" I leave that part out then.")
		case s.now.Sub(h.partAt) < wayStill:
			write(grey, "After a minute it goes on without it.")
		default:
			s.farNext(write, again)
		}
	case h.stage == farRuns && quiet >= wayStill:
		write(white, "BytesOS has begun there and then stood still.")
		s.farNext(write, again)
	case h.stage == farRuns:
		write(white, "BytesOS runs there and wakes the parts of the computer, one after the other.")
		if h.part != "" {
			write(grey, "Now: "+h.part)
		}
	case h.stage == farLoaded && quiet < farSilent:
		write(white, "It has all of BytesOS and is starting it. An old computer takes a minute or two for that.")
	case h.stage == farLoaded:
		write(white, "It has all of BytesOS, but it says nothing. What does its own screen say?")
		if h.next.Number < h.now.Number {
			write(grey, "If BytesOS is on its screen, all is well there.")
		} else {
			write(grey, "If BytesOS is on its screen, all is well there. If the screen is dark, stands still or shows its old system:")
		}
		s.farNext(write, again)
	case h.stage == farMenu && quiet < farQuiet:
		write(white, "My start program runs. Next it loads BytesOS.")
	case h.stage == farMenu:
		write(white, "My start program runs there, but it loads nothing. Its screen should say why. Very old computers have a 32-bit processor, and BytesOS needs one with 64.")
	case quiet < farQuiet:
		write(white, "It loads BytesOS from me. Leave the cable in.")
		if d := h.left(s.now); d >= 90*time.Second { // less than two is soon enough
			write(grey, fmt.Sprintf("About %d minutes to go. A port at the back is often faster.", int(d.Round(time.Minute).Minutes())))
		}
	default:
		write(paint["down"], fmt.Sprintf("It stopped after %d %%.", h.percent))
		write(white, "Switch it off, wait five seconds, and try another of its USB ports or another cable. Tap \"Once more\" before you switch it on.")
	}
	return asks
}

// farNext says what a new start does differently
func (s *Screen) farNext(write func(rgb, string), again string) {
	h := s.howFar
	switch {
	case h.next.Number < h.now.Number:
		write(white, "I have tried all my ways. This computer and BytesOS do not get along yet. Nothing on it was changed.")
	case !h.next.Is(h.now) && h.next.Number == cable.Ways:
		write(white, again+" I start it with as little as possible then. That is the last way I know.")
	case !h.next.Is(h.now):
		write(white, again+" I start it more carefully then.")
	default:
		write(white, again)
	}
}

// farStopped: nothing goes on there, so somebody will want to try once more
func (s *Screen) farStopped() bool {
	return s.farOut() || s.now.Sub(s.howFar.at) >= farQuiet
}

// farHint is for a computer that has looked at the drive and started something else
func (s *Screen) farHint() string {
	if h := s.howFar; (h.stage == farLooked || h.stage == farHalf) && s.now.Sub(h.at) >= farQuiet && s.now.Sub(h.at) < 10*time.Minute {
		return "It looked at my drive but did not start from it. Perhaps it waits in its start menu, but most likely its old system has started. Then switch it off and try once more."
	}
	return ""
}
