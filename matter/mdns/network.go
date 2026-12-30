// SPDX-License-Identifier: GPL-2.0-only

package mdns

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const port = 5353

// line is one socket: where it sends to and which interface it belongs to.
type line struct {
	conn *net.UDPConn
	to   netip.AddrPort // not valid: it only listens
	zone string
}

// Network is the Asker for the real network. It asks on every interface, over
// IPv4 and IPv6, from a port of its own, so that a program that already answers
// on port 5353 is not disturbed. Devices answer such questions directly; it also
// listens for those that answer to everybody.
func Network(ctx context.Context, questions <-chan []byte, heard func(packet []byte, zone string)) error {
	lines := openLines()
	if len(lines) == 0 {
		return errors.New("mdns: no network")
	}
	return talk(ctx, lines, port, questions, heard)
}

func openLines() []line {
	interfaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var lines []line
	for _, i := range interfaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		four, six := false, false
		for _, a := range addrs {
			prefix, err := netip.ParsePrefix(a.String())
			if err != nil {
				continue
			}
			own := prefix.Addr()
			switch {
			case own.Is4() && !four:
				// Linux sends to the group through the interface of this address.
				if c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: own.AsSlice()}); err == nil {
					four = true
					lines = append(lines, line{c, netip.AddrPortFrom(netip.AddrFrom4([4]byte{224, 0, 0, 251}), port), i.Name})
				}
			case own.Is6() && own.IsLinkLocalUnicast() && !six:
				if c, err := net.ListenUDP("udp6", &net.UDPAddr{IP: own.AsSlice(), Zone: i.Name}); err == nil {
					six = true
					lines = append(lines, line{c, netip.AddrPortFrom(netip.MustParseAddr("ff02::fb%"+i.Name), port), i.Name})
				}
			}
		}
		if four {
			lines = listenToAll(lines, "udp4", "224.0.0.251", i)
		}
		if six {
			lines = listenToAll(lines, "udp6", "ff02::fb", i)
		}
	}
	return lines
}

// listenToAll joins the group. If another program does not share the port, the
// direct answers must do.
func listenToAll(lines []line, network, group string, i net.Interface) []line {
	c, err := net.ListenMulticastUDP(network, &i, &net.UDPAddr{IP: net.ParseIP(group), Port: port})
	if err != nil {
		return lines
	}
	return append(lines, line{conn: c, zone: i.Name})
}

// talk sends and listens on these sockets until ctx ends, and closes them.
func talk(ctx context.Context, lines []line, port uint16, questions <-chan []byte, heard func([]byte, string)) error {
	var wait sync.WaitGroup
	for _, l := range lines {
		wait.Go(func() { l.listen(port, heard) })
	}
	defer wait.Wait()
	defer func() {
		for _, l := range lines {
			l.conn.Close()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case q := <-questions:
			sent := false
			var last error
			for _, l := range lines {
				if !l.to.IsValid() {
					continue
				}
				if _, err := l.conn.WriteToUDPAddrPort(q, l.to); err != nil {
					last = err
				} else {
					sent = true
				}
			}
			if !sent {
				return last
			}
		}
	}
}

func (l line) listen(port uint16, heard func([]byte, string)) {
	b := make([]byte, 9000)
	for {
		n, from, err := l.conn.ReadFromUDPAddrPort(b)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if from.Port() == port { // the standard: all true answers come from there
			heard(slices.Clone(b[:n]), l.zone)
		}
	}
}

// nearby returns a function that says whether an address is in this house. An
// answer in the local network is not proven, and it must not make this computer
// talk to somebody outside, nor to its own inner services.
func nearby() func(netip.Addr) bool {
	var own []netip.Prefix
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if p, err := netip.ParsePrefix(a.String()); err == nil && !p.Addr().IsLoopback() {
			own = append(own, p.Masked())
		}
	}
	return func(a netip.Addr) bool { return inHouse(a, own) }
}

func inHouse(a netip.Addr, own []netip.Prefix) bool {
	a = a.Unmap()
	if a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
		return false
	}
	return a.IsPrivate() || a.IsLinkLocalUnicast() ||
		slices.ContainsFunc(own, func(p netip.Prefix) bool { return p.Contains(a.WithZone("")) })
}
