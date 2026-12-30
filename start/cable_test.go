// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"crypto/ed25519"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/door"
	"bytesos/view"
)

// cabled is a computer on the cable that shows its screen, all in one colour
type cabled struct {
	at     string
	key    ed25519.PrivateKey
	mu     sync.Mutex
	colour uint32
	keys   chan uint32
	points chan [3]int
	conns  []net.Conn
	old    bool // it knows nothing about a screen
}

func newCabled(t *testing.T, phone ed25519.PublicKey) *cabled {
	t.Helper()
	k, err := door.Load(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 here")
	}
	o := &cabled{at: l.Addr().String(), key: k, colour: 0x112233, keys: make(chan uint32, 20), points: make(chan [3]int, 20)}
	conf, err := door.Config(k, door.Known(door.Name(phone)))
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{TLSConfig: conf, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/screen" || r.Header.Get("Upgrade") != "rfb" || o.old {
			http.NotFound(w, r)
			return
		}
		c, b, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		o.mu.Lock()
		o.conns = append(o.conns, c)
		o.mu.Unlock()
		c.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: rfb\r\n\r\n"))
		(&view.Here{Name: "BytesOS", W: 320, H: 200, Look: func(p []uint32) error {
			o.mu.Lock()
			defer o.mu.Unlock()
			for i := range p {
				p[i] = o.colour
			}
			return nil
		}, Key: func(sym uint32, down bool) {
			if down {
				o.keys <- sym
			}
		}, Point: func(x, y int, b byte) { o.points <- [3]int{x, y, int(b)} }}).Serve(context.Background(), c, b.Reader)
	})}
	go s.ServeTLS(l, "", "")
	t.Cleanup(func() { s.Close() })
	return o
}

func (o *cabled) gone() {
	o.mu.Lock()
	defer o.mu.Unlock()
	for _, c := range o.conns {
		c.Close()
	}
	o.conns = nil
}

func TestCableScreen(t *testing.T) {
	home, _ := door.Load(filepath.Join(t.TempDir(), "home"))
	w, err := newWay(t.TempDir(), door.Name(door.Public(home)))
	if err != nil && w == nil {
		t.Fatal(err)
	}
	if _, err := w.screen(t.Context()); err == nil || !strings.Contains(err.Error(), "no computer") {
		t.Fatal(err)
	}
	o := newCabled(t, door.Public(w.key))
	w.at, w.computer = o.at, door.Name(door.Public(o.key))
	s := sample(false)
	if s.door = w; can(s, "cable") {
		t.Error("it is offered without a computer")
	}
	s.computer = &Computer{}
	if s.do("cable"); *s.at() != (visit{page: "view", check: theCable}) {
		t.Fatal("it is not offered")
	}
	s.tendWindow()
	g := s.window
	if g == nil {
		t.Fatal("nothing begins")
	}
	defer func() { s.window.end() }()
	next := func() glimpse {
		t.Helper()
		select {
		case e := <-g.news():
			s.glimpsed(e, time.Now(), time.Now())
			return e
		case <-time.After(5 * time.Second):
			t.Fatal("nothing comes")
			return glimpse{}
		}
	}
	middle := func() (k uint32) {
		g.v.Read(func(p []uint32, w, h int) { k = p[h/2*w+w/2] })
		return
	}
	next() // it is there
	g.shown(false)
	if e := next(); e.err != nil || middle() != 0xff112233 {
		t.Fatalf("%v %x", e.err, middle())
	}
	g.press(stroke{"y", 2, 'y'})
	if k := <-o.keys; k != 'y' {
		t.Fatal(k)
	}
	g.point(10, 20, view.Left)
	if p := <-o.points; p != [3]int{10, 20, 1} {
		t.Fatal(p)
	}
	o.mu.Lock()
	o.colour = 0x445566
	o.mu.Unlock()
	g.shown(false)
	if next(); middle() != 0xff445566 {
		t.Fatalf("%x", middle())
	}
	c, _ := newCanvas(2560, 1440, topLeft)
	s.draw(c)
	for _, p := range s.places {
		if p.say == "Keep it on" {
			t.Error("it wants to stay on")
		}
	}
	// The cable was loose, and it comes back by itself
	o.gone()
	g.shown(false)
	for e := next(); e.err == nil; e = next() {
		g.shown(false)
	}
	if e := next(); e.err != nil || e.v == nil {
		t.Fatal(e.err)
	}
	s.back()
	s.tendWindow()
	if s.window != nil {
		t.Error("the picture goes on when nobody looks")
	}
	s.window = &window{end: func() {}}
	// Another computer has taken its place on the cable
	w.computer = door.Name(door.Public(home))
	if _, err := w.screen(t.Context()); err == nil {
		t.Error("any computer will do")
	}
	w.computer, o.old = door.Name(door.Public(o.key)), true
	if _, err := w.screen(t.Context()); err == nil || !strings.Contains(err.Error(), "cannot show") {
		t.Error(err)
	}
	if _, home := through["GET /screen"]; home {
		t.Error("home can see it")
	}
	if n := s.conf.freeName(theCable); n == theCable {
		t.Error("another one can have its name")
	}
}

func can(s *Screen, what string) bool { _, ok := s.find(what); return ok }
