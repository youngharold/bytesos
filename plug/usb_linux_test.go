package main

import (
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// pretended is a computer with disks, as the kernel shows them
type pretended struct {
	t        *testing.T
	sys, dev string
}

type portion struct {
	at, size int64  // in MB
	kind     string // in the table: two digits, or 32 of them
	head     string // NTFS, FAT, exFAT, junk or nothing
}

func (p pretended) disk(name string, usb bool, size int64, block int, gpt bool, parts ...portion) {
	put := func(file, what string) {
		os.MkdirAll(filepath.Dir(file), 0o755)
		if err := os.WriteFile(file, []byte(what), 0o644); err != nil {
			p.t.Fatal(err)
		}
	}
	bus := filepath.Join(p.sys, "devices", map[bool]string{true: "usb1", false: "pci1"}[usb])
	real := filepath.Join(bus, "block", name)
	put(real+"/size", itoa(size<<11))
	put(real+"/diskseq", "7")
	put(real+"/device/model", "Extreme")
	put(real+"/queue/logical_block_size", itoa(int64(block)))
	os.MkdirAll(filepath.Join(p.sys, "bus/usb"), 0o755)
	os.MkdirAll(filepath.Join(p.sys, "bus/pci"), 0o755)
	os.Symlink(filepath.Join(p.sys, "bus", map[bool]string{true: "usb", false: "pci"}[usb]), bus+"/subsystem")
	os.MkdirAll(filepath.Join(p.sys, "block"), 0o755)
	os.MkdirAll(filepath.Join(p.sys, "class/block"), 0o755)
	os.Symlink(real, filepath.Join(p.sys, "block", name))
	os.Symlink(real, filepath.Join(p.sys, "class/block", name))
	table := make([]byte, 64<<10)
	table[510], table[511] = 0x55, 0xaa
	le := binary.LittleEndian
	if gpt {
		table[446+4] = 0xee
		h := table[block:]
		copy(h, "EFI PART")
		le.PutUint64(h[72:], 2)
		le.PutUint32(h[80:], 128)
		le.PutUint32(h[84:], 128)
	}
	for i, q := range parts {
		start := q.at << 20 / int64(block)
		if kind, err := hex.DecodeString(q.kind); err != nil {
			p.t.Fatal(err)
		} else if gpt {
			e := table[2*block+i*128:]
			copy(e, kind)
			le.PutUint64(e[32:], uint64(start))
		} else {
			e := table[446+16*i:]
			e[4] = kind[0]
			le.PutUint32(e[8:], uint32(start))
		}
		part := name + itoa(int64(i+1))
		put(filepath.Join(real, part, "size"), itoa(q.size<<11))
		put(filepath.Join(real, part, "start"), itoa(q.at<<11))
		os.Symlink(filepath.Join(real, part), filepath.Join(p.sys, "class/block", part))
		b := make([]byte, 0x10048)
		switch q.head {
		case "NTFS":
			copy(b[3:], "NTFS    ")
		case "FAT":
			copy(b[82:], "FAT32   ")
		case "exFAT":
			copy(b[3:], "EXFAT   ")
		case "spare": // the beginning is gone, and only the end knows what it was
			b = make([]byte, q.size<<20)
			s := b[len(b)-512:]
			copy(s[3:], "NTFS    ")
			le.PutUint16(s[0x0b:], 512)
			le.PutUint64(s[0x28:], uint64(q.size<<11-1))
			s[510] = 0x55
		case "junk":
			copy(b[600:], "somebody has written this")
		}
		put(filepath.Join(p.dev, part), string(b))
	}
	put(filepath.Join(p.dev, name), string(table))
}

func itoa(i int64) string { return strconv.FormatInt(i, 10) }

const (
	gptStart = "28732ac11ff8d211ba4b00a0c93ec93b"
	gptData  = "a2a0d0ebe5b9334487c068b6b72699c7"
	gptKept  = "16e3c9e35c0bb84d817df92df00215ae"
)

func TestDrivesFor(t *testing.T) {
	for _, c := range []struct {
		what   string
		gpt    bool
		block  int
		size   int64
		parts  []portion
		is     string // what somebody can choose
		others string
	}{
		{"a stick as it is sold", false, 512, 64000, []portion{{1, 63999, "0c", "FAT"}}, "67 GB USB drive, Extreme (sdb1 vfat)", ""},
		{"formatted on a Mac", true, 512, 64000, []portion{{1, 200, gptStart, "FAT"}, {201, 63700, gptData, "exFAT"}}, "67 GB USB drive, Extreme (sdb2 exfat)", ""},
		{"a large one with sectors of 4096 bytes", true, 4096, 2000000, []portion{{1, 200, gptStart, "FAT"}, {201, 1999000, gptData, "exFAT"}}, "2097 GB USB drive, Extreme (sdb2 exfat)", ""},
		{"nothing to write to", true, 512, 2000000, []portion{{1, 200, gptStart, "FAT"}, {201, 1999000, gptData, "NTFS"}}, "", "2097 GB USB drive, Extreme, formatted with NTFS"},
		{"a small part and one of Windows", false, 512, 64000, []portion{{1, 8000, "0c", "FAT"}, {8001, 55000, "07", "NTFS"}}, "67 GB USB drive, Extreme, its part with 8.4 GB (sdb1 vfat)", ""},
		{"two of them", false, 512, 64000, []portion{{1, 32000, "0c", "FAT"}, {32001, 31000, "07", "exFAT"}}, "67 GB USB drive, Extreme, its part with 34 GB (sdb1 vfat); 67 GB USB drive, Extreme, its part with 33 GB (sdb2 exfat)", ""},
	} {
		p := pretended{t, t.TempDir(), t.TempDir()}
		p.disk("sda", false, 500000, 512, false, portion{1, 499999, "07", "NTFS"})
		p.disk("sdb", true, c.size, c.block, c.gpt, c.parts...)
		all, others := drivesFor(p.sys, p.dev)
		var is []string
		for _, a := range all {
			is = append(is, a.is+" ("+a.part+" "+a.kind+")")
		}
		if got := strings.Join(is, "; "); got != c.is || strings.Join(others, "; ") != c.others {
			t.Errorf("%s: %q, %q", c.what, got, others)
		}
	}
}

func TestPlacesOf(t *testing.T) {
	p := pretended{t, t.TempDir(), t.TempDir()}
	p.disk("sda", false, 500000, 512, false, portion{1, 100, "07", "NTFS"}, portion{101, 400000, "07", "NTFS"}, portion{400101, 900, "0b", "FAT"}, portion{401001, 90000, "0f", "junk"})
	p.disk("sdb", false, 500000, 512, true, portion{1, 100, gptStart, "FAT"}, portion{101, 16, gptKept, "junk"}, portion{117, 400000, gptData, "NTFS"}, portion{400117, 500, "a4bb94ded106404da16abfd50179d6ac", "junk"}, portion{400617, 700, gptData, "junk"}, portion{401317, 700, gptData, ""}, portion{402017, 2, gptData, "spare"})
	p.disk("sdc", true, 64000, 512, false, portion{1, 63999, "0c", "FAT"})
	got := placesOf(p.sys, p.dev)
	if !slices.Equal(got.windows, []string{"sda1", "sda2", "sdb3", "sdb7"}) || got.locked || len(got.dead) > 0 {
		t.Error(got)
	}
	if !slices.Equal(got.other, []string{"Part sda3 of a disk, 943 MB (FAT)", "Part sdb5 of a disk, 734 MB"}) {
		t.Errorf("%q", got.other)
	}
	for _, c := range []struct { // where a Windows can be that nobody finds
		what string
		part portion
		want bool
	}{
		{"nothing special", portion{401, 9000, "07", "NTFS"}, false}, {"a small FAT", portion{401, 900, "0c", "FAT"}, false}, {"never used", portion{401, 9000, "07", ""}, false},
		{"for repairs", portion{401, 9000, "27", "junk"}, false}, {"a large FAT", portion{401, 9000, "0c", "FAT"}, true}, {"an unknown kind", portion{401, 9000, "07", "junk"}, true},
	} {
		p := pretended{t, t.TempDir(), t.TempDir()}
		p.disk("sda", false, 500000, 512, false, portion{1, 400, "07", "NTFS"}, c.part)
		if got := placesOf(p.sys, p.dev); got.strange != c.want {
			t.Errorf("%s: %+v", c.what, got)
		}
	}
}

// Whatever a table says, reading it ends well
func TestNoFiles(t *testing.T) {
	b := make([]byte, tableSize)
	for i := range b {
		b[i] = 0xff
	}
	b[510], b[511] = 0x55, 0xaa
	for _, block := range []int{0, 512, 4096, 1 << 30} {
		copy(b[min(block, 4096):], "EFI PART")
		noFiles(b, block)
		noFiles(b[:100], block)
	}
}

func TestFolderFor(t *testing.T) {
	for name, is := range map[string]string{"SAMSUNG ELECTRONICS CO., LTD. N150/N210/N220": "Files from SAMSUNG ELECTRONICS CO., LTD. N150-N210-N220", "": "Files from a computer",
		`a\b`: "Files from a-b", "Acer Inc.": "Files from Acer Inc_", strings.Repeat("ü", 40): "Files from " + strings.Repeat("ü", 30), "x" + strings.Repeat("ü", 40): "Files from x" + strings.Repeat("ü", 29)} {
		if got := folderFor(name); got != is {
			t.Errorf("%q: %q", name, got)
		}
	}
}

func TestSaves(t *testing.T) {
	h := &hardware{}
	done, err := h.saves()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.onDisk("sda", "1", nil); err == nil || !strings.Contains(err.Error(), "are being saved") {
		t.Error("somebody can erase the disk that is being saved:", err)
	}
	if _, err := h.saves(); err == nil {
		t.Error("two at once")
	}
	done()
	done()
	if h.saving.Load() || !h.job.TryLock() {
		t.Error("it stays closed")
	}
	if _, err := h.saves(); err == nil {
		t.Error("it saves from a disk that is being written")
	}
}

func TestIdle(t *testing.T) {
	f := new(face)
	if !f.idle(time.Minute) {
		t.Error("nobody was here")
	}
	f.here = time.Now()
	if f.idle(time.Minute) {
		t.Error("somebody was here just now")
	}
	f.here, f.kept = time.Time{}, true
	if f.idle(time.Minute) {
		t.Error("somebody has a question to answer")
	}
}
