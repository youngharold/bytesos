package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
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
	can := func(parts ...startPart) bool {
		yes, err := canStart(dir, parts)
		if err != nil {
			t.Fatal(err)
		}
		return yes
	}
	old := p // a disk from before, that is still in the computer
	old.id[3]++
	usb := append([]byte{1, 0, 0, 0, 4, 0}, append(utf16z("UEFI: a stick"), 0x7f, 0xff, 4, 0)...)

	if can(p) { // nothing is there at all
		t.Error("an empty list starts nothing")
	}
	set("Boot0000", usb)
	set("BootOrder", []byte{0, 0})
	if can(p, old) {
		t.Error("a stick is not a disk of this computer")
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
	if !can(p) || !can(old, p) || can(old) {
		t.Error("a line of one disk is enough for all, and it has to be one of them")
	}
	if changed, err := lineFirst(dir, "", l, put); err != nil || changed {
		t.Error("it writes what is there already:", err)
	}

	// Windows writes something for its own use behind it, and some BIOS change the letters.
	// Somebody has switched it off
	own := append(bytes.Replace(line, utf16z(`\EFI\Microsoft`)[:28], utf16z(`\efi\MICROSOFT`)[:28], 1), "WINDOWS and more"...)
	own[0] = 0
	set("Boot0001", own)
	if can(p) {
		t.Error("a line that is not in use")
	}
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
		if !can(p, old) {
			t.Error("somebody has chosen what this computer starts")
		}
	}
	set("BootOrder", []byte{0, 0})
	if can(p) {
		t.Error("a line outside of the order is never tried")
	}
	os.Remove(filepath.Join(dir, "BootOrder"+startVars))
	set("Boot0001", linux)
	if !can(p) {
		t.Error("without an order every line counts")
	}
	os.Mkdir(filepath.Join(dir, "BootOrder"+startVars), 0o700) // it is there and cannot be read
	if _, err := canStart(dir, []startPart{p}); err == nil {
		t.Error("a list that cannot be read is not an empty one")
	}
}
