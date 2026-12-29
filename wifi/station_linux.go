// SPDX-License-Identifier: GPL-2.0-only
package wifi

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"syscall"
	"time"
)

// Station keeps one network card in one network
type Station struct {
	Card    string
	Network string
	Key     []byte                        // see Key
	Say     func(format string, a ...any) `json:"-"` // a line for the log, without names
	Up      func(bool)                    `json:"-"` // the network can be used now, or not any more

	k      *kernel
	socket int
	me     [6]byte
	events chan event
	in     chan packet
	points []point
	near   map[string]Near // when it only looks, see Look
	seen   int             // access points at the last look, whatever their name
	unfit  int             // with our name, but other security
	failed map[[6]byte]int
}

type point struct {
	mac  [6]byte
	rsn  []byte
	dbm  int
	freq []byte
}

var errOff = errors.New("the Wi-Fi of this computer is switched off, look for a switch or a key on it")

// ErrGone says that the network card is not there any more, or is another one now
var ErrGone = errors.New("the Wi-Fi card is gone")

// Stay joins, and joins again whenever the link breaks. It only comes back when
// the card is gone.
func (s *Station) Stay() error {
	i, err := net.InterfaceByName(s.Card)
	if err != nil || len(i.HardwareAddr) != 6 {
		return ErrGone
	}
	if len(s.Key) != 32 || len(s.Network) < 1 || len(s.Network) > 32 {
		return errors.New("no network, or no key for it")
	}
	s.me, s.failed = [6]byte(i.HardwareAddr), map[[6]byte]int{}
	if err := flags(s.Card, true); errors.Is(err, syscall.ERFKILL) {
		return errOff
	} else if err != nil {
		return fmt.Errorf("switching the card on: %w", err)
	}
	if s.k, err = newKernel(i.Index); err != nil {
		return err
	}
	defer s.k.close()
	if s.socket, err = packets(i.Index); err != nil {
		return err
	}
	defer syscall.Close(s.socket)
	s.events, s.in = make(chan event, 64), make(chan packet, 16)
	go s.k.listen(s.k.evt, s.events)
	go receive(s.socket, s.in)
	wait := 5 * time.Second
	for {
		if errors.Is(flags(s.Card, true), syscall.ERFKILL) { // somebody has switched it off
			return errOff
		}
		if err := s.scan(); err != nil {
			s.Say("looking for networks: %v", err)
		} else if p := s.best(); p == nil {
			s.Say("not found: %d access points in range, %d with this name but other security", s.seen, s.unfit)
		} else if was, err := s.join(*p); was {
			s.Say("the link has ended: %v", err)
			wait = time.Second
		} else {
			s.Say("not joined: %v", err)
			s.letDown(p.mac)
		}
		if now, err := net.InterfaceByName(s.Card); err != nil || now.Index != i.Index {
			return ErrGone
		}
		time.Sleep(wait)
		wait = min(max(2*wait, 5*time.Second), time.Minute)
	}
}

// best is the strongest of those that have let us down least
func (s *Station) best() (p *point) {
	for i, x := range s.points {
		if p == nil || s.failed[x.mac] < s.failed[p.mac] || s.failed[x.mac] == s.failed[p.mac] && x.dbm > p.dbm {
			p = &s.points[i]
		}
	}
	return
}

func (s *Station) letDown(mac [6]byte) {
	if len(s.failed) > 64 {
		clear(s.failed)
	}
	s.failed[mac]++
}

func (s *Station) scan() error {
	for len(s.events) > 0 {
		<-s.events
	}
	// Everything, and by its name also a network that hides
	err := s.k.ask(cmdTriggerScan, 0, nest(attrScanSSIDs, attr(1), attr(2, []byte(s.Network))), nil)
	if err != nil && err != syscall.EBUSY {
		return err
	}
	for end := time.After(20 * time.Second); ; {
		select {
		case e, ok := <-s.events:
			if !ok || e.cmd == cmdScanAborted {
				return errors.New("it was broken off")
			}
			if e.cmd != cmdScanResults {
				continue
			}
			s.points, s.seen, s.unfit = nil, 0, 0
			return s.k.ask(cmdGetScan, dump, nil, s.found)
		case <-end:
			return errors.New("it did not finish")
		}
	}
}

func (s *Station) found(_ int, b []byte) {
	b = find(b, attrBSS)
	mac, e := find(b, bssID), find(b, bssElements)
	if len(mac) != 6 || e == nil {
		return
	}
	s.seen++
	if s.near != nil {
		s.hear(string(element(e, 0)), fits(element(e, rsnID)), strength(b))
		return
	}
	if string(element(e, 0)) != s.Network {
		return
	}
	p := point{mac: [6]byte(mac), rsn: bytes.Clone(element(e, rsnID)), dbm: strength(b), freq: bytes.Clone(find(b, bssFreq))}
	if !fits(p.rsn) || len(s.points) > 64 {
		s.unfit++
		return
	}
	s.points = append(s.points, p)
}

func strength(bss []byte) int {
	if v := find(bss, bssSignal); len(v) == 4 {
		return int(int32(native.Uint32(v))) / 100
	}
	return -100
}

// hear keeps the strongest access point of each network
func (s *Station) hear(name string, fits bool, dbm int) {
	n, ok := s.near[name]
	if !ok && len(s.near) >= 200 || len(name) < 1 || len(name) > 32 {
		return
	}
	if !ok || fits && !n.Fits || fits == n.Fits && dbm > n.DBm {
		s.near[name] = Near{[]byte(name), fits, dbm}
	}
}

// Look listens once to all networks around, and joins none
func Look(card string) (all []Near, err error) {
	i, err := net.InterfaceByName(card)
	if err != nil {
		return nil, ErrGone
	}
	if err := flags(card, true); errors.Is(err, syscall.ERFKILL) {
		return nil, errOff
	} else if err != nil {
		return nil, fmt.Errorf("switching the card on: %w", err)
	}
	s := Station{Card: card, near: map[string]Near{}, events: make(chan event, 64)}
	if s.k, err = newKernel(i.Index); err != nil {
		return nil, err
	}
	defer s.k.close()
	go s.k.listen(s.k.evt, s.events)
	for range 3 { // some cards hear little at the first try
		if err = s.scan(); err == nil && len(s.near) > 0 {
			break
		}
		time.Sleep(time.Second)
	}
	for _, n := range s.near {
		all = append(all, n)
	}
	return all, err
}

// card gives the keys of one connection to the kernel
type card struct {
	k   *kernel
	mac []byte
}

func (c card) pair(key []byte) error              { return c.k.key(c.mac, 0, key, nil) }
func (c card) group(i int, key, seq []byte) error { return c.k.key(nil, i, key, seq) }
func (c card) open() error {
	if err := c.k.authorize(c.mac); err != nil && err != syscall.EOPNOTSUPP {
		return err
	}
	return nil
}

// join uses one access point until the link ends. was says that it could be used.
func (s *Station) join(p point) (was bool, err error) {
	for len(s.events) > 0 {
		<-s.events
	}
	for len(s.in) > 0 {
		<-s.in
	}
	x := &exchange{ap: p.mac, me: s.me, pmk: s.Key, rsn: p.rsn, card: card{s.k, p.mac[:]}, now: time.Now,
		send: func(b []byte) error { return sendTo(s.socket, s.k.index, p.mac, b) }}
	a := bytes.Join([][]byte{attr(attrSSID, []byte(s.Network)), attr(attrMAC, p.mac[:]), attr(attrAuthType, u32(0)), attr(attrPrivacy),
		attr(attrWPAVersions, u32(2)), attr(attrPairCiphers, u32(suiteCCMP)), attr(attrGroupCipher, u32(suiteCCMP)),
		attr(attrAKM, u32(suitePSK)), attr(attrIE, ours), attr(attrSocketOwner),
		attr(attrControlPort)}, nil) // until open, the card lets nothing through but the talk about keys
	if len(p.freq) == 4 {
		a = append(a, attr(attrFreq, p.freq)...)
	}
	leave := func() { s.k.ask(cmdDisconnect, 0, nil, nil) }
	defer func() {
		leave()
		if was {
			s.Up(false)
		}
	}()
	if err := s.k.ask(cmdConnect, 0, a, nil); err != nil {
		return false, err
	}
	var in chan packet // the kernel takes no keys before it says "connected", so the messages wait
	end := time.After(15 * time.Second)
	look := time.NewTicker(30 * time.Second)
	defer look.Stop()
	since := time.Now()
	for {
		select {
		case <-end:
			if was {
				continue
			}
			if x.snonce != nil {
				return false, errors.New("the network did not accept our key, " + WrongPassword)
			}
			return false, errors.New("no answer in time")
		case <-look.C:
			if i, err := net.InterfaceByName(s.Card); err != nil || i.Index != s.k.index || i.Flags&net.FlagRunning == 0 {
				return was, errors.New("the link is gone") // an event may have been lost
			}
			if was && time.Since(since) > 10*time.Minute {
				delete(s.failed, p.mac)
			}
		case m, ok := <-in:
			if !ok {
				return was, ErrGone
			}
			up, err := x.on(m.from, m.data)
			if err != nil {
				return was, err
			}
			if up && !was {
				was, since = true, time.Now()
				s.Say("joined, signal %d dBm", p.dbm)
				s.Up(true)
			}
		case e, ok := <-s.events:
			if !ok {
				return was, ErrGone
			}
			switch e.cmd {
			case cmdConnect:
				if c := find(e.data, attrStatus); len(c) == 2 && native.Uint16(c) != 0 {
					return was, fmt.Errorf("the access point refused, code %d", native.Uint16(c))
				}
				in = s.in
			case cmdDisconnect:
				r := 0
				if c := find(e.data, attrReason); len(c) == 2 {
					r = int(native.Uint16(c))
				}
				if !was && x.snonce != nil {
					return false, fmt.Errorf("reason %d, %s", r, WrongPassword)
				}
				return was, fmt.Errorf("reason %d", r)
			case cmdRoam:
				return was, errors.New("the card has gone to another access point")
			case lost:
				return was, errors.New("events were lost")
			}
		}
	}
}
