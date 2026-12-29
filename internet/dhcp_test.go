// SPDX-License-Identifier: GPL-2.0-only
package internet

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"testing"
	"time"
)

var card = [6]byte{2, 0, 0, 1, 2, 3}

// home is a router in a pretended time
type home struct {
	t        time.Time
	queue    [][]byte
	asked    []ask
	to       []netip.Addr
	silent   func(n int) bool
	lends    time.Duration
	address  string
	no       bool
	dead     error
	waited   time.Duration
	mostTime time.Time
}

func (h *home) now() time.Time { return h.t }
func (h *home) wait(d time.Duration) {
	if d > 0 {
		h.t = h.t.Add(d)
	}
}
func (h *home) chance() uint32 { return rand.Uint32() }

var errEnd = errors.New("the end of the test")

func (h *home) receive(until time.Time) ([]byte, error) {
	if len(h.queue) == 0 {
		h.t = until
		return nil, errLate
	}
	b := h.queue[0]
	h.queue = h.queue[1:]
	h.t = h.t.Add(time.Millisecond)
	return b, nil
}

func (h *home) send(b []byte, to netip.Addr) error {
	a := ask{id: binary.BigEndian.Uint32(b[4:]), card: [6]byte(b[28:34]), have: netip.AddrFrom4([4]byte(b[12:16]))}
	for o := b[head:]; o[0] != 255; o = o[2+int(o[1]):] {
		switch o[0] {
		case optKind:
			a.kind = o[2]
		case optAddress:
			a.want = netip.AddrFrom4([4]byte(o[2:6]))
		case optOf:
			a.of = netip.AddrFrom4([4]byte(o[2:6]))
		}
	}
	h.asked, h.to = append(h.asked, a), append(h.to, to)
	if h.dead != nil {
		return h.dead
	}
	if h.silent != nil && h.silent(len(h.asked)) {
		return nil
	}
	kind := byte(offer)
	if a.kind == request {
		kind = ack
		if h.no {
			kind = nak
		}
	}
	h.queue = append(h.queue, h.says(a, kind))
	return nil
}

func (h *home) says(a ask, kind byte) []byte {
	b := make([]byte, head)
	b[0], b[1], b[2] = 2, 1, 6
	binary.BigEndian.PutUint32(b[4:], a.id)
	copy(b[16:], netip.MustParseAddr(h.address).AsSlice())
	copy(b[28:], a.card[:])
	copy(b[236:], cookie)
	b = append(b, optKind, 1, kind, 0, optMask, 4, 255, 255, 255, 0, optRouter, 4, 192, 168, 7, 1, optOf, 4, 192, 168, 7, 1,
		optNames, 4, 192, 168, 7, 1, optNames, 4, 9, 9, 9, 9, optFor, 4)
	return append(binary.BigEndian.AppendUint32(b, uint32(h.lends/time.Second)), 255)
}

func run(h *home, uses int) (used []Lease, at []time.Time, err error) {
	h.t = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if h.address == "" {
		h.address = "192.168.7.20"
	}
	c := &Client{Card: card, line: h, Use: func(l Lease) error {
		used, at = append(used, l), append(at, h.t)
		if len(used) == uses {
			return errEnd
		}
		return nil
	}}
	return used, at, c.Run()
}

func TestLease(t *testing.T) {
	h := &home{lends: 2 * time.Hour}
	used, at, err := run(h, 3)
	want := Lease{netip.MustParsePrefix("192.168.7.20/24"), netip.MustParseAddr("192.168.7.1"),
		[]netip.Addr{netip.MustParseAddr("192.168.7.1"), netip.MustParseAddr("9.9.9.9")}, nil, 2 * time.Hour, netip.MustParseAddr("192.168.7.1")}
	if err != errEnd || len(used) != 3 || used[0].Address != want.Address || used[0].Router != want.Router || used[0].For != want.For || used[0].Of != want.Of ||
		len(used[0].Names) != 2 || used[0].Names[0] != want.Names[0] || used[0].Names[1] != want.Names[1] {
		t.Fatal(used, err)
	}
	if len(h.asked) != 4 || h.asked[0].kind != discover || h.asked[1].kind != request || h.asked[1].want != want.Address.Addr() || h.asked[1].of != want.Of {
		t.Error("the first questions", h.asked)
	}
	// Later only the one that has lent it is asked, and it hears which address it is
	if h.to[1].IsValid() || h.to[2] != want.Of || h.asked[2].have != want.Address.Addr() || h.asked[2].want.IsValid() || h.asked[2].of.IsValid() {
		t.Error("the later one", h.asked[2], h.to[2])
	}
	if d := at[1].Sub(at[0]); d < time.Hour || d > time.Hour+time.Second {
		t.Error("asked again after", d)
	}
}

func TestSilentRouter(t *testing.T) {
	h := &home{lends: time.Hour, silent: func(n int) bool { return n <= 3 }}
	if used, at, err := run(h, 1); err != errEnd || !used[0].Address.IsValid() || at[0].Sub(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) > 20*time.Second {
		t.Error("it gives up too early or waits too long", at, err)
	}
	// It goes away for ever: the address is used until the end of its time, and no longer
	h = &home{lends: time.Hour, silent: func(n int) bool { return n > 2 }}
	used, at, err := run(h, 2)
	if err != errEnd || used[1].Address.IsValid() {
		t.Fatal(used, err)
	}
	if d := at[1].Sub(at[0]); d < 55*time.Minute || d > time.Hour {
		t.Error("it stops after", d)
	}
	everybody := false
	for i := range h.to[2:] {
		everybody = everybody || !h.to[2+i].IsValid()
	}
	if len(h.asked) > 150 || !everybody {
		t.Error("questions without an answer", len(h.asked), everybody)
	}
	// It wants the address back
	h = &home{lends: time.Hour}
	h.silent = func(n int) bool { h.no = n > 2; return false }
	if used, _, err := run(h, 2); err != errEnd || used[1].Address.IsValid() {
		t.Error("it goes on with an address that it has lost", used, err)
	}
	// The card is not there: no question every millisecond
	h = &home{lends: time.Hour, dead: errors.New("no such card")}
	c := &Client{Card: card, line: h}
	h.t = time.Unix(0, 0)
	if _, err := c.get(); err != errLate || len(h.asked) > 20 {
		t.Error("a card that is not up", err, len(h.asked))
	}
}

func TestStrangers(t *testing.T) {
	h := &home{address: "192.168.7.20", lends: time.Hour}
	a := ask{kind: discover, id: 77, card: card}
	good := h.says(a, offer)
	if k, l, err := a.read(good); err != nil || k != offer || l.Address.String() != "192.168.7.20/24" {
		t.Fatal(k, l, err)
	}
	for name, change := range map[string]func(b []byte) []byte{
		"another question": func(b []byte) []byte { b[7]++; return b },
		"another card":     func(b []byte) []byte { b[30]++; return b },
		"no cookie":        func(b []byte) []byte { b[236]++; return b },
		"cut off":          func(b []byte) []byte { return b[:len(b)-3] },
		"short":            func(b []byte) []byte { return b[:100] },
		"no address":       func(b []byte) []byte { copy(b[16:], make([]byte, 4)); return b },
		"this computer":    func(b []byte) []byte { copy(b[16:], []byte{127, 0, 0, 1}); return b },
		"everybody":        func(b []byte) []byte { copy(b[16:], []byte{255, 255, 255, 255}); return b },
		"a mask with holes": func(b []byte) []byte {
			b[head+6] = 0xf0
			b[head+7] = 0xf0
			return b
		},
	} {
		if k, l, err := a.read(change(append([]byte(nil), good...))); err == nil {
			t.Error(name, k, l)
		}
	}
	for range 200000 { // nothing that comes may stop the program
		b := append([]byte(nil), good...)
		for range 1 + rand.IntN(6) {
			b[rand.IntN(len(b))] = byte(rand.Uint32())
		}
		k, l, err := a.read(b[:rand.IntN(len(b)+1)])
		if err == nil && k != nak && (!l.Address.IsValid() || !usable(l.Address.Addr()) || l.For < time.Minute || l.For > 24*time.Hour) {
			t.Fatal("it believes", l)
		}
	}
}

// pretend answers one kind of question after another
func pretend(t *testing.T, says func(q []byte) []byte) string {
	c, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	go func() {
		b := make([]byte, 100)
		for {
			n, from, err := c.ReadFrom(b)
			if err != nil {
				return
			}
			if a := says(b[:n]); a != nil {
				c.WriteTo(a, from)
			}
		}
	}()
	return c.LocalAddr().String()
}

func TestTime(t *testing.T) {
	is := time.Date(2027, 3, 4, 5, 6, 7, 0, time.UTC)
	after, before := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), time.Date(2046, 1, 1, 0, 0, 0, 0, time.UTC)
	says := func(is time.Time, change func(b []byte)) func(q []byte) []byte {
		return func(q []byte) []byte {
			b := make([]byte, 48)
			b[0], b[1] = 4<<3|4, 2
			copy(b[24:], q[40:48])
			binary.BigEndian.PutUint32(b[40:], uint32(int64(is.Sub(time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC))/time.Second)+2208988800))
			if change != nil {
				change(b)
			}
			return b
		}
	}
	good := pretend(t, says(is, nil))
	bad := []string{pretend(t, says(is.AddDate(-3, 0, 0), nil)), pretend(t, says(is, func(b []byte) { b[1] = 0 })), pretend(t, says(is, func(b []byte) { b[0] |= 0xc0 }))}
	var d net.Dialer
	if got, err := Time(context.Background(), &d, append(bad, good), after, before); err != nil || !got.Equal(is) {
		t.Error(got, err)
	}
	if got, err := Time(context.Background(), &d, bad, after, before); err == nil {
		t.Error("it believes", got)
	}
	later := time.Date(2037, 1, 2, 3, 4, 5, 0, time.UTC) // the counter began again in 2036
	if got, err := Time(context.Background(), &d, []string{pretend(t, says(later, nil))}, after, before); err != nil || !got.Equal(later) {
		t.Error(got, err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer stop()
	stranger := pretend(t, says(is, func(b []byte) { b[25]++ })) // answers a question of somebody else
	if got, err := Time(ctx, &d, []string{stranger}, after, before); err == nil {
		t.Error("it believes a stranger", got)
	}
}
