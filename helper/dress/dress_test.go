package main

import (
	"bytes"
	"debug/pe"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestDress(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\nfunc main() {}\n"), 0o644)
	for _, arch := range []string{"amd64", "arm64"} {
		out := filepath.Join(dir, arch+".exe")
		c := exec.Command("go", "build", "-ldflags", "-s -w", "-o", out, filepath.Join(dir, "main.go"))
		c.Env = append(os.Environ(), "GOOS=windows", "GOARCH="+arch, "CGO_ENABLED=0")
		if b, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
		plain, _ := os.ReadFile(out)
		b, err := dress(bytes.Clone(plain), "1.2.3")
		if err != nil {
			t.Fatal(err)
		}
		f, err := pe.NewFile(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		if f.Characteristics&0xc00 != 0xc00 {
			t.Errorf("%s: it is not loaded whole", arch)
		}
		h := f.OptionalHeader.(*pe.OptionalHeader64)
		s := f.Section(".rsrc")
		if s == nil || h.DataDirectory[2].VirtualAddress != s.VirtualAddress || h.SizeOfImage < s.VirtualAddress+s.VirtualSize || h.SizeOfImage%h.SectionAlignment != 0 {
			t.Fatalf("%s: %+v", arch, s)
		}
		d, _ := s.Data()
		// Walk the tree as Windows does
		for i, want := range [][]byte{[]byte("V\x00S\x00_\x00"), []byte("<?xml")} {
			at := le.Uint32(d[16+8*i+4:]) &^ (1 << 31)
			at = le.Uint32(d[at+16+4:]) &^ (1 << 31)
			at = le.Uint32(d[at+16+4:])
			where, size := le.Uint32(d[at:]), le.Uint32(d[at+4:])
			if v := d[where-s.VirtualAddress:][:size]; !bytes.Contains(v[:12], want) {
				t.Errorf("%s: %q", arch, v[:12])
			}
		}
		for i, old := range f.Sections[:len(f.Sections)-1] { // the rest is as before
			g, _ := pe.NewFile(bytes.NewReader(plain))
			x, _ := old.Data()
			y, _ := g.Sections[i].Data()
			if !bytes.Equal(x, y) || old.VirtualAddress+old.VirtualSize > s.VirtualAddress {
				t.Errorf("%s: section %s has changed", arch, old.Name)
			}
		}
		if _, err := dress(b, "1.2.3"); err == nil {
			t.Error("dressed twice")
		}
	}
	for _, b := range [][]byte{nil, []byte("MZ"), bytes.Repeat([]byte("MZ"), 400)} {
		if _, err := dress(b, "1.2.3"); err == nil {
			t.Error("that was no program")
		}
	}
}
