// SPDX-License-Identifier: GPL-2.0-only
package view

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Near is a computer that tells its network by itself that others can see its screen
type Near struct{ Name, Address string }

const (
	mostNear = 24
	mostName = 40 // letters of a name
)

var everybody = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// Service is what a device offers to its network
type Service struct {
	Kind string // like _rfb._tcp
	Name string // of this one
	At   netip.AddrPort
}

const screens = "_rfb._tcp"

// Find looks for the computers that offer their screens
func Find(ctx context.Context, wait time.Duration) []Near { return find(ctx, wait, everybody) }

func find(ctx context.Context, wait time.Duration, to *net.UDPAddr) (all []Near) {
	return nears(browse(ctx, wait, to, []string{screens}))
}

func nears(found []Service) (all []Near) {
	for _, s := range found {
		n := Near{s.Name, s.At.Addr().String()}
		if s.At.Port() != 5900 {
			n.Address = s.At.String()
		}
		all = append(all, n)
	}
	return
}

// Browse asks everybody on the network, with multicast DNS (RFC 6762 and 6763), and listens for a
// moment. It asks from an ordinary port. Then the answers come to this place only, and nothing here
// has to stay open.
func Browse(ctx context.Context, wait time.Duration, kinds ...string) []Service {
	return browse(ctx, wait, everybody, kinds)
}

func browse(ctx context.Context, wait time.Duration, to *net.UDPAddr, kinds []string) (all []Service) {
	ctx, end := context.WithTimeout(ctx, wait)
	defer end()
	type reply struct {
		b    []byte
		from netip.Addr
		net  netip.Prefix
	}
	comes := make(chan reply, 16)
	homes := places()
	for _, home := range homes {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: home.Addr().AsSlice()})
		if err != nil {
			continue
		}
		go func() {
			<-ctx.Done()
			c.Close()
		}()
		go func() { // the first question can get lost
			for range 3 {
				c.WriteToUDP(question(kinds), to)
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait / 4):
				}
			}
		}()
		go func() {
			b := make([]byte, 9000)
			for {
				n, from, err := c.ReadFromUDPAddrPort(b)
				if err != nil {
					return
				}
				select {
				case comes <- reply{slices.Clone(b[:n]), from.Addr().Unmap(), home}:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	for {
		select {
		case r := <-comes:
			if !r.net.Contains(r.from) || slices.ContainsFunc(homes, func(p netip.Prefix) bool { return p.Addr() == r.from }) && !r.from.IsLoopback() {
				continue // from outside, or this device itself
			}
			for _, n := range read(r.b, r.from, r.net, kinds) {
				all = join(all, n)
			}
		case <-ctx.Done():
			slices.SortFunc(all, func(a, b Service) int {
				return strings.Compare(strings.ToLower(a.Name)+a.At.String()+a.Kind, strings.ToLower(b.Name)+b.At.String()+b.Kind)
			})
			return
		}
	}
}

// join takes one more into the list. Two of the same name can be one computer, with a cable and a
// radio. Or one of them only says so and waits for a password. So both are there, with their addresses.
func join(all []Service, n Service) []Service {
	of := 0
	for _, o := range all {
		if o.Kind == n.Kind {
			of++
		}
	}
	if of >= mostNear || slices.ContainsFunc(all, func(o Service) bool { return o.Kind == n.Kind && o.At == n.At }) {
		return all
	}
	return append(all, n)
}

// places are the addresses of this device in its networks
func places() (all []netip.Prefix) {
	cards, _ := net.Interfaces()
	for _, i := range cards {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		at, _ := i.Addrs()
		for _, a := range at {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && !p.Addr().IsLoopback() {
				all = append(all, p)
			}
		}
	}
	return
}

func question(kinds []string) []byte {
	b := []byte{0, 0, 0, 0, 0, byte(len(kinds)), 0, 0, 0, 0, 0, 0}
	for _, k := range kinds {
		for l := range strings.SplitSeq(k+".local", ".") {
			b = append(append(b, byte(len(l))), l...)
		}
		b = append(b, 0, 0, 12, 0x80, 1) // a pointer, please to me alone
	}
	return b
}

// read takes the services out of an answer. Everything in it was written by somebody else.
func read(b []byte, from netip.Addr, home netip.Prefix, kinds []string) (all []Service) {
	if len(b) < 12 || b[2]&0x80 == 0 {
		return
	}
	count := func(i int) int { return int(binary.BigEndian.Uint16(b[i:])) }
	at := 12
	for range count(4) {
		if _, at = label(b, at); at < 0 || at+4 > len(b) {
			return
		}
		at += 4
	}
	type host struct {
		port int
		name string
	}
	type called struct{ kind, name string }
	var names []called
	ports, addresses := map[string]host{}, map[string]netip.Addr{}
	for range min(count(6)+count(8)+count(10), 200) {
		var l []string
		if l, at = label(b, at); at < 0 || at+10 > len(b) {
			break
		}
		kind, size := binary.BigEndian.Uint16(b[at:]), int(binary.BigEndian.Uint16(b[at+8:]))
		alive := binary.BigEndian.Uint32(b[at+4:]) > 0 // or it says goodbye
		if at += 10; at+size > len(b) {
			break
		}
		name, body := key(l), b[at:at+size]
		switch {
		case kind == 12 && alive && slices.Contains(kinds, strings.TrimSuffix(name, ".local")):
			if l, end := label(b, at); end >= 0 && len(l) > 1 && key(l[1:]) == name {
				names = append(names, called{strings.TrimSuffix(name, ".local"), l[0]})
			}
		case kind == 33 && size > 6:
			if l, end := label(b, at+6); end >= 0 {
				ports[name] = host{int(binary.BigEndian.Uint16(body[4:])), key(l)}
			}
		case kind == 1 && size == 4:
			addresses[name] = netip.AddrFrom4([4]byte(body))
		}
		at += size
	}
	for _, n := range names {
		h, known := ports[key([]string{n.name, n.kind, "local"})]
		if !known || h.port == 0 {
			if h.port = 80; n.kind == screens {
				h.port = 5900
			}
		}
		address := from // one can answer for another that sleeps, but only in this network
		if a, ok := addresses[h.name]; ok && home.Contains(a) && a != home.Addr() {
			address = a
		}
		near := Service{Kind: n.kind, Name: readable(n.name), At: netip.AddrPortFrom(address, uint16(h.port))}
		if near.Name == "" {
			near.Name = address.String()
		}
		all = append(all, near)
	}
	return
}

// key is a name for comparing. A label can hold a dot, but what is compared here has none.
func key(l []string) string { return strings.ToLower(strings.Join(l, ".")) }

// label reads a name and says where it ends, or -1. Names can lead back to earlier ones.
func label(b []byte, at int) (l []string, end int) {
	end = -1
	for range 64 {
		if at >= len(b) {
			return nil, -1
		}
		n := int(b[at])
		switch {
		case n == 0:
			if end < 0 {
				end = at + 1
			}
			return l, end
		case n&0xc0 == 0xc0:
			if at+2 > len(b) {
				return nil, -1
			}
			if end < 0 {
				end = at + 2
			}
			at = int(binary.BigEndian.Uint16(b[at:]) & 0x3fff)
		case n&0xc0 != 0 || at+1+n > len(b):
			return nil, -1
		default:
			l, at = append(l, string(b[at+1:at+1+n])), at+1+n
		}
	}
	return nil, -1
}

func readable(s string) string {
	if !utf8.ValidString(s) {
		return ""
	}
	r := []rune(strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)), " "))
	return strings.TrimSpace(string(r[:min(len(r), mostName)]))
}
