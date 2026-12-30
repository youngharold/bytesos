// SPDX-License-Identifier: GPL-2.0-only

package view

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"net"
	"slices"
	"sync/atomic"
	"time"
)

// Here is a screen of our own that somebody else may see and work at. It speaks to one
// visitor, a View like the one in this package: 32 bits for a point, and pictures as ZRLE.
// Who may come in is not its business. That has to be clear before.
type Here struct {
	Name  string
	W, H  int
	Look  func(pix []uint32) error // all of it, as 0xRRGGBB
	Point func(x, y int, buttons byte)
	Key   func(sym uint32, down bool)

	seen atomic.Int64 // when the picture was taken that the visitor has
}

const (
	often   = 50 * time.Millisecond  // it looks this often whether something has changed
	seldom  = 200 * time.Millisecond // or this often, when nothing has for a while
	aWhile  = 5 * time.Second
	hardly  = 15 * time.Millisecond // after a key or a finger
	atRest  = 3                     // it rests for so many times as long as a look takes
	mostSay = 1 << 20               // of a text that somebody has copied there. We do not want it
)

// Serve ends when the visitor goes, or with ctx. r reads from c, and may hold something already.
func (h *Here) Serve(ctx context.Context, c net.Conn, r io.Reader) error {
	if h.W < 1 || h.H < 1 || h.W > mostSide || h.H > mostSide || h.W*h.H > mostPoints {
		return errors.New("a screen of this size cannot be shown elsewhere")
	}
	ctx, end := context.WithCancelCause(ctx)
	defer end(nil)
	defer context.AfterFunc(ctx, func() { c.Close() })()
	defer c.Close()
	if err := h.greet(c, r); err != nil {
		return Plain(err)
	}
	wants, hurry := make(chan bool, 2), make(chan bool, 1)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		end(h.listen(ctx, c, r, wants, hurry))
	}()
	defer func() { // what is still on its way was meant for this visit, and not for what comes after it
		end(nil)
		c.Close()
		<-gone
	}()
	p, looked := newPacker(h.W, h.H), int64(0)
	for {
		var all bool
		select {
		case all = <-wants:
			h.seen.Store(looked) // it asks when it has shown the one before, see Ahead
		case <-ctx.Done():
			return Plain(context.Cause(ctx))
		}
		for quiet := time.Now(); ; {
			from := time.Now()
			if err := h.Look(p.now); err != nil {
				return err
			}
			took := time.Since(from)
			b, err := p.pack(all)
			if err != nil {
				return err
			}
			if looked = from.UnixNano(); b != nil {
				c.SetWriteDeadline(time.Now().Add(patience))
				if _, err := c.Write(b); err != nil {
					return Plain(err)
				}
				break
			}
			h.seen.Store(looked)
			d := often
			if time.Since(quiet) > aWhile {
				d = seldom
			}
			select {
			case all = <-wants: // it has thought about it again, and wants all of it
			case <-hurry:
				quiet = time.Now()
				time.Sleep(hardly) // what it does is not on the screen yet
			case <-time.After(max(d, atRest*took)):
			case <-ctx.Done():
				return Plain(context.Cause(ctx))
			}
		}
	}
}

// Seen says from when the picture is that the visitor has in front of them
func (h *Here) Seen() time.Time { return time.Unix(0, h.seen.Load()) }

func (h *Here) greet(c net.Conn, r io.Reader) error {
	c.SetDeadline(time.Now().Add(patience))
	defer c.SetDeadline(time.Time{})
	b := make([]byte, 12)
	if _, err := io.WriteString(c, "RFB 003.008\n"); err != nil {
		return err
	}
	if _, err := io.ReadFull(r, b); err != nil {
		return err
	}
	if string(b) != "RFB 003.008\n" {
		return errStrange
	}
	if _, err := c.Write([]byte{1, 1}); err != nil { // one way in, and it asks nothing
		return err
	}
	if _, err := io.ReadFull(r, b[:1]); err != nil {
		return err
	}
	if b[0] != 1 {
		return errStrange
	}
	if _, err := c.Write([]byte{0, 0, 0, 0}); err != nil {
		return err
	}
	if _, err := io.ReadFull(r, b[:1]); err != nil { // whether others may look too. There are none
		return err
	}
	o := binary.BigEndian.AppendUint16(nil, uint16(h.W))
	o = append(binary.BigEndian.AppendUint16(o, uint16(h.H)), points...)
	o = append(binary.BigEndian.AppendUint32(o, uint32(len(h.Name))), h.Name...)
	_, err := c.Write(o)
	return err
}

// points is how each of them is written: 32 bits, blue first
var points = []byte{32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0, 0, 0, 0}

func (h *Here) listen(ctx context.Context, c net.Conn, r io.Reader, wants, hurry chan bool) error {
	b, known := make([]byte, 20), false
	soon := func() {
		select {
		case hurry <- true:
		default:
		}
	}
	for {
		c.SetReadDeadline(time.Time{})
		if _, err := io.ReadFull(r, b[:1]); err != nil {
			return err
		}
		c.SetReadDeadline(time.Now().Add(patience))
		n, ok := map[byte]int{0: 19, 2: 3, 3: 9, 4: 7, 5: 5, 6: 7}[b[0]]
		if !ok {
			return errStrange
		}
		if _, err := io.ReadFull(r, b[1:1+n]); err != nil {
			return err
		}
		switch b[0] {
		case 0:
			if !bytes.Equal(b[4:17], points[:13]) {
				return errors.New("it wants another kind of picture than I can make")
			}
		case 2:
			all := make([]byte, 4*int(binary.BigEndian.Uint16(b[2:])))
			if _, err := io.ReadFull(r, all); err != nil {
				return err
			}
			for known = false; len(all) > 0; all = all[4:] {
				known = known || binary.BigEndian.Uint32(all) == asZRLE
			}
		case 3: // it wants a picture. Of a part, it gets everything
			if !known {
				return errors.New("it does not know how my pictures are packed")
			}
			select {
			case wants <- b[1] == 0:
			case <-ctx.Done():
				return context.Cause(ctx)
			}
		case 4:
			if h.Key != nil && ctx.Err() == nil {
				h.Key(binary.BigEndian.Uint32(b[4:]), b[1] != 0)
				soon()
			}
		case 5:
			if x, y := int(binary.BigEndian.Uint16(b[2:])), int(binary.BigEndian.Uint16(b[4:])); h.Point != nil && ctx.Err() == nil {
				h.Point(min(x, h.W-1), min(y, h.H-1), b[1])
				soon()
			}
		case 6:
			n := binary.BigEndian.Uint32(b[4:])
			if n > mostSay {
				return errStrange
			}
			if _, err := io.CopyN(io.Discard, r, int64(n)); err != nil {
				return err
			}
		}
	}
}

// packer knows what the visitor has seen, and makes a message of what is different now
type packer struct {
	w, h     int
	was, now []uint32
	first    bool
	in       bytes.Buffer
	z        *zlib.Writer
	out      []byte
	row      [1 + tile*tile*3]byte
}

func newPacker(w, h int) *packer {
	p := &packer{w: w, h: h, was: make([]uint32, w*h), now: make([]uint32, w*h), first: true}
	p.z, _ = zlib.NewWriterLevel(&p.in, zlib.BestSpeed) // one for all of the pictures, that is how they are read
	return p
}

// changed is in rows of tiles, each from the first to the last one that is different
func (p *packer) changed(all bool) (rs []image.Rectangle) {
	for y := 0; y < p.h; y += tile {
		to := min(p.h, y+tile)
		if all {
			rs = append(rs, image.Rect(0, y, p.w, to))
			continue
		}
		left, right := p.w, 0
		for i := y; i < to; i++ {
			was, now := p.was[i*p.w:][:p.w], p.now[i*p.w:][:p.w]
			if slices.Equal(was, now) {
				continue
			}
			a, b := 0, p.w
			for a < left && was[a] == now[a] {
				a++
			}
			for b > right && was[b-1] == now[b-1] {
				b--
			}
			left, right = min(left, a), max(right, b)
		}
		if left < right {
			rs = append(rs, image.Rect(left/tile*tile, y, min(p.w, (right+tile-1)/tile*tile), to))
		}
	}
	return
}

// pack is nil when nothing is different
func (p *packer) pack(all bool) ([]byte, error) {
	rs := p.changed(all || p.first)
	if len(rs) == 0 {
		return nil, nil
	}
	p.first = false
	p.out = binary.BigEndian.AppendUint16(append(p.out[:0], 0, 0), uint16(len(rs)))
	for _, r := range rs {
		p.in.Reset()
		for x := r.Min.X; x < r.Max.X; x += tile {
			if _, err := p.z.Write(p.tile(x, r.Min.Y, min(tile, r.Max.X-x), r.Dy())); err != nil {
				return nil, err
			}
		}
		if err := p.z.Flush(); err != nil {
			return nil, err
		}
		for _, n := range []int{r.Min.X, r.Min.Y, r.Dx(), r.Dy()} {
			p.out = binary.BigEndian.AppendUint16(p.out, uint16(n))
		}
		p.out = binary.BigEndian.AppendUint32(p.out, asZRLE)
		p.out = binary.BigEndian.AppendUint32(p.out, uint32(p.in.Len()))
		p.out = append(p.out, p.in.Bytes()...)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			copy(p.was[y*p.w+r.Min.X:y*p.w+r.Max.X], p.now[y*p.w+r.Min.X:])
		}
	}
	return p.out, nil
}

// tile is valid until the next one. Up to 16 colours go as a list and numbers, more as they are
func (p *packer) tile(x, y, w, h int) []byte {
	var few [16]uint32
	n, last := 0, 0
count:
	for i := range h {
		for _, k := range p.now[(y+i)*p.w+x:][:w] {
			if k &= 0xffffff; n > 0 && few[last] == k {
				continue
			}
			for last = 0; last < n && few[last] != k; last++ {
			}
			if last == n {
				if n++; n > len(few) {
					break count
				}
				few[last] = k
			}
		}
	}
	b := p.row[:0]
	put := func(k uint32) { b = append(b, byte(k), byte(k>>8), byte(k>>16)) }
	if n > len(few) {
		b = append(b, 0)
		for i := range h {
			for _, k := range p.now[(y+i)*p.w+x:][:w] {
				put(k)
			}
		}
		return b
	}
	b = append(b, byte(n))
	for _, k := range few[:n] {
		put(k)
	}
	if n == 1 {
		return b
	}
	bits := 4
	if n == 2 {
		bits = 1
	} else if n <= 4 {
		bits = 2
	}
	last = 0
	for i := range h {
		at, some := 0, byte(0)
		for _, k := range p.now[(y+i)*p.w+x:][:w] {
			if k &= 0xffffff; few[last] != k {
				for last = 0; few[last] != k; last++ {
				}
			}
			some |= byte(last) << (8 - bits - at)
			if at += bits; at == 8 {
				b, at, some = append(b, some), 0, 0
			}
		}
		if at > 0 {
			b = append(b, some)
		}
	}
	return b
}
