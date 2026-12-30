// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net"
	"net/netip"
	"slices"
	"testing"
	"time"
)

var aBox = netip.MustParseAddr("fe80::b0c5")

// said is what a box says. flags: of a prefix of the cable, or what it thinks of the way
func said(more ...[]byte) []byte {
	return slices.Concat([]byte{134, 0, 0, 0, 64, 0, 7, 8, 0, 0, 0, 0, 0, 0, 0, 0}, slices.Concat(more...))
}

func gives(prefix string, flags byte, seconds uint32) []byte {
	b := binary.BigEndian.AppendUint32([]byte{3, 4, 64, flags}, seconds)
	b = append(binary.BigEndian.AppendUint32(b, seconds), 0, 0, 0, 0)
	return append(b, netip.MustParseAddr(prefix).AsSlice()...)
}

func way(prefix string, long, good byte, seconds uint32) []byte {
	b := binary.BigEndian.AppendUint32([]byte{24, 2, long, good << 3}, seconds)
	return append(b, netip.MustParseAddr(prefix).AsSlice()[:8]...)
}

func TestReadAdvice(t *testing.T) {
	good := said([]byte{1, 1, 2, 0, 0, 0, 0, 11}, gives("fd99:1:2:3::", 0xc0, 1800), way("fd11:2222:3333:4444::", 64, 1, 1800), gives("2001:db8:1:2::", 0xc0, 600))
	a, ok := readAdvice(good, aBox, 255)
	if !ok || len(a.roads) != 1 || len(a.give) != 2 || a.roads[0].to != netip.MustParsePrefix("fd11:2222:3333:4444::/64") || a.roads[0].box != aBox || a.roads[0].good != 1 ||
		a.roads[0].lasts != 30*time.Minute || a.give[0].to != netip.MustParsePrefix("fd99:1:2:3::/64") || a.give[1].lasts != 10*time.Minute {
		t.Fatalf("%v %+v", ok, a)
	}
	for name, x := range map[string]struct {
		b    []byte
		from netip.Addr
		hops int
	}{
		"from afar": {good, aBox, 254}, "no hops": {good, aBox, 0}, "not of the cable": {good, netip.MustParseAddr("fd99::1"), 255}, "nobody": {good, netip.Addr{}, 255},
		"short": {good[:15], aBox, 255}, "cut": {good[:len(good)-1], aBox, 255}, "another kind": {append([]byte{136}, good[1:]...), aBox, 255},
		"a piece without a size": {said([]byte{24, 0, 64, 0, 0, 0, 0, 0}), aBox, 255},
	} {
		if a, ok := readAdvice(x.b, x.from, x.hops); ok || len(a.roads)+len(a.give) > 0 {
			t.Errorf("%s: %+v", name, a)
		}
	}
	for name, b := range map[string][]byte{
		"a way out": way("::", 0, 1, 1800), "half of the world": way("8000::", 1, 1, 1800), "a large network": way("fd11::", 48, 1, 1800), "one of the world": way("2001:db8::", 64, 1, 1800),
		"everybody": way("ff02::", 64, 1, 1800), "the cable": way("fe80::", 64, 1, 1800), "a word that means nothing": way("fd11::", 64, 2, 1800),
		"an address in it is not for us": gives("fd99::", 0x80, 1800), "it is not on the cable": gives("fd99::", 0x40, 1800), "an address of the cable": gives("fe80::", 0xc0, 1800),
	} {
		if a, ok := readAdvice(said(b), aBox, 255); !ok || len(a.roads)+len(a.give) > 0 {
			t.Errorf("%s: %v %+v", name, ok, a)
		}
	}
	for range 200_000 { // nothing that anybody sends may stop it
		b := slices.Clone(good)
		for range 1 + rand.IntN(6) {
			b[rand.IntN(len(b))] = byte(rand.Uint32())
		}
		readAdvice(b[:rand.IntN(len(b)+1)], aBox, 255)
	}
}

func TestMissing(t *testing.T) {
	is := func(all ...string) (to []netip.Addr) {
		for _, a := range all {
			to = append(to, netip.MustParseAddr(a))
		}
		return
	}
	for _, x := range []struct {
		lamp []netip.Addr
		want int
	}{
		{is("fd11:2222:3333:4444::1a3b"), 1}, {is("fd11::1", "fd11::2"), 1}, {is("fd11::1", "fd12::1", "fd13::1"), 2}, {nil, 0},
		{is("fd11::1", "192.168.1.30"), 0}, {is("fd11::1", "fe80::1%eth0"), 0}, {is("2001:db8::1"), 0}, {is("::ffff:192.168.1.30", "fd11::1"), 0},
	} {
		if got := missing(x.lamp); len(got) != x.want {
			t.Error(x.lamp, got)
		}
	}
}

func TestRoadsFind(t *testing.T) {
	card := net.Interface{Index: 3, Name: "wlan0"}
	var hears []advice
	var asked int
	var taken []road
	var mine []netip.Addr
	own := []netip.Prefix{}
	made := func() *roads {
		asked, taken, mine = 0, nil, nil
		return &roads{cards: func() []net.Interface { return []net.Interface{card} }, known: map[netip.Prefix]road{}, vain: map[netip.Prefix]time.Time{},
			hear: func(_ context.Context, cards []net.Interface, enough func(advice) bool) error {
				asked++
				for _, a := range hears {
					for _, l := range [][]road{a.roads, a.give} {
						for i := range l {
							l[i].card = card
						}
					}
					if enough(a) {
						return nil
					}
				}
				return errors.New("nobody")
			},
			take: func(r road, me netip.Addr, _ time.Duration) error {
				taken, mine = append(taken, r), append(mine, me)
				return nil
			},
			has: func(string) []netip.Prefix { return own }}
	}
	read := func(from string, more ...[]byte) advice {
		a, ok := readAdvice(said(more...), netip.MustParseAddr(from), 255)
		if !ok {
			t.Fatal(from)
		}
		return a
	}
	lamp, lots := []netip.Addr{netip.MustParseAddr("fd11::1a3b")}, [][]byte{}
	for i := range 40 { // one that shouts
		lots = append(lots, way(netip.AddrFrom16([16]byte{0xfd, 0x66, byte(i)}).String(), 64, 1, 1800))
	}
	hears = []advice{read("fe80::bad", lots...), read("fe80::1", way("fd11::", 64, 3, 1800)), read("fe80::2", way("fd11::", 64, 0, 99999), gives("2001:db8::", 0xc0, 1800)), read("fe80::3", gives("fd99::", 0xc0, 1800))}
	r := made()
	r.find(context.Background(), lamp)
	if asked != 1 || len(taken) != 1 || taken[0].box != netip.MustParseAddr("fe80::2") || taken[0].lasts != mostLasts || !netip.MustParsePrefix("2001:db8::/64").Contains(mine[0]) {
		t.Errorf("%d %+v %v", asked, taken, mine)
	}
	r.find(context.Background(), lamp)
	if asked != 1 {
		t.Error("asked again at once")
	}
	// After a while it asks again. One that says nothing then does not take the way that still counts
	k := r.known[netip.MustParsePrefix("fd11::/64")]
	k.since = k.since.Add(-2 * time.Minute)
	r.known[k.to], hears = k, nil
	r.find(context.Background(), lamp)
	if asked != 2 || len(r.known) != 1 || len(r.vain) != 0 {
		t.Error(asked, r.known, r.vain)
	}
	// Nobody knows the way: not asked again for a minute
	r = made()
	r.find(context.Background(), lamp)
	r.find(context.Background(), lamp)
	if asked != 1 || len(taken) != 0 {
		t.Error(asked, taken)
	}
	// The way alone is not enough: the lamp could not answer
	r, hears = made(), []advice{read("fe80::1", way("fd11::", 64, 0, 1800))}
	if r.find(context.Background(), lamp); len(taken) != 0 {
		t.Error(taken)
	}
	own = []netip.Prefix{netip.MustParsePrefix("fd77::/64")}
	r = made()
	if r.find(context.Background(), lamp); len(taken) != 1 || mine[0].IsValid() {
		t.Error("it has an address already:", taken, mine)
	}
	own = []netip.Prefix{netip.MustParsePrefix("fd11::/64")}
	r = made()
	if r.find(context.Background(), lamp); asked != 0 {
		t.Error("this lamp is on our own cable")
	}
	own = nil
	// It takes back what it has said before
	r, hears = made(), []advice{read("fe80::1", way("fd11::", 64, 0, 0), gives("fd99::", 0xc0, 1800))}
	if r.find(context.Background(), lamp); len(taken) != 0 {
		t.Error(taken)
	}
	// Whoever makes up lamps does not fill anything
	r = made()
	for i := range 50 {
		p := netip.AddrFrom16([16]byte{0xfd, 0x55, byte(i), 15: 1})
		hears = []advice{read("fe80::1", way(p.String(), 64, 0, 1800), gives("fd99::", 0xc0, 1800))}
		r.find(context.Background(), []netip.Addr{p})
	}
	if len(r.known) > mostRoads {
		t.Error(len(r.known))
	}
}
