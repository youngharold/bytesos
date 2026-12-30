// SPDX-License-Identifier: GPL-2.0-only
package tv

import (
	"encoding/binary"
	"io"
	"net"
	"time"
)

// Google's TVs speak in protocol buffers. This is as much of them as a remote control needs: numbers, and
// pieces with more of the same in them. Each message has its length in front.

const mostPacket = 64 << 10

type packet []byte

// num adds a number to it
func (p packet) num(field int, n uint64) packet {
	return binary.AppendUvarint(binary.AppendUvarint(p, uint64(field)<<3), n)
}

// part adds a piece to it
func (p packet) part(field int, b []byte) packet {
	p = binary.AppendUvarint(p, uint64(field)<<3|2)
	return append(binary.AppendUvarint(p, uint64(len(b))), b...)
}

// open takes one apart: the last number and the last piece of each field. ok is false when it is broken
func (p packet) open() (nums map[int]uint64, parts map[int]packet, ok bool) {
	nums, parts = map[int]uint64{}, map[int]packet{}
	for len(p) > 0 {
		tag, n := binary.Uvarint(p)
		if n <= 0 || tag>>3 == 0 || tag>>3 > 1<<20 {
			return nil, nil, false
		}
		p = p[n:]
		field := int(tag >> 3)
		switch tag & 7 {
		case 0:
			v, n := binary.Uvarint(p)
			if n <= 0 {
				return nil, nil, false
			}
			nums[field], p = v, p[n:]
		case 2:
			v, n := binary.Uvarint(p)
			if n <= 0 || v > uint64(len(p)-n) {
				return nil, nil, false
			}
			parts[field], p = p[n:n+int(v)], p[n+int(v):]
		case 1, 5: // numbers of a fixed size, which nobody here needs
			size := map[uint64]int{1: 8, 5: 4}[tag&7]
			if len(p) < size {
				return nil, nil, false
			}
			p = p[size:]
		default:
			return nil, nil, false
		}
	}
	return nums, parts, true
}

func sendPacket(c net.Conn, p packet) error {
	c.SetWriteDeadline(time.Now().Add(patience))
	if _, err := c.Write(append(binary.AppendUvarint(nil, uint64(len(p))), p...)); err != nil {
		return whyNot(err)
	}
	return nil
}

// readPacket reads one, a byte at a time as long as it is the length
func readPacket(c io.Reader) (packet, error) {
	var size uint64
	for i := 0; ; i++ {
		var b [1]byte
		if _, err := io.ReadFull(c, b[:]); err != nil {
			return nil, whyNot(err)
		}
		size |= uint64(b[0]&0x7f) << (7 * i)
		if b[0]&0x80 == 0 {
			break
		}
		if i == 3 {
			return nil, ErrOdd
		}
	}
	if size > mostPacket {
		return nil, ErrOdd
	}
	p := make(packet, size)
	if _, err := io.ReadFull(c, p); err != nil {
		return nil, whyNot(err)
	}
	return p, nil
}
