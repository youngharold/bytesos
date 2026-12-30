// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bufio"
	"bytesos/view"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/door"
)

func TestPoints(t *testing.T) {
	for _, c := range []struct {
		name string
		p    points
		b    []byte
		want []uint32
	}{
		{"32 bits", points{w: 2, h: 1, line: 12, bytes: 4, x: 1, r: [2]uint32{16, 8}, g: [2]uint32{8, 8}, b: [2]uint32{0, 8}},
			[]byte{9, 9, 9, 9, 3, 2, 1, 0xff, 6, 5, 4, 0}, []uint32{0x010203, 0x040506}},
		{"red first", points{w: 1, h: 1, line: 4, bytes: 4, r: [2]uint32{0, 8}, g: [2]uint32{8, 8}, b: [2]uint32{16, 8}},
			[]byte{1, 2, 3, 0}, []uint32{0x010203}},
		{"24 bits", points{w: 1, h: 2, line: 4, bytes: 3, r: [2]uint32{16, 8}, g: [2]uint32{8, 8}, b: [2]uint32{0, 8}},
			[]byte{3, 2, 1, 0, 6, 5, 4, 0}, []uint32{0x010203, 0x040506}},
		{"16 bits", points{w: 3, h: 1, line: 6, bytes: 2, r: [2]uint32{11, 5}, g: [2]uint32{5, 6}, b: [2]uint32{0, 5}},
			[]byte{0xff, 0xff, 0, 0xf8, 0x1f, 0}, []uint32{0xffffff, 0xff0000, 0x0000ff}},
	} {
		if err := c.p.check(); err != nil {
			t.Fatal(c.name, err)
		}
		pix := make([]uint32, c.p.w*c.p.h)
		if c.p.read(c.b, pix); !slices.Equal(pix, c.want) {
			t.Errorf("%s: %06x, not %06x", c.name, pix, c.want)
		}
	}
	for _, p := range []points{{}, {w: 8, h: 8, line: 8, bytes: 1}, {w: 8, h: 8, line: 16, bytes: 4, r: [2]uint32{16, 8}, g: [2]uint32{8, 8}, b: [2]uint32{0, 8}},
		{w: 8, h: 8, line: 32, bytes: 4, r: [2]uint32{30, 8}, g: [2]uint32{8, 8}, b: [2]uint32{0, 8}}} {
		if p.check() == nil {
			t.Errorf("%+v is no screen", p)
		}
	}
}

func TestHands(t *testing.T) {
	var said strings.Builder
	var touches []touch
	h := &hands{w: 1024, h: 768, typed: func(b []byte) { said.Write(b) }, touch: func(t touch) { touches = append(touches, t) }}
	for _, k := range []uint32{'y', 'E', 's', 0xff08, 0xff0d, 0xff1b, 0xffc2, 0xff52, 0x20ac} {
		h.key(k, true)
		h.key(k, false)
	}
	h.key(0xffe3, true)
	h.key('c', true)
	h.key('c', false)
	h.key(0xffe3, false)
	h.key('d', true)
	if s := said.String(); s != "yEs\x7f\r\x1b\x1b[Ad" {
		t.Errorf("%q", s)
	}
	h.point(0, 0, 0)
	h.point(1023, 767, 1)
	h.point(1000, 700, 1) // a finger that moves is not told about
	h.point(512, 384, 0)
	h.point(512, 384, 8) // the wheel
	h.point(512, 384, 4)
	if len(touches) != 2 || touches[0].Kind != "down" || touches[0].X > 65535 || touches[0].X*1024>>16 != 1023 || touches[0].Y*768>>16 != 767 ||
		touches[1].Kind != "up" || touches[1].X*1024>>16 != 512 || touches[1].Y*768>>16 != 384 {
		t.Error(touches)
	}
}

// A finger that comes down on an old picture does nothing, also when the new one is there before it goes up
func TestHandsOnOldPicture(t *testing.T) {
	var said string
	old := true
	h := &hands{w: 64, h: 64, typed: func([]byte) { said += "key " }, touch: func(t touch) { said += t.Kind + " " }, old: func() bool { return old }}
	h.point(9, 9, 1)
	h.key(0xff0d, true) // nor does a key
	h.key(0xff0d, false)
	old = false
	h.point(10, 9, 1)
	h.point(10, 9, 0)
	if said != "" {
		t.Error(said)
	}
	h.point(9, 9, 1)
	old = true // what comes while it is down does not matter
	h.point(9, 9, 0)
	if said != "down up " {
		t.Error(said)
	}
}

// Only the phone that was here first gets the picture, and only the newest of its visits
func TestMirror(t *testing.T) {
	key := func() ed25519.PrivateKey {
		_, k, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	me, phone, other := key(), key(), key()
	d := &doorway{key: me, root: t.TempDir()}
	ends := make(chan error, 5)
	m := &mirror{d: d, show: func(ctx context.Context, c net.Conn, r io.Reader) error {
		io.WriteString(c, "picture\n")
		context.AfterFunc(ctx, func() { c.Close() })
		_, err := io.Copy(io.Discard, r)
		ends <- ctx.Err()
		return err
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	end := make(chan bool)
	defer close(end)
	nothing := func(io.Writer) error { return nil }
	empty := func() []byte { return nil }
	go d.serveOn(l, m.on(ctx, d.handler(empty, empty, nothing)), end)
	call := func(k ed25519.PrivateKey, what string) (net.Conn, *bufio.Reader, int) {
		t.Helper()
		conf, err := door.Config(k, func(ed25519.PublicKey) bool { return true })
		if err != nil {
			t.Fatal(err)
		}
		c, err := tls.Dial("tcp", l.Addr().String(), conf)
		if err != nil {
			return nil, nil, 0
		}
		t.Cleanup(func() { c.Close() })
		c.SetDeadline(time.Now().Add(5 * time.Second))
		io.WriteString(c, what)
		r := bufio.NewReader(c)
		a, err := http.ReadResponse(r, nil)
		if err != nil {
			return nil, nil, 0
		}
		return c, r, a.StatusCode
	}
	const ask = "GET /screen HTTP/1.1\r\nHost: plug\r\nConnection: Upgrade\r\nUpgrade: rfb\r\n\r\n"
	d.shown = "123456" // the code waits for a yes, and it goes on waiting
	_, r, code := call(phone, ask)
	if code != http.StatusSwitchingProtocols {
		t.Fatal(code)
	}
	if s, err := r.ReadString('\n'); s != "picture\n" {
		t.Fatal(s, err)
	}
	if d.code() != "123456" || d.isIn() {
		t.Error("looking at the screen has said yes to the code")
	}
	if _, _, code := call(other, ask); code == http.StatusSwitchingProtocols {
		t.Error("another phone sees the screen")
	}
	if _, _, code := call(phone, "GET /screen HTTP/1.1\r\nHost: plug\r\n\r\n"); code != http.StatusBadRequest {
		t.Error("without asking for a picture:", code)
	}
	_, r, _ = call(phone, ask)
	if s, _ := r.ReadString('\n'); s != "picture\n" {
		t.Error("the second visit gets nothing")
	}
	if err := <-ends; err == nil {
		t.Error("the first visit has not been ended")
	}
	stop() // the cable was pulled
	select {
	case <-ends:
	case <-time.After(3 * time.Second):
		t.Error("the picture stays when the cable is gone")
	}
}

// The door on any other network does not have this place, whoever knocks there
func TestNoMirrorElsewhere(t *testing.T) {
	_, me, _ := ed25519.GenerateKey(nil)
	who, _, _ := ed25519.GenerateKey(nil)
	d := &doorway{key: me, root: t.TempDir(), stays: true, phone: who}
	r := httptest.NewRequest("GET", "/screen", nil)
	r.Header.Set("Upgrade", "rfb")
	r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{PublicKey: who}}}
	w := httptest.NewRecorder()
	d.handler(nil, nil, nil).ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Error(w.Code, w.Body)
	}
}

// What the first visit has sent and nobody has read yet does not come after it
func TestMirrorOldVisit(t *testing.T) {
	_, me, _ := ed25519.GenerateKey(nil)
	_, phone, _ := ed25519.GenerateKey(nil)
	var mu sync.Mutex
	visits, over, late, lost := 0, false, 0, 0
	d := &doorway{key: me, root: t.TempDir()}
	m := &mirror{d: d, show: func(ctx context.Context, c net.Conn, r io.Reader) error {
		mu.Lock()
		visits++
		first := visits == 1
		if !first && !over {
			t.Error("two at once")
		}
		mu.Unlock()
		slowly := func(kind string) {
			time.Sleep(20 * time.Millisecond) // the start screen draws
			mu.Lock()
			defer mu.Unlock()
			if over && first {
				late++
			}
			if kind == "lost" {
				lost++
			}
		}
		hand := &hands{w: 64, h: 64, touch: func(t touch) { slowly(t.Kind) }, typed: func([]byte) { slowly("") }}
		defer func() {
			if hand.down && !hand.void {
				hand.touch(touch{Kind: "lost"})
			}
			mu.Lock()
			over = true
			mu.Unlock()
		}()
		return (&view.Here{Name: "x", W: 64, H: 64, Look: func([]uint32) error { return nil }, Point: hand.point, Key: hand.key}).Serve(ctx, c, r)
	}}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	end := make(chan bool)
	defer close(end)
	go d.serveOn(l, m.on(t.Context(), d.handler(func() []byte { return nil }, func() []byte { return nil }, func(io.Writer) error { return nil })), end)
	visit := func() net.Conn {
		conf, _ := door.Config(phone, func(ed25519.PublicKey) bool { return true })
		c, err := tls.Dial("tcp", l.Addr().String(), conf)
		if err != nil {
			t.Fatal(err)
		}
		c.SetReadDeadline(time.Now().Add(5 * time.Second))
		io.WriteString(c, "GET /screen HTTP/1.1\r\nHost: plug\r\nConnection: Upgrade\r\nUpgrade: rfb\r\n\r\n")
		r := bufio.NewReader(c)
		if a, err := http.ReadResponse(r, nil); err != nil || a.StatusCode != 101 {
			t.Fatal(err, a)
		}
		io.WriteString(c, "RFB 003.008\n\x01\x01")
		if _, err := io.ReadFull(r, make([]byte, 12+2+4+24+1)); err != nil {
			t.Fatal(err)
		}
		return c
	}
	c := visit()
	b := []byte{5, 1, 0, 9, 0, 9} // a finger that stays
	for range 200 {
		b = append(b, 4, 1, 0, 0, 0, 0, 0, 'a', 4, 0, 0, 0, 0, 0, 0, 'a')
	}
	c.Write(b)
	time.Sleep(100 * time.Millisecond)
	visit()
	time.Sleep(300 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if visits != 2 || late != 0 || lost != 1 {
		t.Errorf("%d visits, %d things after the first one, %d times lost", visits, late, lost)
	}
}
