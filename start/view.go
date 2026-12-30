// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"bytesos/view"
)

// The screen of another computer on this one: to look at it, to work there with a finger, or to
// give a computer one more display. See ../view for the language they speak.

// Far is such a computer
type Far struct {
	Name     string `json:"name"`
	Address  string `json:"address"`
	User     string `json:"user"`
	Password string `json:"password"`
	Size     string `json:"size,omitempty"` // like 1280x720, for a screen that is only made for this one
	own      bool   // it was typed on this device, see far.go

	dial func(context.Context) (net.Conn, error) // the one on the cable, see cable.go
	who  string                                  // and which one that is
}

func (f *Far) size() (w, h int) {
	fmt.Sscanf(f.Size, "%dx%d", &w, &h)
	return
}

func farReady(all []Far) error {
	for i, f := range all {
		if f.Name == "" || f.Address == "" {
			return errors.New("each of the screens needs a name and an address")
		}
		if w, h := f.size(); f.Size != "" && (w < 200 || h < 200 || w > 8192 || h > 8192) {
			return fmt.Errorf("the size of the screen %q has to be like 1280x720", f.Name)
		}
		if slices.ContainsFunc(all[:i], func(o Far) bool { return strings.EqualFold(o.Name, f.Name) }) {
			return fmt.Errorf("two of the screens are called %q", f.Name)
		}
	}
	return nil
}

func (c *Config) far(name string) *Far {
	if i := slices.IndexFunc(c.Screens, func(f Far) bool { return f.Name == name }); i >= 0 {
		return &c.Screens[i]
	}
	return nil
}

// glimpse is what comes from there: the first one, a change, or the end
type glimpse struct {
	v      *view.View
	orders chan order // of a new connection
	where  []image.Rectangle
	err    error
}

// seals are those of the computers that encrypt, by address, as they were the last time
const seals = kept + "/seals.json"

// readSeals fails when there is a list that cannot be read. Then nobody knows who has to answer.
func (s *Screen) readSeals() (map[string]string, error) {
	all := map[string]string{}
	b, err := os.ReadFile(filepath.Join(s.root, seals))
	if errors.Is(err, fs.ErrNotExist) {
		return all, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	if err == nil && all == nil {
		err = errors.New("it is no list")
	}
	return all, err
}

// sealed notes one, or forgets it
func (s *Screen) sealed(address, seal string) {
	all, err := s.readSeals()
	if err != nil || all[address] == seal {
		return
	}
	if all[address] = seal; seal == "" {
		delete(all, address)
	}
	name := filepath.Join(s.root, seals)
	if _, err := os.Stat(filepath.Dir(name)); err != nil {
		return
	}
	b, err := json.Marshal(all)
	if err == nil {
		err = writeSafely(name, append(b, '\n'))
	}
	if err != nil {
		log.Print("the certificate of a screen: ", err)
	}
}

// order is what goes there
type order struct {
	point   bool
	x, y    int
	buttons byte
	sym     uint32
	down    bool
}

type window struct {
	far    *Far
	other  *view.Other // somebody else may answer there
	end    context.CancelFunc
	comes  chan glimpse
	next   chan time.Duration // it was drawn, and this is how long the one after it can wait
	wake   chan bool          // but not any longer
	slept  bool               // the screen was resting when it was drawn the last time
	orders chan order         // for this connection only
	torn   bool               // the list of the certificates cannot be read

	v     *view.View // nil while there is no connection
	say   string     // why
	over  bool       // and it does not try again by itself
	asked bool       // for another size
	first bool       // no picture has come yet over this connection
	whole bool       // the canvas shows the picture and nothing else was drawn since
	laid  laid
	w, h  int

	zoom   float64
	mx, my float64 // what is in the middle
	lx, ly float64 // where somebody has touched it last

	bar   time.Time // until then the buttons are there
	stays bool      // or until somebody touches the picture
	drawn bool      // they are on the screen
	keys  bool
	signs bool
	big   bool
	armed []uint32 // Ctrl and the like, for the next key

	life  time.Time // when something there has moved that is no clock
	known []image.Rectangle
	since time.Time // small new places while it rests: from when, and how often
	times int

	hand hand
	mine bool // the finger that is down is on the picture
}

// seen says whether there is something to work with
func (g *window) seen() bool { return g != nil && g.v != nil }

func (g *window) news() <-chan glimpse {
	if g == nil {
		return nil
	}
	return g.comes
}

func newWindow(f *Far, seal string) *window {
	ctx, end := context.WithCancel(context.Background())
	g := &window{far: f, end: end, comes: make(chan glimpse), next: make(chan time.Duration, 1), wake: make(chan bool, 1),
		zoom: 1, mx: .5, my: .5, lx: .5, ly: .5}
	go g.look(ctx, seal)
	return g
}

const tooOften = 20 * time.Millisecond

func (g *window) look(ctx context.Context, seal string) {
	tell := func(e glimpse) bool {
		select {
		case g.comes <- e:
			return true
		case <-ctx.Done():
			return false
		}
	}
	wait := func(d time.Duration) {
		if d <= 0 {
			return
		}
		select {
		case <-time.After(d):
		case <-g.wake:
		case <-ctx.Done():
		}
	}
	for pause := 2 * time.Second; ctx.Err() == nil; pause = min(2*pause, time.Minute) {
		from := time.Now()
		v, err := view.Open(ctx, view.To{Address: g.far.Address, User: g.far.User, Password: g.far.Password, Seal: seal, Dial: g.far.dial})
		if err == nil {
			seal = v.Seal // from now on it has to stay the same
			err = g.follow(ctx, v, tell, wait)
			v.Close()
		}
		if !tell(glimpse{err: err}) {
			return
		}
		if final(err) { // asking again and again would look like an attack
			return
		}
		if time.Since(from) > time.Minute {
			pause = 2 * time.Second
		}
		wait(pause)
	}
}

// final says whether asking again would change nothing
func final(err error) bool {
	return errors.As(err, new(view.No)) || errors.As(err, new(*view.Other))
}

func (g *window) follow(ctx context.Context, v *view.View, tell func(glimpse) bool, wait func(time.Duration)) error {
	ctx, end := context.WithCancel(ctx)
	defer end()
	context.AfterFunc(ctx, v.Close)
	select { // nothing may be left from the connection before
	case <-g.next:
	default:
	}
	orders := make(chan order, 256)
	if !tell(glimpse{v: v, orders: orders}) {
		return ctx.Err()
	}
	select {
	case <-g.next:
	case <-ctx.Done():
		return ctx.Err()
	}
	go func() {
		for {
			select {
			case o := <-orders:
				if o.point {
					v.Point(o.x, o.y, o.buttons)
				} else {
					v.Key(o.sym, o.down)
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	for {
		if err := v.Want(); err != nil {
			return err
		}
		where, err := v.Next()
		if err != nil {
			return err
		}
		if len(where) == 0 {
			wait(tooOften)
			continue
		}
		if !tell(glimpse{v: v, where: where}) {
			return ctx.Err()
		}
		select {
		case d := <-g.next:
			v.Ahead(d == 0 && g.far.dial == nil) // over the cable it has to know what is drawn, see view.Here
			wait(d)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// do sends something there, and never waits
func (g *window) do(o order) {
	if g.v == nil {
		return
	}
	select {
	case g.orders <- o:
	default: // it takes nothing any more
		g.v.Close()
	}
}

func (g *window) point(x, y int, buttons byte) {
	g.do(order{point: true, x: x, y: y, buttons: buttons})
}

// take notes what has come. It says whether something moves there: a clock does not count, nor
// does the mark that blinks where somebody could write.
func (g *window) take(e glimpse, now time.Time, resting bool) (alive bool) {
	if e.err != nil {
		g.v, g.orders, g.whole, g.say, g.over, g.hand = nil, nil, false, e.err.Error(), final(e.err), hand{}
		errors.As(e.err, &g.other)
		return false
	}
	if g.v != e.v {
		g.v, g.say, g.whole, g.asked, g.armed = e.v, "", false, false, nil
		g.stays, g.life, g.orders, g.first = true, now, e.orders, true
		return false
	}
	w, h := g.v.Size()
	if w != g.w || h != g.h {
		g.w, g.h, g.whole, g.known = w, h, false, nil
	}
	if fw, fh := g.far.size(); fw > 0 && !g.asked {
		g.asked = true
		if _, err := g.v.Fit(fw, fh); err != nil {
			g.v.Close()
		}
	}
	if g.first { // it was there before, so nothing has moved
		g.first = false
		return false
	}
	small := false
	for _, r := range e.where {
		if r.Dx()*r.Dy()*100 >= w*h {
			alive = true
		} else if !slices.ContainsFunc(g.known, func(k image.Rectangle) bool { return r.In(k) }) {
			small = true
			if g.known = append(g.known, r); len(g.known) > 8 {
				g.known = g.known[1:]
			}
		}
	}
	if small && resting { // it may be the first look at a clock. Somebody who writes there does that again
		if now.Sub(g.since) > time.Minute {
			g.since, g.times = now, 0
		}
		g.times++
		small = g.times >= 3
	}
	if alive = alive || small; alive {
		g.life, g.since = now, time.Time{}
	}
	return alive
}

// paint draws only what has changed there
func (g *window) paint(c *canvas, where []image.Rectangle) {
	g.v.Read(func(pix []uint32, w, h int) {
		if w != g.laid.w || h != g.laid.h {
			return
		}
		for _, r := range where {
			c.image(pix, g.laid, g.laid.covers(r))
		}
	})
}

// shown lets the next picture come
func (g *window) shown(resting bool) {
	d := time.Duration(0)
	if resting { // only to see whether somebody has come back there
		d = 5 * time.Second
	}
	select {
	case g.next <- d:
	default:
	}
}

func (g *window) hurry() {
	select {
	case g.wake <- true:
	default:
	}
}

// keptView is the screen that stays here, as if this were its display
func (s *Screen) keptView() bool { return s.keep.page == "view" && s.conf.far(s.keep.check) != nil }

// atKept says whether the screen that stays on is in front, and not another one
func (s *Screen) atKept() bool {
	v := s.at()
	return s.keptView() && v.page == "view" && v.check == s.keep.check
}

// tendWindow begins and ends the connection. There is one only while its picture is on the
// screen, or while this is a display that rests.
func (s *Screen) tendWindow() {
	if !s.resting { // whatever has woken it
		s.dark = false
	}
	name := ""
	if v := s.at(); v.page == "view" && (!s.resting || s.keptView() && !s.dark) {
		name = v.check
	}
	f := s.farOf(name)
	if g := s.window; g != nil && (g.far.Name != name || g.far.dial != nil && (f == nil || f.who != g.far.who)) {
		g.end()
		s.window = nil
	}
	if f != nil && s.window == nil && f.dial != nil { // it is new each time, so there is no certificate to remember
		s.window = newWindow(f, "")
	} else if f != nil && s.window == nil {
		if known, err := s.readSeals(); err != nil {
			log.Print("the certificates of the screens: ", err)
			s.window = &window{far: f, end: func() {}, over: true, torn: true, say: "my list of the certificates is damaged"}
		} else {
			s.window = newWindow(f, known[f.Address])
		}
	}
	if g := s.window; g != nil {
		if g.slept && !s.resting { // somebody is here and wants to see how it is now
			g.hurry()
		}
		g.slept = s.resting
	}
}

// glimpsed is what happens when something came from there. It says whether all has to be drawn.
func (s *Screen) glimpsed(e glimpse, now, touched time.Time) (all, alive bool) {
	g := s.window
	first := e.err != nil || e.v != g.v
	alive = g.take(e, now, s.resting) && (s.atKept() || now.Sub(touched) < filmFor)
	if first && e.v != nil && e.v.Seal != "" && g.far.dial == nil {
		s.sealed(g.far.Address, e.v.Seal)
	}
	if first && g.stays && s.atKept() { // nobody may be here to touch it
		g.stays, g.bar = false, now.Add(barFor)
	}
	if alive && s.resting && !s.dark {
		s.resting = false
		return true, true
	}
	return first || !g.whole || g.drawn && !g.hasBar(now), alive && !s.resting
}

func (s *Screen) viewsRow(c *canvas, r rect) {
	mid, all := r.y+r.h/2, s.conf.Screens
	say := ""
	if len(all) > 1 {
		say = fmt.Sprint(len(all))
	}
	var names []string
	for _, f := range all {
		names = append(names, f.Name)
	}
	c.right("body", r.x+r.w-40, mid-20, grey, say)
	c.text("title", r.x+40, mid-16, white, "Screens")
	if len(names) == 0 {
		names = []string{"Of another computer, here"}
	}
	c.text("small", r.x+40, mid+76, grey, c.cut("small", strings.Join(names, "  ·  "), r.w-80))
}

func (s *Screen) viewList(c *canvas, v *visit) {
	y := s.head(c, "Screens", "", grey) + 24
	s.touchable(c, rect{c.w - margin - 700, 0, 700 + margin, 230}, func(s *Screen) { s.addFar(Far{}) })
	s.places[len(s.places)-1].say = "Another one"
	c.right("body", c.w-margin, 166, accent, "Another one")
	mine, known := s.conf.Screens, map[string]string{}
	if len(mine) == 0 {
		for _, l := range c.lines("body", "See the screen of another computer here, and work there with a finger. Or let this device be one more display for it.", c.w-2*margin-40, 5) {
			y += 80
			c.text("body", margin+20, y, grey, l)
		}
		s.choice(c, rect{margin, y + 70, 760, 180}, "Add a computer", false, func(s *Screen) { s.addFar(Far{}) })
		y += 70 + 180 + 40
	} else {
		known, _ = s.readSeals()
	}
	if s.farFile.lost {
		for _, l := range c.lines("body", "I could not write this list down. The last change is gone after the next start.", c.w-2*margin-40, 3) {
			y += 80
			c.text("body", margin+20, y, paint["slow"], l)
		}
		y += 30
	}
	near := s.unknown()
	all := len(mine) + len(near)
	most := (c.h - margin/2 - y) / 150
	if all > most {
		most--
	}
	if v.shift >= all {
		v.shift = 0
	}
	to := min(all, v.shift+most)
	for i := v.shift; i < to; i++ {
		r := rect{margin, y + (i-v.shift)*150, c.w - 2*margin, 150}
		if i >= len(mine) { // it has said by itself that it is here
			n := near[i-len(mine)]
			s.touchable(c, r, func(s *Screen) { s.addFar(Far{Name: n.Name, Address: n.Address}) })
			s.places[len(s.places)-1].say = "Add " + n.Name
			c.right("body", r.x+r.w-20, r.y+95, accent, "Add")
			w := c.width("body", "Add") + 50
			c.right("small", r.x+r.w-20-w, r.y+93, grey, n.Address)
			c.text("body", r.x+20, r.y+95, grey, c.cut("body", n.Name, r.w-60-w-c.width("small", n.Address)))
			continue
		}
		f := &mine[i]
		if f.own {
			r.w -= 340
			s.touchable(c, rect{r.x + r.w, r.y, 340, r.h}, func(s *Screen) { s.changeFar(f.Name) })
			s.places[len(s.places)-1].say = "Change " + f.Name
			c.right("body", r.x+r.w+320, r.y+95, accent, "Change")
		}
		s.touchable(c, r, func(s *Screen) { s.open(visit{page: "view", check: f.Name}) })
		say := ""
		if known[f.Address] != "" {
			say = "encrypted"
		}
		if s.keep.page == "view" && s.keep.check == f.Name {
			say = strings.TrimPrefix(say+", stays on", ", ")
		}
		c.right("small", r.x+r.w-20, r.y+93, grey, say)
		c.text("body", r.x+20, r.y+95, white, c.cut("body", f.Name, r.w-60-c.width("small", say)))
	}
	if left := all - (to - v.shift); left > 0 {
		r := rect{margin, y + most*150, c.w - 2*margin, 150}
		s.touchable(c, r, func(s *Screen) { v.shift += most })
		c.right("body", r.x+r.w-20, r.y+95, accent, fmt.Sprintf("%d more ›", left))
	}
}

const barHigh = 130

func (g *window) hasBar(now time.Time) bool { return g.stays || now.Before(g.bar) }

func (s *Screen) viewPage(c *canvas, v *visit) {
	g := s.window
	kept := s.keep.page == "view" && s.keep.check == v.check
	if !g.seen() {
		y := s.head(c, v.check, "", grey) + 130
		say, k := "Looking for its screen…", grey
		switch {
		case g == nil:
			if say = "This screen is not in my list any more."; v.check == theCable {
				say = "The computer has gone from the cable. Its screen comes back with it."
			}
		case g.say != "":
			say, k = upper(g.say)+".", paint["slow"]
		}
		for _, l := range c.lines("title", say, c.w-2*margin, 3) {
			c.text("title", margin, y, k, l)
			y += 110
		}
		if g != nil && g.say != "" {
			if !g.over {
				c.text("body", margin, y, grey, "I go on trying.")
				y += 60
			}
			again := func(s *Screen) { g.end(); s.window = nil }
			if g.torn {
				for _, l := range c.lines("body", "So I cannot tell whether the same computers answer as before. A new list begins empty, for all of them, and I take whoever answers next.", c.w-2*margin, 4) {
					c.text("body", margin, y, grey, l)
					y += 70
				}
				s.choice(c, rect{margin, y + 20, 660, 180}, "Begin a new list", false, func(s *Screen) {
					os.Remove(filepath.Join(s.root, seals))
					again(s)
				})
				return
			}
			if g.other == nil {
				s.choice(c, rect{margin, y + 20, 660, 180}, "Try now", false, again)
				return
			}
			for _, l := range c.lines("body", "It may have been set up again. Or somebody else answers in its place and waits for your password.", c.w-2*margin, 4) {
				c.text("body", margin, y, grey, l)
				y += 70
			}
			s.choice(c, rect{margin, y + 20, 660, 180}, "I changed it", false, func(s *Screen) {
				s.sealed(g.far.Address, g.other.Seal)
				again(s)
			})
		}
		return
	}
	c.dim, c.dx, c.dy = 1, 0, 0
	if kept { // nothing burns in, and nobody sees that it moves
		m := s.now.Hour()*60 + s.now.Minute()
		c.dx, c.dy = m%5-2, m/5%5-2
	}
	dx, dy := c.dx, c.dy
	top, below := 0, 0
	if g.drawn = g.hasBar(s.now) && !s.locked; g.drawn {
		top = barHigh
	}
	keys := g.keys && !s.locked
	if keys {
		below = 6 * keyHigh(c)
	}
	mx, my := g.mx, g.my
	if keys && g.zoom == 1 { // what somebody writes on must not lie under the keys
		mx, my = .5, g.ly
	}
	g.v.Read(func(pix []uint32, w, h int) {
		g.w, g.h = w, h
		g.laid = lay(c, rect{dx, top + dy, c.w, c.h - top - below}, w, h, g.zoom, mx, my)
		c.image(pix, g.laid, g.laid.area)
	})
	c.dx, c.dy = 0, 0
	if top > 0 {
		s.viewBar(c, v, kept)
	}
	if keys {
		s.viewKeys(c, rect{0, c.h - below, c.w, below})
	}
	if g.hand.mode == held {
		c.ring(g.hand.x0, g.hand.y0, 150, 8, accent)
	}
	g.whole = g.hand.mode != held
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (s *Screen) viewBar(c *canvas, v *visit, kept bool) {
	g := s.window
	c.fill(rect{0, 0, c.w, barHigh}, rgb{0, 0, 0})
	type button struct {
		say string
		on  bool
		do  func(*Screen)
	}
	stay := func(s *Screen) { g.bar, g.stays = s.now.Add(barFor), false }
	larger := button{"Larger", false, func(s *Screen) { stay(s); g.zoom, g.mx, g.my = 2, g.lx, g.ly }}
	if g.zoom > 1 {
		larger = button{"All of it", false, func(s *Screen) { stay(s); g.zoom, g.mx, g.my = 1, .5, .5 }}
	}
	keep := button{"Keep it on", false, func(s *Screen) { stay(s); s.leaveOn(visit{page: "view", check: v.check}) }}
	if kept {
		keep = button{"It stays on", true, func(s *Screen) { stay(s); s.leaveOn(visit{}) }}
	}
	x := c.w - 20
	all := []button{keep, larger, {"Keys", g.keys, func(s *Screen) { stay(s); g.keys = !g.keys }}}
	if g.far.dial != nil { // it stays on the cable only for a while
		all = all[1:]
	}
	for _, b := range all {
		w := c.width("body", b.say) + 80
		x -= w
		r := rect{x, 0, w, barHigh}
		s.touchable(c, r, b.do)
		s.places[len(s.places)-1].say = b.say
		k := white
		if b.on {
			k = accent
		}
		c.text("body", x+40, 84, k, b.say)
	}
	s.touchable(c, rect{0, 0, x - 20, barHigh}, func(s *Screen) { s.back() })
	s.places[len(s.places)-1].say = "Back"
	end := c.text("title", 40, 92, accent, "‹")
	end = c.text("body", end+30, 84, white, c.cut("body", v.check, x-end-60))
	if hint := "Two fingers bring this back"; c.width("small", hint) < x-end-120 {
		c.right("small", x-40, 80, grey, hint)
	}
}

// What a finger does there. A tap is a click. Moving it scrolls, or moves the picture when it
// is larger than the screen. Whoever holds it for a moment and lets go has clicked with the
// other button, and whoever moves it then pulls something along.
type hand struct {
	mode   int
	x0, y0 int // where it came down
	x, y   int
	since  time.Time
	wheel  int
	tapped time.Time // the last tap, for two of them
	tx, ty int
	px, py int // where that was over there
}

const (
	nothing = iota
	waits
	scrolls
	astray // it came down where no picture is
	held
	pulls
)

const (
	holdFor   = 550 * time.Millisecond
	tapsTwice = 450 * time.Millisecond
	oneTurn   = 90 // points for one step of the wheel
)

// hold is when a finger has been still for long enough
func (g *window) hold() <-chan time.Time {
	if !g.seen() || g.hand.mode != waits {
		return nil
	}
	return alarm(g.hand.since.Add(holdFor))
}

func (g *window) isHeld() {
	if h := &g.hand; h.mode == waits {
		h.mode = held
		x, y := g.laid.point(h.x0, h.y0)
		g.point(x, y, 0)
	}
}

// finger is for the picture. Whatever is on a button does not come here. It says whether all
// has to be drawn.
func (g *window) finger(t finger, x, y int, now time.Time) (all bool) {
	h := &g.hand
	click := func(px, py int, b byte) {
		g.point(px, py, 0)
		g.point(px, py, b)
		g.point(px, py, 0)
	}
	again := func() bool { // the second half of a double click
		return now.Sub(h.tapped) < tapsTwice && abs(x-h.tx)+abs(y-h.ty) < 2*stillWithin
	}
	drop := func() {
		if h.mode == pulls {
			px, py := g.laid.point(h.x, h.y)
			g.point(px, py, 0)
		}
		all = all || h.mode == held
		h.mode = nothing
	}
	switch t.kind {
	case "down":
		drop()
		if t.two {
			return !t.more && g.turnBar(now)
		}
		if h.x0, h.y0, h.x, h.y, h.since, h.wheel = x, y, x, y, now, 0; g.laid.area.has(x, y) || again() {
			h.mode = waits
		} else {
			h.mode = astray
		}
	case "lost":
		drop()
	case "move":
		if h.mode == nothing || h.mode == astray {
			return
		}
		far := abs(x-h.x0)+abs(y-h.y0) > stillWithin
		dx, dy := x-h.x, y-h.y
		if h.mode == waits && far {
			h.mode = scrolls
		}
		if h.mode == held && far {
			h.mode, all = pulls, true
			px, py := g.laid.point(h.x0, h.y0)
			g.point(px, py, view.Left)
		}
		if h.mode == waits || h.mode == held {
			return
		}
		h.x, h.y = x, y
		if h.mode == pulls {
			px, py := g.laid.point(x, y)
			g.point(px, py, view.Left)
			return
		}
		return g.shift(dx, dy)
	case "up":
		switch {
		case t.two:
			drop()
		case h.mode == waits:
			px, py := g.laid.point(x, y)
			if again() { // the same place there, or it would be none. The picture can have moved since
				x, y, px, py = h.tx, h.ty, h.px, h.py
			}
			click(px, py, view.Left)
			h.tapped, h.tx, h.ty, h.px, h.py = now, x, y, px, py
			g.lx, g.ly = (float64(px)+.5)/float64(g.laid.w), (float64(py)+.5)/float64(g.laid.h)
			if g.stays { // somebody has begun to work there
				g.stays, g.bar, all = false, time.Time{}, true
			}
		case h.mode == held:
			px, py := g.laid.point(h.x0, h.y0)
			click(px, py, view.Right)
		case h.mode == astray && abs(x-h.x0)+abs(y-h.y0) <= stillWithin:
			g.turnBar(now)
			all = true
		}
		drop()
	}
	return
}

// lost takes the finger away, because the picture under it is another one now
func (g *window) lost(now time.Time) {
	if g.seen() {
		g.finger(finger{kind: "lost"}, 0, 0, now)
	}
}

func (g *window) turnBar(now time.Time) bool {
	if g.hasBar(now) {
		g.bar, g.stays = time.Time{}, false
	} else {
		g.bar = now.Add(barFor)
	}
	return true
}

// shift moves the picture. What is left of the way, because there is no more of it, turns the wheel.
func (g *window) shift(dx, dy int) (all bool) {
	l := &g.laid
	ox, oy := max(0, min(l.dw-l.area.w, l.ox-dx)), max(0, min(l.dh-l.area.h, l.oy-dy))
	left := dy - (l.oy - oy)
	if ox != l.ox || oy != l.oy {
		l.ox, l.oy = ox, oy
		g.mx, g.my = l.middle()
		if g.keys && g.zoom == 1 {
			g.ly = g.my
		}
		all = true
	}
	h := &g.hand
	h.wheel += left
	for ; abs(h.wheel) >= oneTurn; h.wheel -= oneTurn * h.wheel / abs(h.wheel) {
		b := byte(view.Up)
		if h.wheel < 0 {
			b = view.Down
		}
		px, py := l.point(h.x0, h.y0)
		g.point(px, py, b)
		g.point(px, py, 0)
	}
	return all
}

// stroke is a key: what stands on it, how wide it is in twentieths, and its number in X11. A
// letter is its own number.
type stroke struct {
	say  string
	wide int
	sym  uint32
}

const (
	symBack, symTab, symEnter, symEsc = 0xff08, 0xff09, 0xff0d, 0xff1b
	symShift, symCtrl, symAlt, symWin = 0xffe1, 0xffe3, 0xffe9, 0xffeb
	symLeft, symUp, symRight, symDown = 0xff51, 0xff52, 0xff53, 0xff54
)

func (g *window) strokes() [][]stroke {
	row := func(signs string) (all []stroke) {
		for _, r := range signs {
			all = append(all, stroke{string(r), 2, uint32(r)})
		}
		return
	}
	all := [][]stroke{{{"Esc", 2, symEsc}, {"Tab", 2, symTab}, {"Ctrl", 2, symCtrl}, {"Alt", 2, symAlt}, {"Win", 2, symWin},
		{"Left", 2, symLeft}, {"Down", 2, symDown}, {"Up", 2, symUp}, {"Right", 2, symRight}, {"Hide", 2, 0}}}
	last := []stroke{{"Signs", 3, 0}, {"-", 2, '-'}, {".", 2, '.'}, {"/", 2, '/'}, {"Space", 7, ' '}, {"Enter", 4, symEnter}}
	if g.signs {
		last[0].say = "Letters"
		return append(all, row("!@#$%^&*()"), row(`-_=+[]{}\|`), row(`;:'",.<>/?`),
			append(row("`~"), stroke{"Home", 2, 0xff50}, stroke{"End", 2, 0xff57}, stroke{"Pg Up", 2, 0xff55}, stroke{"Pg Dn", 2, 0xff56},
				stroke{"F5", 2, 0xffc2}, stroke{"F11", 2, 0xffc8}, stroke{"Delete", 2, 0xffff}, stroke{"Del", 2, symBack}), last)
	}
	up := func(s string) string {
		if g.big {
			return strings.ToUpper(s)
		}
		return s
	}
	shift := "ABC"
	if g.big {
		shift = "abc"
	}
	return append(all, row("1234567890"), row(up("qwertyuiop")), row(up("asdfghjkl")+"'"),
		append(append([]stroke{{shift, 2, 0}}, row(up("zxcvbnm")+",")...), stroke{"Del", 2, symBack}), last)
}

// press is one of them
func (g *window) press(k stroke) {
	switch k.say {
	case "Hide":
		g.keys, g.armed = false, nil
		return
	case "Signs", "Letters":
		g.signs = !g.signs
		return
	case "ABC", "abc":
		g.big = !g.big
		return
	case "Ctrl", "Alt", "Win":
		if i := slices.Index(g.armed, k.sym); i < 0 {
			g.armed = append(g.armed, k.sym) // it waits for the next one
			return
		} else { // twice is that key alone
			g.armed = slices.Delete(g.armed, i, i+1)
		}
	}
	with := slices.Clone(g.armed)
	if k.sym >= 'A' && k.sym <= 'Z' || k.sym < 128 && strings.ContainsRune(`~!@#$%^&*()_+{}|:"<>?`, rune(k.sym)) {
		with = append(with, symShift) // some want to see the key that makes it large
	}
	for _, m := range with {
		g.do(order{sym: m, down: true})
	}
	g.do(order{sym: k.sym, down: true})
	g.do(order{sym: k.sym})
	for _, m := range slices.Backward(with) {
		g.do(order{sym: m})
	}
	g.armed, g.big = nil, false
}

func keyHigh(c *canvas) int { return min(150, c.h*52/100/6) }

func (s *Screen) viewKeys(c *canvas, at rect) {
	g := s.window
	const gap = 12
	c.fill(at, rgb{0, 0, 0})
	high := at.h / 6
	for i, row := range g.strokes() {
		x := 0
		for _, k := range row {
			r := rect{at.x + x*at.w/20, at.y + i*high, 0, high}
			x += k.wide
			r.w = at.x + x*at.w/20 - r.x
			s.touchable(c, r, func(s *Screen) { g.press(k) })
			s.places[len(s.places)-1].say = k.say
			in := keyGrey
			if s.pressed != nil && *s.pressed == r {
				in = accent
			} else if slices.Contains(g.armed, k.sym) && k.sym != 0 {
				in = keyLoud
			}
			c.fill(rect{r.x + gap/2, r.y + gap/2, r.w - gap, r.h - gap}, in)
			style, down := "title", 30
			if len(k.say) > 1 {
				style, down = "small", 14
			}
			c.text(style, r.x+(r.w-c.width(style, k.say))/2, r.y+high/2+down, white, k.say)
		}
	}
}
