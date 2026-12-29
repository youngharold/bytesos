package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestJoined(t *testing.T) {
	const size = 1 << 20
	for _, c := range []struct {
		fromEnd, block int
		what           string
		want           bool
	}{
		{1024, 512, "Intel Raid ISM Cfg Sig. 1.0.00", true}, {8192, 4096, "Intel Raid ISM Cfg Sig. 1.3.00", true}, {8192, 512, "Intel Raid ISM Cfg Sig. ", false},
		{1024, 512, "NVIDIA  ", true}, {512, 512, "\xde\x11\xde\x11", true}, {255 * 512, 512, "Promise Technology, Inc.", true}, {254 * 512, 512, "Promise Technology, Inc.", false},
		{512, 512, "EFI PART", false}, {1024, 0, "Intel Raid ISM", false}, {1024, 1 << 40, "", false}, {1024, -5, "", false},
	} {
		b := make([]byte, size)
		copy(b[size-c.fromEnd:], c.what)
		if joined(bytes.NewReader(b), size, c.block) != c.want {
			t.Errorf("%+v", c)
		}
	}
	if joined(bytes.NewReader(nil), size, 512) || joined(bytes.NewReader(nil), 0, 512) {
		t.Error("nothing")
	}
	one := Disk{Name: "nvme0n1", ID: "1", GB: 512, Kind: "NVMe SSD", Contents: "a part of a RAID", Raid: true}
	fits := []Disk{one, {Name: "sda", ID: "2", GB: 500, Kind: "SSD"}}
	flat := func(p string) string { return strings.Join(strings.Fields(p), " ") }
	if p := flat(whichDisk(fits)); !strings.Contains(p, "with a part of a RAID, nvme0n1 IT IS A PART OF A RAID, together with other disks 2 ") || strings.Contains(p, "written to the others") {
		t.Error(p)
	}
	if p := flat(maySheet(one, false)); !strings.Contains(p, "IT IS A PART OF A RAID") {
		t.Error(p)
	}
	if p := flat(whichDisk(fits[1:])); strings.Contains(p, "RAID") || !strings.Contains(p, "written to the others") {
		t.Error(p)
	}
}

// Everything on the page of text stays inside of its 80 letters
func TestLongRemarks(t *testing.T) {
	for _, how := range []string{hiddenRAID, hiddenStrange} {
		r := Report{Locked: true, Hidden: how, Disks: []Disk{{Name: "nvme0n1", GB: 512, Kind: "NVMe SSD", Model: strings.Repeat("x", 40), Contents: "Windows, a part of a RAID", Raid: true}}}
		p := strings.NewReplacer("\x1b[1;35m", "", "\x1b[0m", "").Replace(page(r, true, false, "", ""))
		for _, l := range strings.Split(p, "\n") {
			if len(l) > 80 {
				t.Errorf("wider than 80: %q", l)
			}
		}
		if !strings.Contains(strings.Join(strings.Fields(p), " "), "a part of a RAID") {
			t.Error(p)
		}
	}
}

// A dead sector beside the note does not hide it
func TestJoinedOnADyingDisk(t *testing.T) {
	d := &tray{b: make([]byte, 1<<20)}
	copy(d.b[1<<20-1024:], "Intel Raid ISM Cfg Sig. ")
	d.dead = 1<<20 - 63*512
	if !joined(d, 1<<20, 512) {
		t.Error("it is not seen")
	}
}
