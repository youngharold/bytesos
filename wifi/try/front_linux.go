//go:build router

// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"bytesos/wifi"
)

// A whole BytesOS in a virtual computer needs somebody to talk to in the air. front
// runs before its first program: it makes three simulated radios and gives two of
// them to a pretended router in a network world of its own, which so has two Wi-Fis
// with one password. Behind that router is a
// second network card, which is the home's network. Then BytesOS starts as always.
// See tools/wifi-home-test.py.

func front() {
	for _, m := range [][2]string{{"proc", "/proc"}, {"sysfs", "/sys"}, {"devtmpfs", "/dev"}} {
		os.MkdirAll(m[1], 0o755)
		syscall.Mount(m[0], m[1], m[0], 0, "")
	}
	log, _ := os.OpenFile("/dev/kmsg", os.O_WRONLY, 0)
	os.Stdout, os.Stderr = log, log
	order, _ := os.ReadFile("/front/order")
	for _, f := range strings.Fields(string(order)) {
		with := ""
		if strings.Contains(f, "hwsim") {
			with = "radios=3"
		}
		if err := load("/front/"+f, with); err != nil {
			fmt.Println("router:", f, err)
		}
	}
	var radio, other, behind *net.Interface
	for range 100 {
		all, _ := net.Interfaces()
		for i, x := range all {
			if x.Name == "wlan1" {
				radio = &all[i]
			} else if x.Name == "wlan2" {
				other = &all[i]
			} else if strings.HasPrefix(x.Name, "e") {
				behind = &all[i]
			}
		}
		if radio != nil && other != nil && behind != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if radio == nil || other == nil || behind == nil {
		fmt.Println("router: a card is missing")
	} else {
		c := exec.Command("/front/try", "router-home")
		c.Stdout, c.Stderr = log, log
		c.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNET}
		if err := c.Start(); err != nil {
			fmt.Println("router:", err)
		} else if world, err := os.Open(fmt.Sprintf("/proc/%d/ns/net", c.Process.Pid)); err != nil {
			fmt.Println("router:", err)
		} else if err := errors.Join(wifi.Move(radio.Index, int(world.Fd())), wifi.Move(other.Index, int(world.Fd()))); err != nil {
			fmt.Println("router: the radio:", err)
		} else if err := move(behind.Index, int(world.Fd())); err != nil {
			fmt.Println("router: the card:", err)
		}
	}
	// Like a laptop whose Wi-Fi was switched off by the system before
	off, _ := filepath.Glob("/sys/class/net/wlan0/phy80211/rfkill*/soft")
	for _, f := range off {
		fmt.Println("router: the computer's radio is off:", os.WriteFile(f, []byte("1"), 0))
	}
	fmt.Println("router:", syscall.Exec("/init", []string{"/init"}, os.Environ()))
}

// move gives an ordinary network card to another network world
func move(index, world int) error {
	s, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return err
	}
	defer syscall.Close(s)
	n := binary.NativeEndian
	b := n.AppendUint32(nil, 40)
	b = n.AppendUint16(b, syscall.RTM_NEWLINK)
	b = n.AppendUint16(b, syscall.NLM_F_REQUEST|syscall.NLM_F_ACK)
	b = append(b, make([]byte, 12)...) // number, sender, family and kind
	b = n.AppendUint32(b, uint32(index))
	b = append(b, make([]byte, 8)...)
	b = n.AppendUint16(b, 8)
	b = n.AppendUint16(b, 28) // IFLA_NET_NS_FD
	b = n.AppendUint32(b, uint32(world))
	if err := syscall.Sendto(s, b, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return err
	}
	a := make([]byte, 4096)
	k, _, err := syscall.Recvfrom(s, a, 0)
	if err != nil || k < 20 {
		return err
	}
	if e := int32(n.Uint32(a[16:])); e != 0 {
		return syscall.Errno(-e)
	}
	return nil
}

func routerHome() {
	var behind *net.Interface
	for behind == nil {
		time.Sleep(100 * time.Millisecond)
		all, _ := net.Interfaces()
		for i, x := range all {
			if strings.HasPrefix(x.Name, "e") {
				_, err1 := net.InterfaceByName("wlan1")
				if _, err2 := net.InterfaceByName("wlan2"); err1 == nil && err2 == nil {
					behind = &all[i]
				}
			}
		}
	}
	for _, w := range []string{"default", "all"} { // the router itself says nothing
		os.WriteFile("/proc/sys/net/ipv6/conf/"+w+"/disable_ipv6", []byte("1"), 0)
	}
	key, _ := wifi.Key(password, network)
	other, _ := wifi.Key(password, second)
	open := func(card, name string, key []byte) {
		r := &wifi.Router{Card: card, Network: name, Key: key, Joined: func([6]byte) { fmt.Println("router: a station has joined", card) },
			Say: func(f string, a ...any) {
				fmt.Printf("router: "+f+"\n", a...)
				if strings.Contains(f, "on the air") {
					one, _ := net.InterfaceByName(card)
					go func() { fmt.Println("router:", bridge(one, behind)) }()
				}
			}}
		fmt.Println("router:", card, r.Run())
	}
	go open("wlan2", second, other)
	open("wlan1", network, key)
}

const everything = 0x0300 // ETH_P_ALL, the other way round

// bridge carries packets between the air and the cable
func bridge(one, two *net.Interface) error {
	open := func(i *net.Interface, all bool) (int, error) {
		wifi.On(i.Name)
		s, err := syscall.Socket(syscall.AF_PACKET, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, everything)
		if err == nil {
			err = syscall.Bind(s, &syscall.SockaddrLinklayer{Protocol: everything, Ifindex: i.Index})
		}
		if !all || err != nil { // a radio that is an access point hears everything of its stations
			return s, err
		}
		{ // also what is not for this card
			m := binary.NativeEndian.AppendUint32(nil, uint32(i.Index))
			m = append(m, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
			err = syscall.SetsockoptString(s, 263, 1, string(m))
		}
		// Packets as they are, not several in one
		off := struct{ what, value uint32 }{0x2c, 0}
		q := struct {
			name [16]byte
			data unsafe.Pointer
			_    [16]byte
		}{data: unsafe.Pointer(&off)}
		copy(q.name[:15], i.Name)
		syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), 0x8946, uintptr(unsafe.Pointer(&q)))
		return s, err
	}
	a, err := open(one, false)
	if err != nil {
		return err
	}
	b, err := open(two, true)
	if err != nil {
		return err
	}
	carry := func(from, to int, i *net.Interface) {
		p := make([]byte, 65536)
		for {
			n, who, err := syscall.Recvfrom(from, p, 0)
			if err != nil || n < 14 || bytes.Equal(p[12:14], []byte{0x88, 0x8e}) {
				continue
			}
			if l, ok := who.(*syscall.SockaddrLinklayer); ok && l.Pkttype == 4 { // our own
				continue
			}
			if err := syscall.Sendto(to, p[:n], 0, &syscall.SockaddrLinklayer{Ifindex: i.Index, Halen: 6}); err != nil {
				fmt.Println("router: a packet of", n, err)
			}
		}
	}
	go carry(a, b, two)
	carry(b, a, one)
	return nil
}
