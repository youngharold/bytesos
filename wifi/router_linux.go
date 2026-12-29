//go:build linux && router

// SPDX-License-Identifier: GPL-2.0-only
package wifi

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"net"
	"syscall"
	"time"
)

// Router is a small access point, only for tests: one station at a time. It is
// built with the tag "router" and never goes onto a drive.
type Router struct {
	Card, Network string
	Key           []byte
	Say           func(format string, a ...any)
	Joined        func(mac [6]byte)
	Kick          chan bool // throws the station out

	k *kernel
}

// Port says whether the card is with an access point, and whether other packets than
// the talk about keys can pass already.
func Port(card string) (there, open bool, err error) {
	i, err := net.InterfaceByName(card)
	if err != nil {
		return
	}
	k, err := newKernel(i.Index)
	if err != nil {
		return
	}
	defer k.close()
	const attrInfo, infoFlags, associated = 21, 17, 1 << 7
	err = k.ask(cmdGetStation, dump, nil, func(_ int, b []byte) {
		if f := find(find(b, attrInfo), infoFlags); len(f) == 8 {
			set := native.Uint32(f) & native.Uint32(f[4:])
			there, open = set&associated != 0, set&authorized != 0
		}
	})
	return
}

// On switches a network card on
func On(card string) error { return flags(card, true) }

// Move gives a radio to the network world of another program
func Move(index, netns int) error {
	k, err := newKernel(index)
	if err != nil {
		return err
	}
	defer k.close()
	return k.ask(cmdSetNetns, 0, attr(attrNetns, u32(netns)), nil)
}

// The group key must not be used for a station that has no key of its own yet
const keyTypes, keyMulticast = 8, 2

var rates = []byte{0x82, 0x84, 0x8b, 0x96, 0x0c, 0x12, 0x18, 0x24}

func (r *Router) Run() error {
	i, err := net.InterfaceByName(r.Card)
	if err != nil {
		return err
	}
	me := [6]byte(i.HardwareAddr)
	flags(r.Card, false)
	if r.k, err = newKernel(i.Index); err != nil {
		return err
	}
	if err := r.k.ask(cmdSetInterface, 0, attr(attrIftype, u32(3)), nil); err != nil {
		return fmt.Errorf("as an access point: %w", err)
	}
	if err := flags(r.Card, true); err != nil {
		return err
	}
	// What stations send goes to a socket of its own
	air, err := newKernel(i.Index)
	if err != nil {
		return err
	}
	for _, t := range []int{0x00b0, 0x0000, 0x0020, 0x0040} { // authentication, association, again, "who is there?"
		if err := air.ask(cmdRegisterFrame, 0, append(attr(attrFrameType, u16(t)), attr(attrFrameMatch)...), nil); err != nil {
			return fmt.Errorf("frames %#x: %w", t, err)
		}
	}
	syscall.SetsockoptTimeval(air.cmd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{})
	head := func(kind byte, to [6]byte) []byte {
		b := append([]byte{kind, 0, 0, 0}, to[:]...)
		return append(append(append(b, me[:]...), me[:]...), 0, 0)
	}
	about := append([]byte{0, 0, 0, 0, 0, 0, 0, 0, 100, 0, 0x11, 0, 0, byte(len(r.Network))}, r.Network...)
	about = append(append(append(about, 1, byte(len(rates))), rates...), 3, 1, 1)
	all := [6]byte{255, 255, 255, 255, 255, 255}
	if err := r.k.ask(cmdStartAP, 0, bytes.Join([][]byte{attr(attrBeaconHead, head(0x80, all), about), attr(attrBeaconTail, ours),
		attr(attrBeaconInterval, u32(100)), attr(attrDTIM, u32(2)), attr(attrSSID, []byte(r.Network)), attr(attrHiddenSSID, u32(0)),
		attr(attrAuthType, u32(0)), attr(attrPrivacy), attr(attrWPAVersions, u32(2)), attr(attrPairCiphers, u32(suiteCCMP)),
		attr(attrGroupCipher, u32(suiteCCMP)), attr(attrAKM, u32(suitePSK)), attr(attrFreq, u32(2412)), attr(attrChannelWidth, u32(0))}, nil), nil); err != nil {
		return fmt.Errorf("starting: %w", err)
	}
	group := make([]byte, 16)
	rand.Read(group)
	if err := r.k.key(nil, 1, group, nil); err != nil {
		return fmt.Errorf("group key: %w", err)
	}
	if err := r.k.ask(cmdSetKey, 0, nest(attrKey, attr(keyIndex, []byte{1}), attr(keyDefault), nest(keyTypes, attr(keyMulticast))), nil); err != nil {
		return fmt.Errorf("group key as the one to use: %w", err)
	}
	socket, err := packets(i.Index)
	if err != nil {
		return err
	}
	frames, in := make(chan event, 16), make(chan packet, 16)
	go air.listen(air.cmd, frames)
	go receive(socket, in)
	r.Say("the pretended router is on the air")
	send := func(b []byte) {
		if err := r.k.ask(cmdFrame, 0, append(attr(attrFreq, u32(2412)), attr(attrFrame, b)...), nil); err != nil {
			r.Say("answer: %v", err)
		}
	}
	var sta [6]byte
	var x *exchange // the numbers of the station
	var ptk, anonce []byte
	count := uint64(0)
	say := func(info int, data []byte) {
		count++
		b := make([]byte, header)
		b[0], b[1], b[4], b[8] = 2, 3, 2, 16
		if info&infoCrypt != 0 {
			for data = append(data, 0xdd); len(data)%8 != 0; {
				data = append(data, 0)
			}
			data = wrap(ptk[16:32], data)
		}
		binary.BigEndian.PutUint16(b[2:], uint16(header-4+len(data)))
		binary.BigEndian.PutUint16(b[5:], uint16(info|2|infoAck))
		binary.BigEndian.PutUint64(b[9:], count)
		copy(b[17:49], anonce)
		binary.BigEndian.PutUint16(b[97:], uint16(len(data)))
		b = append(b, data...)
		if info&infoMIC != 0 {
			copy(b[81:97], mac(ptk[:16], b))
		}
		sendTo(socket, i.Index, sta, b)
	}
	for {
		select {
		case <-r.Kick:
			send(append(head(0xc0, sta), 3, 0))
			r.k.ask(cmdDelStation, 0, attr(attrMAC, sta[:]), nil)
		case e, ok := <-frames:
			f := find(e.data, attrFrame)
			if !ok {
				return ErrGone
			}
			if e.cmd != cmdFrame || len(f) < 24 {
				continue
			}
			from := [6]byte(f[10:16])
			switch f[0] {
			case 0x40:
				send(append(append(head(0x50, from), about...), ours...))
			case 0xb0:
				sta = from
				r.k.ask(cmdDelStation, 0, attr(attrMAC, sta[:]), nil)
				send(append(head(0xb0, from), 0, 0, 2, 0, 0, 0))
			case 0x00, 0x20:
				if err := r.k.ask(cmdNewStation, 0, bytes.Join([][]byte{attr(attrMAC, sta[:]), attr(attrStaAID, u16(1)), attr(attrStaListen, u16(1)),
					attr(attrStaRates, rates), attr(attrStaFlags, u32(1<<5|1<<7), u32(1<<5|1<<7))}, nil), nil); err != nil {
					r.Say("a new station: %v", err)
				}
				send(append(append(head(0x10, from), 0x11, 0, 0, 0, 1, 0xc0, 1, byte(len(rates))), rates...))
				time.Sleep(50 * time.Millisecond)
				anonce = make([]byte, 32)
				rand.Read(anonce)
				say(infoPair, nil)
			}
		case p := <-in:
			b := p.data
			if p.from != sta || len(b) < header {
				continue
			}
			switch info := int(binary.BigEndian.Uint16(b[5:])); {
			case info&infoSecure == 0 && info&infoPair != 0: // message 2
				x = &exchange{ap: me, me: sta, pmk: r.Key, snonce: bytes.Clone(b[17:49])}
				ptk = x.pairKey(anonce)
				got := bytes.Clone(b[81:97])
				clear(b[81:97])
				if !bytes.Equal(mac(ptk[:16], b)[:16], got) {
					r.Say("a station has the wrong password")
					continue
				}
				say(infoPair|infoMIC|infoInstall|infoSecure|infoCrypt, append(append(bytes.Clone(ours), 0xdd, 22, 0, 0x0f, 0xac, 1, 1, 0), group...))
			case info&infoPair != 0: // message 4
				if err := r.k.key(sta[:], 0, ptk[32:48], nil); err != nil {
					r.Say("its key: %v", err)
				}
				if err := r.k.authorize(sta[:]); err != nil {
					r.Say("letting it in: %v", err)
				}
				r.Joined(sta)
			}
		}
	}
}
