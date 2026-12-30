package main

import (
	"bytes"
	"bytesos/cable"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// What a computer gives away is what it was installed from, and nothing that it keeps
func TestDriveOn(t *testing.T) {
	image, err := os.ReadFile(os.Getenv("PLUG_IMAGE"))
	if err != nil {
		t.Skip("needs PLUG_IMAGE")
	}
	disk := func(name string) paper {
		f, err := os.Create(filepath.Join(t.TempDir(), name))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		if err := f.Truncate(2 << 30); err != nil { // hardly any of it is ever written
			t.Fatal(err)
		}
		return paper{f}
	}
	if err := forDisk(image); err != nil {
		t.Fatal(err)
	}
	p := disk("one")
	if _, err := driveOn(p, 1<<30); err != errNotOurs {
		t.Error("an empty disk", err)
	}
	if err := install(p, 2<<30, bytes.NewReader(image), int64(len(image)), Own{Key: "the secret of this computer", Home: "its home"}); err != nil {
		t.Fatal(err)
	}
	got, err := driveOn(p, 1<<30)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got[sector:], image[sector:]) || bytes.Contains(got, []byte("the secret")) || bytes.Contains(got, []byte("its home")) {
		t.Error("it is not the same drive")
	}
	if parts, err := partitions(got[:sector]); err != nil || len(parts) != 1 {
		t.Error(parts, err)
	}
	// and the next one can be installed from it
	q := disk("two")
	if err := install(q, 2<<30, bytes.NewReader(got), int64(len(got)), Own{Key: "another"}); err != nil {
		t.Error(err)
	}
	if again, err := driveOn(q, 1<<30); err != nil || !bytes.Equal(again, got) {
		t.Error("the third one gets something else", err)
	}
	if _, err := driveOn(p, 1<<20); err == nil {
		t.Error("it did not look at the memory")
	}
	s := disk("stick")
	s.WriteAt(image, 0)
	if _, err := driveOn(s, 1<<30); err != errNotOurs { // a stick may have the key of a Wi-Fi
		t.Error("a stick", err)
	}
}

func TestWired(t *testing.T) {
	sys := t.TempDir()
	put := func(p, s string) {
		os.MkdirAll(filepath.Join(sys, filepath.Dir(p)), 0o755)
		os.WriteFile(filepath.Join(sys, p), []byte(s), 0o644)
	}
	put("class/net/eth0/device/vendor", "0x8086")
	put("class/net/eth0/carrier", "0\n")
	put("class/net/eth1/device/vendor", "0x10ec")
	put("class/net/eth1/carrier", "1\n")
	put("class/net/wlan0/device/vendor", "0x8086")
	put("class/net/wlan0/phy80211/name", "phy0")
	put("class/net/wlan0/carrier", "1\n")
	put("class/net/lo/carrier", "1\n")
	if all, on := strings.Join(wired(sys, false), " "), strings.Join(wired(sys, true), " "); all != "eth0 eth1" || on != "eth1" {
		t.Error(all, on)
	}
}

func TestGivingPages(t *testing.T) {
	for _, p := range []string{giving(nil, false, false, false, false), giving([]string{"52:54:00:12:34:56 asks for a system. It gets BytesOS."}, false, false, false, false), giving([]string{"1", "2", "3", "It has fetched BytesOS for its disk. You can end this when its own screen says that it is done."}, true, true, false, false), giving([]string{"1", "2"}, true, false, false, false), giving([]string{"1"}, true, true, true, false), giving([]string{"1", "2", "3", "4"}, true, true, true, true), giving([]string{"1", "2", "3", "4"}, false, false, false, true), isStraight("no router on the network cable has given an address to this computer")} {
		if n := strings.Count(p, "\n"); n > 24 || strings.Contains(p, "\n\n\n") {
			t.Errorf("%d lines:\n%s", n, p)
		}
	}
	card := "52:54:00:12:34:56"
	back := []string{card + " asks for a system. It gets BytesOS.", card + " has come back without a word from BytesOS. This time it starts in a careful way.",
		card + " has come back without a word from BytesOS. This time it starts with as little as possible, which is slow.",
		card + " has come back again without a word from BytesOS. It gets nothing more. BytesOS cannot start on it yet, or does not know its network card. Its screen says which."}
	p := giving(back[:3], true, true, true, true)
	if n := strings.Count(p, "\n"); n > 24 || !strings.Contains(p, "stands still") || !strings.Contains(p, "BytesOS starts on") || !strings.Contains(p, "as little as") {
		t.Errorf("%d lines:\n%s", n, p)
	}
	p = giving(back, true, true, true, true)
	if n := strings.Count(p, "\n"); n > 24 || strings.Contains(p, "stands still") || !strings.Contains(p, "BytesOS did not start on") || !strings.Contains(p, "nothing more") {
		t.Errorf("%d lines:\n%s", n, p)
	}
	p = giving(append(back[1:3:3], cable.ItRuns), true, true, true, true)
	if n := strings.Count(p, "\n"); n > 24 || strings.Contains(p, "stands still") || !strings.Contains(p, "BytesOS runs on") || strings.Contains(p, cable.ItRuns) || strings.Contains(p, "\n\n\n") {
		t.Errorf("%d lines:\n%s", n, p)
	}
	if p = giving(nil, true, false, false, false); strings.Contains(p, "stands still") || strings.Contains(p, "\n\n\n") {
		t.Error("it would get nothing:", p)
	}
	if got := startWord("quiet plug.net plug.from=fe80::1/2/3 x", "plug.from="); got != "fe80::1/2/3" || startWord("a b", "plug.from=") != "" {
		t.Error(got)
	}
	line := "quiet plug.net plug.home=abc plug.from=fe80::1/2/3 plug.mark=XY plug.build=12"
	if got := nextLine(line, "1", ""); strings.Contains(got, "plug.from") || strings.Contains(got, "plug.mark") || strings.Contains(got, "plug.net") || !strings.Contains(got, "plug.build=12") {
		t.Error(got)
	}
	if got := nextLine(line, "memory", ""); !strings.Contains(got, "plug.from=fe80::1/2/3") || !strings.Contains(got, "plug.mark=XY") {
		t.Error(got)
	}
}

// Every key that the page of text offers must also come through
func TestOfferedKeys(t *testing.T) {
	r := Report{Windows: true, Tall: true, Rises: true, Gives: true, Room: true, Air: true, Open: true, Strong: "Claude"}
	n := 0
	for _, l := range strings.Split(page(r, true, false, "", ""), "\n") {
		for _, w := range strings.Split(strings.TrimSpace(l), "     ") { // "O  switch off     R  restart"
			if w = strings.TrimSpace(w); len(w) < 4 || w[1:3] != "  " || w[0] < 'A' || w[0] > 'Z' {
				continue
			}
			n++
			p := presses{c: make(chan byte, 1)}
			p.add(w[0])
			select {
			case k := <-p.c:
				if k != w[0]|0x20 {
					t.Errorf("%q gives %c", w, k)
				}
			default:
				t.Errorf("nothing happens after %q", w)
			}
		}
	}
	if n < 13 {
		t.Error("only", n, "keys were found on the page")
	}
}

// Each card gets a network that this computer has nowhere else
func TestOwnNets(t *testing.T) {
	p := netip.MustParsePrefix
	got := ownNets([]string{"eth0", "eth1"}, []netip.Prefix{p("192.168.0.7/24"), p("10.77.1.9/24"), p("fe80::1/64")})
	if len(got) != 2 || got["eth0"] != p("10.77.0.1/24") || got["eth1"] != p("10.77.2.1/24") {
		t.Error(got)
	}
	if got := ownNets([]string{"eth0"}, []netip.Prefix{p("10.0.0.7/8")}); got["eth0"] != p("172.30.0.1/24") {
		t.Error(got)
	}
	if got := ownNets([]string{"eth0"}, []netip.Prefix{p("10.0.0.7/8"), p("172.16.0.1/12")}); len(got) != 0 {
		t.Error("it takes a network that is there already: ", got)
	}
}
