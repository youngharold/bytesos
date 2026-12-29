// SPDX-License-Identifier: GPL-2.0-only
package view

import (
	"bufio"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"image"
	"io"
	"sync"
)

// unpacker unpacks one stream that goes on from one part of the picture to the next. What is
// left over of a part belongs to the one after it.
type unpacker struct {
	in  []byte
	out *bufio.Reader // asks for more only when it has nothing left, so it never goes too far
}

var errShort = errors.New("a part of its picture is damaged")

func (z *unpacker) Read(b []byte) (int, error) {
	if len(z.in) == 0 {
		return 0, errShort // what is there has to be enough
	}
	n := copy(b, z.in)
	z.in = z.in[n:]
	return n, nil
}

// ReadByte is there so that nobody reads ahead
func (z *unpacker) ReadByte() (byte, error) {
	if len(z.in) == 0 {
		return 0, errShort
	}
	b := z.in[0]
	z.in = z.in[1:]
	return b, nil
}

func (z *unpacker) full(b []byte) error {
	if z.out == nil {
		r, err := zlib.NewReader(z)
		if err != nil {
			return errShort
		}
		z.out = bufio.NewReaderSize(r, 16<<10)
	}
	if _, err := io.ReadFull(z.out, b); err != nil {
		return errShort
	}
	return nil
}

func (z *unpacker) byte() (byte, error) {
	b, err := z.out.ReadByte()
	if err != nil {
		return 0, errShort
	}
	return b, nil
}

const tile = 64

var tiles = sync.Pool{New: func() any { return new([tile * tile * 3]byte) }}

// zrle takes a part that comes in tiles. Each one is a single colour, a few colours, or runs of
// the same colour, whatever is shortest, and all of it is packed.
func (v *View) zrle(r image.Rectangle) error {
	b, err := v.take(4)
	if err != nil {
		return err
	}
	n := int64(binary.BigEndian.Uint32(b))
	if n > int64(4*r.Dx()*r.Dy()+r.Dx()*r.Dy()/8+64<<10) || len(v.z.in) > 64<<10 { // more than the bare points
		return errStrange
	}
	in := make([]byte, len(v.z.in)+int(n))
	copy(in, v.z.in)
	if _, err := io.ReadFull(v.r, in[len(v.z.in):]); err != nil {
		return err
	}
	v.z.in = in
	for y := r.Min.Y; y < r.Max.Y; y += tile { // whoever draws does not have to wait for all of it
		if err := v.tiles(r, y); err != nil {
			return err
		}
	}
	return nil
}

func (v *View) tiles(r image.Rectangle, y int) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	for x := r.Min.X; x < r.Max.X; x += tile {
		if err := v.tile(x, y, min(tile, r.Max.X-x), min(tile, r.Max.Y-y)); err != nil {
			return err
		}
	}
	return nil
}

func colour(b []byte) uint32 {
	return 0xff000000 | uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16
}

func (v *View) tile(x, y, w, h int) error {
	z := &v.z
	var first [1]byte
	if err := z.full(first[:]); err != nil {
		return err
	}
	kind := first[0]
	var few [128]uint32
	n := int(kind)
	if kind >= 128 {
		n = int(kind) - 128
	}
	buf := tiles.Get().(*[tile * tile * 3]byte)
	defer tiles.Put(buf)
	if n > 0 && (kind <= 16 || kind >= 130) {
		if err := z.full(buf[:3*n]); err != nil {
			return err
		}
		for i := range n {
			few[i] = colour(buf[3*i:])
		}
	}
	line := func(i int) []uint32 { return v.pix[(y+i)*v.w+x:][:w] }
	switch {
	case kind == 0:
		if err := z.full(buf[:3*w*h]); err != nil {
			return err
		}
		for i := range h {
			for k, l := 0, line(i); k < w; k++ {
				l[k] = colour(buf[3*(i*w+k):])
			}
		}
	case kind == 1:
		fill(line(0), few[0])
		for i := 1; i < h; i++ {
			copy(line(i), line(0))
		}
	case kind <= 16:
		bits := 4
		if n == 2 {
			bits = 1
		} else if n <= 4 {
			bits = 2
		}
		each := (w*bits + 7) / 8
		if err := z.full(buf[:each*h]); err != nil {
			return err
		}
		for i := range h {
			for k, l := 0, line(i); k < w; k++ {
				at := k * bits
				which := buf[i*each+at/8] >> (8 - bits - at%8) & (1<<bits - 1)
				l[k] = 0xff000000 | few[which] // more than there are is black
			}
		}
	case kind == 128, kind >= 130:
		for at := 0; at < w*h; {
			var k uint32
			run := 1
			if kind == 128 {
				b, err := z.out.Peek(3)
				if err != nil {
					return errShort
				}
				k = colour(b)
				z.out.Discard(3)
			} else {
				b, err := z.byte()
				if err != nil {
					return err
				}
				if k = few[b&127]; b < 128 {
					v.pix[(y+at/w)*v.w+x+at%w] = k
					at++
					continue
				}
			}
			for {
				b, err := z.byte()
				if err != nil {
					return err
				}
				if run += int(b); b < 255 {
					break
				}
				if run > w*h {
					return errStrange
				}
			}
			if run > w*h-at {
				return errStrange
			}
			for run > 0 {
				from := at % w
				n := min(run, w-from)
				fill(v.pix[(y+at/w)*v.w+x+from:][:n], k)
				at, run = at+n, run-n
			}
		}
	default:
		return errStrange
	}
	return nil
}

func fill(l []uint32, k uint32) {
	for i := range l {
		l[i] = k
	}
}
