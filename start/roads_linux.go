// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"syscall"
	"time"
)

// hearBoxes asks all boxes on these cards, and gives on what they say until it is enough
func hearBoxes(ctx context.Context, cards []net.Interface, enough func(advice) bool) error {
	p, err := net.ListenPacket("ip6:ipv6-icmp", "::")
	if err != nil {
		return err
	}
	defer p.Close()
	defer context.AfterFunc(ctx, func() { p.SetDeadline(time.Unix(1, 0)) })()
	c := p.(*net.IPConn)
	raw, err := c.SyscallConn()
	if err != nil {
		return err
	}
	const onlyTheseHops, tellsHops, whichKinds = syscall.IPV6_MULTICAST_HOPS, syscall.IPV6_RECVHOPLIMIT, 1
	if e := raw.Control(func(f uintptr) {
		all := [8]uint32{} // of all kinds of messages only their advice
		for i := range all {
			all[i] = ^uint32(0)
		}
		all[134/32] &^= 1 << (134 % 32)
		syscall.SetsockoptInt(int(f), syscall.SOL_SOCKET, syscall.SO_RCVBUFFORCE, 2<<20)           // so that shouting does not hide the good answer
		err = errors.Join(syscall.SetsockoptInt(int(f), syscall.IPPROTO_IPV6, onlyTheseHops, 255), // boxes answer only to one on their own cable
			syscall.SetsockoptInt(int(f), syscall.IPPROTO_IPV6, tellsHops, 1),
			syscall.SetsockoptICMPv6Filter(int(f), syscall.IPPROTO_ICMPV6, whichKinds, &syscall.ICMPv6Filter{Data: all}))
	}); e != nil || err != nil {
		return errors.Join(e, err)
	}
	go func() { // some do not hear the first question
		for {
			for _, i := range cards {
				c.WriteTo([]byte{133, 0, 0, 0, 0, 0, 0, 0}, &net.IPAddr{IP: net.ParseIP("ff02::2"), Zone: i.Name})
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(1200 * time.Millisecond):
			}
		}
	}()
	b, more := make([]byte, 1500), make([]byte, 128)
	for heard := 0; heard < 1000; heard++ { // whoever shouts that much does it to keep us busy
		n, m, _, from, err := c.ReadMsgIP(b, more)
		if ctx.Err() != nil {
			return errors.New("no box that knows it has answered")
		} else if err != nil {
			return err
		}
		hops := 0
		all, _ := syscall.ParseSocketControlMessage(more[:m])
		for _, x := range all {
			if x.Header.Level == syscall.IPPROTO_IPV6 && x.Header.Type == syscall.IPV6_HOPLIMIT && len(x.Data) >= 4 {
				hops = int(binary.NativeEndian.Uint32(x.Data))
			}
		}
		at, ok := netip.AddrFromSlice(from.IP)
		k := slices.IndexFunc(cards, func(i net.Interface) bool { return i.Name == from.Zone })
		if !ok || k < 0 {
			continue
		}
		a, ok := readAdvice(b[:n], at, hops)
		if !ok {
			continue
		}
		for _, l := range [][]road{a.roads, a.give} {
			for i := range l {
				l[i].card = cards[k]
			}
		}
		if enough(a) {
			return nil
		}
	}
	return errors.New("too many answers")
}

// takeRoad tells the kernel about this way, and about our own address when we need one. Both end by themselves
func takeRoad(root string, r road, me netip.Addr, lasts time.Duration) error {
	if me.IsValid() {
		s := uint32(lasts / time.Second)
		ends := binary.NativeEndian.AppendUint32(binary.NativeEndian.AppendUint32(nil, s), s)
		at := me.As16()
		b := []byte{syscall.AF_INET6, 128, 0, 0} // of the whole world, as the kernel calls it, although this one is of the house
		b = binary.NativeEndian.AppendUint32(b, uint32(r.card.Index))
		b = slices.Concat(b, netPart(2, at[:]), netPart(1, at[:]), netPart(6, append(ends, make([]byte, 8)...)))
		if err := tellKernel(syscall.RTM_NEWADDR, b); err != nil {
			return fmt.Errorf("an address of our own: %w", err)
		}
		if !waitTried(root, r.card.Name, me) {
			return errors.New("the kernel does not let us use our own address")
		}
	}
	to, box := r.to.Addr().As16(), r.box.WithZone("").As16()
	const fromAdvice, priority, expires = 9, 6, 23
	b := []byte{syscall.AF_INET6, 64, 0, 0, syscall.RT_TABLE_MAIN, fromAdvice, syscall.RT_SCOPE_UNIVERSE, syscall.RTN_UNICAST, 0, 0, 0, 0}
	b = slices.Concat(b, netPart(syscall.RTA_DST, to[:]), netPart(syscall.RTA_GATEWAY, box[:]), netPart(syscall.RTA_OIF, binary.NativeEndian.AppendUint32(nil, uint32(r.card.Index))),
		netPart(priority, binary.NativeEndian.AppendUint32(nil, 2048)), netPart(expires, binary.NativeEndian.AppendUint32(nil, uint32(r.lasts/time.Second))))
	if err := tellKernel(syscall.RTM_NEWROUTE, b); err != nil {
		return fmt.Errorf("the way itself: %w", err)
	}
	return nil
}

func netPart(kind int, data []byte) []byte {
	b := binary.NativeEndian.AppendUint16(nil, uint16(4+len(data)))
	b = append(binary.NativeEndian.AppendUint16(b, uint16(kind)), data...)
	return append(b, make([]byte, (4-len(b)%4)%4)...)
}

// tellKernel sends one order about its network, and waits for the kernel's answer
func tellKernel(kind int, body []byte) error {
	s, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer syscall.Close(s)
	syscall.SetsockoptTimeval(s, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 2})
	b := binary.NativeEndian.AppendUint32(nil, uint32(16+len(body)))
	b = binary.NativeEndian.AppendUint16(b, uint16(kind))
	b = binary.NativeEndian.AppendUint16(b, syscall.NLM_F_REQUEST|syscall.NLM_F_ACK|syscall.NLM_F_CREATE|syscall.NLM_F_REPLACE)
	b = append(append(b, 1, 0, 0, 0, 0, 0, 0, 0), body...)
	if err := syscall.Sendto(s, b, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	b = make([]byte, 4096)
	n, _, err := syscall.Recvfrom(s, b, 0)
	if err != nil {
		return err
	}
	if n < 20 || binary.NativeEndian.Uint16(b[4:]) != syscall.NLMSG_ERROR {
		return errors.New("the kernel answers something else")
	}
	if e := int32(binary.NativeEndian.Uint32(b[16:])); e != 0 {
		return syscall.Errno(-e)
	}
	return nil
}
