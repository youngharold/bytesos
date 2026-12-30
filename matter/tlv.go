// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"encoding/binary"
	"errors"
	"unicode/utf8"
)

// Everything Matter says is written in TLV: a control byte, a tag, a value.
// The reader makes a tree of it. The bytes come from the network, so depth and
// number of elements are limited and every length is checked before use.

type kind uint8

const (
	kindNone kind = iota // what get returns for something that is not there
	kindInt
	kindUint
	kindBool
	kindFloat
	kindText
	kindBytes
	kindNull
	kindStruct
	kindArray
	kindList
)

const (
	noTag    = -1 // members of an array
	otherTag = -2 // tags with a profile: allowed, but nothing here uses them

	tlvDepth    = 12
	tlvElements = 4096
)

type element struct {
	tag  int
	kind kind
	num  uint64 // kindUint, kindBool, and kindInt as two's complement
	data []byte // kindText, kindBytes; part of the message, not a copy
	kids []element
}

var errTLV = errors.New("malformed TLV")

// readTLV reads exactly one element that fills all of b.
func readTLV(b []byte) (element, error) {
	r := tlvReader{b: b, left: tlvElements}
	e, end, err := r.element(0)
	if err != nil {
		return element{}, err
	}
	if end || len(r.b) != 0 {
		return element{}, errTLV
	}
	return e, nil
}

type tlvReader struct {
	b    []byte
	left int
}

func (r *tlvReader) take(n uint64) ([]byte, error) {
	if n > uint64(len(r.b)) {
		return nil, errTLV
	}
	b := r.b[:n:n]
	r.b = r.b[n:]
	return b, nil
}

// number reads a little-endian number of 1, 2, 4 or 8 bytes.
func (r *tlvReader) number(size uint64) (uint64, error) {
	b, err := r.take(size)
	if err != nil {
		return 0, err
	}
	var full [8]byte
	copy(full[:], b)
	return binary.LittleEndian.Uint64(full[:]), nil
}

func (r *tlvReader) tag(control byte) (int, error) {
	switch control >> 5 {
	case 0:
		return noTag, nil
	case 1:
		n, err := r.number(1)
		return int(n), err
	default:
		size := [8]uint64{2: 2, 3: 4, 4: 2, 5: 4, 6: 6, 7: 8}[control>>5]
		_, err := r.take(size)
		return otherTag, err
	}
}

// element reads one element; end is true if it was the end of a container.
func (r *tlvReader) element(depth int) (e element, end bool, err error) {
	if r.left--; r.left < 0 || depth > tlvDepth {
		return e, false, errTLV
	}
	c, err := r.take(1)
	if err != nil {
		return e, false, err
	}
	control := c[0]
	if control == 0x18 {
		return e, true, nil
	}
	if e.tag, err = r.tag(control); err != nil {
		return e, false, err
	}
	size := uint64(1) << (control & 3)
	switch t := control & 0x1f; {
	case t <= 0x03:
		e.kind = kindInt
		e.num, err = r.number(size)
		shift := 64 - 8*size
		e.num = uint64(int64(e.num<<shift) >> shift)
	case t <= 0x07:
		e.kind = kindUint
		e.num, err = r.number(size)
	case t <= 0x09:
		e.kind, e.num = kindBool, uint64(t&1)
	case t <= 0x0b:
		e.kind = kindFloat // the value is of no use here
		_, err = r.take(4 << (t & 1))
	case t <= 0x13:
		e.kind = kindText
		if t >= 0x10 {
			e.kind = kindBytes
		}
		var n uint64
		if n, err = r.number(size); err == nil {
			e.data, err = r.take(n)
		}
		if e.kind == kindText && !utf8.Valid(e.data) {
			err = errTLV
		}
	case t == 0x14:
		e.kind = kindNull
	case t <= 0x17:
		e.kind = kindStruct + kind(t-0x15)
		e.kids, err = r.members(e.kind, depth)
	default:
		err = errTLV
	}
	return e, false, err
}

func (r *tlvReader) members(in kind, depth int) ([]element, error) {
	var kids []element
	for {
		e, end, err := r.element(depth + 1)
		if err != nil {
			return nil, err
		}
		if end {
			return kids, nil
		}
		if in == kindStruct && e.tag == noTag || in == kindArray && e.tag != noTag {
			return nil, errTLV
		}
		kids = append(kids, e)
	}
}

// get returns the member with this tag. If there is none, the result has
// kindNone, and asking it for more gives kindNone again.
func (e element) get(tag int) element {
	for _, k := range e.kids {
		if k.tag == tag {
			return k
		}
	}
	return element{}
}

// uint returns a number that is not negative and not above max.
func (e element) uint(max uint64) (uint64, bool) {
	ok := e.kind == kindUint || e.kind == kindInt && int64(e.num) >= 0
	if !ok || e.num > max {
		return 0, false
	}
	return e.num, true
}

func (e element) bytes(min, max int) ([]byte, bool) {
	if e.kind != kindBytes || len(e.data) < min || len(e.data) > max {
		return nil, false
	}
	return e.data, true
}

func (e element) isTrue() bool { return e.kind == kindBool && e.num == 1 }

// tlvWriter writes in the shortest form, as the standard wants it for
// everything that is signed.
type tlvWriter struct{ b []byte }

func (w *tlvWriter) head(tag int, t byte) {
	if tag == noTag {
		w.b = append(w.b, t)
		return
	}
	w.b = append(w.b, 0x20|t, byte(tag))
}

func (w *tlvWriter) sized(tag int, t byte, v uint64) {
	switch {
	case v <= 0xff:
		w.head(tag, t)
		w.b = append(w.b, byte(v))
	case v <= 0xffff:
		w.head(tag, t|1)
		w.b = binary.LittleEndian.AppendUint16(w.b, uint16(v))
	case v <= 0xffffffff:
		w.head(tag, t|2)
		w.b = binary.LittleEndian.AppendUint32(w.b, uint32(v))
	default:
		w.head(tag, t|3)
		w.b = binary.LittleEndian.AppendUint64(w.b, v)
	}
}

func (w *tlvWriter) uint(tag int, v uint64) { w.sized(tag, 0x04, v) }
func (w *tlvWriter) null(tag int)           { w.head(tag, 0x14) }
func (w *tlvWriter) open(tag int, k kind)   { w.head(tag, 0x15+byte(k-kindStruct)) }
func (w *tlvWriter) close()                 { w.b = append(w.b, 0x18) }

func (w *tlvWriter) bool(tag int, v bool) {
	if v {
		w.head(tag, 0x09)
	} else {
		w.head(tag, 0x08)
	}
}

func (w *tlvWriter) bytes(tag int, v []byte) {
	w.sized(tag, 0x10, uint64(len(v)))
	w.b = append(w.b, v...)
}

func (w *tlvWriter) text(tag int, v string) {
	w.sized(tag, 0x0c, uint64(len(v)))
	w.b = append(w.b, v...)
}
