package windows

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"slices"
	"testing"
	"unicode/utf16"
)

// aFAT builds one with these files by hand: two folders of one cluster, and a third that goes
// on in a cluster far away
func aFAT(wide bool) []byte {
	const sector, clusters = 512, 70000
	n, kept, root := clusters, 32, 0
	if !wide {
		n, root = 5000, 512
	}
	per := 2
	if wide {
		per = 4
	}
	long := (n*per + sector) / sector
	b := make([]byte, (kept+2*long+root*32/sector+n)*sector)
	le := binary.LittleEndian
	le.PutUint16(b[11:], sector)
	b[13], b[16], b[510], b[511] = 1, 2, 0x55, 0xaa
	le.PutUint16(b[14:], uint16(kept))
	le.PutUint32(b[32:], uint32(len(b)/sector))
	if wide {
		le.PutUint32(b[36:], uint32(long))
		le.PutUint32(b[44:], 2)
	} else {
		le.PutUint16(b[17:], uint16(root))
		le.PutUint16(b[22:], uint16(long))
	}
	data := (kept+2*long)*sector + root*32
	link := func(c, to int) {
		if wide {
			le.PutUint32(b[kept*sector+c*4:], uint32(to)|0xf0000000)
		} else {
			le.PutUint16(b[kept*sector+c*2:], uint16(to))
		}
	}
	at := func(c int) []byte { return b[data+(c-2)*sector:] }
	entry := func(p []byte, short string, attr byte, c, size int) {
		copy(p, short)
		p[11] = attr
		le.PutUint16(p[20:], uint16(c>>16))
		le.PutUint16(p[26:], uint16(c))
		le.PutUint32(p[28:], uint32(size))
	}
	top := at(2)
	if !wide {
		top = b[(kept+2*long)*sector:]
	} else {
		link(2, 0x0fffffff)
	}
	entry(top, "SYSTEM     ", 8, 0, 0) // the name of the disk is no folder
	entry(top[32:], "\xe5FI        ", 0x10, 9, 0)
	entry(top[64:], "EFI        ", 0x10, 3, 0)
	link(3, 0x0fffffff)
	name := append(utf16.Encode([]rune("Microsoft")), 0, 0xffff, 0xffff, 0xffff)
	p := at(3)
	p[0], p[11] = 0x41, 0x0f
	for i, o := range []int{1, 3, 5, 7, 9, 14, 16, 18, 20, 22, 24, 28, 30} {
		le.PutUint16(p[o:], name[i])
	}
	entry(p[32:], "MICROS~1   ", 0x10, 4, 0)
	link(4, 0x0fffffff)
	entry(at(4), "BOOT       ", 0x10, 5, 0)
	link(5, 4000)
	link(4000, 0x0fffffff)
	for i := range 16 {
		entry(at(5)[32*i:], "AA-BB   MUI", 0x20, 7, 1)
	}
	entry(at(4000), "BOOTMGFWEFI", 0x20, 6, 1<<20)
	entry(at(4000)[32:], "BCD        ", 0x20, 0, 0)
	return b
}

func TestStarts(t *testing.T) {
	names := []string{"EFI/Microsoft/Boot/bootmgfw.efi", "efi/micros~1/boot/BCD", "EFI/Boot/bootx64.efi", "EFI", "EFI/Microsoft/Boot/bootmgfw.efi/x", "SYSTEM/x"}
	for _, wide := range []bool{true, false} {
		b := aFAT(wide)
		got, err := Starts(bytes.NewReader(b), int64(len(b)), names...)
		if want := []bool{true, false, false, false, false, false}; err != nil || !slices.Equal(got, want) {
			t.Errorf("wide %v: %v %v", wide, got, err)
		}
	}
	if _, err := Starts(bytes.NewReader(make([]byte, 4096)), 4096, "EFI"); !errors.Is(err, ErrOther) {
		t.Error(err)
	}
	b := aFAT(true) // a folder that bites its own tail
	binary.LittleEndian.PutUint32(b[32*512+4000*4:], 5)
	if _, err := Starts(bytes.NewReader(b), int64(len(b)), "EFI/Microsoft/Boot/none"); err == nil {
		t.Error("a circle has an end")
	}
	if name := os.Getenv("FAT"); name != "" { // one that somebody else has made, from the first MiB on: out/plug.img
		f, err := os.Open(name)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		i, _ := f.Stat()
		got, err := Starts(io.NewSectionReader(f, 1<<20, i.Size()-1<<20), i.Size()-1<<20, "EFI/BOOT/BOOTX64.EFI", "EFI/Boot/grubx64.efi", "EFI/Microsoft/Boot/bootmgfw.efi")
		if err != nil || !slices.Equal(got, []bool{true, true, false}) {
			t.Error(got, err)
		}
	}
}

func FuzzStarts(f *testing.F) {
	b := aFAT(false)
	f.Add(b[:512], 0)
	f.Fuzz(func(t *testing.T, head []byte, at int) {
		c := bytes.Clone(b)
		copy(c[max(0, at%len(c)):], head)
		Starts(bytes.NewReader(c), int64(len(c)), "EFI/Microsoft/Boot/bootmgfw.efi")
	})
}
