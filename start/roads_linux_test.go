// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// A pretended box with a Thread radio on a pretended cable, and a lamp behind it, for a real kernel. It
// needs a network of its own that may be changed: tools/roads-test.sh
func TestRoads(t *testing.T) {
	if os.Getenv("ROADS") != "alone" {
		t.Skip("only in a network of its own")
	}
	f, err := syscall.Open("/dev/net/tun", syscall.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	var req [40]byte
	copy(req[:], "house0")
	binary.NativeEndian.PutUint16(req[16:], 0x1002) // a whole cable, without a header
	ioctl := func(fd uintptr, what uintptr) {
		t.Helper()
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, what, uintptr(unsafe.Pointer(&req))); e != 0 {
			t.Fatal(e)
		}
	}
	conf := "/proc/sys/net/ipv6/conf/house0/"
	ioctl(uintptr(f), 0x400454ca)
	s, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	clear(req[16:])
	binary.NativeEndian.PutUint16(req[16:], syscall.AF_INET)
	copy(req[20:], []byte{10, 1, 1, 2})
	ioctl(uintptr(s), syscall.SIOCSIFADDR)
	clear(req[16:])
	binary.NativeEndian.PutUint16(req[16:], syscall.IFF_UP|syscall.IFF_BROADCAST|syscall.IFF_MULTICAST)
	ioctl(uintptr(s), syscall.SIOCSIFFLAGS)

	box, lamp := net.ParseIP("fe80::b0c5"), net.ParseIP("fd11:2222:3333:4444::1a3b")
	mac := net.HardwareAddr{2, 0, 0, 0, 0, 0xb}
	asked, answered := make(chan byte, 99), make(chan net.IP, 9)
	send := func(to net.HardwareAddr, src, dst net.IP, next byte, body []byte) {
		at := 2 // where the sum stands
		if next == 17 {
			at = 6
		}
		p := append(append(append([]byte{}, src.To16()...), dst.To16()...), 0, 0, byte(len(body)>>8), byte(len(body)), 0, 0, 0, next)
		p = append(p, body...)
		var sum uint32
		for i, b := range p {
			sum += uint32(b) << (8 * (1 - i%2))
		}
		for sum > 0xffff {
			sum = sum>>16 + sum&0xffff
		}
		binary.BigEndian.PutUint16(body[at:], ^uint16(sum))
		h := append(append(append([]byte{}, to...), mac...), 0x86, 0xdd, 0x60, 0, 0, 0, byte(len(body)>>8), byte(len(body)), next, 255)
		h = append(append(append(h, src.To16()...), dst.To16()...), body...)
		syscall.Write(f, h)
	}
	advice := func(to net.HardwareAddr, dst net.IP) {
		// It also says that it is a way out, how large packets may be, and a way to half of the world: none of that is wanted
		b := []byte{134, 0, 0, 0, 64, 0, 7, 8, 0, 0, 0, 0, 0, 0, 0, 0}
		b = append(b, 1, 1)
		b = append(b, mac...)
		b = append(b, 5, 1, 0, 0, 0, 0, 5, 0)
		b = append(b, 3, 4, 64, 0xc0, 0, 0, 7, 8, 0, 0, 7, 8, 0, 0, 0, 0)
		b = append(b, net.ParseIP("fd99:1:2:3::")...)
		b = append(b, 24, 2, 64, 0, 0, 0, 7, 8)
		b = append(b, lamp[:8]...)
		b = append(b, 24, 2, 1, 0, 0, 0, 7, 8, 0x80, 0, 0, 0, 0, 0, 0, 0)
		b = append(b, 24, 1, 0, 0, 0, 0, 7, 8)
		send(to, box, dst, 58, b)
	}
	shout := func() { // somebody else on this cable who wants to fill the memory, or to have the lamp for himself
		give := func(p string) []byte {
			return append([]byte{3, 4, 64, 0xc0, 0, 0, 7, 8, 0, 0, 7, 8, 0, 0, 0, 0}, net.ParseIP(p)...)
		}
		b := append([]byte{134, 0, 0, 0, 64, 0, 7, 8, 0, 0, 0, 0, 0, 0, 0, 0}, append(give("fd66::"), give(lamp.Mask(net.CIDRMask(64, 128)).String())...)...)
		b = append(b, 24, 2, 64, 0, 0, 0, 7, 8, 0xfd, 0x13, 0, 0, 0, 0, 0, 0)
		send(net.HardwareAddr{0x33, 0x33, 0, 0, 0, 1}, net.ParseIP("fe80::bad"), net.ParseIP("ff02::1"), 58, b)
		for n := range 200 {
			b := []byte{134, 0, 0, 0, 64, 0, 7, 8, 0, 0, 0, 0, 0, 0, 0, 0}
			for i := range 40 {
				b = append(b, 24, 2, 64, 0, 0, 0, 7, 8, 0xfd, 0x66, byte(n), byte(i), 0, 0, 0, 0)
				if i%8 == 0 {
					b = append(append(b, 3, 4, 64, 0xc0, 0, 0, 7, 8, 0, 0, 7, 8, 0, 0, 0, 0, 0x20, 1, byte(n), byte(i)), make([]byte, 12)...)
				}
			}
			send(net.HardwareAddr{0x33, 0x33, 0, 0, 0, 1}, net.ParseIP("fe80::bad"), net.ParseIP("ff02::1"), 58, b)
		}
	}
	go func() {
		b := make([]byte, 2000)
		for {
			n, err := syscall.Read(f, b)
			if err != nil {
				t.Log("the cable: ", err)
				return
			}
			if n < 58 || b[12] != 0x86 || b[13] != 0xdd {
				continue
			}
			from, src, dst, body := net.HardwareAddr(bytes.Clone(b[6:12])), net.IP(bytes.Clone(b[22:38])), net.IP(bytes.Clone(b[38:54])), bytes.Clone(b[54:n])
			switch {
			case b[20] == 58 && body[0] == 133:
				asked <- b[21]
				shout()
				advice(from, net.ParseIP("ff02::1"))
			case b[20] == 58 && body[0] == 135 && net.IP(body[8:24]).Equal(box) && !src.IsUnspecified():
				a := append([]byte{136, 0, 0, 0, 0xe0, 0, 0, 0}, box...)
				send(from, box, src, 58, append(append(a, 2, 1), mac...))
			case b[20] == 17 && dst.Equal(lamp) && !strings.HasPrefix(src.String(), "fd99:1:2:3:"):
				t.Error("the lamp cannot answer to this address:", src)
			case b[20] == 17 && dst.Equal(lamp):
				answered <- src
				u := []byte{body[2], body[3], body[0], body[1], 0, 13, 0, 0, 'l', 'i', 'g', 'h', 't'}
				send(from, lamp, src, 17, u)
			}
		}
	}()

	r := newRoads("/", "")
	if cards := r.cards(); len(cards) != 1 || cards[0].Name != "house0" {
		t.Fatal(cards)
	}
	talk := func() (string, error) {
		c, err := net.DialUDP("udp6", nil, &net.UDPAddr{IP: lamp, Port: 5540})
		if err != nil {
			return "", err
		}
		defer c.Close()
		c.Write([]byte("on"))
		c.SetReadDeadline(time.Now().Add(time.Second))
		b := make([]byte, 99)
		n, err := c.Read(b)
		return string(b[:n]), err
	}
	advice(net.HardwareAddr{0x33, 0x33, 0, 0, 0, 1}, net.ParseIP("ff02::1"))
	if _, err := talk(); err == nil {
		t.Error("it takes advice that it has not asked for")
	}
	to := []netip.Addr{netip.MustParseAddr(lamp.String())}
	// First a lamp that the one who shouts has made up. So there is an address of ours that a real box does not know
	r.find(context.Background(), []netip.Addr{netip.MustParseAddr("fd13::1")})
	for len(asked) > 0 {
		<-asked
	}
	began := time.Now()
	r.find(context.Background(), to)
	t.Log("found after", time.Since(began))
	select {
	case hops := <-asked:
		if hops != 255 {
			t.Error("the box would not listen to it", hops)
		}
	case <-time.After(3 * time.Second):
		t.Error("the box was not asked")
	}
	if said, err := talk(); said != "light" {
		t.Errorf("the lamp: %q %v", said, err)
	} else if src := <-answered; !strings.HasPrefix(src.String(), "fd99:1:2:3:") {
		t.Error("it speaks from", src)
	}
	b, _ := os.ReadFile("/proc/net/ipv6_route")
	found := 0
	for l := range strings.Lines(string(b)) {
		w := strings.Fields(l)
		if len(w) != 10 || w[9] != "house0" || w[4] == strings.Repeat("0", 32) {
			continue
		}
		flags, _ := strconv.ParseUint(w[8], 16, 32)
		if found++; w[0][:16] != "fd11222233334444" && w[0][:16] != "fd13000000000000" || w[1] != "40" || flags&0x400000 == 0 {
			t.Error("a way that nobody wanted, or one that never ends:", l)
		}
	}
	if own := r.has("house0"); found != 2 || len(own) != 2 {
		t.Error(found, "ways,", own)
	}
	for _, far := range []string{"2001:db8::1", "9000::1"} {
		if c, err := net.DialUDP("udp6", nil, &net.UDPAddr{IP: net.ParseIP(far), Port: 53}); err == nil {
			c.Close()
			t.Error("there is a way out to", far)
		}
	}
	if m, _ := os.ReadFile(conf + "mtu"); strings.TrimSpace(string(m)) != "1500" {
		t.Errorf("mtu %s", m)
	}
	for len(asked) > 0 {
		<-asked
	}
	r.find(context.Background(), to) // once is enough
	select {
	case <-asked:
		t.Error("asked twice")
	case <-time.After(300 * time.Millisecond):
	}
	// Nobody knows the way to this one, and the first lamp goes on
	began = time.Now()
	r.find(context.Background(), []netip.Addr{netip.MustParseAddr("fd12::1")})
	if d := time.Since(began); d > 2*roadLook {
		t.Error("it looked for", d)
	}
	if said, err := talk(); said != "light" {
		t.Errorf("the lamp: %q %v", said, err)
	}
	// The Wi-Fi begins anew: the kernel has forgotten all of it
	for _, up := range []uint16{syscall.IFF_MULTICAST | syscall.IFF_BROADCAST, syscall.IFF_UP | syscall.IFF_MULTICAST | syscall.IFF_BROADCAST} {
		var req [40]byte
		copy(req[:], "house0")
		binary.NativeEndian.PutUint16(req[16:], up)
		s, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), syscall.SIOCSIFFLAGS, uintptr(unsafe.Pointer(&req[0]))); e != 0 {
			t.Fatal(e)
		}
		syscall.Close(s)
	}
	if _, err := talk(); err == nil {
		t.Error("the kernel has not forgotten it")
	}
	r.find(context.Background(), to)
	if said, err := talk(); said != "light" {
		t.Errorf("the lamp after a new start of the Wi-Fi: %q %v", said, err)
	}
}
