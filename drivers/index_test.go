package drivers

import (
	"math/rand"
	"path"
	"strings"
	"testing"
)

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		p, s string
		want bool
	}{
		{"pci:v00008086d00001E03sv*sd*bc*sc*i*", "pci:v00008086d00001E03sv00001028sd00000535bc01sc06i01", true},
		{"pci:v*d*sv*sd*bc01sc06i01*", "pci:v00008086d00001E03sv00001028sd00000535bc01sc06i01", true},
		{"pci:v*d*sv*sd*bc01sc08i02*", "pci:v00008086d00001E03sv00001028sd00000535bc01sc06i01", false},
		{"usb:v*p*d*dc*dsc*dp*ic02isc0Dip00in*", "usb:v18D1p4EE7d0704dcEFdsc02dp01ic02isc0Dip00in01", true},
		{"cpu:type:x86,ven0000fam0006mod*:feature:*0[0-9A-F]*", "cpu:type:x86,ven0000fam0006mod003A:feature:,0B,", true},
		{"a?c", "abc", true}, {"a?c", "ac", false}, {"*", "", true}, {"", "", true}, {"", "x", false}, {"a*", "", false},
	} {
		if match(c.p, c.s) != c.want {
			t.Errorf("%q and %q: not %v", c.p, c.s, c.want)
		}
	}
	// The standard library knows the same rules when there is no slash
	r := rand.New(rand.NewSource(1))
	pick := func(from string, n int) string {
		var b strings.Builder
		for range r.Intn(n) {
			b.WriteByte(from[r.Intn(len(from))])
		}
		return b.String()
	}
	for range 200000 {
		p, s := pick("ab*?", 9), pick("ab", 12)
		if want, _ := path.Match(p, s); want != match(p, s) {
			t.Fatalf("%q and %q: want %v", p, s, want)
		}
	}
}

func TestIndex(t *testing.T) {
	x := Read(strings.NewReader("kernel/a/ahci.ko.xz: kernel/a/libahci.ko.xz kernel/a/libata.ko.xz kernel/a/scsi_mod.ko.xz\nkernel/a/libahci.ko.xz: kernel/a/libata.ko.xz\nkernel/a/snd-x.ko.xz:\n"),
		strings.NewReader("# x\nalias pci:v*bc01sc06i01* ahci\nalias pci:v* gone\nalias pci:v*bc01* snd-x\n"))
	if d := x.For("pci:v1bc01sc06i01"); len(d) != 2 || d[0] != "ahci" || d[1] != "snd_x" {
		t.Error(d)
	}
	if o := strings.Join(x.Order("ahci"), " "); o != "kernel/a/scsi_mod.ko.xz kernel/a/libata.ko.xz kernel/a/libahci.ko.xz kernel/a/ahci.ko.xz" {
		t.Error(o)
	}
	if x.Order("nothing") != nil {
		t.Error("a module that is not there has an order")
	}
}
