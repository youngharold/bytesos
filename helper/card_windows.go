package main

import (
	"net"
	"strings"
	"unsafe"

	"bytesos/phone/link"

	"golang.org/x/sys/windows"
)

// card is the phone's network card as this computer sees it
type card struct {
	index int
	own6  net.IP // this computer's own address on it. The phone answers no other
	own4  net.IP // the old kind, if it has one
}

// phoneCard finds the network card that is the phone. No other card is ever
// used. It asks for as little as possible: no gateways, name servers or names.
func phoneCard() *card {
	const flags = windows.GAA_FLAG_SKIP_ANYCAST | windows.GAA_FLAG_SKIP_MULTICAST |
		windows.GAA_FLAG_SKIP_DNS_SERVER | windows.GAA_FLAG_SKIP_FRIENDLY_NAME
	size := uint32(16 << 10)
	for range 4 { // cards may come while it asks
		b := make([]uint64, size/8+1)
		first := (*windows.IpAdapterAddresses)(unsafe.Pointer(&b[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, first, &size)
		if err == windows.ERROR_BUFFER_OVERFLOW && size < 4<<20 {
			continue
		}
		if err != nil {
			return nil
		}
		for a := first; a != nil; a = a.Next {
			n := min(int(a.PhysicalAddressLength), len(a.PhysicalAddress))
			if !strings.EqualFold(net.HardwareAddr(a.PhysicalAddress[:n]).String(), link.ComputerCard) {
				continue
			}
			c := card{index: int(a.IfIndex)}
			if c.index == 0 {
				c.index = int(a.Ipv6IfIndex)
			}
			for u := a.FirstUnicastAddress; u != nil; u = u.Next {
				if ip := u.Address.IP(); !ip.IsLinkLocalUnicast() {
					continue
				} else if ip.To4() != nil {
					c.own4 = append(net.IP(nil), ip...)
				} else {
					c.own6 = append(net.IP(nil), ip...)
				}
			}
			return &c
		}
		return nil
	}
	return nil
}
