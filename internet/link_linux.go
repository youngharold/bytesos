// SPDX-License-Identifier: GPL-2.0-only
package internet

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/netip"
	"syscall"
	"time"
	"unsafe"
)

// Join is a client for one network card. The kernel lets go of an address by itself
// when its time is over, also when this program is not there any more.
func Join(name string, index int, card [6]byte, use func(Lease)) (*Client, error) {
	s, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	const toDevice = 25 // SO_BINDTODEVICE
	if err := errors.Join(
		syscall.SetsockoptInt(s, syscall.SOL_SOCKET, syscall.SO_REUSEADDR, 1),
		syscall.SetsockoptInt(s, syscall.SOL_SOCKET, syscall.SO_BROADCAST, 1),
		syscall.SetsockoptString(s, syscall.SOL_SOCKET, toDevice, name),
		syscall.Bind(s, &syscall.SockaddrInet4{Port: 68})); err != nil {
		syscall.Close(s)
		return nil, err
	}
	var now Lease
	k := card4{index: index}
	return &Client{Card: card, line: wire(s), Use: func(l Lease) error {
		if now.Address.IsValid() && now.Address != l.Address {
			if err := k.address(now, false); err != nil {
				return fmt.Errorf("the old address stays: %w", err)
			}
		}
		if now = l; !l.Address.IsValid() {
			use(l)
			return nil
		}
		if err := k.address(l, true); err != nil {
			return fmt.Errorf("the address %s: %w", l.Address, err)
		}
		if l.Router.IsValid() {
			if err := k.wayOut(l.Router); err != nil {
				return fmt.Errorf("the way through %s: %w", l.Router, err)
			}
		}
		use(l)
		return nil
	}}, nil
}

// Take gives an address to a card for a while, without a router
func Take(index int, at netip.Prefix, most time.Duration) error {
	return card4{index: index}.address(Lease{Address: at, For: most}, true)
}

// Leave takes the address of a card away, whoever has given it.
func Leave(name string) error {
	s, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(s)
	var r [40]byte
	copy(r[:15], name)
	native.PutUint16(r[16:], syscall.AF_INET) // and an address of zeros
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), syscall.SIOCSIFADDR, uintptr(unsafe.Pointer(&r))); e != 0 {
		return e
	}
	return nil
}

type wire int

func (w wire) now() time.Time { return time.Now() }
func (w wire) wait(d time.Duration) {
	if d > 0 {
		time.Sleep(d)
	}
}
func (w wire) chance() uint32 { return rand.Uint32() }

func (w wire) send(b []byte, to netip.Addr) error {
	a := &syscall.SockaddrInet4{Port: 67, Addr: [4]byte{255, 255, 255, 255}}
	if to.Is4() {
		a.Addr = to.As4()
	}
	return syscall.Sendto(int(w), b, 0, a)
}

func (w wire) receive(until time.Time) ([]byte, error) {
	b := make([]byte, 1600)
	for {
		d := time.Until(until)
		if d <= 0 {
			return nil, errLate
		}
		v := syscall.NsecToTimeval(int64(max(d, time.Millisecond)))
		if err := syscall.SetsockoptTimeval(int(w), syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &v); err != nil {
			return nil, err
		}
		n, _, err := syscall.Recvfrom(int(w), b, 0)
		switch {
		case err == nil:
			return b[:n], nil
		case err != syscall.EINTR && err != syscall.EAGAIN:
			w.wait(min(d, time.Second)) // the card is gone, or the network is down
		}
	}
}

// card4 tells the kernel which address a card has.
type card4 struct{ index int }

var native = binary.NativeEndian

func u32(v uint32) []byte { return native.AppendUint32(nil, v) }

func attr(kind uint16, data []byte) []byte {
	b := native.AppendUint16(native.AppendUint16(nil, uint16(len(data)+4)), kind)
	b = append(b, data...)
	return append(b, make([]byte, (4-len(b)%4)%4)...)
}

func (c card4) address(l Lease, on bool) error {
	ip := l.Address.Addr().AsSlice()
	// family, size of the network, flags, scope, card
	b := append([]byte{syscall.AF_INET, byte(l.Address.Bits()), 0, 0}, u32(uint32(c.index))...)
	b = append(b, attr(syscall.IFA_LOCAL, ip)...)
	b = append(b, attr(syscall.IFA_ADDRESS, ip)...)
	if !on {
		return c.tell(syscall.RTM_DELADDR, 0, b)
	}
	if l.Address.Bits() < 31 {
		all := l.Address.Masked().Addr().As4()
		binary.BigEndian.PutUint32(all[:], binary.BigEndian.Uint32(all[:])|(1<<(32-l.Address.Bits())-1))
		b = append(b, attr(syscall.IFA_BROADCAST, all[:])...)
	}
	life := uint32(l.For / time.Second)
	b = append(b, attr(syscall.IFA_CACHEINFO, append(append(u32(life), u32(life)...), make([]byte, 8)...))...)
	return c.tell(syscall.RTM_NEWADDR, syscall.NLM_F_CREATE|syscall.NLM_F_REPLACE, b)
}

func (c card4) wayOut(router netip.Addr) error {
	const onLink = 4 // also a router outside of the network that it lends
	b := []byte{syscall.AF_INET, 0, 0, 0, syscall.RT_TABLE_MAIN, syscall.RTPROT_DHCP, syscall.RT_SCOPE_UNIVERSE, syscall.RTN_UNICAST, onLink, 0, 0, 0}
	b = append(b, attr(syscall.RTA_GATEWAY, router.AsSlice())...)
	b = append(b, attr(syscall.RTA_OIF, u32(uint32(c.index)))...)
	b = append(b, attr(syscall.RTA_PRIORITY, u32(uint32(100+c.index)))...) // so each card can have one
	return c.tell(syscall.RTM_NEWROUTE, syscall.NLM_F_CREATE|syscall.NLM_F_REPLACE, b)
}

func (c card4) tell(what uint16, flags uint16, body []byte) error {
	s, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer syscall.Close(s)
	syscall.SetsockoptTimeval(s, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &syscall.Timeval{Sec: 5})
	b := native.AppendUint16(u32(uint32(16+len(body))), what)
	b = native.AppendUint16(b, flags|syscall.NLM_F_REQUEST|syscall.NLM_F_ACK)
	b = append(append(b, 1, 0, 0, 0, 0, 0, 0, 0), body...)
	if err := syscall.Sendto(s, b, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	for r := make([]byte, 4096); ; {
		n, _, err := syscall.Recvfrom(s, r, 0)
		if err == syscall.EINTR {
			continue
		}
		if err != nil {
			return err
		}
		if n >= 20 && native.Uint16(r[4:]) == syscall.NLMSG_ERROR && native.Uint32(r[8:]) == 1 {
			if e := int32(native.Uint32(r[16:])); e != 0 {
				return syscall.Errno(-e)
			}
			return nil
		}
	}
}
