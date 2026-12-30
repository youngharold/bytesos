// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"encoding/binary"
	"errors"
)

// A packet is a header that everybody can read and a message inside, which is
// encrypted as soon as there is a session.

const (
	flagSource = 0x04
	destNode   = 0x01

	packetLimit = 1280 // what fits through every network without being cut
)

var errPacket = errors.New("malformed packet")

type header struct {
	session   uint16 // 0 = no session yet
	security  byte
	counter   uint32
	source    uint64
	dest      uint64
	hasSource bool
	hasDest   bool
}

func (h header) bytes() []byte {
	b := []byte{0}
	b = binary.LittleEndian.AppendUint16(b, h.session)
	b = append(b, h.security)
	b = binary.LittleEndian.AppendUint32(b, h.counter)
	if h.hasSource {
		b[0] |= flagSource
		b = binary.LittleEndian.AppendUint64(b, h.source)
	}
	if h.hasDest {
		b[0] |= destNode
		b = binary.LittleEndian.AppendUint64(b, h.dest)
	}
	return b
}

// readHeader returns the header and its length. Messages to groups, control
// messages and hidden headers never come to a controller like this one, so they
// are refused.
func readHeader(b []byte) (h header, size int, err error) {
	if len(b) < 8 || len(b) > packetLimit {
		return h, 0, errPacket
	}
	flags := b[0]
	h.session = binary.LittleEndian.Uint16(b[1:])
	h.security = b[3]
	h.counter = binary.LittleEndian.Uint32(b[4:])
	const extended = 0x20
	if flags&^(flagSource|destNode) != 0 || h.security&^extended != 0 {
		return h, 0, errPacket
	}
	r := tlvReader{b: b[8:]}
	if h.hasSource = flags&flagSource != 0; h.hasSource {
		if h.source, err = r.number(8); err != nil {
			return h, 0, errPacket
		}
	}
	if h.hasDest = flags&destNode != 0; h.hasDest {
		if h.dest, err = r.number(8); err != nil {
			return h, 0, errPacket
		}
	}
	if h.security&extended != 0 && r.skipBlock() != nil {
		return h, 0, errPacket
	}
	return h, len(b) - len(r.b), nil
}

// skipBlock leaves out an extension: two bytes of length and what follows.
func (r *tlvReader) skipBlock() error {
	n, err := r.number(2)
	if err == nil {
		_, err = r.take(n)
	}
	return err
}

const (
	fromStarter  = 0x01 // sent by the side that began the exchange
	hasAck       = 0x02
	wantsAck     = 0x04
	hasExtension = 0x08
	hasVendor    = 0x10
)

const (
	protocolSecure      = 0 // sessions, acknowledgements, status reports
	protocolInteraction = 1 // reading and commands
)

type message struct {
	starter  bool
	op       byte
	exchange uint16
	protocol uint16
	acks     bool
	ack      uint32 // counter of the packet that is acknowledged
	reliable bool
	payload  []byte
}

func (m message) bytes() []byte {
	b := []byte{0, m.op}
	if m.starter {
		b[0] |= fromStarter
	}
	if m.reliable {
		b[0] |= wantsAck
	}
	b = binary.LittleEndian.AppendUint16(b, m.exchange)
	b = binary.LittleEndian.AppendUint16(b, m.protocol)
	if m.acks {
		b[0] |= hasAck
		b = binary.LittleEndian.AppendUint32(b, m.ack)
	}
	return append(b, m.payload...)
}

func readMessage(b []byte) (m message, err error) {
	if len(b) < 6 {
		return m, errPacket
	}
	flags := b[0]
	m.starter = flags&fromStarter != 0
	m.acks = flags&hasAck != 0
	m.reliable = flags&wantsAck != 0
	m.op = b[1]
	m.exchange = binary.LittleEndian.Uint16(b[2:])
	m.protocol = binary.LittleEndian.Uint16(b[4:])
	r := tlvReader{b: b[6:]}
	if flags&hasVendor != 0 {
		vendor, err := r.number(2)
		if err != nil || vendor != 0 {
			return m, errPacket // protocols of single makers
		}
	}
	if m.acks {
		ack, err := r.number(4)
		if err != nil {
			return m, errPacket
		}
		m.ack = uint32(ack)
	}
	if flags&hasExtension != 0 && r.skipBlock() != nil {
		return m, errPacket
	}
	m.payload = r.b
	return m, nil
}

// nonce makes every encryption with one key different: the counter never comes
// twice, and the number of the sender keeps both sides apart.
func nonce(security byte, counter uint32, sender uint64) []byte {
	b := binary.LittleEndian.AppendUint32([]byte{security}, counter)
	return binary.LittleEndian.AppendUint64(b, sender)
}

// window remembers which counters have come, so that nobody can send a recorded
// packet again. Whatever is older than 32 packets counts as repeated.
type window struct {
	top  uint32
	seen uint32 // bit n: counter top-1-n has come
}

func newWindow() window { return window{seen: ^uint32(0)} }

// isNew says whether this counter comes for the first time, and notes it.
func (w *window) isNew(counter uint32) bool {
	if counter > w.top {
		ahead := counter - w.top
		if ahead > 32 {
			w.seen = 0
		} else {
			w.seen = uint32(uint64(w.seen)<<ahead | 1<<(ahead-1))
		}
		w.top = counter
		return true
	}
	behind := w.top - counter
	if behind == 0 || behind > 32 {
		return false
	}
	bit := uint32(1) << (behind - 1)
	fresh := w.seen&bit == 0
	w.seen |= bit
	return fresh
}

// status is the answer with which each side ends the making of a session.
type status struct {
	general  uint16
	protocol uint32
	code     uint16
}

const (
	opAck    = 0x10
	opStatus = 0x40

	generalFailure = 1
	generalBusy    = 8

	codeNoRoot  = 1
	codeInvalid = 2
	codeClose   = 3
	codeBusy    = 4
)

func (s status) bytes() []byte {
	b := binary.LittleEndian.AppendUint16(nil, s.general)
	b = binary.LittleEndian.AppendUint32(b, s.protocol)
	return binary.LittleEndian.AppendUint16(b, s.code)
}

func readStatus(b []byte) (s status, err error) {
	if len(b) < 8 {
		return s, errPacket
	}
	return status{binary.LittleEndian.Uint16(b), binary.LittleEndian.Uint32(b[2:]), binary.LittleEndian.Uint16(b[6:])}, nil
}
