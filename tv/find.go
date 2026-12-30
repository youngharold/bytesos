// SPDX-License-Identifier: GPL-2.0-only
package tv

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// Service is the name under which the TVs of Google tell the network that they are there, over
// multicast DNS. The others answer another question, see Search
const Service = "_androidtvremote2._tcp"

// asks is what each of the others listens for (SSDP, a part of UPnP)
var asks = map[string]string{"roku:ecp": "roku", "urn:lge-com:service:webos-second-screen:1": "lg", "urn:samsung.com:device:RemoteControlReceiver:1": "samsung",
	"urn:schemas-upnp-org:service:RenderingControl:1": "samsung"} // newer ones only have this, like all that plays music. Which asks who it is

const mostFound = 40

// Seen is one that has answered
type Seen struct{ Kind, Name, Address string }

// Search asks everybody in the networks of this device for a TV, and listens for a moment. Only the
// address of who has answered counts, whatever the answer says about another one.
func Search(ctx context.Context, wait time.Duration) []Seen {
	return search(ctx, wait, &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}, places())
}

func places() (all []netip.Prefix) {
	cards, _ := net.Interfaces()
	for _, i := range cards {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Flags&(net.FlagPointToPoint|net.FlagLoopback) != 0 {
			continue
		}
		at, _ := i.Addrs()
		for _, a := range at {
			if p, err := netip.ParsePrefix(a.String()); err == nil && p.Addr().Is4() && Good(p.Addr().String()) {
				all = append(all, p)
			}
		}
	}
	return
}

func search(ctx context.Context, wait time.Duration, to *net.UDPAddr, homes []netip.Prefix) (all []Seen) {
	ctx, end := context.WithTimeout(ctx, wait)
	defer end()
	comes := make(chan Seen, 16)
	var listen sync.WaitGroup
	for _, home := range homes {
		c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: home.Addr().AsSlice()})
		if err != nil {
			continue
		}
		context.AfterFunc(ctx, func() { c.Close() })
		go func() {
			for range 2 { // the first question can get lost
				for what := range asks {
					c.WriteToUDP([]byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 1\r\nST: "+what+"\r\n\r\n"), to)
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait / 3):
				}
			}
		}()
		listen.Add(1)
		go func() {
			defer listen.Done()
			b := make([]byte, 4096)
			for {
				n, from, err := c.ReadFromUDPAddrPort(b)
				if err != nil {
					return
				}
				at := from.Addr().Unmap()
				if kind := heard(b[:n]); kind != "" && home.Contains(at) && Good(at.String()) {
					select {
					case comes <- Seen{Kind: kind, Address: at.String()}:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	go func() { listen.Wait(); close(comes) }()
	for s := range comes {
		if len(all) < mostFound && !slices.Contains(all, s) {
			all = append(all, s)
		}
	}
	return
}

// heard says which kind of TV has written this answer
func heard(b []byte) string {
	first, rest, _ := bytes.Cut(b, []byte("\r\n"))
	if !bytes.HasPrefix(first, []byte("HTTP/1.1 200")) {
		return ""
	}
	for l := range strings.SplitSeq(string(rest), "\r\n") {
		if name, what, ok := strings.Cut(l, ":"); ok && strings.EqualFold(strings.TrimSpace(name), "ST") {
			return asks[strings.TrimSpace(what)]
		}
	}
	return ""
}

// Which asks each of them who it is
func Which(ctx context.Context, all []Seen) (out []Set) {
	var mu sync.Mutex
	var wait sync.WaitGroup
	some := make(chan bool, 8)
	for i, s := range all {
		if i >= 2*mostFound || !Good(s.Address) {
			continue
		}
		wait.Add(1)
		go func() {
			defer wait.Done()
			some <- true
			defer func() { <-some }()
			if is, err := who(ctx, s); err == nil {
				mu.Lock()
				defer mu.Unlock()
				if !slices.ContainsFunc(out, func(o Set) bool { return o.ID == is.ID }) {
					out = append(out, is)
				}
			}
		}()
	}
	wait.Wait()
	slices.SortFunc(out, func(a, b Set) int {
		return strings.Compare(strings.ToLower(a.Name)+a.ID, strings.ToLower(b.Name)+b.ID)
	})
	return
}

func who(ctx context.Context, s Seen) (Set, error) {
	switch s.Kind {
	case "roku":
		return whoRoku(ctx, s.Address)
	case "lg":
		return whoLG(ctx, s.Address)
	case "samsung":
		return whoSamsung(ctx, s.Address)
	case "google":
		return whoGoogle(ctx, s.Address, s.Name)
	}
	return Set{}, ErrUnknown
}

// Who finds out what is at an address that somebody has typed
func Who(ctx context.Context, address string) (Set, error) {
	if !Good(address) {
		return Set{}, ErrOutside
	}
	type found struct {
		s   Set
		err error
	}
	kinds := []string{"roku", "lg", "samsung", "google"}
	comes := make([]chan found, len(kinds))
	for i, k := range kinds {
		comes[i] = make(chan found, 1)
		go func() {
			s, err := who(ctx, Seen{Kind: k, Address: address})
			comes[i] <- found{s, err}
		}()
	}
	why := ErrAway
	for _, c := range comes { // in this order: more than one can answer for the same box
		f := <-c
		switch {
		case f.err == nil:
			return f.s, nil
		case errors.Is(f.err, ErrSetting), errors.Is(f.err, ErrNet):
			return Set{}, f.err
		case !errors.Is(f.err, ErrAway):
			why = ErrUnknown
		}
	}
	return Set{}, why
}
