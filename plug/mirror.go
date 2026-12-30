// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"

	"bytesos/door"
	"bytesos/view"
)

// The phone on the cable can be the screen, the keyboard and the mouse of this computer. That is
// for a laptop whose display is broken, and for a computer that never had one.
//
// The phone is its keyboard on this cable anyway, so a person who holds it can do no more there
// than before, only see what they do. Home cannot come this way: the phone has no such line in the
// list of what it hands on, and the doors on every other network do not have this place at all.

// mirror is that place. Nothing else that the door has goes through it
type mirror struct {
	d    *doorway
	show func(ctx context.Context, c net.Conn, r io.Reader) error

	mu   sync.Mutex
	end  context.CancelFunc // the visitor who is here now
	gone chan struct{}      // closed when they have left
}

// on puts it in front of the door on the cable. When ctx ends, so does the picture.
func (m *mirror) on(ctx context.Context, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/screen" {
			next.ServeHTTP(w, r)
			return
		}
		switch h, ok := w.(http.Hijacker); {
		case !m.d.first(door.Other(r.TLS)):
			http.Error(w, "another phone was here first", http.StatusForbidden)
		case r.Method != http.MethodGet || r.Header.Get("Upgrade") != "rfb" || !ok:
			http.Error(w, "this is only for a picture", http.StatusBadRequest)
		default:
			c, b, err := h.Hijack()
			if err != nil {
				return
			}
			defer c.Close()
			ctx, left := m.next(ctx)
			defer left()
			if _, err := io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: rfb\r\n\r\n"); err == nil {
				m.show(ctx, c, b.Reader)
			}
		}
	})
}

// next is for a new visitor. The one before goes: it is the same phone, whose cable was loose
func (m *mirror) next(ctx context.Context) (context.Context, func()) {
	ctx, end := context.WithCancel(ctx)
	gone := make(chan struct{})
	m.mu.Lock()
	before, was := m.end, m.gone
	m.end, m.gone = end, gone
	m.mu.Unlock()
	if before != nil {
		before()
		<-was
	}
	return ctx, sync.OnceFunc(func() { end(); close(gone) })
}

// hands turn what comes from the phone into what a keyboard and a touch screen would have said
type hands struct {
	w, h  int
	typed func([]byte)
	touch func(touch)
	old   func() bool // the picture there is older than what stands here now
	down  bool
	void  bool            // the finger that is down does nothing
	with  map[uint32]bool // Ctrl and the like, as long as they are held
}

func (h *hands) point(x, y int, buttons byte) {
	t := touch{X: (2*x + 1) * 65536 / (2 * h.w), Y: (2*y + 1) * 65536 / (2 * h.h)}
	if down := buttons&view.Left != 0; down != h.down {
		if h.down = down; down { // on an old picture they cannot have meant what stands here now
			h.void = h.old != nil && h.old()
		}
		if h.void { // also when it goes up again
			return
		}
		if t.Kind = "up"; down {
			t.Kind = "down"
		}
		h.touch(t)
	}
}

// The numbers are those of X11
func (h *hands) key(sym uint32, down bool) {
	if sym >= 0xffe3 && sym <= 0xffee { // Ctrl, Alt and the like. A letter with one of them is no letter
		if h.with == nil {
			h.with = map[uint32]bool{}
		}
		if h.with[sym] = down; !down {
			delete(h.with, sym)
		}
		return
	}
	if s := says(sym); down && s != "" && len(h.with) == 0 && (h.old == nil || !h.old()) {
		h.typed([]byte(s))
	}
}

func says(sym uint32) string {
	if sym >= ' ' && sym <= '~' {
		return string(rune(sym))
	}
	return map[uint32]string{0xff08: "\x7f", 0xff09: "\t", 0xff0d: "\r", 0xff1b: escape, 0xff51: "\x1b[D", 0xff52: "\x1b[A", 0xff53: "\x1b[C", 0xff54: "\x1b[B",
		0xff50: "\x1b[1~", 0xff57: "\x1b[4~", 0xff55: "\x1b[5~", 0xff56: "\x1b[6~", 0xffff: "\x1b[3~"}[sym]
}

// points is how a picture lies in the memory of the screen
type points struct {
	w, h    int
	line    int       // bytes from one line to the next
	bytes   int       // for one point
	x, y    int       // of the part that is shown
	r, g, b [2]uint32 // where each colour begins, and how many bits it has
}

func (p *points) check() error {
	ok := p.w > 0 && p.h > 0 && p.w <= 8192 && p.h <= 8192 && p.bytes >= 2 && p.bytes <= 4 && p.x >= 0 && p.y >= 0 && p.y <= 1<<16 && p.line >= (p.x+p.w)*p.bytes && p.line <= 1<<17
	for _, c := range [][2]uint32{p.r, p.g, p.b} {
		ok = ok && c[1] >= 1 && c[1] <= 8 && c[0]+c[1] <= uint32(8*p.bytes)
	}
	if !ok {
		return errors.New("this screen is of a kind that I cannot show elsewhere")
	}
	return nil
}

func (p *points) size() int { return p.line * p.h }

// read makes 0xRRGGBB of it
func (p *points) read(b []byte, pix []uint32) {
	plain := p.bytes == 4 && p.r == [2]uint32{16, 8} && p.g == [2]uint32{8, 8} && p.b == [2]uint32{0, 8}
	part := func(v uint32, c [2]uint32) uint32 { // the largest one is 255, however many bits it has
		most := uint32(1)<<c[1] - 1
		return (v >> c[0] & most) * 255 / most
	}
	for y := range p.h {
		from, to := b[y*p.line+p.x*p.bytes:][:p.w*p.bytes], pix[y*p.w:][:p.w]
		for x := range to {
			var v uint32
			switch p.bytes {
			case 4:
				v = binary.LittleEndian.Uint32(from[4*x:])
			case 3:
				v = uint32(from[3*x]) | uint32(from[3*x+1])<<8 | uint32(from[3*x+2])<<16
			case 2:
				v = uint32(binary.LittleEndian.Uint16(from[2*x:]))
			}
			if plain {
				to[x] = v & 0xffffff
			} else {
				to[x] = part(v, p.r)<<16 | part(v, p.g)<<8 | part(v, p.b)
			}
		}
	}
}
