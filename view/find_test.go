// SPDX-License-Identifier: GPL-2.0-only
package view

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func dnsName(l ...string) (b []byte) {
	for _, s := range l {
		b = append(append(b, byte(len(s))), s...)
	}
	return append(b, 0)
}

func record(name []byte, kind uint16, alive uint32, body []byte) []byte {
	b := binary.BigEndian.AppendUint16(append([]byte{}, name...), kind)
	b = binary.BigEndian.AppendUint32(append(b, 0x80, 1), alive)
	return append(binary.BigEndian.AppendUint16(b, uint16(len(body))), body...)
}

func said(records ...[]byte) []byte {
	b := []byte{0, 0, 0x84, 0, 0, 1, 0, byte(len(records)), 0, 0, 0, 0}
	b = append(b, question([]string{screens})[12:]...)
	for _, r := range records {
		b = append(b, r...)
	}
	return b
}

func TestFindRead(t *testing.T) {
	home, from := netip.MustParsePrefix("10.0.0.2/24"), netip.MustParseAddr("10.0.0.9")
	all := []byte{0xc0, 12} // the name of the service, as in the question
	ptr := func(name string) []byte {
		return record(all, 12, 120, append(append([]byte{byte(len(name))}, name...), all...))
	}
	srv := func(name string, port uint16, host string) []byte {
		body := binary.BigEndian.AppendUint16([]byte{0, 0, 0, 0}, port)
		return record(dnsName(name, "_rfb", "_tcp", "local"), 33, 120, append(body, dnsName(host, "local")...))
	}
	a := func(host string, ip ...byte) []byte { return record(dnsName(host, "local"), 1, 120, ip) }
	for _, c := range []struct {
		name string
		b    []byte
		want []Near
	}{
		{"alone", said(ptr("Desk")), []Near{{"Desk", "10.0.0.9"}}},
		{"a port", said(ptr("Desk"), srv("Desk", 5901, "desk")), []Near{{"Desk", "10.0.0.9:5901"}}},
		{"the usual port", said(ptr("Desk"), srv("Desk", 5900, "desk"), a("desk", 10, 0, 0, 9)), []Near{{"Desk", "10.0.0.9"}}},
		{"for one that sleeps", said(ptr("Desk"), srv("Desk", 5900, "Desk"), a("desk", 10, 0, 0, 30)), []Near{{"Desk", "10.0.0.30"}}},
		{"an address elsewhere", said(ptr("Desk"), srv("Desk", 5900, "desk"), a("desk", 8, 8, 8, 8)), []Near{{"Desk", "10.0.0.9"}}},
		{"my own address", said(ptr("Desk"), srv("Desk", 5900, "desk"), a("desk", 10, 0, 0, 2)), []Near{{"Desk", "10.0.0.9"}}},
		{"a dot in it", said(ptr("Desk 2.0"), srv("Desk 2.0", 5902, "desk")), []Near{{"Desk 2.0", "10.0.0.9:5902"}}},
		{"signs that nobody can read", said(ptr("De\x1b[2Jsk\n\u202e")), []Near{{"De [2Jsk", "10.0.0.9"}}},
		{"no letters", said(ptr("\xff\xfe")), []Near{{"10.0.0.9", "10.0.0.9"}}},
		{"goodbye", said(record(all, 12, 0, append([]byte{4, 'D', 'e', 's', 'k'}, all...))), nil},
		{"another service", said(record(dnsName("_ipp", "_tcp", "local"), 12, 120, dnsName("P", "_ipp", "_tcp", "local"))), nil},
		{"points elsewhere", said(record(all, 12, 120, dnsName("P", "_ipp", "_tcp", "local"))), nil},
		{"a question", question([]string{screens}), nil},
		{"round and round", append(said()[:12], 0xc0, 12, 0, 12, 0, 1), nil},
		{"nothing", nil, nil},
	} {
		if got := nears(read(c.b, from, home, []string{screens})); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if got := read(said(ptr(strings.Repeat("é", 31))), from, home, []string{screens}); len(got) != 1 || len([]rune(got[0].Name)) > mostName {
		t.Errorf("%q", got)
	}
}

func TestFindJoin(t *testing.T) {
	some := []Near{{"Mini", "10.0.0.45"}, {"Desk", "10.0.0.9"}, {"mini", "10.0.0.37"}, {"Mini", "10.0.0.45"}, {"Other", "10.0.0.9"}, {"Mini", "10.0.0.120"}}
	var all []Service
	for _, n := range some {
		all = join(all, Service{screens, n.Name, netip.AddrPortFrom(netip.MustParseAddr(n.Address), 5900)})
	}
	if want := []Near{{"Mini", "10.0.0.45"}, {"Desk", "10.0.0.9"}, {"mini", "10.0.0.37"}, {"Mini", "10.0.0.120"}}; !reflect.DeepEqual(nears(all), want) {
		t.Errorf("%q", all)
	}
	for i := range 100 {
		all = join(all, Service{screens, "a", netip.AddrPortFrom(netip.MustParseAddr("10.0.0.9"), uint16(i+1))})
	}
	if len(all) != mostNear {
		t.Error(len(all))
	}
	// Many of one kind leave room for another one, also at the same place
	if all = join(all, Service{"_wled._tcp", "Shelf", all[0].At}); len(all) != mostNear+1 {
		t.Error(len(all))
	}
}

func FuzzFind(f *testing.F) {
	home, from := netip.MustParsePrefix("10.0.0.2/24"), netip.MustParseAddr("10.0.0.9")
	f.Add(question([]string{screens}))
	f.Add(said(record([]byte{0xc0, 12}, 12, 120, []byte{4, 'D', 'e', 's', 'k', 0xc0, 12})))
	f.Fuzz(func(t *testing.T, b []byte) {
		for _, n := range nears(read(b, from, home, []string{screens, "_wled._tcp"})) {
			if n.Name == "" || strings.ContainsAny(n.Name, "\n\x1b") || !strings.HasPrefix(n.Address, "10.0.0.") {
				t.Fatalf("%q", n)
			}
		}
	})
}

// Two kinds in one question, and lamps without a port of their own are web servers
func TestBrowseRead(t *testing.T) {
	home, from := netip.MustParsePrefix("10.0.0.2/24"), netip.MustParseAddr("10.0.0.9")
	kinds := []string{"_wled._tcp", "_hue._tcp"}
	q := question(kinds)
	b := append([]byte{0, 0, 0x84, 0, 0, 2, 0, 4, 0, 0, 0, 0}, q[12:]...)
	is := func(name, kind string) []byte {
		return record(dnsName(kind, "_tcp", "local"), 12, 120, dnsName(name, kind, "_tcp", "local"))
	}
	port := record(dnsName("Bridge", "_hue", "_tcp", "local"), 33, 120, append([]byte{0, 0, 0, 0, 1, 187}, dnsName("bridge", "local")...))
	for _, r := range [][]byte{is("Shelf", "_wled"), is("Bridge", "_hue"), is("Desk", "_rfb"), port} {
		b = append(b, r...)
	}
	want := []Service{{"_wled._tcp", "Shelf", netip.MustParseAddrPort("10.0.0.9:80")}, {"_hue._tcp", "Bridge", netip.MustParseAddrPort("10.0.0.9:443")}}
	if got := read(b, from, home, kinds); !reflect.DeepEqual(got, want) {
		t.Errorf("%v", got)
	}
}

// With a pretended network: one computer that answers twice
func TestFind(t *testing.T) {
	homes := places()
	if len(homes) == 0 {
		t.Skip("no network here")
	}
	if len(question([]string{screens})) != 33 {
		t.Error(len(question([]string{screens})))
	}
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: homes[0].Addr().AsSlice()})
	if err != nil {
		t.Skip(err)
	}
	defer c.Close()
	go func() {
		b := make([]byte, 100)
		for {
			if _, _, err := c.ReadFromUDP(b); err != nil {
				return
			}
		}
	}()
	from := time.Now()
	if all := find(context.Background(), 200*time.Millisecond, c.LocalAddr().(*net.UDPAddr)); len(all) != 0 || time.Since(from) > time.Second {
		t.Error(all, time.Since(from))
	}
}

// Who is really there. It only counts them, because names are nobody's business.
func TestFindReal(t *testing.T) {
	if os.Getenv("FIND") == "" {
		t.Skip("set FIND=1 to ask the real network")
	}
	all := Find(context.Background(), 2*time.Second)
	ports := 0
	for _, n := range all {
		if strings.Contains(n.Address, ":") {
			ports++
		}
	}
	t.Log(len(all), "computers,", ports, "with a port of their own")
}
