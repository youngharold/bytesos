// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"io"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/view"
)

// Only what has changed is drawn, and then it looks as if all of it were new
func TestImage(t *testing.T) {
	rnd := rand.New(rand.NewPCG(4, 4))
	for turn := range 4 {
		for _, size := range []image.Point{{160, 90}, {320, 180}, {427, 240}, {640, 480}, {97, 300}, {700, 400}, {1500, 900}, {1, 1}} {
			for _, zoom := range []float64{1, 2} {
				pix := make([]uint32, size.X*size.Y)
				for i := range pix {
					pix[i] = 0xff000000 | rnd.Uint32()&0xffffff
				}
				a, _ := newCanvas(180, 320, turn)
				b, _ := newCanvas(180, 320, turn)
				l := lay(a, rect{3, 20, a.w, a.h - 60}, size.X, size.Y, zoom, rnd.Float64(), rnd.Float64())
				if l.area.x < 0 || l.ox < 0 || l.oy < 0 || l.ox+l.area.w > l.dw || l.oy+l.area.h > l.dh || l.area.y < 20 || l.area.y+l.area.h > a.h-40 {
					t.Fatalf("%v at %v: %+v", size, zoom, l)
				}
				a.image(pix, l, l.area)
				for range 30 {
					x, y := rnd.IntN(size.X), rnd.IntN(size.Y)
					r := image.Rect(x, y, x+1+rnd.IntN(size.X-x), y+1+rnd.IntN(size.Y-y))
					for j := r.Min.Y; j < r.Max.Y; j++ {
						for i := r.Min.X; i < r.Max.X; i++ {
							pix[j*size.X+i] = 0xff000000 | rnd.Uint32()&0xffffff
						}
					}
					a.image(pix, l, l.covers(r))
				}
				b.image(pix, l, l.area)
				if !slices.Equal(a.pix, b.pix) {
					t.Errorf("turn %d, %v at %v: it does not look the same", turn, size, zoom)
				}
				// a point of the canvas is in the part that covers it
				for range 200 {
					x, y := l.area.x+rnd.IntN(l.area.w), l.area.y+rnd.IntN(l.area.h)
					px, py := l.point(x, y)
					if !l.covers(image.Rect(px, py, px+1, py+1)).has(x, y) {
						t.Fatalf("%v at %v: %d,%d is %d,%d and is not there", size, zoom, x, y, px, py)
					}
				}
			}
		}
	}
	// Twice as large is every point four times, and one more is in between
	c, _ := newCanvas(4, 4, upright)
	c.image([]uint32{0xff000000, 0xffffffff, 0xff808080, 0xff102030}, lay(c, rect{0, 0, 4, 4}, 2, 2, 1, .5, .5), rect{0, 0, 4, 4})
	if want := []uint32{0xff000000, 0xff000000, 0xffffffff, 0xffffffff}; !slices.Equal(c.pix[:4], want) || !slices.Equal(c.pix[4:8], want) || c.pix[8] != 0xff808080 || c.pix[15] != 0xff102030 {
		t.Errorf("%08x", c.pix)
	}
	c, _ = newCanvas(3, 3, upright)
	c.image([]uint32{0xff000000, 0xff808080, 0xff000000, 0xff808080}, lay(c, rect{0, 0, 3, 3}, 2, 2, 1, .5, .5), rect{0, 0, 3, 3})
	if a, m, z := c.pix[0]&255, c.pix[1]&255, c.pix[2]&255; a != 0 || m < 0x3c || m > 0x44 || z < 0x7c || z > 0x80 {
		t.Errorf("%08x", c.pix)
	}
}

// What is sent without a look at it before must not confuse whoever compares afterwards
func TestStraight(t *testing.T) {
	rnd := rand.New(rand.NewPCG(7, 7))
	c, _ := newCanvas(200, 330, topLeft)
	old, screen := make([]uint32, 200*330), make([]uint32, 200*330)
	for round := range 300 {
		if rnd.IntN(4) == 0 {
			c.clear()
		}
		for range rnd.IntN(4) {
			r := rect{rnd.IntN(330), rnd.IntN(200), 1 + rnd.IntN(90), 1 + rnd.IntN(90)}
			c.fill(r, rgb{uint8(rnd.IntN(3) * 100), 90, uint8(rnd.IntN(255))})
		}
		send := c.changes
		if rnd.IntN(2) == 0 {
			send = func([]uint32) [][2]int { return c.straight() }
		}
		for _, l := range send(old) {
			copy(screen[l[0]*200:l[1]*200], c.pix[l[0]*200:l[1]*200])
		}
		if !slices.Equal(screen, c.pix) {
			t.Fatal("it shows something else, round", round)
		}
	}
}

// desk is a computer whose screen can be seen
type desk struct {
	l     net.Listener
	mu    sync.Mutex
	heard []string
	conns int
	conn  net.Conn
	w, h  int
	pix   []uint32
	word  bool // it wants a password
	draw  chan image.Rectangle
}

func newDesk(t *testing.T, w, h int) *desk {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	d := &desk{l: l, w: w, h: h, pix: make([]uint32, w*h), draw: make(chan image.Rectangle, 10)}
	for i := range d.pix { // a desktop with a window and a bar
		x, y := i%w, i/w
		k := uint32(0x20304c + y*40/h*0x010101)
		switch {
		case y > h-h/18:
			k = 0x101418
			if x%(h/18) > 6 && x < h/2 && y > h-h/18+6 && y < h-6 {
				k = 0x3d6fd8
			}
		case x > w/6 && x < w*5/6 && y > h/6 && y < h*5/6:
			k = 0xf4f4f6
			if y < h/6+h/24 {
				k = 0xd0d4dc
			} else if y/8%3 == 0 && x > w/6+20 && x < w*4/6+y*7%90 && x/5%7 > 0 {
				k = 0x404448
			}
		}
		d.pix[i] = k
	}
	t.Cleanup(func() { l.Close(); d.hang() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			d.mu.Lock()
			d.conns++
			d.conn = c
			d.mu.Unlock()
			go d.serve(c)
		}
	}()
	return d
}

// asks for a password from now on, or not. It returns how many have come
func (d *desk) asks(word bool) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.word = word
	return d.conns
}

func (d *desk) hang() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.conn != nil {
		d.conn.Close()
	}
}

func (d *desk) serve(c net.Conn) {
	defer c.Close()
	take := func(n int) []byte {
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return nil
		}
		return b
	}
	u16 := binary.BigEndian.AppendUint16
	io.WriteString(c, "RFB 003.008\n")
	take(12)
	d.mu.Lock()
	word := d.word
	d.mu.Unlock()
	if word {
		c.Write([]byte{1, 2})
		take(1)
		c.Write(make([]byte, 16))
		take(16)
		c.Write([]byte{0, 0, 0, 1, 0, 0, 0, 0})
		return
	}
	c.Write([]byte{1, 1})
	take(1)
	c.Write(make([]byte, 4))
	take(1)
	c.Write(append(u16(u16(nil, uint16(d.w)), uint16(d.h)), append(make([]byte, 16), 0, 0, 0, 1, 'd')...))
	take(20 + 28)
	send := func(r image.Rectangle) {
		b := u16(u16(u16(u16([]byte{0, 0, 0, 1}, uint16(r.Min.X)), uint16(r.Min.Y)), uint16(r.Dx())), uint16(r.Dy()))
		b = append(b, 0, 0, 0, 0)
		d.mu.Lock()
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				b = binary.LittleEndian.AppendUint32(b, d.pix[y*d.w+x])
			}
		}
		d.mu.Unlock()
		c.Write(b)
	}
	note := func(s string) { d.mu.Lock(); d.heard = append(d.heard, s); d.mu.Unlock() }
	for {
		b := take(1)
		if b == nil {
			return
		}
		kind := b[0]
		if b = take(map[byte]int{3: 9, 4: 7, 5: 5}[kind]); b == nil { // it has hung up in the middle of that
			return
		}
		switch kind {
		case 3:
			if b[0] == 0 {
				send(image.Rect(0, 0, d.w, d.h))
				continue
			}
			go func() { send(<-d.draw) }()
		case 4:
			note(fmt.Sprintf("%s%x", map[byte]string{0: "-", 1: "+"}[b[0]], binary.BigEndian.Uint32(b[3:])))
		case 5:
			note(fmt.Sprintf("%d,%d:%d", binary.BigEndian.Uint16(b[1:]), binary.BigEndian.Uint16(b[3:]), b[0]))
		}
	}
}

func (d *desk) all() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return strings.Join(d.heard, " ")
}

// says waits until it has heard this, and nothing else
func (d *desk) says(t *testing.T, what, want string) {
	t.Helper()
	got := ""
	for range 200 {
		d.mu.Lock()
		got = strings.Join(d.heard, " ")
		d.mu.Unlock()
		if len(got) >= len(want) {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	d.mu.Lock()
	d.heard = nil
	d.mu.Unlock()
	if got != want {
		t.Errorf("%s: it hears %q, want %q", what, got, want)
	}
}

// looking is a screen on which the desk can be seen
func looking(t *testing.T, d *desk, c *canvas) *Screen {
	t.Helper()
	s := withOffers(t)
	s.root = t.TempDir()
	s.conf.Screens = []Far{{Name: "Desk", Address: d.l.Addr().String()}, {Name: "Attic", Address: "127.0.0.1:1"}}
	s.way = []visit{{page: "home"}, {page: "view", check: "Desk"}}
	t.Cleanup(func() {
		if s.window != nil {
			s.window.end()
		}
	})
	for range 2 { // that it is there, and the first picture
		arrives(t, s, c)
	}
	return s
}

func arrives(t *testing.T, s *Screen, c *canvas) (alive bool) {
	t.Helper()
	s.tendWindow()
	select {
	case e := <-s.window.news():
		s.now = time.Now()
		all, alive := s.glimpsed(e, s.now, s.now)
		if !s.resting {
			if all {
				s.draw(c)
			} else {
				s.window.paint(c, e.where)
			}
		}
		s.window.shown(s.resting)
		return alive
	case <-time.After(5 * time.Second):
		t.Fatal("nothing comes")
	}
	return
}

func TestView(t *testing.T) {
	d := newDesk(t, 1280, 720)
	c, _ := newCanvas(1440, 2560, topLeft)
	s := looking(t, d, c)
	g := s.window
	if !g.whole || !g.hasBar(s.now) || g.laid.area != (rect{0, barHigh, 2560, 1440 - barHigh}) || g.laid.oy != barHigh/2 {
		t.Errorf("%+v", g.laid)
	}
	now := time.Now()
	do := func(kind string, x, y int, two bool, ms int) {
		now = now.Add(time.Duration(ms) * time.Millisecond)
		if g.finger(finger{kind: kind, two: two}, x, y, now) {
			s.now = now
			s.draw(c)
		}
	}
	tap := func(x, y int) { do("down", x, y, false, 1000); do("up", x+3, y-3, false, 80) }
	tap(1000, 700)
	d.says(t, "a tap", "501,316:0 501,316:1 501,316:0") // the bar was above it
	if g.hasBar(now) || g.laid.oy != 0 {
		t.Error("the bar stays")
	}
	tap(1000, 700)
	d.says(t, "a tap", "501,348:0 501,348:1 501,348:0")
	do("down", 1030, 690, false, 200)
	do("up", 1040, 720, false, 60)
	d.says(t, "the second of two", "501,348:0 501,348:1 501,348:0")

	do("down", 400, 400, false, 1000)
	do("move", 410, 395, false, 10)
	if g.hold() == nil {
		t.Error("nobody waits")
	}
	do("move", 400, 300, false, 20) // a finger that goes up: what is below comes
	do("move", 400, 100, false, 20)
	do("up", 400, 100, false, 20)
	d.says(t, "it scrolls", strings.TrimSpace(strings.Repeat("200,200:16 200,200:0 ", 3)))

	do("down", 400, 400, false, 1000)
	g.isHeld()
	do("up", 405, 400, false, 700)
	d.says(t, "the other button", "200,200:0 200,200:0 200,200:4 200,200:0")

	do("down", 400, 400, false, 1000)
	g.isHeld()
	do("move", 500, 400, false, 700)
	do("move", 600, 500, false, 20)
	do("up", 600, 500, false, 20)
	d.says(t, "it pulls", "200,200:0 200,200:1 250,200:1 300,250:1 300,250:0")
	do("down", 400, 400, false, 1000)
	g.isHeld()
	do("move", 500, 400, false, 700)
	do("lost", 0, 0, false, 20)
	do("up", 600, 500, false, 20)
	d.says(t, "nothing is held for ever", "200,200:0 200,200:1 250,200:1 250,200:0")

	do("down", 400, 400, false, 1000) // two fingers
	do("up", 400, 400, true, 50)
	do("down", 900, 400, true, 0)
	do("up", 400, 400, false, 50)
	do("up", 900, 400, false, 50)
	if !g.hasBar(now) || g.hasBar(now.Add(13*time.Second)) {
		t.Error("the bar does not come")
	}
	area := g.laid.area
	g.laid.area = rect{0, 400, 2560, 500} // beside it nobody clicks
	do("down", 400, 300, false, 1000)
	if g.hold() != nil {
		t.Error("it waits beside the picture")
	}
	g.isHeld()
	do("up", 400, 300, false, 900)
	if g.hasBar(now) {
		t.Error("the bar stays")
	}
	g.laid.area = rect{0, 400, 2560, 500}
	do("down", 400, 300, false, 1000)
	do("up", 410, 300, false, 50)
	g.laid.area = area
	d.says(t, "fingers for the bar", "")
	press := func(say string) {
		t.Helper()
		s.now = now
		s.draw(c)
		for _, p := range slices.Backward(s.places) {
			if p.say == say {
				p.do(s)
				s.draw(c)
				return
			}
		}
		t.Error("nowhere:", say)
	}
	press("Larger")
	if l := g.laid; l.dw != 5120 || l.ox != 2006-1280 { // around the last tap
		t.Errorf("%+v", l)
	}
	now = now.Add(20 * time.Second)
	s.now = now
	s.draw(c)
	tap(1280, 720)
	d.says(t, "a tap in the larger one", fmt.Sprintf("%d,%d:0 %[1]d,%[2]d:1 %[1]d,%[2]d:0", (1283+g.laid.ox)/4, (717+g.laid.oy)/4))
	ox, oy := g.laid.ox, g.laid.oy
	do("down", 1000, 700, false, 1000)
	do("move", 1100, 600, false, 10)
	do("up", 1100, 600, false, 10)
	if g.laid.ox != ox-100 || g.laid.oy != oy+100 {
		t.Error("it does not move")
	}
	d.says(t, "it only moves", "")
	g.turnBar(now)
	press("Keys")
	if g.laid.area.h > 1440*52/100 {
		t.Error("the keys lie on it")
	}
	for _, k := range []string{"a", "ABC", "a", "Ctrl", "c", "Win", "Win", "Enter", "Signs", "?", "Pg Dn", "Letters", "Del"} {
		if k == "a" && g.big {
			k = "A"
		}
		press(k)
	}
	d.says(t, "keys", "+61 -61 +ffe1 +41 -41 -ffe1 +ffe3 +63 -63 -ffe3 +ffeb -ffeb +ff0d -ff0d +ffe1 +3f -3f -ffe1 +ff56 -ff56 +ff08 -ff08")
	press("Hide")
	if g.keys || g.big || g.armed != nil {
		t.Error("the keys stay")
	}

	// What changes there is drawn, and nothing else
	g.zoom, g.bar = 1, time.Time{}
	s.draw(c)
	d.mu.Lock()
	for y := 100; y < 130; y++ {
		for x := 200; x < 300; x++ {
			d.pix[y*d.w+x] = 0xff00ff
		}
	}
	d.mu.Unlock()
	d.draw <- image.Rect(200, 100, 300, 130)
	if !arrives(t, s, c) {
		t.Error("nothing moves there")
	}
	was := slices.Clone(c.pix)
	if s.draw(c); !slices.Equal(was, c.pix) || c.pix[c.base+500*c.sx+220*c.sy] != 0xffff00ff {
		t.Error("it is not on the screen")
	}
	for range 3 { // something blinks
		d.draw <- image.Rect(210, 100, 212, 120)
		if arrives(t, s, c) {
			t.Error("a mark that blinks counts as somebody")
		}
	}
	s.back()
	if s.tendWindow(); s.window != nil {
		t.Error("it goes on in the dark")
	}
}

// A display stays on while something happens there, and wakes when it begins again
func TestKeptView(t *testing.T) {
	d := newDesk(t, 640, 480)
	c, _ := newCanvas(1440, 2560, topLeft)
	s := looking(t, d, c)
	os.MkdirAll(s.root+"/data/settings", 0o755)
	s.recalled = true
	s.leaveOn(visit{page: "view", check: "Desk"})
	if s.sleep(); s.at().page != "view" || s.kept() != nil {
		t.Error("it goes away when the screen rests")
	}
	s.draw(c) // a clock
	for i, r := range []image.Rectangle{image.Rect(5, 5, 9, 9), image.Rect(5, 5, 9, 9)} {
		d.draw <- r
		if i == 0 {
			arrives(t, s, c)
			s.resting = true
			s.window.hurry()
			continue
		}
		s.window.hurry()
		if arrives(t, s, c); !s.resting {
			t.Error("a clock wakes it")
		}
	}
	s.window.hurry()
	d.draw <- image.Rect(0, 0, 400, 400)
	if !arrives(t, s, c) || s.resting || !s.window.whole {
		t.Error("it does not wake")
	}
	var b button
	b.take(s, true, s.now)
	b.take(s, false, s.now)
	if s.tendWindow(); !s.resting || s.window != nil {
		t.Error("whoever puts it to rest wants it dark")
	}
	s2 := withOffers(t)
	s2.conf.Screens, s2.root, s2.way = s.conf.Screens, s.root, []visit{{page: "home"}}
	if s2.recall(); s2.at().page != "view" || !s2.keptView() {
		t.Error("a power cut ends it")
	}
	s2.leaveOn(visit{})
	s2 = withOffers(t)
	s2.conf.Screens, s2.root, s2.way = s.conf.Screens, s.root, []visit{{page: "home"}}
	if s2.recall(); s2.keptView() || len(s2.way) != 1 {
		t.Error("it comes back")
	}
}

func TestViewTrouble(t *testing.T) {
	d := newDesk(t, 640, 480)
	c, _ := newCanvas(1440, 2560, upright)
	s := looking(t, d, c)
	s.window.finger(finger{kind: "down"}, 700, 1200, time.Now())
	d.hang()
	if arrives(t, s, c); s.window.seen() || s.window.over || !strings.Contains(s.window.say, "ended") {
		t.Error("it does not say that it is gone:", s.window.say)
	}
	s.window.hurry()
	arrives(t, s, c)
	if arrives(t, s, c); !s.window.seen() || !s.window.whole {
		t.Error("it does not come back")
	}
	d.asks(true)
	d.hang()
	arrives(t, s, c)
	s.window.hurry()
	if arrives(t, s, c); !s.window.over || !strings.Contains(s.window.say, "password") {
		t.Error(s.window.say)
	}
	n := d.asks(true)
	s.window.hurry()
	if time.Sleep(50 * time.Millisecond); d.asks(true) != n {
		t.Error("it tries a wrong password again")
	}
	s.draw(c)
	d.asks(false)
	for _, p := range s.places {
		if p.say == "Try now" {
			p.do(s)
		}
	}
	if arrives(t, s, c); !s.window.seen() {
		t.Error("it does not try again")
	}
	for _, bad := range []string{`[{"name":"a"}]`, `[{"name":"a","address":"b"},{"name":"A","address":"c"}]`, `[{"name":"a","address":"b","size":"large"}]`} {
		f := t.TempDir() + "/c"
		os.WriteFile(f, []byte(`{"screens":`+bad+`}`), 0o600)
		if _, err := readConfig(f); err == nil {
			t.Error(bad)
		}
	}
}

func TestViewPages(t *testing.T) {
	dir := os.Getenv("PICTURES")
	d := newDesk(t, 1280, 720)
	for end, turn := range map[string]int{"": topLeft, "-tall": upright} {
		c, _ := newCanvas(1440, 2560, turn)
		s := looking(t, d, c)
		for name, set := range map[string]func(){
			"bar": func() { s.window.stays = true }, "keys": func() { s.window.keys, s.window.armed, s.window.ly = true, []uint32{symCtrl}, .7 },
			"signs": func() { s.window.keys, s.window.signs = true, true }, "large": func() { s.window.zoom, s.window.mx, s.window.my = 2, .4, .4 },
			"held": func() { s.window.hand.mode, s.window.hand.x0, s.window.hand.y0 = held, 700, 700 },
			"gone": func() { s.window.v, s.window.say = nil, "it has ended the connection" },
			"home": func() { s.way = s.way[:1] }, "list": func() { s.way = []visit{{page: "home"}, {page: "views"}} },
		} {
			w, way := s.window, slices.Clone(s.way)
			v := w.v
			s.window.stays, s.window.bar = false, time.Time{}
			set()
			s.draw(c)
			for _, p := range s.places {
				if p.x < 0 || p.y < 0 || p.x+p.w > c.w || p.y+p.h > c.h {
					t.Errorf("%s%s: a place is outside: %v %s", name, end, p.rect, p.say)
				}
			}
			if dir != "" {
				f, _ := os.Create(dir + "/view-" + name + end + ".png")
				png.Encode(f, c.picture())
				f.Close()
			}
			w.v, w.say, w.stays, w.keys, w.signs, w.zoom, w.mx, w.my, w.hand, w.armed, s.way = v, "", true, false, false, 1, .5, .5, hand{}, nil, way
		}
		s.window.end()
		s.window = nil
	}
}

// How long a picture of another computer takes on a slow processor
func BenchmarkImage(b *testing.B) {
	for name, size := range map[string]image.Point{"twice": {1280, 720}, "between": {1920, 1080}} {
		b.Run(name, func(b *testing.B) {
			c, _ := newCanvas(1440, 2560, topLeft)
			pix := make([]uint32, size.X*size.Y)
			for i := range pix {
				pix[i] = 0xff000000 | uint32(i)
			}
			l := lay(c, rect{0, 0, c.w, c.h}, size.X, size.Y, 1, .5, .5)
			for b.Loop() {
				c.image(pix, l, l.area)
			}
		})
	}
	b.Run("changes", func(b *testing.B) {
		c, _ := newCanvas(1440, 2560, topLeft)
		old := make([]uint32, len(c.pix))
		for b.Loop() {
			c.touch(0, 0, c.w, c.h)
			old[0]++
			for y := range c.h {
				old[y*1440+5]++
			}
			c.changes(old)
		}
	})
}

// Somebody else may answer in the place of a computer
func TestViewOther(t *testing.T) {
	d := newDesk(t, 320, 200)
	c, _ := newCanvas(1440, 2560, topLeft)
	s := looking(t, d, c)
	s.root = t.TempDir()
	os.MkdirAll(s.root+"/data/settings", 0o755)
	s.sealed("10.0.0.9:5900", "cc")
	s.sealed(d.l.Addr().String(), "aa")
	for _, seal := range []string{"bb", ""} {
		s.window.take(glimpse{err: &view.Other{Seal: seal}}, s.now, false)
		if !s.window.over || s.window.seen() {
			t.Fatal("it goes on")
		}
		s.draw(c)
		if dir := os.Getenv("PICTURES"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "view-other"+seal+".png"))
			if err != nil {
				t.Fatal(err)
			}
			png.Encode(f, c.picture())
			f.Close()
		}
		i := slices.IndexFunc(s.places, func(p place) bool { return p.say == "I changed it" })
		if i < 0 {
			t.Fatal("nobody can say that it is right")
		}
		old := s.window
		s.places[i].do(s)
		if s.window != nil && s.window == old {
			t.Error("it does not try again")
		}
		all, _ := s.readSeals()
		if all["10.0.0.9:5900"] != "cc" || all[d.l.Addr().String()] != seal {
			t.Error("noted:", all)
		}
		s.tendWindow()
	}
	s.window.end()
}

// Two fingers can come down in the same moment, and still they are one touch
func TestTwoAtOnce(t *testing.T) {
	f := &fingers{maxX: 1439, maxY: 2559, w: 1440, h: 2560}
	both := events([3]int{evAbs, absSlot, 0}, [3]int{evAbs, absTracking, 1}, [3]int{evAbs, absX, 400}, [3]int{evAbs, absY, 900},
		[3]int{evAbs, absSlot, 1}, [3]int{evAbs, absTracking, 2}, [3]int{evAbs, absX, 900}, [3]int{evAbs, absY, 900}, [3]int{evSyn, 0, 0})
	d := newDesk(t, 1280, 720)
	c, _ := newCanvas(1440, 2560, topLeft)
	s := looking(t, d, c)
	now := time.Now()
	s.window.stays = false
	for _, e := range f.read(both) {
		s.window.finger(e, e.x, e.y, now)
	}
	if !s.window.hasBar(now) {
		t.Error("the buttons do not come")
	}
	d.says(t, "two fingers", "")

	// The first tap of two takes the buttons away. The second one is on the same place there
	s.window.stays = true
	s.draw(c)
	for range 2 {
		s.window.finger(finger{kind: "down"}, 1000, 1390, now)
		if s.window.finger(finger{kind: "up"}, 1000, 1390, now.Add(50*time.Millisecond)) {
			s.draw(c)
		}
		now = now.Add(200 * time.Millisecond)
	}
	at := "500,662"
	d.says(t, "a double click", strings.TrimSpace(strings.Repeat(at+":0 "+at+":1 "+at+":0 ", 2)))
}

// A list of certificates that nobody can read must not mean that any will do
func TestTorn(t *testing.T) {
	d := newDesk(t, 320, 200)
	c, _ := newCanvas(1440, 2560, topLeft)
	s := looking(t, d, c)
	s.root = t.TempDir()
	os.MkdirAll(s.root+"/data/settings", 0o755)
	for _, b := range []string{"", "null", `{"a":`, "[]"} {
		os.WriteFile(filepath.Join(s.root, seals), []byte(b), 0o600)
		if s.window != nil {
			s.window.end()
		}
		s.window = nil
		n := d.asks(false)
		s.sealed("x", "y")
		if s.tendWindow(); !s.window.over || s.window.seen() {
			t.Fatalf("%q: it connects", b)
		}
		s.window.shown(false)
		s.window.lost(s.now)
		time.Sleep(20 * time.Millisecond)
		if d.asks(false) != n {
			t.Errorf("%q: it connects", b)
		}
	}
	picture(t, s, c, "view-torn")
	tapOn(t, s, c, "Begin a new list")
	if arrives(t, s, c); !s.window.seen() {
		t.Error("it does not begin again")
	}
}

func TestNearby(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	s := withOffers(t)
	s.conf.Screens = []Far{{Name: "Desk", Address: "10.0.0.9:5900"}, {Name: "Attic", Address: "attic.local"}}
	s.way = []visit{{page: "home"}, {page: "views"}}
	some := []view.Near{{Name: "Other name", Address: "10.0.0.9"}, {Name: "attic", Address: "10.0.0.8"}, {Name: "Kitchen’s", Address: "10.0.0.7:5901"}}
	if !s.nearby(slices.Clone(some)) || s.nearby(some) {
		t.Error("it does not see what is new")
	}
	if n := s.unknown(); len(n) != 1 || n[0].Name != "Kitchen's" {
		t.Errorf("%+v", n)
	}
	picture(t, s, c, "far-near")
	tapOn(t, s, c, "Add Kitchen's")
	if s.at().page != "far" || s.draft.Name != "Kitchen's" || s.draft.Address != "10.0.0.7:5901" {
		t.Errorf("%+v", s.draft)
	}
	s.conf.Screens = nil
	s.way = s.way[:2]
	for i := range 20 {
		s.around = append(s.around, view.Near{Name: strings.Repeat("A very long name ", 3), Address: "10.0.0." + string(rune('0'+i%10)) + "0"})
	}
	picture(t, s, c, "far-many")
	s.draw(c)
	for _, p := range s.places {
		if p.y+p.h > c.h || p.x+p.w > c.w {
			t.Errorf("outside: %+v %s", p.rect, p.say)
		}
	}
}

// A display that rests looks every five seconds. A clock does not wake it, also after a new
// connection, and somebody who writes there does.
func TestTicks(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	s := looking(t, newDesk(t, 640, 360), c)
	g, now := s.window, time.Now()
	see := func(resting bool, x int) bool {
		now = now.Add(5 * time.Second)
		return g.take(glimpse{v: g.v, orders: g.orders, where: []image.Rectangle{image.Rect(x, 0, x+6, 6)}}, now, resting)
	}
	if see(true, 0) || see(true, 0) || see(true, 0) || see(true, 0) {
		t.Error("the same clock wakes it")
	}
	if see(true, 100) {
		t.Error("two small things within a minute wake it")
	}
	if !see(true, 200) {
		t.Error("somebody writes there, and it rests")
	}
	if now = now.Add(time.Hour); see(true, 300) {
		t.Error("one small thing wakes it an hour later")
	}
	if !see(false, 400) || see(false, 400) {
		t.Error("while it is on, one new small thing counts, and only once")
	}
	was := g.v
	other := looking(t, newDesk(t, 640, 360), c).window
	g.take(glimpse{v: other.v, orders: g.orders}, now, true) // a new connection
	g.take(glimpse{v: other.v, orders: g.orders}, now, true)
	if g.v == was || see(false, 400) {
		t.Error("after a new connection it does not know the clock any more")
	}
}
