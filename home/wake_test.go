package main

import (
	"bytes"
	"encoding/hex"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCards(t *testing.T) {
	for at, want := range map[string]string{
		"[fe80::5054:ff:fe12:3456%en0]:4244": "52:54:00:12:34:56", "[fe80::0211:22ff:fe33:4455%eth0]:4244": "00:11:22:33:44:55",
		"[fe80::1c2d:3e4f:5a6b:7c8d%en0]:4244": "", "[2001:db8::5054:ff:fe12:3456]:4244": "", "192.0.2.7:4244": "", "": "", "fe80::1": "",
	} {
		if got := cardOf(at).String(); got != want {
			t.Errorf("%q: %q instead of %q", at, got, want)
		}
	}
	file, a, b := filepath.Join(t.TempDir(), "cards"), strings.Repeat("a", 43), strings.Repeat("b", 43)
	at := func(last byte) net.HardwareAddr { return net.HardwareAddr{0x52, 0x54, 0, 0x12, 0x34, last} }
	meetCards(file, a, nil)
	if _, err := os.Stat(file); err == nil {
		t.Error("it wrote something down about nobody")
	}
	meetCards(file, a, at(1))
	meetCards(file, b, at(2), nil, at(2))
	meetCards(file, a, at(1))
	for n := byte(3); n < 8; n++ {
		meetCards(file, a, at(n))
	}
	var got []string
	for _, m := range cardsOf(file, a) {
		got = append(got, m.String()[15:])
	}
	if s := strings.Join(got, " "); s != "04 05 06 07" { // the newest ones
		t.Error(s)
	}
	if m := cardsOf(file, b); len(m) != 1 || m[0].String() != "52:54:00:12:34:02" {
		t.Error(m)
	}
	if i, err := os.Stat(file); err != nil || i.Mode().Perm() != 0o600 {
		t.Error(i.Mode(), err)
	}
}

func TestCall(t *testing.T) {
	m, _ := net.ParseMAC("52:54:00:12:34:56")
	if got := hex.EncodeToString(call(m)); len(got) != 204 || got != "ffffffffffff"+strings.Repeat("525400123456", 16) {
		t.Error(got)
	}
	for _, a := range loud() {
		if a.IP.IsLoopback() || a.IP.To4() != nil && a.IP.To4()[3]&1 == 0 || a.IP.To4() == nil && a.Zone == "" {
			t.Error(a)
		}
	}
}

func TestWakeSaysWhy(t *testing.T) {
	home, file := make([]byte, 32), filepath.Join(t.TempDir(), "cards")
	var out bytes.Buffer
	if err := wake(&out, home, nil, "Kitchen", file, time.Second); err == nil || !strings.Contains(err.Error(), `"Kitchen"`) {
		t.Error(err)
	}
	two := []one{{name: strings.Repeat("a", 43), label: "Old laptop"}, {name: strings.Repeat("b", 43), label: "New laptop"}}
	if err := wake(&out, home, two, "laptop", file, time.Second); err == nil || !strings.Contains(err.Error(), "more than one") {
		t.Error(err)
	}
	if err := wake(&out, home, []one{{name: strings.Repeat("a", 43), label: "Kitchen"}}, "Kitchen", file, time.Second); err == nil || !strings.Contains(err.Error(), "does not know its network card") {
		t.Error(err)
	}
}
