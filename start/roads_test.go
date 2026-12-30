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
	"sync"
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
	var given []time.Duration
	var own []netip.Prefix
	is := netip.MustParseAddr
	made := func(says ...advice) *roads {
		asked, taken, given, own, hears = 0, nil, nil, nil, says
		return &roads{turn: make(chan bool, 1), cards: func() []net.Interface { return []net.Interface{card} }, known: map[netip.Prefix]road{}, vain: map[netip.Prefix]time.Time{},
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
			take: func(r road, lasts time.Duration) error {
				if taken, given = append(taken, r), append(given, lasts); lasts > 0 && !slices.Contains(own, netip.PrefixFrom(r.me, 128)) {
					own = append(own, netip.PrefixFrom(r.me, 128))
				}
				return nil
			},
			has: func(string) []netip.Prefix { return own }}
	}
	read := func(from string, more ...[]byte) advice {
		a, ok := readAdvice(said(more...), is(from), 255)
		if !ok {
			t.Fatal(from)
		}
		return a
	}
	in := func(a netip.Addr, p string) bool { return netip.MustParsePrefix(p).Contains(a) }
	all := context.Background()
	lamp, net11, lots := []netip.Addr{is("fd11::1a3b")}, netip.MustParsePrefix("fd11::/64"), [][]byte{}
	for i := range 40 { // one that shouts
		lots = append(lots, way(netip.AddrFrom16([16]byte{0xfd, 0x66, byte(i)}).String(), 64, 1, 1800))
	}
	older := func(r *roads, d time.Duration) {
		k := r.known[net11]
		k.since, k.ends = k.since.Add(-d), k.ends.Add(-d)
		r.known[net11] = k
	}
	good := func() advice { return read("fe80::1", way("fd11::", 64, 0, 1800), gives("fd99::", 0xc0, 1800)) }

	r := made(read("fe80::bad", lots...), read("fe80::1", way("fd11::", 64, 3, 1800)), read("fe80::2", way("fd11::", 64, 0, 99999), gives("2001:db8::", 0xc0, 1800)), read("fe80::3", gives("fd99::", 0xc0, 1800)))
	r.find(all, lamp)
	if asked != 1 || len(taken) != 1 || taken[0].box != is("fe80::2") || taken[0].lasts != mostLasts || !in(taken[0].me, "2001:db8::/64") {
		t.Errorf("%d %+v", asked, taken)
	}
	if r.find(all, lamp); asked != 1 {
		t.Error("asked again at once")
	}
	// After a while it asks again. When nobody says anything then, the way that still counts stays
	older(r, 2*time.Minute)
	hears = nil
	if r.find(all, lamp); asked != 2 || len(r.known) != 1 || len(r.vain) != 0 {
		t.Error(asked, r.known, r.vain)
	}
	// The box says the way anew but gives no address this time: ours still counts, and is not made longer
	hears = []advice{read("fe80::2", way("fd11::", 64, 0, 1800))}
	if r.find(all, lamp); asked != 3 || len(taken) != 2 || taken[1].me != taken[0].me || given[1] != 0 || !r.known[net11].ends.Equal(taken[1].ends) {
		t.Error(asked, taken, given)
	}
	older(r, 28*time.Minute) // and now it ends soon
	if r.find(all, lamp); asked != 4 || len(taken) != 2 {
		t.Error(asked, taken)
	}

	// Nobody knows the way: not asked again for a minute
	r = made()
	r.find(all, lamp)
	if r.find(all, lamp); asked != 1 || len(taken) != 0 || len(r.vain) != 1 {
		t.Error(asked, taken, r.vain)
	}
	// But one who has gone says nothing about the boxes
	r = made()
	gone, end := context.WithCancel(all)
	hear := r.hear
	r.hear = func(ctx context.Context, c []net.Interface, f func(advice) bool) error { end(); return hear(ctx, c, f) }
	if r.find(gone, lamp); asked != 1 || len(r.vain) != 0 {
		t.Error(asked, r.vain)
	}
	// While one looks, another one waits only as long as he wants to, and one who knows the way does not wait
	r = made(good())
	r.find(all, lamp)
	r.turn <- true
	short, end := context.WithTimeout(all, 50*time.Millisecond)
	defer end()
	began := time.Now()
	r.find(short, lamp)
	if d := time.Since(began); d > 20*time.Millisecond {
		t.Error("it waits for", d, "although it knows the way")
	}
	if r.find(short, []netip.Addr{is("fd12::1")}); time.Since(began) > time.Second || asked != 1 {
		t.Error("it waits for", time.Since(began))
	}
	<-r.turn
	// The Wi-Fi has begun anew
	own = nil
	if r.find(all, lamp); asked != 2 || len(taken) != 2 {
		t.Error("it relies on what the kernel has forgotten", asked, taken)
	}

	// The way alone is not enough: the lamp could not answer
	r = made(read("fe80::1", way("fd11::", 64, 0, 1800)))
	if r.find(all, lamp); len(taken) != 0 {
		t.Error(taken)
	}
	// Somebody says that the lamp's own network is on our cable. That must not make us believe it
	r = made(read("fe80::bad", gives("fd11::", 0xc0, 1800), gives("fd66::", 0xc0, 1800)), good())
	if r.find(all, lamp); len(taken) != 1 || taken[0].box != is("fe80::1") || !in(taken[0].me, "fd99::/64") {
		t.Errorf("%+v", taken)
	}
	r = made(read("fe80::bad", gives("fd11::", 0xc0, 1800)), read("fe80::2", gives("fd99::", 0xc0, 1800)), read("fe80::1", way("fd11::", 64, 0, 1800)))
	if r.find(all, lamp); len(taken) != 1 || !in(taken[0].me, "fd99::/64") {
		t.Errorf("%+v", taken)
	}
	// Nor does it help to offer more addresses than anybody can keep
	lots = nil
	for i := range 40 {
		lots = append(lots, gives(netip.AddrFrom16([16]byte{0xfd, 0x66, byte(i)}).String(), 0xc0, 1800))
	}
	r = made(read("fe80::bad", lots...), read("fe80::bad1", lots...), good())
	if r.find(all, lamp); len(taken) != 1 || !in(taken[0].me, "fd99::/64") {
		t.Errorf("%+v", taken)
	}
	// Nor when he has done it before, for a lamp that he has made up
	r = made(read("fe80::bad", way("fd12::", 64, 0, 1800), gives("fd11::", 0xc0, 1800)))
	r.find(all, []netip.Addr{is("fd12::1")})
	hears = []advice{good()}
	if r.find(all, lamp); len(taken) != 2 || !in(taken[0].me, "fd11::/64") || taken[1].box != is("fe80::1") || !in(taken[1].me, "fd99::/64") {
		t.Errorf("%+v", taken)
	}
	// Nor when this program has begun anew since, and does not know its old address
	r = made(good())
	own = []netip.Prefix{netip.MustParsePrefix("fd11::77/128")}
	if r.find(all, lamp); len(taken) != 1 {
		t.Error(asked, taken)
	}
	// Really on our own cable
	r = made(good())
	own = []netip.Prefix{netip.MustParsePrefix("fd11::77/64")}
	if r.find(all, lamp); asked != 0 {
		t.Error("this lamp is on our own cable")
	}
	// It takes back what it has said before
	r = made(read("fe80::1", way("fd11::", 64, 0, 0), gives("fd99::", 0xc0, 1800)))
	if r.find(all, lamp); len(taken) != 0 {
		t.Error(taken)
	}
	// Whoever makes up lamps does not fill anything
	r = made()
	for i := range 50 {
		p := netip.AddrFrom16([16]byte{0xfd, 0x55, byte(i), 15: 1})
		if hears = nil; i%2 == 0 {
			hears = []advice{read("fe80::1", way(p.String(), 64, 0, 1800), gives("fd99::", 0xc0, 1800))}
		}
		r.find(all, []netip.Addr{p})
	}
	if len(r.known) != mostRoads || len(r.vain) != mostRoads {
		t.Error(len(r.known), len(r.vain))
	}
	// Several at once, as when a lamp joins
	r = made(good())
	var wait sync.WaitGroup
	for range 20 {
		wait.Go(func() { r.find(all, lamp) })
	}
	if wait.Wait(); asked != 1 || len(taken) != 1 {
		t.Error(asked, taken)
	}
}
