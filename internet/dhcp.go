// SPDX-License-Identifier: GPL-2.0-only

// Package internet gives a computer its way out: it asks the router of a home for
// an address, see RFC 2131, and it asks what time it is, see RFC 4330.
//
// Everything that comes in here was written by strangers.
package internet

import (
	"bytes"
	"encoding/binary"
	"errors"
	"net/netip"
	"time"
)

// Lease is what the router lends us.
type Lease struct {
	Address netip.Prefix  `json:"address"` // with the size of its network
	Router  netip.Addr    `json:"router"`
	Names   []netip.Addr  `json:"names"` // who knows the names of the internet
	Clocks  []netip.Addr  `json:"clocks,omitempty"`
	For     time.Duration `json:"for"`
	Of      netip.Addr    `json:"of"` // who has lent it
}

const (
	discover, offer, request, ack, nak = 1, 2, 3, 5, 6

	optMask, optRouter, optNames, optClocks       = 1, 3, 6, 42
	optAddress, optFor, optKind, optOf, optWishes = 50, 51, 53, 54, 55
	optMost, optMe                                = 57, 61

	head  = 240 // up to and with the cookie
	least = 300 // some routers throw shorter ones away
)

var cookie = []byte{99, 130, 83, 99}

// ask is one message to a router.
type ask struct {
	kind  byte
	id    uint32
	card  [6]byte
	since time.Duration // how long we have been trying
	have  netip.Addr    // the address that we use already
	want  netip.Addr    // the one that was offered
	of    netip.Addr    // by whom
}

func (a ask) bytes() []byte {
	b := make([]byte, head, 400)
	b[0], b[1], b[2] = 1, 1, 6
	binary.BigEndian.PutUint32(b[4:], a.id)
	binary.BigEndian.PutUint16(b[8:], uint16(min(a.since/time.Second, 0xffff)))
	if a.have.Is4() {
		copy(b[12:], a.have.AsSlice())
	} else {
		b[10] = 0x80 // answer to everybody, we have no address yet
	}
	copy(b[28:], a.card[:])
	copy(b[236:], cookie)
	add := func(kind byte, v ...byte) { b = append(append(b, kind, byte(len(v))), v...) }
	add(optKind, a.kind)
	add(optMe, append([]byte{1}, a.card[:]...)...)
	if a.want.Is4() {
		add(optAddress, a.want.AsSlice()...)
	}
	if a.of.Is4() {
		add(optOf, a.of.AsSlice()...)
	}
	add(optMost, 1500>>8, 1500&0xff)
	add(optWishes, optMask, optRouter, optNames, optClocks, optFor, optOf)
	b = append(b, 255)
	for len(b) < least {
		b = append(b, 0)
	}
	return b
}

var errOther = errors.New("not for us")

// read takes an answer apart. Only one for this question and this card counts.
func (a ask) read(b []byte) (kind byte, l Lease, err error) {
	if len(b) < head || b[0] != 2 || b[1] != 1 || b[2] != 6 || binary.BigEndian.Uint32(b[4:]) != a.id ||
		!bytes.Equal(b[28:34], a.card[:]) || !bytes.Equal(b[236:240], cookie) {
		return 0, l, errOther
	}
	all := map[byte][]byte{}
	for o := b[head:]; len(o) > 0 && o[0] != 255; {
		if o[0] == 0 {
			o = o[1:]
			continue
		}
		if len(o) < 2 || len(o) < 2+int(o[1]) {
			return 0, l, errors.New("the answer of the router is cut off")
		}
		all[o[0]] = append(all[o[0]], o[2:2+int(o[1])]...) // one may come in parts, RFC 3396
		o = o[2+int(o[1]):]
	}
	if len(all[optKind]) != 1 {
		return 0, l, errOther
	}
	kind = all[optKind][0]
	some := func(kind byte) (out []netip.Addr) {
		for v := all[kind]; len(v) >= 4 && len(out) < 3; v = v[4:] {
			if ip := netip.AddrFrom4([4]byte(v)); usable(ip) {
				out = append(out, ip)
			}
		}
		return
	}
	if of := some(optOf); len(of) > 0 {
		l.Of = of[0]
	}
	if kind == nak {
		return kind, l, nil
	}
	if kind != offer && kind != ack {
		return 0, l, errOther
	}
	ip, bits := netip.AddrFrom4([4]byte(b[16:20])), 0
	if m := all[optMask]; len(m) == 4 {
		v := binary.BigEndian.Uint32(m)
		for ; v&(1<<31) != 0; v <<= 1 {
			bits++
		}
		if v != 0 {
			bits = 0
		}
	}
	if !usable(ip) || bits < 8 || bits > 32 || !l.Of.IsValid() {
		return 0, l, errors.New("the answer of the router makes no sense")
	}
	l.Address = netip.PrefixFrom(ip, bits)
	if r := some(optRouter); len(r) > 0 && r[0] != ip {
		l.Router = r[0]
	}
	l.Names, l.Clocks, l.For = some(optNames), some(optClocks), time.Hour
	if v := all[optFor]; len(v) == 4 {
		l.For = time.Duration(binary.BigEndian.Uint32(v)) * time.Second
	}
	l.For = max(time.Minute, min(l.For, 24*time.Hour)) // we ask again at least that often
	return kind, l, nil
}

// usable is an address that a single computer can have.
func usable(ip netip.Addr) bool {
	return ip.Is4() && !ip.IsUnspecified() && !ip.IsLoopback() && !ip.IsMulticast() && !ip.IsLinkLocalUnicast() && ip.As4()[0] < 224 && ip.As4()[0] != 0
}

// line is how the messages travel. A test has one of its own.
type line interface {
	send(b []byte, to netip.Addr) error // nobody in particular: to everybody
	receive(until time.Time) ([]byte, error)
	wait(d time.Duration)
	now() time.Time
	chance() uint32
}

var errLate = errors.New("nobody has answered")

// Client keeps an address as long as it runs.
type Client struct {
	Card [6]byte
	Use  func(l Lease) error // with an empty one there is none any more
	line line
}

// talk sends one question until an answer of the right kind comes, or until it is late.
func (c *Client) talk(a ask, to netip.Addr, until time.Time, kinds ...byte) (byte, Lease, error) {
	began := c.line.now()
	for pause := 2 * time.Second; ; pause = min(2*pause, 32*time.Second) {
		a.since = c.line.now().Sub(began)
		sent := c.line.send(a.bytes(), to)
		end := c.line.now().Add(pause + time.Duration(c.line.chance()%1000)*time.Millisecond)
		for {
			b, err := c.line.receive(end)
			if err != nil {
				break
			}
			kind, l, err := a.read(b)
			if err != nil || !bytes.Contains(kinds, []byte{kind}) || a.of.IsValid() && l.Of.IsValid() && l.Of != a.of {
				continue
			}
			return kind, l, nil
		}
		if d := end.Sub(c.line.now()); sent != nil && d > 0 {
			c.line.wait(d) // the card is not up yet
		}
		if !c.line.now().Before(until) {
			return 0, Lease{}, errLate
		}
	}
}

// get asks for an address, from nothing.
func (c *Client) get() (Lease, error) {
	a := ask{kind: discover, id: c.line.chance(), card: c.Card}
	_, l, err := c.talk(a, netip.Addr{}, c.line.now().Add(2*time.Minute), offer)
	if err != nil {
		return l, err
	}
	a.kind, a.want, a.of = request, l.Address.Addr(), l.Of
	kind, l, err := c.talk(a, netip.Addr{}, c.line.now().Add(10*time.Second), ack, nak)
	if err == nil && kind == nak {
		err = errors.New("the router has changed its mind")
	}
	return l, err
}

// Run asks, uses what it gets, and asks again before the time is over. It ends only
// when the address cannot be used here.
func (c *Client) Run() error {
	for {
		l, err := c.get()
		if err != nil {
			c.line.wait(time.Second)
			continue
		}
		for from := c.line.now(); ; {
			if err := c.Use(l); err != nil {
				return err
			}
			// Half of the time later the one that has lent it is asked, and at the end anybody
			c.line.wait(from.Add(l.For / 2).Sub(c.line.now()))
			a := ask{kind: request, id: c.line.chance(), card: c.Card, have: l.Address.Addr()}
			at := c.line.now()
			kind, next, err := c.talk(a, l.Of, from.Add(l.For*7/8), ack, nak)
			if err != nil {
				at = c.line.now()
				kind, next, err = c.talk(a, netip.Addr{}, from.Add(l.For-l.For/50), ack, nak)
			}
			if err != nil || kind == nak || next.Address != l.Address {
				break
			}
			l, from = next, at
		}
		if err := c.Use(Lease{}); err != nil {
			return err
		}
	}
}
