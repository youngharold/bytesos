package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartLine(t *testing.T) {
	// Written out by hand after chapters 3.1.3 and 10.3 of the UEFI standard
	want := "01000000" + "5e00" + // in use, 94 bytes of way
		"42007900740065007300" + "4f0053000000" + // BytesOS
		"04012a00" + "01000000" + "0008000000000000" + "0070010000000000" + "42595453" + strings.Repeat("00", 12) + "0101" +
		"04043000" + hex.EncodeToString(utf16z(`\EFI\BOOT\BOOTX64.EFI`)) + "7fff0400"
	got := hex.EncodeToString(startLine(part{0xef, 2048, 0x17000}))
	if got != want {
		t.Errorf("\n%s\n%s", got, want)
	}
}

func TestStartFirst(t *testing.T) {
	dir, wrote := t.TempDir(), 0
	set := func(name, h string) {
		b, err := hex.DecodeString(h)
		if err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(dir, name+startVars), append([]byte{7, 0, 0, 0}, b...), 0o600)
	}
	get := func(name string) string {
		b, _ := os.ReadFile(filepath.Join(dir, name+startVars))
		if len(b) < 4 {
			return "none"
		}
		return hex.EncodeToString(b[4:])
	}
	put := func(name string, b []byte) error { wrote++; return os.WriteFile(filepath.Join(dir, name), b, 0o600) }
	p := part{0xef, 2048, 0x17000}
	line := hex.EncodeToString(startLine(p))

	// A list that is empty
	if changed, err := startFirst(dir, p, put); err != nil || !changed || get("BootOrder") != "0000" || get("Boot0000") != line || wrote != 2 {
		t.Fatal(changed, err, get("BootOrder"), wrote)
	}
	if changed, err := startFirst(dir, p, put); err != nil || changed || wrote != 2 {
		t.Fatal("it writes again what is there:", changed, err, wrote)
	}

	// One with others in it. They keep their lines and their order
	os.RemoveAll(dir)
	os.Mkdir(dir, 0o700)
	set("Boot0000", "0100000004005700000004000000")
	set("Boot0001", "0100000004005800000004000000")
	set("Boot0003", "01")
	set("BootOrder", "030000000100")
	set("BootCurrent", "0000")
	os.WriteFile(filepath.Join(dir, "Boot0002-another-owner"), []byte("none of ours"), 0o600)
	if startedByLine(dir) {
		t.Fatal("that was the other one")
	}
	if changed, err := startFirst(dir, p, put); err != nil || !changed || get("Boot0002") != line || get("BootOrder") != "0200030000000100" || !strings.HasPrefix(get("Boot0000"), "01000000040057") {
		t.Fatal(changed, err, get("BootOrder"), get("Boot0002"))
	}
	set("BootCurrent", "0200")
	if !startedByLine(dir) {
		t.Fatal("it does not know its own line")
	}

	// The next installation has another size: the same line, not one more
	q := part{0xef, 2048, 0x20000}
	set("BootOrder", "000002000300") // and somebody has put another one first
	if _, err := startFirst(dir, q, put); err != nil || get("Boot0002") != hex.EncodeToString(startLine(q)) || get("BootOrder") != "020000000300" || get("Boot0004") != "none" {
		t.Fatal(err, get("BootOrder"))
	}

	// A BIOS that says yes and does not do it
	before := get("BootOrder")
	if _, err := startFirst(dir, p, func(string, []byte) error { return nil }); err == nil || get("BootOrder") != before {
		t.Fatal("it believes everything")
	}
	if _, err := startFirst(dir, p, func(string, []byte) error { return errors.New("full") }); err == nil || !strings.Contains(err.Error(), "full") {
		t.Fatal(err)
	}
	set("BootOrder", "0200000003") // half a number
	if _, err := startFirst(dir, p, put); err == nil {
		t.Fatal("it guesses")
	}
	if !bytes.Equal(utf16z("A"), []byte{'A', 0, 0, 0}) {
		t.Fatal("letters")
	}
}

// A BIOS that has lines but no order yet starts them as it likes. With ours alone in
// the order the others would be gone.
func TestStartFirstWithoutOrder(t *testing.T) {
	dir := t.TempDir()
	set := func(name, b string) {
		x, _ := hex.DecodeString("07000000" + b)
		if err := os.WriteFile(filepath.Join(dir, name+startVars), x, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	set("Boot0005", "01000000"+"0400"+"57000000"+"7fff0400")
	set("Boot0001", "01000000"+"0400"+"58000000"+"7fff0400")
	set("Boot0002", "00000000"+"0400"+"59000000"+"7fff0400") // switched off
	put := func(name string, b []byte) error { return os.WriteFile(filepath.Join(dir, name), b, 0o600) }
	for i, want := range []bool{true, false} {
		if changed, err := startFirst(dir, part{0xef, 2048, 0x17000}, put); err != nil || changed != want {
			t.Fatal(i, changed, err)
		}
		if b, _ := os.ReadFile(filepath.Join(dir, "BootOrder"+startVars)); hex.EncodeToString(b[4:]) != "000001000500" {
			t.Fatal(hex.EncodeToString(b))
		}
	}
}
