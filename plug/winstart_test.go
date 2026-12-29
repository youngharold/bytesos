package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func aTable(block int) []byte {
	b, le := make([]byte, tableSize), binary.LittleEndian
	b[510], b[511] = 0x55, 0xaa
	h := b[block:]
	copy(h, "EFI PART")
	le.PutUint64(h[72:], 2)
	le.PutUint32(h[80:], 128)
	le.PutUint32(h[84:], 128)
	for i, kind := range []string{"a4bb94ded106404da16abfd50179d6ac", "28732ac11ff8d211ba4b00a0c93ec93b", "a2a0d0ebe5b9334487c068b6b72699c7"} {
		e := b[2*block+i*128:]
		k, _ := hex.DecodeString(kind)
		copy(e, k)
		copy(e[16:32], bytes.Repeat([]byte{byte(0xa0 + i)}, 16))
		le.PutUint64(e[32:], uint64(2048+i*204800))
		le.PutUint64(e[40:], uint64(2048+(i+1)*204800-1))
	}
	return b
}

func TestWindowsLine(t *testing.T) {
	for _, block := range []int{512, 4096} {
		all := startParts(aTable(block), block)
		if len(all) != 1 || all[0].n != 2 || all[0].from != 206848 || all[0].sectors != 204800 || all[0].id[0] != 0xa1 {
			t.Fatalf("%d: %+v", block, all)
		}
	}
	p := startParts(aTable(512), 512)[0]
	line := windowsLine(p)
	// as Windows itself writes it, without the part for its own use behind it
	want := "01000000" + "7400" + hex.EncodeToString(utf16z("Windows Boot Manager")) + "04012a00" + "02000000" + "0028030000000000" + "0020030000000000" + "a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1" + "0202" +
		"04044600" + hex.EncodeToString(utf16z(`\EFI\Microsoft\Boot\bootmgfw.efi`)) + "7fff0400"
	if hex.EncodeToString(line) != want {
		t.Errorf("\n%x\n%s", line, want)
	}
	if slashes(windowsBook) != "EFI/Microsoft/Boot/BCD" {
		t.Error(slashes(windowsBook))
	}
}

func TestForgotten(t *testing.T) {
	p := startParts(aTable(512), 512)[0]
	line, dir := windowsLine(p), t.TempDir()
	put := func(name string, b []byte) error { return os.WriteFile(filepath.Join(dir, name), b, 0o600) }
	set := func(n string, l []byte) { put(n+startVars, append([]byte{7, 0, 0, 0}, l...)) }
	get := func(n string) string {
		b, _ := os.ReadFile(filepath.Join(dir, n+startVars))
		return hex.EncodeToString(b[min(4, len(b)):])
	}
	old := p // a disk from before
	old.id[3]++
	goes := func(want leads, why string) {
		t.Helper()
		if got, err := canStart(dir); err != nil || got != want {
			t.Errorf("%d instead of %d, %v: %s", got, want, err, why)
		}
	}
	made := func(title string, way ...byte) []byte { // a line with this way to go
		way = append(way, 0x7f, 0xff, 4, 0)
		return slices.Concat([]byte{1, 0, 0, 0, byte(len(way)), 0}, utf16z(title), way)
	}
	pci := []byte{2, 1, 12, 0, 0xd0, 0x41, 3, 10, 0, 0, 0, 0, 1, 1, 6, 0, 2, 0x1f}
	usb := made("UEFI: a stick", append(pci, 3, 5, 6, 0, 1, 0)...)
	whole := made("UEFI: SAMSUNG SSD", append(pci, 3, 18, 10, 0, 0, 0, 0xff, 0xff, 0, 0)...)

	if _, err := canStart(dir); err == nil {
		t.Error("a folder without anything is not an empty list")
	}
	set("SecureBoot", []byte{1})
	goes(nowhere, "an empty list starts nothing")
	set("Boot0000", usb)
	set("BootOrder", []byte{0, 0})
	goes(nowhere, "a stick is not a disk of this computer")
	for _, c := range []struct {
		want leads
		why  string
		line []byte
	}{
		{perhaps, "a whole disk", whole},
		{perhaps, "a whole NVMe disk", made("UEFI: NVMe", append(pci, 3, 23, 16, 0, 1, 0, 0, 0, 1, 2, 3, 4, 5, 6, 7, 8)...)},
		{perhaps, "nobody knows what", made("Something", pci...)},
		{oldWay, "a hard disk the old way", made("Hard Drive", 5, 1, 9, 0, 2, 0, 0, 0, 0)},
		{nowhere, "a CD the old way", made("CDROM", 5, 1, 9, 0, 3, 0, 0, 0, 0)},
		{nowhere, "the network", made("IPv4", append(pci, 3, 11, 37, 0, 1, 2, 3, 4, 5, 6, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0)...)},
		{nowhere, "the menu of the BIOS", made("Setup", 4, 7, 20, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 4, 6, 20, 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)},
		{nowhere, "a part of a stick", made("UEFI: a stick, part 1", append(append(pci, 3, 5, 6, 0, 1, 0), 4, 1, 42, 0)...)},
		{toDisk, "it is cut off", whole[:len(whole)-9]},
		{toDisk, "a step without a length", made("x", 2, 1, 0, 0)},
		{toDisk, "a title without an end", []byte{1, 0, 0, 0, 4, 0, 'x', 0, 'y', 0}},
		{toDisk, "a disk that is not here, or that nobody sees", windowsLine(old)},
	} {
		if got := leadsTo(c.line); got != c.want {
			t.Errorf("%d instead of %d: %s", got, c.want, c.why)
		}
	}
	l, err := lineOf(dir, p)
	if err != nil || !bytes.Equal(l, line) {
		t.Fatalf("%x %v", l, err)
	}
	if changed, err := lineFirst(dir, "", l, put); err != nil || !changed || get("BootOrder") != "01000000" || get("Boot0001") != hex.EncodeToString(line) || get("Boot0000") != hex.EncodeToString(usb) {
		t.Error(changed, err, get("BootOrder"))
	}
	if isFirst(dir, line) != nil || isFirst(dir, usb) == nil {
		t.Error("it stands at the top")
	}
	goes(toDisk, "now it leads there")
	if changed, err := lineFirst(dir, "", l, put); err != nil || changed {
		t.Error("it writes what is there already:", err)
	}

	// Windows writes something for its own use behind it, and some BIOS change the letters.
	// Somebody has switched it off
	own := append(bytes.Replace(line, utf16z(`\EFI\Microsoft`)[:28], utf16z(`\efi\MICROSOFT`)[:28], 1), "WINDOWS and more"...)
	own[0] = 0
	set("Boot0001", own)
	goes(nowhere, "a line that is not in use")
	l, err = lineOf(dir, p)
	if own[0] = 1; err != nil || !bytes.Equal(l, own) {
		t.Fatalf("%x %v", l, err)
	}
	if changed, err := lineFirst(dir, "", l, put); err != nil || !changed || get("BootOrder") != "01000000" || get("Boot0001") != hex.EncodeToString(own) || get("Boot0002") != "" {
		t.Error("its own line is used again, and no second one is made:", changed, err, get("BootOrder"), get("Boot0002"))
	}

	// Another system on the same disk stands in the list, or BytesOS does
	linux := bytes.Replace(line, utf16z(windowsTitle), utf16z("ubuntu"), 1)
	for _, l := range [][]byte{linux, startLine(part{0xef, 2048, 0x17000})} {
		set("Boot0001", l)
		goes(toDisk, "somebody has chosen what this computer starts")
	}
	set("BootOrder", []byte{0, 0})
	goes(nowhere, "a line outside of the order is never tried")
	os.Remove(filepath.Join(dir, "BootOrder"+startVars))
	set("Boot0001", linux)
	goes(toDisk, "without an order every line counts")
	os.Mkdir(filepath.Join(dir, "BootOrder"+startVars), 0o700) // it is there and cannot be read
	if _, err := canStart(dir); err == nil {
		t.Error("a list that cannot be read is not an empty one")
	}
}

func TestKnown(t *testing.T) {
	for _, block := range []int{512, 4096} {
		if !known(aTable(block), block) || !known(make([]byte, tableSize), block) {
			t.Error("a new table, and a disk without any")
		}
		old := aTable(block)
		clear(old[block : block+8])
		if known(old, block) {
			t.Error("a table of the old kind, or a broken one")
		}
	}
	for _, c := range []struct {
		old  bool
		why  string
		make func(b []byte)
	}{
		{false, "a new table", func([]byte) {}},
		{true, "a start program of its own for old computers", func(b []byte) { copy(b[1024:], "Hah!IdontNeedEFI") }},
		{false, "an old table with files only", func(b []byte) { clear(b[512:520]) }},
		{true, "an old table with a part to start", func(b []byte) { clear(b[512:520]); b[462] = 0x80 }},
		{false, "nothing at all", func(b []byte) { clear(b) }},
	} {
		b := aTable(512)
		if c.make(b); startsOld(b, 512) != c.old {
			t.Error(c.why)
		}
	}
	if known(make([]byte, 100), 512) || known(make([]byte, tableSize), 0) {
		t.Error("too little")
	}
}

func TestHidden(t *testing.T) {
	sys := t.TempDir()
	set := func(dev, name, what string) {
		d := filepath.Join(sys, "bus/pci/devices", dev)
		os.MkdirAll(d, 0o700)
		os.WriteFile(filepath.Join(d, name), []byte(what+"\n"), 0o600)
	}
	for i, c := range []struct {
		dev, name, what string
		want            string
	}{
		{"0000:00:02.0", "class", "0x030000", ""}, // graphics without a driver
		{"0000:00:1f.2", "driver", "", ""},
		{"0000:00:1f.2", "class", "0x010601", ""}, // disks with one
		{"0000:00:1f.2", "remapped_nvme", "0", ""},
		{"0000:00:1f.2", "remapped_nvme", "1", hiddenRAID},
		{"0000:00:1f.2", "remapped_nvme", "0", ""},
		{"0000:00:0e.0", "class", "0x010400", hiddenStrange}, // disks without one
		{"0000:00:1f.2", "remapped_nvme", "2", hiddenRAID},   // the one that somebody can do something about
	} {
		if set(c.dev, c.name, c.what); hidden(sys) != c.want {
			t.Error(i, c)
		}
	}
}
