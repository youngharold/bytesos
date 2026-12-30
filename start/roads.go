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
// themselves when nobody uses the lamp. There is never a way out of the house in it.
//
// Somebody in the house can still say that the way to a lamp leads to them. Then the lamp does not answer. More
// they do not get: a Matter lamp and this device know each other by their keys.
type roads struct {
	cards func() []net.Interface
	mu    sync.Mutex
	known map[netip.Prefix]road
	vain  map[netip.Prefix]time.Time // nobody knew the way
	me    [8]byte                    // the second half of our address
	hear  func(ctx context.Context, cards []net.Interface, enough func(from advice) bool) error
	take  func(r road, me netip.Addr, lasts time.Duration) error // no address: it has one
	has   func(card string) []netip.Prefix                       // its addresses that reach further than the cable
}

// road is the way to one small network
type road struct {
	to    netip.Prefix
	box   netip.Addr // who sends it on
	card  net.Interface
	good  int // what the box thinks of it: 1, 0 or -1
	lasts time.Duration
	since time.Time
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
				a.give = append(a.give, road{to: p, lasts: min(seconds(this[4:]), seconds(this[8:]))})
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

// find looks for the way to this lamp, if it needs one that we do not have
func (r *roads) find(ctx context.Context, lamp []netip.Addr) {
	to := missing(lamp)
	if len(to) == 0 {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	cards := r.cards()
	near := func(p netip.Prefix) bool {
		return slices.ContainsFunc(cards, func(c net.Interface) bool { return slices.Contains(r.has(c.Name), p) })
	}
	if to = slices.DeleteFunc(to, func(p netip.Prefix) bool {
		k, is := r.known[p]
		return is && time.Since(k.since) < min(k.lasts, time.Minute) || time.Since(r.vain[p]) < time.Minute || near(p)
	}); len(to) == 0 || len(cards) == 0 {
		return
	}
	found, gives := map[netip.Prefix]road{}, map[string]road{}
	ctx, end := context.WithTimeout(ctx, roadLook)
	defer end()
	err := r.hear(ctx, cards, func(a advice) bool {
		for _, g := range a.give { // an address that nobody outside can reach is the better one
			if was, is := gives[g.card.Name]; g.lasts >= leastLasts && (!is || isOfHouse(g.to) && !isOfHouse(was.to)) {
				gives[g.card.Name] = g
			}
		}
		for _, x := range a.roads {
			if was, is := found[x.to]; slices.Contains(to, x.to) && x.lasts >= leastLasts && (!is || x.good > was.good) {
				found[x.to] = x
			}
		}
		for _, p := range to {
			if x, is := found[p]; !is || gives[x.card.Name].to == (netip.Prefix{}) && len(r.has(x.card.Name)) == 0 {
				return false
			}
		}
		return true
	})
	for _, p := range to {
		x, is := found[p]
		if is {
			var me netip.Addr
			var lasts time.Duration
			if g, given := gives[x.card.Name]; given {
				if r.me == [8]byte{} {
					rand.Read(r.me[:])
				}
				at := g.to.Addr().As16()
				copy(at[8:], r.me[:])
				me, lasts = netip.AddrFrom16(at), min(g.lasts, mostLasts)
			} else if len(r.has(x.card.Name)) == 0 {
				is = false // the lamp could not answer
			}
			x.lasts, x.since = min(x.lasts, mostLasts), time.Now()
			if is {
				if err = r.take(x, me, lasts); err != nil {
					is = false
				}
			}
		}
		if was, old := r.known[p]; !is && old && time.Since(was.since) < was.lasts {
			continue // it has not been said anew, and still counts
		}
		if !is {
			log.Printf("no way to the lamps in %v: %v", p, err)
			if len(r.vain) >= mostRoads {
				clear(r.vain)
			}
			r.vain[p] = time.Now()
			continue
		}
		for len(r.known) >= mostRoads { // the kernel lets the oldest go by itself
			var oldest netip.Prefix
			for k, v := range r.known {
				if oldest == (netip.Prefix{}) || v.since.Before(r.known[oldest].since) {
					oldest = k
				}
			}
			delete(r.known, oldest)
		}
		r.known[p] = x
	}
}

func newRoads(root, cable string) *roads {
	return &roads{cards: func() []net.Interface { return houseCards(root, cable) }, known: map[netip.Prefix]road{}, vain: map[netip.Prefix]time.Time{},
		hear: hearBoxes, take: func(r road, me netip.Addr, lasts time.Duration) error { return takeRoad(root, r, me, lasts) },
		has: func(card string) (all []netip.Prefix) {
			for a, is := range tryouts(root, card) {
				var b [16]byte
				if n, err := hex.Decode(b[:], []byte(a[:min(len(a), 32)])); err != nil || n != 16 || is&(onTrial|isRefused) != 0 {
					continue
				}
				if p := netip.PrefixFrom(netip.AddrFrom16(b), 64).Masked(); isOfHouse(p) || isOfWorld(p) {
					all = append(all, p)
				}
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
