// SPDX-License-Identifier: GPL-2.0-only

package view

import (
	"bytes"
	"context"
	"io"
	"math/rand/v2"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// mine is a screen that a test draws on
type mine struct {
	sync.Mutex
	pix   []uint32
	looks int
}

func (m *mine) look(p []uint32) error {
	m.Lock()
	defer m.Unlock()
	copy(p, m.pix)
	m.looks++
	return nil
}

func visit(t *testing.T, h *Here) (*View, chan error) {
	t.Helper()
	a, b := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- h.Serve(context.Background(), a, a) }()
	v, err := open(context.Background(), To{Dial: func(context.Context) (net.Conn, error) { return b, nil }}, &View{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(v.Close)
	return v, done
}

func TestHere(t *testing.T) {
	const w, h = 333, 207 // nothing fits into tiles
	r := rand.New(rand.NewPCG(1, 2))
	m := &mine{pix: make([]uint32, w*h)}
	v, _ := visit(t, &Here{Name: "An old one", W: w, H: h, Look: m.look})
	if v.Name != "An old one" {
		t.Fatal(v.Name)
	}
	for round := range 60 {
		m.Lock()
		if round > 0 {
			colours := []int{1, 2, 3, 4, 5, 16, 17, 1 << 20}[r.IntN(8)]
			x, y := r.IntN(w), r.IntN(h)
			for i := y; i < min(h, y+1+r.IntN(h)); i++ {
				for k := x; k < min(w, x+1+r.IntN(90)); k++ {
					m.pix[i*w+k] = uint32(r.IntN(colours)) * 0x010307 & 0xffffff
				}
			}
			m.pix[y*w+x] ^= 1
		}
		m.Unlock()
		if err := v.Want(); err != nil {
			t.Fatal(err)
		}
		where, err := v.Next()
		if err != nil {
			t.Fatal(err)
		}
		all := 0
		for _, r := range where {
			all += r.Dx() * r.Dy()
		}
		if round == 0 && all != w*h {
			t.Fatalf("the first picture has only %d points", all)
		}
		v.Read(func(p []uint32, _, _ int) {
			for i := range p {
				if p[i] != 0xff000000|m.pix[i] {
					t.Fatalf("round %d: %d,%d is %06x and should be %06x", round, i%w, i/w, p[i], m.pix[i])
				}
			}
		})
	}
}

func TestHereWaits(t *testing.T) {
	m := &mine{pix: make([]uint32, 100*100)}
	type did struct {
		x, y int
		b    byte
		sym  uint32
		down bool
	}
	got := make(chan did, 10)
	v, done := visit(t, &Here{W: 100, H: 100, Look: m.look,
		Point: func(x, y int, b byte) { got <- did{x: x, y: y, b: b} },
		Key: func(sym uint32, down bool) {
			got <- did{sym: sym, down: down}
			m.Lock()
			m.pix[7]++
			m.Unlock()
		}})
	time.Sleep(3 * often)
	if m.Lock(); m.looks != 0 {
		t.Fatal("it looks although nobody has asked")
	}
	m.Unlock()
	v.Want()
	v.Next()
	v.Want()
	time.Sleep(3 * often)
	v.Point(200, 50, Left)
	if d := <-got; d != (did{x: 99, y: 50, b: 1}) {
		t.Fatal(d)
	}
	from := time.Now()
	v.Key('a', true)
	if d := <-got; d != (did{sym: 'a', down: true}) {
		t.Fatal(d)
	}
	where, err := v.Next()
	if err != nil || len(where) != 1 || where[0].Dx() != tile || time.Since(from) > often {
		t.Fatal(where, err, time.Since(from))
	}
	v.Close()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("it ends without a reason")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("it goes on without a visitor")
	}
}

// Whatever comes, it ends and does not break
func TestHereStrange(t *testing.T) {
	hello := "RFB 003.008\n\x01\x01"
	kinds := "\x02\x00\x00\x01\x00\x00\x00\x10"
	r := rand.New(rand.NewPCG(3, 4))
	some := []string{"", "RFB 003.003\n", "RFB 003.008\n\x02", hello + "\x07", hello + "\x03\x00", hello + "\x03\x01\x00\x00\x00\x00\x00\x10\x00\x10",
		hello + "\x02\x00\xff\xff", hello + "\x06\x00\x00\x00\xff\xff\xff\xff", hello + "\x00" + strings.Repeat("\x01", 19)}
	for range 300 {
		b := make([]byte, r.IntN(60))
		for i := range b {
			b[i] = byte(r.IntN(8))
		}
		some = append(some, hello+kinds+string(b))
	}
	for _, s := range some {
		a, b := net.Pipe()
		done := make(chan error, 1)
		h := &Here{W: 70, H: 70, Look: func([]uint32) error { return nil }, Point: func(int, int, byte) {}, Key: func(uint32, bool) {}}
		go func() { done <- h.Serve(context.Background(), a, a) }()
		go io.Copy(io.Discard, b)
		b.SetWriteDeadline(time.Now().Add(time.Second))
		io.Copy(b, bytes.NewReader([]byte(s)))
		b.Close()
		select {
		case err := <-done:
			if err == nil {
				t.Fatalf("%q ends without a reason", s)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%q never ends", s)
		}
	}
}

func BenchmarkPack(b *testing.B) {
	p := newPacker(1280, 800)
	for i := range p.now {
		p.now[i] = uint32(i%7) * 0x203040
	}
	for b.Loop() {
		p.now[1000]++
		if _, err := p.pack(true); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(len(p.out)), "bytes")
}
