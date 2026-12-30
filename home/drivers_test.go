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
		"all.dep": "kernel/net/phy/libphy.ko.xz:\nkernel/net/e1000e.ko.xz: kernel/net/other.ko.xz\nkernel/net/8390/8390.ko.xz: kernel/lib/crc32.ko.xz\nkernel/lib/crc32.ko.xz:\n" +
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

// lacking is a computer that home has not much to do with
type lacking struct {
	missing string // before
	then    string // and after a start with what home has sent
	modules string
	install bool
	dies    int // so many answers after the start it is gone
	noStart bool

	system  []string // all that it has got
	kept    []bool
	started time.Time
	since   int
}

func (p *lacking) there(t *testing.T) there {
	return there{wait: 10 * time.Millisecond, look: func() {},
		ask: func(method, what string, _ io.Reader, _ int64, w io.Writer) error {
			old := len(p.system) == 0 || time.Since(p.started) < 30*time.Millisecond // the one before still answers
			if !old {
				if p.since++; p.noStart || p.dies > 0 && p.since > p.dies {
					return io.EOF
				}
			}
			switch what {
			case "/report":
				m := p.missing
				if len(p.system) > 0 {
					m = p.then
				}
				disk := ""
				if p.install {
					disk = `"own_disk":"sda",`
				}
				fmt.Fprintf(w, `{"model":"x",%s"missing":[%s]}`, disk, m)
			case "/file?path=/proc/modules":
				io.WriteString(w, p.modules)
			case "/file?path=/proc/uptime":
				if old {
					io.WriteString(w, "4000.10 100.0\n")
				} else {
					fmt.Fprintf(w, "%.3f 0.0\n", time.Since(p.started).Seconds()-0.03)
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
			p.system, p.kept, p.started, p.since = append(p.system, string(s)), append(p.kept, v.Get("keep") != ""), time.Now(), 0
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
	const ne2k = "kernel/net/8390/ne2k-pci.ko.xz\x00"
	for _, c := range []struct {
		name  string
		p     lacking
		keep  bool
		sent  string   // which systems it gets: m for the memory, k to keep
		has   []string // in the last one
		not   []string
		says  []string
		fails string
	}{
		{name: "one works", p: lacking{missing: network + "," + unknown, then: unknown}, sent: "m",
			has:  []string{"SYSTEM\x00\x00070701", ne2k, "lib/modules/6.1-pc/kernel/net/8390/8390.ko.xz\x00", "lib/modules/6.1-pc/kernel/lib/crc32.ko.xz\x00", "alias pci:v000010ECd00008029* ne2k-pci", "alias pci:v00008086d* e1000e", "kernel/net/e1000e.ko.xz:", "TRAILER!!!"},
			not:  []string{"other", "radio", "libphy.ko.xz\x00"},
			says: []string{"network card (10ec:8029): its driver is ne2k_pci.", "card reader (9999:0001): Linux has no driver", "network card (10ec:8029): it works now.", "until it is switched off"}},
		{name: "and stays", p: lacking{missing: network, install: true}, keep: true, sent: "mk", has: []string{ne2k}, says: []string{"it works now", "It stays."}},
		{name: "what did not help does not stay", p: lacking{missing: network + "," + radio, then: radio, install: true}, keep: true, sent: "mk", has: []string{ne2k}, not: []string{"kernel/wifi/radio.ko.xz"}, says: []string{"(2222:0001): still not used", "It stays."}},
		{name: "nowhere to stay", p: lacking{missing: network}, keep: true, fails: "not on a disk"},
		{name: "kept later", p: lacking{install: true, modules: "ne2k_pci 100 0 - Live 0x0\n8390 5 1 ne2k_pci, Live 0x0\n"}, keep: true, sent: "k", has: []string{ne2k}, says: []string{"Nothing is lacking", "It stays."}},
		{name: "kept later, with another part that nobody can help", p: lacking{install: true, missing: unknown, then: unknown, modules: "ne2k_pci 100 0 - Live 0x0\n"}, keep: true, sent: "k", has: []string{ne2k}, says: []string{"It stays."}},
		{name: "what came before comes along", p: lacking{missing: network, modules: "other 100 0 - Live 0x0\nlibphy 5 1 other, Live 0x0\nstrange 1 0 - Live 0x0\n"}, sent: "m",
			has: []string{"kernel/net/other.ko.xz\x00", ne2k}, not: []string{"strange", "libphy.ko.xz\x00"}, says: []string{"it works now"}},
		{name: "a file of the maker", p: lacking{missing: radio, then: radio, install: true}, keep: true, sent: "m", has: []string{"kernel/wifi/radio.ko.xz"}, says: []string{"still not used. This driver can want a file of the maker, for example radio/first.bin"}, fails: "not helped"},
		{name: "it is there already", p: lacking{missing: stuck}, says: []string{"its driver e1000e is there already"}, fails: "nothing that home could bring"},
		{name: "a newer drive has it", p: lacking{missing: strings.Replace(stuck, `,"file":true`, "", 1)}, sent: "m", not: []string{"e1000e.ko.xz\x00"}, says: []string{"it works now"}},
		{name: "an old BytesOS", p: lacking{missing: `{"kind":"Wi-Fi","bus":"pci","id":"2222:0001"}`}, says: []string{"too old to say more"}, fails: "nothing that home could bring"},
		{name: "all is well", says: []string{"Nothing is lacking"}},
		{name: "all is well, and there is nothing to keep", p: lacking{install: true}, keep: true, says: []string{"Nothing is lacking"}},
		{name: "gone", p: lacking{missing: network, noStart: true}, sent: "m", fails: "does not answer"},
		{name: "it dies at once", p: lacking{missing: network, install: true, dies: 1}, keep: true, sent: "m", fails: "did not answer any more"},
		{name: "it dies after its first report", p: lacking{missing: network, install: true, dies: 2}, keep: true, sent: "m", fails: "did not answer any more"},
	} {
		var out strings.Builder
		err := bring(c.p.there(t), file, c.keep, &out)
		if (err == nil) != (c.fails == "") || err != nil && !strings.Contains(err.Error(), c.fails) {
			t.Error(c.name, err)
		}
		sent, last := "", ""
		for i, k := range c.p.kept {
			sent, last = sent+map[bool]string{true: "k", false: "m"}[k], c.p.system[i]
		}
		if sent != c.sent {
			t.Errorf("%s: sent %q and not %q", c.name, sent, c.sent)
		}
		for _, x := range c.has {
			if !strings.Contains(last, x) {
				t.Errorf("%s: no %q in the system", c.name, x)
			}
		}
		for _, x := range c.not {
			if strings.Contains(last, x) {
				t.Errorf("%s: %q is in the system", c.name, x)
			}
		}
		for _, x := range c.says {
			if !strings.Contains(out.String(), x) {
				t.Errorf("%s: does not say %q but\n%s", c.name, x, out.String())
			}
		}
		if err != nil && strings.Contains(out.String(), "works now") || c.keep && strings.Contains(out.String(), "switched off") {
			t.Error(c.name, out.String())
		}
	}
	if err := bring(there{}, filepath.Join(t.TempDir(), "nothing"), false, io.Discard); err == nil {
		t.Error("a store that is not there")
	}
	// Whatever it claims to have, home is done with it soon
	many := lacking{missing: strings.Repeat(unknown+",", 200000) + unknown}
	var out strings.Builder
	if err := bring(many.there(t), file, false, &out); err == nil || strings.Count(out.String(), "\n") > 10 {
		t.Error("too many", err, strings.Count(out.String(), "\n"))
	}
}

// A driver of the drive has all that it needs there, also when the store would know more for it
func TestNeed(t *testing.T) {
	s, err := openStore(aStore(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.zip.Close()
	if f := s.need([]string{"e1000e", "nobody"}); len(f) != 0 {
		t.Error(f)
	}
	if f := s.need([]string{"ne2k_pci", "ne2k_pci"}); len(f) != 3 {
		t.Error(f)
	}
}
