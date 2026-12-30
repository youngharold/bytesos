package main

import (
	"archive/zip"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// a small store: the drive has libphy, home has more
func aStore(t *testing.T) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "drivers.zip")
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	z := zip.NewWriter(f)
	for n, s := range map[string]string{
		"release": "6.1-pc", "kernel": "KERNEL", "system": "SYSTEM",
		"drive.dep":   "kernel/net/phy/libphy.ko.xz:\nkernel/net/e1000e.ko.xz:\n",
		"drive.alias": "alias pci:v00008086d* e1000e\n",
		"all.dep": "kernel/net/phy/libphy.ko.xz:\nkernel/net/e1000e.ko.xz:\nkernel/net/8390/8390.ko.xz: kernel/lib/crc32.ko.xz\nkernel/lib/crc32.ko.xz:\n" +
			"kernel/net/8390/ne2k-pci.ko.xz: kernel/net/8390/8390.ko.xz\nkernel/net/other.ko.xz: kernel/net/phy/libphy.ko.xz\nkernel/wifi/radio.ko.xz:\n",
		"all.alias":                          "alias pci:v00008086d* e1000e\nalias pci:v000010ECd00008029* ne2k-pci\nalias pci:v00001111d* other\nalias pci:v00002222d* radio\n",
		"firmware":                           "radio: radio/first.bin radio/second.bin\n",
		"modules/kernel/net/8390/8390.ko.xz": "8390", "modules/kernel/lib/crc32.ko.xz": "crc", "modules/kernel/net/8390/ne2k-pci.ko.xz": "ne2k",
		"modules/kernel/net/other.ko.xz": "other", "modules/kernel/wifi/radio.ko.xz": "radio",
	} {
		w, _ := z.Create(n)
		io.WriteString(w, s)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return name
}

type lacking struct {
	missing string // before
	then    string // and after a start with what home has sent
	modules string
	system  string
	keep    bool
	deaf    bool
	started time.Time
}

func (p *lacking) there(t *testing.T) there {
	return there{wait: 10 * time.Millisecond, look: func() {},
		ask: func(method, what string, _ io.Reader, _ int64, w io.Writer) error {
			switch what {
			case "/report":
				m := p.missing
				if p.system != "" {
					m = p.then
				}
				fmt.Fprintf(w, `{"model":"x","missing":[%s]}`, m)
			case "/file?path=/proc/modules":
				io.WriteString(w, p.modules)
			case "/file?path=/proc/uptime":
				if p.system == "" || time.Since(p.started) < 50*time.Millisecond { // the one before still answers
					io.WriteString(w, "4000.10 100.0\n")
				} else if p.deaf {
					return io.EOF
				} else {
					fmt.Fprintf(w, "%.3f 0.0\n", time.Since(p.started).Seconds()-0.05)
				}
			default:
				t.Error(method, what)
			}
			return nil
		},
		send: func(to string, v url.Values, files [][2]string, _ io.Writer) error {
			k, _ := os.ReadFile(files[0][1])
			s, _ := os.ReadFile(files[1][1])
			if to != "/system" || string(k) != "KERNEL" || files[0][0] != "kernel" || files[1][0] != "system" {
				t.Error(to, string(k), files)
			}
			p.system, p.keep, p.started = string(s), v.Get("keep") != "", time.Now()
			return nil
		}}
}

const (
	network = `{"kind":"network card","bus":"pci","id":"10ec:8029","alias":"pci:v000010ECd00008029sv0sd0bc02sc00i00"}`
	unknown = `{"kind":"card reader","bus":"pci","id":"9999:0001","alias":"pci:v00009999d00000001"}`
	radio   = `{"kind":"Wi-Fi","bus":"pci","id":"2222:0001","alias":"pci:v00002222d00000001"}`
	stuck   = `{"kind":"network card","bus":"pci","id":"8086:0001","alias":"pci:v00008086d00000001","file":true}`
)

func TestBring(t *testing.T) {
	file := aStore(t)
	for _, c := range []struct {
		name  string
		p     lacking
		keep  bool
		has   []string // in the system that it gets
		not   []string
		says  []string
		fails string
	}{
		{name: "one works", p: lacking{missing: network + "," + unknown, then: unknown},
			has:  []string{"SYSTEM\x00\x00070701", "lib/modules/6.1-pc/kernel/net/8390/ne2k-pci.ko.xz", "lib/modules/6.1-pc/kernel/net/8390/8390.ko.xz", "lib/modules/6.1-pc/kernel/lib/crc32.ko.xz", "alias pci:v000010ECd00008029* ne2k-pci", "alias pci:v00008086d* e1000e", "kernel/net/e1000e.ko.xz:", "TRAILER!!!"},
			not:  []string{"other", "radio", "libphy.ko.xz\x00"},
			says: []string{"network card (10ec:8029): its driver is ne2k_pci.", "card reader (9999:0001): Linux has no driver", "network card (10ec:8029): it works now.", "until it is switched off"}},
		{name: "and stays", p: lacking{missing: network}, keep: true, has: []string{"ne2k"}, says: []string{"it works now"}},
		{name: "what came before comes along", p: lacking{missing: network, modules: "other 100 0 - Live 0x0\nlibphy 5 1 other, Live 0x0\nstrange 1 0 - Live 0x0\n"},
			has: []string{"kernel/net/other.ko.xz\x00", "ne2k"}, not: []string{"strange", "libphy.ko.xz\x00"}, says: []string{"it works now"}},
		{name: "a file of the maker", p: lacking{missing: radio, then: radio}, has: []string{"kernel/wifi/radio.ko.xz"}, says: []string{"still not used. This driver can want a file of the maker, for example radio/first.bin"}, fails: "not helped"},
		{name: "it is there already", p: lacking{missing: stuck}, says: []string{"its driver e1000e is there already"}, fails: "nothing that home could bring"},
		{name: "an old BytesOS", p: lacking{missing: `{"kind":"Wi-Fi","bus":"pci","id":"2222:0001"}`}, says: []string{"too old to say more"}, fails: "nothing that home could bring"},
		{name: "all is well", says: []string{"Nothing is lacking"}},
		{name: "gone", p: lacking{missing: network, deaf: true}, has: []string{"ne2k"}, fails: "does not answer"},
	} {
		var out strings.Builder
		err := bring(c.p.there(t), file, c.keep, &out)
		if (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Error(c.name, err)
		}
		if (c.p.system == "") != (c.has == nil) || c.p.keep != c.keep {
			t.Error(c.name, "sent", len(c.p.system), c.p.keep)
		}
		for _, x := range c.has {
			if !strings.Contains(c.p.system, x) {
				t.Errorf("%s: no %q in the system", c.name, x)
			}
		}
		for _, x := range c.not {
			if strings.Contains(c.p.system, x) {
				t.Errorf("%s: %q is in the system", c.name, x)
			}
		}
		for _, x := range c.says {
			if !strings.Contains(out.String(), x) {
				t.Errorf("%s: does not say %q but\n%s", c.name, x, out.String())
			}
		}
		if c.keep && strings.Contains(out.String(), "switched off") {
			t.Error(c.name, out.String())
		}
	}
	if err := bring(there{}, filepath.Join(t.TempDir(), "nothing"), false, io.Discard); err == nil {
		t.Error("a store that is not there")
	}
}
