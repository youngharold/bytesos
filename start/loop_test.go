// SPDX-License-Identifier: GPL-2.0-only
//go:build !linux

package main

import (
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// living is the whole program, as it runs on a device, with a finger and a screen that are pretended
type living struct {
	touches chan finger
	turns   chan string
	power   chan bool
	house   atomic.Int32 // how often the watcher was asked
	now     atomic.Pointer[look]
	w, h    int
}

// look is how things were when the last picture was sent
type look struct {
	resting, dark, open, seen, whole, bar, stays bool
	locked, shut                                 bool
	middle                                       uint32 // its colour
}

func live(t *testing.T, d *desk, how func(*Screen)) *living { return liveOn(t, d, 360, 640, how) }

func liveOn(t *testing.T, d *desk, wide, high int, how func(*Screen)) *living {
	t.Helper()
	l := &living{touches: make(chan finger), turns: make(chan string), power: make(chan bool), w: wide, h: high}
	l.now.Store(&look{})
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		l.house.Add(1)
		w.Write([]byte("{}"))
	}))
	s := newScreen(t.TempDir(), Config{Name: "Test", House: h.URL, Rest: 60, Screens: []Far{{Name: "Desk", Address: d.l.Addr().String()}}})
	os.MkdirAll(s.root+"/data/settings", 0o755)
	s.way = []visit{{page: "home"}, {page: "view", check: "Desk"}}
	if how != nil {
		how(s)
	}
	c, _ := newCanvas(wide, high, topLeft)
	p := &panel{w: wide, h: high, old: make([]uint32, wide*high), seen: func(c *canvas, _ [][2]int) {
		n := &look{resting: s.resting, dark: s.dark, locked: s.locked, shut: s.shut(), middle: c.pix[c.base+320*c.sx+180*c.sy]}
		if g := s.window; g != nil {
			n.open, n.seen, n.whole, n.bar, n.stays = true, g.seen(), g.whole, g.drawn, g.stays
		}
		l.now.Store(n)
	}}
	ended := make(chan bool)
	go func() {
		run(s, p, c, l.touches, l.turns, l.power)
		close(ended)
	}()
	t.Cleanup(func() {
		close(l.touches)
		<-ended
		if s.window != nil {
			s.window.end()
		}
		h.Close()
	})
	return l
}

// touch is a finger on this place of the picture, as somebody sees it
func (l *living) touch(kind string, x, y int, two bool) {
	c, _ := newCanvas(l.w, l.h, topLeft)
	at := c.base + x*c.sx + y*c.sy
	l.touches <- finger{kind: kind, x: at % l.w, y: at / l.w, two: two}
}

// is waits until this is so
func (l *living) is(t *testing.T, what string, long time.Duration, so func(*look) bool) {
	t.Helper()
	for end := time.Now().Add(long); !so(l.now.Load()); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Errorf("%s: not within %v, but %+v", what, long, *l.now.Load())
			return
		}
	}
}

func there(n *look) bool { return n.seen && n.whole }

// hurried makes long times short
func hurried(t *testing.T, round, film, bar time.Duration) {
	a, b, c := often, filmFor, barFor
	often, filmFor, barFor = round, film, bar
	t.Cleanup(func() { often, filmFor, barFor = a, b, c }) // when everything in the test has ended
}

// aDisplay makes a display of it that is not resting, or one that is
func aDisplay(rests bool) func(*Screen) {
	return func(s *Screen) {
		if s.leaveOn(visit{page: "view", check: "Desk"}); rests {
			s.sleep()
		}
	}
}

// A film from another computer comes all the time, and everything else goes on
func TestLiveFilm(t *testing.T) {
	hurried(t, 200*time.Millisecond, 3*time.Second, 700*time.Millisecond)
	d := newDesk(t, 640, 360)
	l := live(t, d, func(s *Screen) { s.conf.Rest = 1 })
	stop := make(chan bool)
	defer close(stop)
	go func() {
		for {
			select {
			case d.draw <- image.Rect(0, 0, 640, 360):
			case <-stop:
				return
			}
		}
	}()
	l.is(t, "the picture", 3*time.Second, there)
	for _, two := range []bool{false, true} { // away, and for a moment there again
		l.touch("down", 300, 200, two)
		l.touch("up", 300, 200, two)
	}
	l.is(t, "the buttons", time.Second, func(n *look) bool { return n.bar && !n.stays })
	from := l.house.Load()
	l.is(t, "the buttons go", 1500*time.Millisecond, func(n *look) bool { return !n.bar })
	time.Sleep(time.Second)
	if n := l.house.Load() - from; n < 5 {
		t.Error("the watcher was asked only so often:", n)
	}
	l.is(t, "it rests", 6*time.Second, func(n *look) bool { return n.resting && !n.open })
}

// The buttons at the top go when their time is over, and not with the next round of the regular work
func TestLiveBar(t *testing.T) {
	hurried(t, time.Hour, time.Hour, 600*time.Millisecond)
	for _, film := range []bool{false, true} {
		d := newDesk(t, 640, 360)
		l := live(t, d, nil)
		stop := make(chan bool)
		if film {
			go func() {
				for {
					select {
					case d.draw <- image.Rect(0, 0, 640, 360):
					case <-stop:
						return
					}
				}
			}()
		}
		l.is(t, "the picture", 3*time.Second, there)
		for _, two := range []bool{false, true} {
			l.touch("down", 300, 200, two)
			l.touch("up", 300, 200, two)
		}
		l.is(t, "the buttons", time.Second, func(n *look) bool { return n.bar && !n.stays })
		l.is(t, "the buttons go", 1500*time.Millisecond, func(n *look) bool { return !n.bar })
		close(stop)
	}
}

// Whoever wakes a display lets it wake by itself again
func TestLiveDark(t *testing.T) {
	d := newDesk(t, 640, 360)
	l := live(t, d, aDisplay(false))
	l.is(t, "the picture", 3*time.Second, there)
	l.power <- true
	l.power <- false
	l.is(t, "it rests", time.Second, func(n *look) bool { return n.resting && n.dark && !n.open })
	l.turns <- "up"
	l.is(t, "it wakes", 3*time.Second, func(n *look) bool { return there(n) && !n.resting && !n.dark })
}

// A display that rests goes on looking, but not often
func TestLiveDisplay(t *testing.T) {
	d := newDesk(t, 640, 360)
	l := live(t, d, aDisplay(true))
	time.Sleep(500 * time.Millisecond)
	if !l.now.Load().resting || d.asks(false) != 1 {
		t.Error("the first picture wakes it:", *l.now.Load(), d.asks(false))
	}
	d.hang()       // the connection is gone for a moment, and nothing has moved
	for range 80 { // it looks every five seconds, and waits two more
		if time.Sleep(100 * time.Millisecond); d.asks(false) == 2 {
			break
		}
	}
	time.Sleep(300 * time.Millisecond)
	if d.asks(false) != 2 || !l.now.Load().resting {
		t.Error("a new connection wakes it, or there is none:", d.asks(false))
	}
	d.draw <- image.Rect(0, 0, 3, 3) // that is too little to wake it
	time.Sleep(5500 * time.Millisecond)
	if len(d.draw) > 0 || !l.now.Load().resting {
		t.Error("it did not look, or a small thing wakes it:", len(d.draw))
	}
	d.mu.Lock()
	for i := range d.pix {
		d.pix[i] = 0x00ff00
	}
	d.mu.Unlock()
	d.draw <- image.Rect(0, 0, 640, 360)
	time.Sleep(200 * time.Millisecond)
	if !l.now.Load().resting {
		t.Error("it looks more often than it has to")
	}
	l.touch("down", 100, 100, false) // whoever wakes it sees at once how it is now
	l.touch("up", 100, 100, false)
	l.is(t, "it shows what is there now", time.Second, func(n *look) bool { return !n.resting && n.middle == 0xff00ff00 })
}

// Nothing stays pressed there when the picture turns, or when the connection breaks
func TestLiveLost(t *testing.T) {
	d := newDesk(t, 640, 360)
	l := live(t, d, aDisplay(false))
	l.is(t, "the picture", 3*time.Second, there)
	heard := func() string {
		d.mu.Lock()
		defer d.mu.Unlock()
		all := strings.Join(d.heard, " ")
		d.heard = nil
		return all
	}
	pull := func() {
		l.touch("down", 300, 250, false)
		time.Sleep(holdFor + 100*time.Millisecond)
		for x := range 20 {
			l.touch("move", 300+10*x, 250, false)
		}
		time.Sleep(50 * time.Millisecond)
	}
	for what, do := range map[string]func(){
		"turned": func() { l.turns <- "right"; l.turns <- "left" }, "the button": func() { l.power <- true },
	} {
		if pull(); !strings.HasSuffix(heard(), ":1") {
			t.Fatal(what, "it does not pull")
		}
		do()
		if time.Sleep(50 * time.Millisecond); !strings.HasSuffix(heard(), ":0") {
			t.Error(what, "the button of the mouse stays down")
		}
		if what == "the button" {
			l.power <- false
			l.touch("down", 1, 1, false)
		}
		l.touch("up", 300, 250, false)
		l.is(t, "the picture", 3*time.Second, there)
		heard()
	}
	pull()
	d.hang()
	heard()
	for range 100 {
		l.touch("move", 300, 250, false)
	}
	l.is(t, "the next connection", 5*time.Second, there)
	if time.Sleep(50 * time.Millisecond); strings.Contains(heard(), ":1") {
		t.Error("the new connection gets what was meant for the old one")
	}
}

// A display that is locked shows the picture, and a finger does nothing there
func TestLiveLock(t *testing.T) {
	was := knocks
	knocks = 500 * time.Millisecond
	t.Cleanup(func() { knocks = was })
	d := newDesk(t, 640, 360)
	l := live(t, d, func(s *Screen) {
		s.lock = &lock{Salt: []byte("a"), Hash: hashOf("2580", []byte("a"))}
		aDisplay(true)(s)
	})
	l.is(t, "it rests", 3*time.Second, func(n *look) bool { return n.resting && n.locked })
	d.draw <- image.Rect(0, 0, 640, 360) // something moves there
	l.is(t, "the picture without the number", 8*time.Second, func(n *look) bool { return there(n) && !n.resting && n.locked && !n.shut })
	before := d.all()
	l.touch("down", 320, 200, false)
	l.touch("up", 320, 200, false)
	l.is(t, "the keys", time.Second, func(n *look) bool { return n.shut && !n.whole })
	l.is(t, "the picture again", 2*time.Second, func(n *look) bool { return there(n) && !n.shut && n.locked })
	if after := d.all(); after != before {
		t.Error("the finger did something there: ", after)
	}
}

// On a display something moves all the time, and nobody is here: it locks itself, and goes on showing it.
func TestLiveAlone(t *testing.T) {
	was, before := displayFor, knocks
	displayFor, knocks = 2*time.Second, 500*time.Millisecond
	t.Cleanup(func() { displayFor, knocks = was, before })
	d := newDesk(t, 640, 360)
	l := live(t, d, func(s *Screen) {
		s.conf.Rest = 1
		s.lock = &lock{Salt: []byte("a"), Hash: hashOf("2580", []byte("a"))}
		aDisplay(false)(s)
	})
	l.is(t, "the picture", 5*time.Second, func(n *look) bool { return there(n) && !n.locked })
	stop := make(chan bool)
	go func() {
		for {
			select {
			case <-stop:
				return
			case d.draw <- image.Rect(0, 0, 640, 360):
				time.Sleep(200 * time.Millisecond)
			}
		}
	}()
	defer close(stop)
	l.is(t, "it is locked, and shows the picture", 6*time.Second, func(n *look) bool { return n.locked && there(n) && !n.shut && !n.resting })
	heard := d.all()
	l.touch("down", 320, 200, false)
	l.touch("up", 320, 200, false)
	l.is(t, "the keys", time.Second, func(n *look) bool { return n.shut })
	if after := d.all(); after != heard {
		t.Error("the finger did something there: ", after)
	}
}

// A locked display that is lit does not work all the time.
func TestLiveLockIsCalm(t *testing.T) {
	d := newDesk(t, 640, 360)
	l := live(t, d, func(s *Screen) {
		s.lock = &lock{Salt: []byte("a"), Hash: hashOf("2580", []byte("a"))}
		aDisplay(false)(s)
		s.locked = true
	})
	l.is(t, "the picture", 5*time.Second, there)
	time.Sleep(300 * time.Millisecond)
	before := l.house.Load()
	time.Sleep(time.Second)
	if n := l.house.Load() - before; n > 2 {
		t.Errorf("%d questions to the house in one second", n)
	}
}

// A finger on "Do all 3", and the main loop does the rest while nobody touches anything
func TestLiveAtOnce(t *testing.T) {
	h := pretendHouse(t)
	from, _ := allAdded(t, h)
	h.set(func() { h.relays[0] = true })
	var at rect
	l := liveOn(t, newDesk(t, 640, 360), 1440, 2560, func(s *Screen) {
		b, _ := os.ReadFile(filepath.Join(from.root, ownLights))
		os.WriteFile(filepath.Join(s.root, ownLights), b, 0o600)
		s.recall()
		s.conf.Agent, s.way = from.conf.Agent, []visit{{page: "home"}, {page: "ask"}}
		s.asked, s.offers = "the coffee machine on, lights off, and dark", []string{"rest", "switch on Coffee machine", "lights off"}
		c, _ := newCanvas(1440, 2560, topLeft)
		s.now = time.Now()
		s.draw(c)
		for _, p := range s.places {
			if p.say == "Do all 3" {
				at = p.rect
			}
		}
	})
	if at.w == 0 {
		t.Fatal("no button")
	}
	time.Sleep(800 * time.Millisecond)            // the first touches count only after a moment
	if l.now.Load().resting || len(h.all()) > 1 { // the bridge was asked for its key
		t.Fatal("it does not wait for a press", h.all())
	}
	l.touch("down", at.x+at.w/2, at.y+at.h/2, false)
	l.touch("up", at.x+at.w/2, at.y+at.h/2, false)
	l.is(t, "the screen rests at the end", 3*time.Second, func(n *look) bool { return n.resting && n.dark })
	h.set(func() {
		if !h.relays[0] || !h.relays[1] || h.shelf["on"] != false || h.hue[hueID+"0"]["on"] != false {
			t.Error(h.relays, h.shelf, h.hue)
		}
	})
}
