// SPDX-License-Identifier: GPL-2.0-only

// Package mdns finds devices in the house by the names they announce in the
// local network (RFC 6762 and 6763), for example lamps. It only asks; it
// announces nothing about this computer. Nothing it hears is proven: whoever
// is in the network can take any name.
package mdns

import (
	"context"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// Service is one device, or one ability of it.
type Service struct {
	Name  string // as the device calls itself, for example "Kitchen lamp"
	Host  string // for example "lamp-12ab.local"
	Port  uint16
	Addrs []netip.Addr      // IPv4 first; link-local IPv6 addresses with their zone
	Text  map[string]string // the TXT pairs; keys in small letters
}

// Asker sends every question that comes and gives every packet it hears to
// heard, with the network interface for link-local addresses, until ctx ends.
// It may call heard from several goroutines.
type Asker func(ctx context.Context, questions <-chan []byte, heard func(packet []byte, zone string)) error

// Client asks. The zero value uses the real network; tests put their own
// functions in.
type Client struct {
	Ask  Asker
	Near func(netip.Addr) bool // which addresses are believed; nil: only those in the house
}

const (
	usualTime = 3 * time.Second

	// addrTime is how long a device with only one kind of address is held back,
	// while it is asked for the other kind.
	addrTime = 300 * time.Millisecond
)

var errIncomplete = errors.New("mdns: nobody with this name answers")

// Browse returns all services of a kind, for example "_wled._tcp". It listens
// until ctx ends, or for 3 seconds if ctx has no deadline.
func Browse(ctx context.Context, service string) ([]Service, error) {
	return Client{}.Browse(ctx, service)
}

// Browse is like the function Browse.
func (c Client) Browse(ctx context.Context, service string) ([]Service, error) {
	var all []Service
	err := c.Watch(ctx, service, func(s Service) bool {
		all = append(all, s)
		return false
	})
	return all, err
}

// Watch calls found once for every service, as soon as its IPv4 and IPv6
// addresses are known, or a moment after the first of them. found must return
// quickly, because nothing is heard meanwhile. Watch ends when found returns
// true, with ctx, or after 3 seconds if ctx has no deadline.
func (c Client) Watch(ctx context.Context, service string, found func(Service) (enough bool)) error {
	kind := split(service)
	return c.search(ctx, &search{kind: kind, first: []question{{kind, typePTR}}}, found)
}

// Lookup asks for one service whose name is known.
func (c Client) Lookup(ctx context.Context, name, service string) (Service, error) {
	full := join(name) + dot + split(service)
	s := &search{only: map[string]*instance{lower(full): {name: full}}}
	var result Service
	err := c.search(ctx, s, func(s Service) bool {
		result = s
		return true
	})
	if err == nil && result.Port == 0 {
		err = errIncomplete
	}
	return result, err
}

func (c Client) search(ctx context.Context, s *search, found func(Service) bool) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if _, has := ctx.Deadline(); !has {
		var stop context.CancelFunc
		ctx, stop = context.WithTimeout(ctx, usualTime)
		defer stop()
	}
	ask := c.Ask
	if ask == nil {
		ask = Network
	}
	if s.near = c.Near; s.near == nil {
		s.near = nearby()
	}
	s.known = s.only
	if s.known == nil {
		s.known = map[string]*instance{}
	}
	s.hosts = map[string][]netip.Addr{}
	s.asked = map[question]bool{}

	var mu sync.Mutex
	done := false
	var report func(all bool)
	report = func(all bool) {
		list, wait := s.ready(all)
		for _, one := range list {
			if !done && found(one) {
				done = true
				cancel()
			}
		}
		if wait {
			time.AfterFunc(addrTime, func() {
				mu.Lock()
				defer mu.Unlock()
				if !done {
					report(false)
				}
			})
		}
	}
	questions := make(chan []byte, 8)
	put := func(q []question) {
		if len(q) > 0 {
			select {
			case questions <- pack(q):
			default: // the network is slower than we ask; the next round repeats it
			}
		}
	}
	go func() {
		// The same question again after 1, 3, 7 seconds, for packets that were lost.
		for wait := time.Second; ; wait *= 2 {
			mu.Lock()
			clear(s.asked)
			put(append(slices.Clone(s.first), s.missing()...))
			mu.Unlock()
			select {
			case <-time.After(wait):
			case <-ctx.Done():
				return
			}
		}
	}()
	err := ask(ctx, questions, func(packet []byte, zone string) {
		mu.Lock()
		defer mu.Unlock()
		if done || ctx.Err() != nil {
			return
		}
		s.hear(packet, zone)
		report(false)
		if !done {
			put(s.missing())
		}
	})
	mu.Lock()
	defer mu.Unlock()
	report(true)
	done = true // for what still waits for its turn
	if err != nil && ctx.Err() == nil {
		return err
	}
	return nil
}

// Bounds for what strangers can make us remember.
const (
	maxInstances = 256
	maxHosts     = 256
	maxAddrs     = 8
	maxPairs     = 64
)

type instance struct {
	name     string
	host     string
	port     uint16
	text     map[string]string // nil until the TXT record has come
	since    time.Time         // when only one kind of address was missing
	reported bool
}

// search holds what is known so far in one search.
type search struct {
	kind  string // looked for with PTR records; empty if only one name is wanted
	only  map[string]*instance
	first []question
	near  func(netip.Addr) bool
	known map[string]*instance
	hosts map[string][]netip.Addr
	asked map[question]bool // in this round
}

// hear takes in one packet. A packet lists its records in any order, so it is
// gone through three times: names, then where they are, then addresses.
func (s *search) hear(packet []byte, zone string) {
	records, err := unpack(packet)
	if err != nil {
		return
	}
	for _, r := range records {
		key := lower(r.target)
		if r.kind == typePTR && s.kind != "" && lower(r.name) == lower(s.kind) &&
			s.known[key] == nil && len(s.known) < maxInstances {
			s.known[key] = &instance{name: r.target}
		}
	}
	for _, r := range records {
		one := s.known[lower(r.name)]
		if one == nil {
			continue
		}
		switch r.kind {
		case typeSRV:
			key := lower(r.target)
			if _, has := s.hosts[key]; has || len(s.hosts) < maxHosts {
				one.host, one.port = r.target, r.port
				s.hosts[key] = s.hosts[key]
			}
		case typeTXT:
			one.text = pairs(r.text)
		}
	}
	for _, r := range records {
		key := lower(r.name)
		have, wanted := s.hosts[key]
		if !wanted || !r.addr.IsValid() || len(have) >= maxAddrs {
			continue
		}
		a := r.addr
		if a.Is6() && a.IsLinkLocalUnicast() {
			if zone == "" {
				continue // without the interface nobody can use it
			}
			a = a.WithZone(zone)
		}
		if s.near(a) && !slices.Contains(have, a) {
			s.hosts[key] = append(have, a)
		}
	}
}

// ready returns the services that are complete and not yet reported. At the end
// of a search one without TXT record counts as well. It says wait if another
// one will be ready after addrTime, whether its other address comes or not.
func (s *search) ready(end bool) (list []Service, wait bool) {
	for _, one := range s.known {
		addrs := s.hosts[lower(one.host)]
		if one.reported || one.port == 0 || len(addrs) == 0 || one.text == nil && !end {
			continue
		}
		if four, six := kinds(addrs); !end && !(four && six) {
			if one.since.IsZero() {
				one.since, wait = time.Now(), true
			}
			if time.Since(one.since) < addrTime {
				continue
			}
		}
		one.reported = true
		addrs = slices.Clone(addrs)
		slices.SortStableFunc(addrs, func(a, b netip.Addr) int { return rank(a) - rank(b) })
		list = append(list, Service{Name: label(one.name), Host: show(one.host), Port: one.port, Addrs: addrs, Text: one.text})
	}
	slices.SortFunc(list, func(a, b Service) int { return strings.Compare(a.Name, b.Name) })
	return list, wait
}

// kinds says whether there is an IPv4 and an IPv6 address.
func kinds(addrs []netip.Addr) (four, six bool) {
	four = slices.ContainsFunc(addrs, netip.Addr.Is4)
	return four, slices.ContainsFunc(addrs, netip.Addr.Is6)
}

func rank(a netip.Addr) int {
	switch {
	case a.Is4():
		return 0
	case a.IsLinkLocalUnicast():
		return 2
	}
	return 1
}

// missing returns questions for what the packets so far have left out.
func (s *search) missing() []question {
	var list []question
	add := func(name string, kind uint16) {
		q := question{name, kind}
		if !s.asked[q] && len(list) < maxQuestions-1 {
			s.asked[q] = true
			list = append(list, q)
		}
	}
	for _, one := range s.known {
		if one.port == 0 {
			add(one.name, typeSRV)
		}
		if one.text == nil {
			add(one.name, typeTXT)
		}
		four, six := kinds(s.hosts[lower(one.host)])
		if one.port != 0 && !one.reported && !six {
			add(one.host, typeAAAA)
		}
		if one.port != 0 && !one.reported && !four {
			add(one.host, typeA)
		}
	}
	return list
}

func pairs(texts []string) map[string]string {
	m := map[string]string{}
	for _, t := range texts {
		key, value, _ := strings.Cut(t, "=")
		key = strings.ToLower(key)
		if _, has := m[key]; key != "" && !has && len(m) < maxPairs {
			m[key] = value
		}
	}
	return m
}
