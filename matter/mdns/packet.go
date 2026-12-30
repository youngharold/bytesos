// SPDX-License-Identifier: GPL-2.0-only

package mdns

import (
	"encoding/binary"
	"errors"
	"net/netip"
	"strings"
)

// The form of DNS packets (RFC 1035). They come from anybody in the network, so
// every length is checked and nothing can make the reader go round in circles.

const (
	typeA    = 1
	typePTR  = 12
	typeTXT  = 16
	typeAAAA = 28
	typeSRV  = 33

	classIN      = 1
	maxQuestions = 30
	maxRecords   = 512
)

// Inside this package a name is its labels with a zero byte between them,
// because a label like "Lamp No. 3" may hold dots itself.
const dot = "\x00"

func split(name string) string {
	name = strings.Trim(name, ".")
	if !strings.HasSuffix(name, ".local") {
		name += ".local"
	}
	return strings.ReplaceAll(name, ".", dot)
}

func join(label string) string { return strings.ReplaceAll(label, dot, "") }
func show(name string) string  { return strings.ToValidUTF8(strings.ReplaceAll(name, dot, "."), "?") }
func lower(name string) string { return strings.ToLower(name) }

func label(name string) string {
	first, _, _ := strings.Cut(name, dot)
	return strings.ToValidUTF8(first, "?")
}

type question struct {
	name string
	kind uint16
}

type record struct {
	name   string
	kind   uint16
	target string // PTR, SRV
	port   uint16
	text   []string
	addr   netip.Addr
}

var errPacket = errors.New("mdns: malformed packet")

func pack(questions []question) []byte {
	b := make([]byte, 12)
	n := 0
	for _, q := range questions {
		name, err := packName(q.name)
		if err != nil || n == maxQuestions {
			continue
		}
		n++
		b = append(b, name...)
		b = binary.BigEndian.AppendUint16(b, q.kind)
		b = binary.BigEndian.AppendUint16(b, classIN)
	}
	binary.BigEndian.PutUint16(b[4:], uint16(n))
	return b
}

func packName(name string) ([]byte, error) {
	var b []byte
	for _, l := range strings.Split(name, dot) {
		if len(l) == 0 || len(l) > 63 {
			return nil, errPacket
		}
		b = append(append(b, byte(len(l))), l...)
	}
	if len(b) > 254 {
		return nil, errPacket
	}
	return append(b, 0), nil
}

// readName reads a name that begins at from and returns where the packet goes
// on behind it. A name may end in a jump to an earlier place; as every jump must
// go further to the front than the one before, there is an end.
func readName(p []byte, from int) (name string, next int, err error) {
	var labels []string
	at, limit, size := from, from, 0
	for {
		if at >= len(p) {
			return "", 0, errPacket
		}
		n := int(p[at])
		switch {
		case n == 0:
			if next == 0 {
				next = at + 1
			}
			return strings.Join(labels, dot), next, nil
		case n < 64:
			if size += n + 1; at+1+n > len(p) || size > 254 {
				return "", 0, errPacket
			}
			l := string(p[at+1 : at+1+n])
			if strings.Contains(l, dot) {
				return "", 0, errPacket
			}
			labels = append(labels, l)
			at += 1 + n
		case n >= 0xc0:
			if at+2 > len(p) {
				return "", 0, errPacket
			}
			if next == 0 {
				next = at + 2
			}
			to := n&0x3f<<8 | int(p[at+1])
			if to >= limit {
				return "", 0, errPacket
			}
			at, limit = to, to
		default:
			return "", 0, errPacket
		}
	}
}

func unpack(p []byte) ([]record, error) {
	if len(p) < 12 || p[2]&0xf8 != 0x80 { // only answers
		return nil, errPacket
	}
	count := func(at int) int { return int(binary.BigEndian.Uint16(p[at:])) }
	at := 12
	for range count(4) {
		_, next, err := readName(p, at)
		if err != nil || next+4 > len(p) {
			return nil, errPacket
		}
		at = next + 4
	}
	var list []record
	for range min(count(6)+count(8)+count(10), maxRecords) {
		name, next, err := readName(p, at)
		if err != nil || next+10 > len(p) {
			return nil, errPacket
		}
		size := int(binary.BigEndian.Uint16(p[next+8:]))
		body := next + 10
		if at = body + size; at > len(p) {
			return nil, errPacket
		}
		kind := binary.BigEndian.Uint16(p[next:])
		class := binary.BigEndian.Uint16(p[next+2:]) & 0x7fff // the upper bit only concerns caches
		gone := binary.BigEndian.Uint32(p[next+4:]) == 0      // the device says goodbye
		if class != classIN || gone {
			continue
		}
		if r, ok := readRecord(p[:at], kind, body); ok {
			r.name = name
			list = append(list, r)
		}
	}
	return list, nil
}

// readRecord reads the body of a record, which fills p from body to its end.
func readRecord(p []byte, kind uint16, body int) (r record, ok bool) {
	r.kind = kind
	var err error
	b := p[body:]
	switch kind {
	case typePTR:
		r.target, _, err = readName(p, body)
	case typeSRV:
		if len(b) < 7 {
			return r, false
		}
		r.port = binary.BigEndian.Uint16(b[4:])
		r.target, _, err = readName(p, body+6)
	case typeTXT:
		for len(b) > 0 {
			n := int(b[0])
			if n+1 > len(b) {
				return r, false
			}
			r.text = append(r.text, string(b[1:1+n]))
			b = b[1+n:]
		}
	case typeA, typeAAAA:
		r.addr, ok = netip.AddrFromSlice(b)
		return r, ok && r.addr.Is4() == (kind == typeA)
	default:
		return r, false
	}
	return r, err == nil
}
