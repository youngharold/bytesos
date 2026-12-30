// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"log"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

// Lamps with Thread have a radio of their own. A box in the house that has this radio too, a speaker for example,
// says to everybody which small network lies behind it, and which addresses the lamps there can answer to.
// Everybody in the house could say such things, and as many as they like. So the kernel does not listen to it:
// it would take all of them, until its memory is full. roads asks only when a lamp has an address that this device
// cannot reach, takes only the way to the network of this one lamp, and one address for itself. Both end by
// themselves after half an hour, and are asked for anew when they are needed. There is never a way out of the
// house in it.
//
// Somebody in the house can still say that the way to a lamp leads to them. Then the lamp does not answer. More
// they do not get: a Matter lamp and this device know each other by their keys.
type roads struct {
	cards func() []net.Interface
	turn  chan bool // only one looks at a time
	mu    sync.Mutex
	known map[netip.Prefix]road
	vain  map[netip.Prefix]time.Time // nobody knew the way
	me    [8]byte                    // the second half of our address
	hear  func(ctx context.Context, cards []net.Interface, enough func(from advice) bool) error
	take  func(r road, lasts time.Duration) error // lasts: of our own address. 0: it is there already
	has   func(card string) []netip.Prefix        // its addresses that reach further than the cable. Those that we took ourselves are of 128 bits
}

// road is the way to one small network
type road struct {
	to    netip.Prefix
	box   netip.Addr // who sends it on
	card  net.Interface
	good  int // what the box thinks of it: 1, 0 or -1
	lasts time.Duration
	since time.Time
	gives *road      // an address that the same box offers
	me    netip.Addr // our own address for it: the box may not know the way back to another one
	ends  time.Time  // and how long that one counts
}

// advice is what one box has said
type advice struct {
	roads []road
	give  []road // networks in which we may take an address: those of the cable itself
}

const (
	mostRoads  = 8
	mostLasts  = 30 * time.Minute
	leastLasts = time.Minute
	roadLook   = 4 * time.Second // a box that has just spoken waits three seconds
)

// readAdvice reads one message of a box. It takes nothing from one that is not completely in order. The
// kernel has compared its sum. hops: 255 says that it was not sent on by anybody, so it is from this cable.
func readAdvice(b []byte, from netip.Addr, hops int) (a advice, ok bool) {
	if len(b) < 16 || b[0] != 134 || b[1] != 0 || hops != 255 || !from.IsLinkLocalUnicast() || !from.Is6() || from.Is4In6() {
		return
	}
	for o := b[16:]; len(o) > 0; {
		if len(o) < 8 || o[1] == 0 || len(o) < 8*int(o[1]) {
			return advice{}, false
		}
		this := o[:8*int(o[1])]
		o = o[len(this):]
		var at [16]byte
		switch {
		case this[0] == 3 && len(this) == 32 && this[2] == 64 && this[3]&0xc0 == 0xc0: // on this cable, and whoever wants may take an address in it
			copy(at[:8], this[16:24])
			if p := netip.PrefixFrom(netip.AddrFrom16(at), 64); isOfHouse(p) || isOfWorld(p) {
				a.give = append(a.give, road{to: p, box: from, lasts: min(seconds(this[4:]), seconds(this[8:]))})
			}
		case this[0] == 24 && len(this) >= 16 && len(this) <= 24 && this[2] == 64:
			copy(at[:8], this[8:16])
			p, good := netip.PrefixFrom(netip.AddrFrom16(at), 64), map[byte]int{0: 0, 1: 1, 3: -1}
			if g, is := good[this[3]>>3&3]; is && isOfHouse(p) {
				a.roads = append(a.roads, road{to: p, box: from, good: g, lasts: seconds(this[4:])})
			}
		}
	}
	return a, true
}

func seconds(b []byte) time.Duration {
	return time.Duration(binary.BigEndian.Uint32(b)) * time.Second
}

// isOfHouse: fd00::/8, which nobody outside can reach. isOfWorld: 2000::/3
func isOfHouse(p netip.Prefix) bool { return p.Addr().As16()[0] == 0xfd }
func isOfWorld(p netip.Prefix) bool { return p.Addr().As16()[0]>>5 == 1 }

// missing says which small network this lamp is in, when there is no other way to it. One that also has
// an address of the house's own network is on the cable or in the Wi-Fi, and needs nothing.
func missing(lamp []netip.Addr) (to []netip.Prefix) {
	for _, a := range lamp {
		if !a.Is6() || a.Is4In6() || a.IsLinkLocalUnicast() {
			return nil
		}
		if p, err := a.WithZone("").Prefix(64); err == nil && isOfHouse(p) && !slices.Contains(to, p) && len(to) < 2 {
			to = append(to, p)
		}
	}
	return
}

// need is what of this has to be looked for now. One that somebody asks for again after a minute is looked for
// again: a new line to a lamp is opened only when the old one is broken, and the box may be another one
func (r *roads) need(to []netip.Prefix) (now []netip.Prefix) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, p := range to {
		k, is := r.known[p]
		if !(is && time.Since(k.since) < min(k.lasts, time.Minute) && r.still(k)) && time.Since(r.vain[p]) >= time.Minute {
			now = append(now, p)
		}
	}
	return
}

// still: a Wi-Fi that begins anew forgets the address and the way
func (r *roads) still(k road) bool {
	return time.Until(k.ends) > 0 && time.Since(k.since) < k.lasts && slices.Contains(r.has(k.card.Name), netip.PrefixFrom(k.me, 128))
}

// find looks for the way to this lamp, if it needs one that we do not have
func (r *roads) find(ctx context.Context, lamp []netip.Addr) {
	to := r.need(missing(lamp))
	if len(to) == 0 {
		return
	}
	select {
	case r.turn <- true:
		defer func() { <-r.turn }()
	case <-ctx.Done():
		return
	}
	cards := r.cards()
	if to = r.need(to); len(to) == 0 || len(cards) == 0 { // somebody else has found it meanwhile
		return
	}
	for _, c := range cards { // on our own cable. An address that we took ourselves says nothing: anybody could have offered it
		for _, a := range r.has(c.Name) {
			if a.Bits() < 128 {
				to = slices.DeleteFunc(to, a.Overlaps)
			}
		}
	}
	if len(to) == 0 {
		return
	}
	if r.me == [8]byte{} {
		rand.Read(r.me[:])
	}
	// Of everything that is said only this is kept, so that nobody can fill it. An address that the box itself offers
	// goes before all others. When it offers none, a false one can win, and the lamp does not answer until the next time
	type offer struct {
		card  string
		house bool // in a network that nobody outside can reach
	}
	found, gives := map[netip.Prefix]road{}, map[offer]road{}
	good := func(g road) bool { return g.lasts >= leastLasts && !slices.Contains(to, g.to) } // nobody lives on this cable in the network that lies behind the box
	// me is the address for this way: from the same box if it gives one, else one that nobody outside can reach
	me := func(x road) (netip.Addr, time.Duration) {
		g, is := gives[offer{x.card.Name, true}]
		if x.gives != nil {
			g, is = *x.gives, true
		}
		if !is {
			g, is = gives[offer{x.card.Name, false}]
		}
		if !is {
			return netip.Addr{}, 0
		}
		b := g.to.Addr().As16()
		copy(b[8:], r.me[:])
		return netip.AddrFrom16(b), min(g.lasts, mostLasts)
	}
	look, end := context.WithTimeout(ctx, roadLook)
	defer end()
	err := r.hear(look, cards, func(a advice) bool {
		var its *road
		for i, g := range a.give {
			if !good(g) {
				continue
			}
			if k := (offer{g.card.Name, isOfHouse(g.to)}); !gives[k].to.IsValid() {
				gives[k] = g
			}
			if its == nil || isOfHouse(g.to) && !isOfHouse(its.to) {
				its = &a.give[i]
			}
		}
		for _, x := range a.roads {
			if was, is := found[x.to]; slices.Contains(to, x.to) && x.lasts >= leastLasts && (!is || x.good > was.good) {
				found[x.to] = x
			}
		}
		for p, x := range found {
			if its != nil && x.box == its.box && x.card.Name == its.card.Name {
				x.gives = its
				found[p] = x
			}
		}
		for _, p := range to {
			if x, is := found[p]; !is {
				return false
			} else if at, _ := me(x); !at.IsValid() {
				return false
			}
		}
		return true
	})
	if ctx.Err() != nil {
		return // whoever wanted it has gone, and that says nothing about the boxes
	}
	for _, p := range to {
		r.mu.Lock()
		was, old := r.known[p]
		old = old && r.still(was)
		r.mu.Unlock()
		x, is := found[p]
		if is {
			var lasts time.Duration
			if x.me, lasts = me(x); !x.me.IsValid() && old && time.Until(was.ends) > leastLasts {
				x.me, x.ends = was.me, was.ends // nobody has given one now, and the old one still counts
			} else {
				is, x.ends = x.me.IsValid(), time.Now().Add(lasts)
			}
			x.lasts, x.since, x.gives = min(x.lasts, mostLasts), time.Now(), nil
			if is {
				if err = r.take(x, lasts); err != nil {
					is = false
				}
			}
		}
		if !is && old {
			continue // it has not been said anew, and still counts
		}
		r.mu.Lock()
		if is {
			makeRoom(r.known, func(x road) time.Time { return x.since })
			r.known[p] = x
		} else {
			log.Printf("no way to the lamps in %v: %v", p, err)
			delete(r.known, p)
			makeRoom(r.vain, func(t time.Time) time.Time { return t })
			r.vain[p] = time.Now()
		}
		r.mu.Unlock()
	}
}

// makeRoom forgets the oldest. The kernel lets them go by itself
func makeRoom[T any](all map[netip.Prefix]T, when func(T) time.Time) {
	for len(all) >= mostRoads {
		var oldest netip.Prefix
		for k, v := range all {
			if !oldest.IsValid() || when(v).Before(when(all[oldest])) {
				oldest = k
			}
		}
		delete(all, oldest)
	}
}

func newRoads(root, cable string) *roads {
	return &roads{turn: make(chan bool, 1), cards: func() []net.Interface { return houseCards(root, cable) }, known: map[netip.Prefix]road{}, vain: map[netip.Prefix]time.Time{},
		hear: hearBoxes, take: func(r road, lasts time.Duration) error { return takeRoad(root, r, lasts) },
		has: func(card string) (all []netip.Prefix) {
			c, err := net.InterfaceByName(card)
			if err != nil {
				return
			}
			tried := tryouts(root, card)
			as, _ := c.Addrs()
			for _, a := range as {
				p, err := netip.ParsePrefix(a.String())
				if err != nil || !p.Addr().Is6() || !isOfHouse(p) && !isOfWorld(p) || tried[hex.EncodeToString(p.Addr().AsSlice())]&(onTrial|isRefused) != 0 {
					continue
				}
				all = append(all, p)
			}
			return
		}}
}

// waitTried waits until the kernel has tried out this address
func waitTried(root, card string, me netip.Addr) bool {
	want := me.As16()
	for range 30 {
		for a, is := range tryouts(root, card) {
			var b [16]byte
			if n, err := hex.Decode(b[:], []byte(a[:min(len(a), 32)])); err == nil && n == 16 && b == want && is&(onTrial|isRefused) == 0 {
				return true
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}
