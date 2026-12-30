// SPDX-License-Identifier: GPL-2.0-only

package mdns

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func anywhere(netip.Addr) bool { return true }

// answering is an Asker that plays the devices: it gives every question to
// reply and passes on the packets that come back.
func answering(reply func(question []byte) [][]byte) Asker {
	return func(ctx context.Context, questions <-chan []byte, heard func([]byte, string)) error {
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case q := <-questions:
				for _, p := range reply(q) {
					heard(p, "eth0")
				}
			}
		}
	}
}

func recorded(t testing.TB, s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	b[2] |= 0x80 // the announcement was recorded while the plug still asked if its name is free
	return b
}

func short(t testing.TB) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	t.Cleanup(cancel)
	return ctx
}

func TestRecordedMember(t *testing.T) {
	c := Client{Near: anywhere, Ask: answering(func([]byte) [][]byte { return [][]byte{recorded(t, recordedMember)} })}
	for _, ask := range []func() (Service, error){
		func() (Service, error) {
			return c.Lookup(short(t), "D559AF361549A9A2-0000000000000009", "_matter._tcp")
		},
		func() (Service, error) {
			all, err := c.Browse(short(t), "_matter._tcp")
			if len(all) != 1 {
				t.Fatalf("%d services", len(all))
			}
			return all[0], err
		},
	} {
		s, err := ask()
		if err != nil {
			t.Fatal(err)
		}
		if s.Name != "D559AF361549A9A2-0000000000000009" || s.Host != "DCA632A0295F0000.local" || s.Port != 5540 {
			t.Errorf("%+v", s)
		}
		want := []netip.Addr{netip.MustParseAddr("192.168.200.46"), netip.MustParseAddr("fe80::9580:b733:6f54:9f43%eth0")}
		if !slices.Equal(s.Addrs, want) {
			t.Error(s.Addrs)
		}
	}
}

func TestRecordedShared(t *testing.T) {
	// It names no address, so the client has to ask for it.
	var asked []question
	c := Client{Near: anywhere, Ask: answering(func(q []byte) [][]byte {
		asked = append(asked, questionsOf(t, q)...)
		return [][]byte{recorded(t, recordedShared), answer(
			ptr("_S9._sub._matterc._udp.local", "3BE0FCD63F79EEC2._matterc._udp.local"),
			addr("EED620202D703163.local", "192.168.1.7"))}
	})}
	all, err := c.Browse(short(t), "_S9._sub._matterc._udp")
	if err != nil || len(all) != 1 {
		t.Fatal(all, err)
	}
	s := all[0]
	if s.Port != 5540 || s.Host != "EED620202D703163.local" || s.Text["d"] != "2391" || s.Text["cm"] != "2" ||
		s.Text["sii"] != "800" || s.Text["vp"] != "4874+83" || s.Text["pi"] != "" || s.Addrs[0].String() != "192.168.1.7" {
		t.Errorf("%+v", s)
	}
	if asked[0] != (question{split("_S9._sub._matterc._udp"), typePTR}) {
		t.Error(asked)
	}
}

// A device that answers only what it was asked, one thing at a time.
func TestFollowUp(t *testing.T) {
	c := Client{Near: anywhere, Ask: answering(func(q []byte) (out [][]byte) {
		for _, one := range questionsOf(t, q) {
			switch one.kind {
			case typePTR:
				out = append(out, answer(ptr("_wled._tcp.local", "Desk No. 3._wled._tcp.local")))
			case typeSRV:
				out = append(out, answer(srv("Desk No. 3._wled._tcp.local", "wled-1.local", 80)))
			case typeTXT:
				out = append(out, answer(txt("Desk No. 3._wled._tcp.local", "mac=0011", "MAC=second", "=x", "alone")))
			case typeA:
				out = append(out, answer(addr("WLED-1.local", "10.0.0.9")))
			}
		}
		return out
	})}
	var got []Service
	start := time.Now()
	err := c.Watch(t.Context(), "_wled._tcp.local.", func(s Service) bool { got = append(got, s); return true })
	want := []Service{{Name: "Desk No. 3", Host: "wled-1.local", Port: 80,
		Addrs: []netip.Addr{netip.MustParseAddr("10.0.0.9")}, Text: map[string]string{"mac": "0011", "alone": ""}}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	if time.Since(start) > time.Second {
		t.Error("it waited although it had everything")
	}
}

// A device tells one address by itself and the other one only when it is asked,
// a moment later. Both are needed: one of them may not lead anywhere.
func TestBothAddresses(t *testing.T) {
	for first, second := range map[string]string{"192.168.1.7": "fe80::7", "fe80::7": "192.168.1.7"} {
		asked := 0
		c := Client{Near: anywhere, Ask: func(ctx context.Context, questions <-chan []byte, heard func([]byte, string)) error {
			late := make(chan struct{}, 8)
			for {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case q := <-questions:
					for _, one := range questionsOf(t, q) {
						kind := uint16(typeAAAA)
						if netip.MustParseAddr(second).Is4() {
							kind = typeA
						}
						if one.kind == kind && show(one.name) == "lamp.local" {
							asked++
							time.AfterFunc(80*time.Millisecond, func() { late <- struct{}{} })
						}
					}
					heard(answer(srv("Hall._wled._tcp.local", "lamp.local", 80), txt("Hall._wled._tcp.local"), addr("lamp.local", first)), "eth0")
				case <-late:
					heard(answer(addr("lamp.local", second)), "eth0")
				}
			}
		}}
		begin := time.Now()
		s, err := c.Lookup(t.Context(), "Hall", "_wled._tcp")
		want := []netip.Addr{netip.MustParseAddr("192.168.1.7"), netip.MustParseAddr("fe80::7%eth0")}
		if err != nil || !slices.Equal(s.Addrs, want) {
			t.Error(s.Addrs, err)
		}
		if asked != 1 || time.Since(begin) > time.Second {
			t.Error("asked", asked, "times, and it took", time.Since(begin))
		}
	}
}

func TestNobody(t *testing.T) {
	c := Client{Ask: answering(func([]byte) [][]byte { return nil })}
	if all, err := c.Browse(short(t), "_hue._tcp"); err != nil || len(all) != 0 {
		t.Error(all, err)
	}
	if _, err := c.Lookup(short(t), "A-B", "_matter._tcp"); err == nil {
		t.Error("found somebody")
	}
}

func TestInHouse(t *testing.T) {
	own := []netip.Prefix{netip.MustParsePrefix("2001:db8:1:2::/64"), netip.MustParsePrefix("203.0.113.0/24")}
	for a, want := range map[string]bool{
		"192.168.1.4": true, "10.1.1.1": true, "172.16.0.1": true, "169.254.3.4": true, "203.0.113.9": true,
		"fe80::1%eth0": true, "fd00::1": true, "2001:db8:1:2::9": true, "::ffff:192.168.1.4": true,
		"8.8.8.8": false, "2001:db8:1:3::9": false, "127.0.0.1": false, "::1": false, "224.0.0.251": false,
		"ff02::fb": false, "0.0.0.0": false, "::ffff:8.8.8.8": false,
	} {
		if inHouse(netip.MustParseAddr(a), own) != want {
			t.Errorf("%s: want %v", a, want)
		}
	}
}

// The real sending and receiving, but only inside this computer.
func TestTalk(t *testing.T) {
	device, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer device.Close()
	stranger, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer stranger.Close()
	go func() {
		b := make([]byte, 1500)
		for {
			_, from, err := device.ReadFromUDPAddrPort(b)
			if err != nil {
				return
			}
			// What comes from another port is not an answer.
			stranger.WriteToUDPAddrPort(lampAnswer("evil"), from)
			time.Sleep(20 * time.Millisecond)
			device.WriteToUDPAddrPort(lampAnswer("good"), from)
		}
	}()
	at := device.LocalAddr().(*net.UDPAddr).AddrPort()
	c := Client{Near: anywhere, Ask: func(ctx context.Context, questions <-chan []byte, heard func([]byte, string)) error {
		own, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			return err
		}
		return talk(ctx, []line{{own, at, "lo"}}, at.Port(), questions, heard)
	}}
	all, err := c.Browse(short(t), "_shelly._tcp")
	if err != nil || len(all) != 1 || all[0].Name != "good" {
		t.Error(all, err)
	}
}

func lampAnswer(name string) []byte {
	full := name + "._shelly._tcp.local"
	return answer(ptr("_shelly._tcp.local", full), srv(full, name+".local", 80), txt(full, "gen=2"), addr(name+".local", "192.168.0.5"))
}

func TestBounds(t *testing.T) {
	// Somebody announces thousands of devices with thousands of addresses.
	c := Client{Near: anywhere, Ask: answering(func([]byte) (out [][]byte) {
		for i := range 2000 {
			name := fmt.Sprintf("d%d._x._tcp.local", i)
			host := fmt.Sprintf("h%d.local", i)
			p := [][]byte{ptr("_x._tcp.local", name), srv(name, host, 1), txt(name, "a=b")}
			for j := range 20 {
				p = append(p, addr(host, fmt.Sprintf("10.0.0.%d", j)))
			}
			out = append(out, answer(p...))
		}
		return out
	})}
	all, err := c.Browse(short(t), "_x._tcp")
	if err != nil || len(all) == 0 || len(all) > maxInstances || len(all[0].Addrs) != maxAddrs {
		t.Error(len(all), err)
	}
}

func TestNames(t *testing.T) {
	// A name that jumps to itself, forward, or in a circle has no end.
	for what, p := range map[string][]byte{
		"itself":  {0xc0, 0x00},
		"forward": {0xc0, 0x02, 0x01, 'a', 0x00},
		"circle":  {0x01, 'a', 0xc0, 0x04, 0x01, 'b', 0xc0, 0x00},
		"cut":     {0x05, 'a'},
		"empty":   {},
		"wrong":   {0x80, 0x00},
	} {
		if _, _, err := readName(p, 0); err == nil {
			t.Error(what, "accepted")
		}
	}
	if n, next, err := readName([]byte{1, 'x', 0, 1, 'y', 0xc0, 0}, 3); err != nil || n != "y"+dot+"x" || next != 7 {
		t.Errorf("%q %d %v", n, next, err)
	}
}

func TestDamagedPackets(t *testing.T) {
	chance := rand.New(rand.NewPCG(1, 2))
	good := [][]byte{recorded(t, recordedMember), recorded(t, recordedShared), lampAnswer("a")}
	for range 60000 {
		p := bytes.Clone(good[chance.IntN(len(good))])
		for range 1 + chance.IntN(4) {
			p[chance.IntN(len(p))] = byte(chance.Uint32())
		}
		p = p[:chance.IntN(len(p)+1)]
		s := &search{kind: split("_shelly._tcp"), near: anywhere, known: map[string]*instance{}, hosts: map[string][]netip.Addr{}, asked: map[question]bool{}}
		s.hear(p, "eth0")
		s.ready(true)
		pack(s.missing())
	}
}

func FuzzUnpack(f *testing.F) {
	f.Add(recorded(f, recordedMember))
	f.Add(recorded(f, recordedShared))
	f.Fuzz(func(t *testing.T, p []byte) {
		if list, err := unpack(p); err == nil && len(list) > maxRecords {
			t.Fatal("too many records")
		}
	})
}

// Small builders for the packets of devices.

func rr(name string, kind uint16, body []byte) []byte {
	b, err := packName(split(name))
	if err != nil {
		panic(err)
	}
	b = binary.BigEndian.AppendUint16(b, kind)
	b = binary.BigEndian.AppendUint16(b, 0x8000|classIN)
	b = binary.BigEndian.AppendUint32(b, 120)
	b = binary.BigEndian.AppendUint16(b, uint16(len(body)))
	return append(b, body...)
}

// full packs a name whose first label may hold dots.
func full(name string) []byte {
	for _, kind := range []string{"._wled._tcp.local", "._shelly._tcp.local"} {
		if first, ok := strings.CutSuffix(name, kind); ok {
			b, _ := packName(first + dot + split(kind))
			return b
		}
	}
	b, _ := packName(split(name))
	return b
}

func rrFull(name string, kind uint16, body []byte) []byte {
	b := rr("x", kind, body)
	return append(full(name), b[len(full("x")):]...)
}

func ptr(name, target string) []byte { return rr(name, typePTR, full(target)) }
func srv(name, host string, port uint16) []byte {
	return rrFull(name, typeSRV, append([]byte{0, 0, 0, 0, byte(port >> 8), byte(port)}, full(host)...))
}
func txt(name string, texts ...string) []byte {
	var b []byte
	for _, s := range texts {
		b = append(append(b, byte(len(s))), s...)
	}
	return rrFull(name, typeTXT, b)
}
func addr(host, a string) []byte {
	ip := netip.MustParseAddr(a)
	if ip.Is4() {
		return rr(host, typeA, ip.AsSlice())
	}
	return rr(host, typeAAAA, ip.AsSlice())
}

func answer(records ...[]byte) []byte {
	b := []byte{0, 0, 0x84, 0, 0, 0, 0, byte(len(records)), 0, 0, 0, 0}
	return append(b, bytes.Join(records, nil)...)
}

func questionsOf(t testing.TB, q []byte) (list []question) {
	at := 12
	for range binary.BigEndian.Uint16(q[4:]) {
		name, next, err := readName(q, at)
		if err != nil {
			t.Error(err)
			return
		}
		list = append(list, question{name, binary.BigEndian.Uint16(q[next:])})
		at = next + 4
	}
	return list
}
