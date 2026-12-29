package windows

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf16"
)

var le = binary.LittleEndian

func wide(s string) (b []byte) {
	for _, u := range utf16.Encode([]rune(s)) {
		b = le.AppendUint16(b, u)
	}
	return
}

func upTo8(b []byte) []byte { return append(b, make([]byte, -len(b)&7)...) }

// inRecord makes an attribute whose content lies in the record
func inRecord(kind uint32, name string, content []byte) []byte {
	h := make([]byte, 24)
	n := wide(name)
	le.PutUint32(h, kind)
	h[9] = byte(len(n) / 2)
	le.PutUint16(h[10:], 24)
	h = upTo8(append(h, n...))
	le.PutUint32(h[16:], uint32(len(content)))
	le.PutUint16(h[20:], uint16(len(h)))
	h = upTo8(append(h, content...))
	le.PutUint32(h[4:], uint32(len(h)))
	return h
}

// onDisk makes one whose content lies in one run. At 0 it is a hole.
func onDisk(kind uint32, name string, at, clusters, size int) []byte {
	h := make([]byte, 64)
	n := wide(name)
	le.PutUint32(h, kind)
	h[8], h[9] = 1, byte(len(n)/2)
	le.PutUint16(h[10:], 64)
	le.PutUint64(h[24:], uint64(clusters-1))
	h = upTo8(append(h, n...))
	le.PutUint16(h[32:], uint16(len(h)))
	le.PutUint64(h[40:], uint64(clusters*4096))
	le.PutUint64(h[48:], uint64(size))
	le.PutUint64(h[56:], uint64(size))
	if at == 0 {
		h = append(h, 0x04)
		h = le.AppendUint32(h, uint32(clusters))
	} else {
		h = append(h, 0x44)
		h = le.AppendUint32(h, uint32(clusters))
		h = le.AppendUint32(h, uint32(at))
	}
	h = upTo8(append(h, 0))
	le.PutUint32(h[4:], uint32(len(h)))
	return h
}

func record(number, flags int, attributes ...[]byte) []byte {
	b := make([]byte, 1024)
	copy(b, "FILE")
	le.PutUint16(b[4:], 0x30)
	le.PutUint16(b[6:], 3)
	le.PutUint16(b[0x10:], uint16(max(number, 1)))
	le.PutUint16(b[0x12:], 1)
	le.PutUint16(b[0x14:], 0x38)
	le.PutUint16(b[0x16:], uint16(flags))
	le.PutUint32(b[0x1c:], 1024)
	le.PutUint16(b[0x28:], uint16(len(attributes)+1))
	le.PutUint32(b[0x2c:], uint32(number))
	o := 0x38
	for i, a := range attributes {
		le.PutUint16(a[14:], uint16(i))
		o += copy(b[o:], a)
	}
	le.PutUint32(b[o:], 0xffffffff)
	le.PutUint32(b[0x18:], uint32(o+8))
	cut(b)
	return b
}

// cut is the opposite of mend
func cut(b []byte) {
	at := int(le.Uint16(b[4:]))
	le.PutUint16(b[at:], 1)
	for i := 1; i <= len(b)/512; i++ {
		copy(b[at+2*i:], b[i*512-2:i*512])
		le.PutUint16(b[i*512-2:], 1)
	}
}

// emptyDisk makes an empty file system of an old version (1.2, Windows NT 4), which needs
// the fewest special files. Clusters of 4096 bytes.
func emptyDisk(clusters int) []byte {
	const mft, bits, bitmap, mirror, defs, letters, log, logSize = 4, 20, 21, 30, 31, 40, 100, 512
	disk := make([]byte, clusters*4096)
	b := disk
	copy(b, "\xeb\x52\x90NTFS    ")
	le.PutUint16(b[0x0b:], 512)
	b[0x0d], b[0x15] = 8, 0xf8
	le.PutUint32(b[0x24:], 0x00800080)
	le.PutUint64(b[0x28:], uint64(clusters*8-1))
	le.PutUint64(b[0x30:], mft)
	le.PutUint64(b[0x38:], mirror)
	b[0x40], b[0x44] = 0xf6, 1
	le.PutUint64(b[0x48:], 0x1234567812345678)
	b[510], b[511] = 0x55, 0xaa
	copy(disk[len(disk)-512:], b[:512])
	at := func(cluster int) []byte { return disk[cluster*4096:] }
	used := func(from, n int) {
		for i := from; i < from+n; i++ {
			at(bitmap)[i/8] |= 1 << (i % 8)
		}
	}
	used(0, 2)
	used(mft, 8)
	used(bits, 2)
	used(mirror, 2)
	used(letters, 32)
	used(log, logSize)
	used(clusters-1, 1) // the last one is not whole
	copy(at(bits), []byte{0xff, 0xff, 0xff, 0})
	for i := range logSize * 4096 {
		at(log)[i] = 0xff
	}
	for i := range 65536 {
		u := unicode.ToUpper(rune(i))
		if utf16.IsSurrogate(rune(i)) || u > 0xffff {
			u = rune(i)
		}
		le.PutUint16(at(letters)[2*i:], uint16(u))
	}
	kinds := []struct {
		name  string
		kind  uint32
		flags uint32
	}{{"$STANDARD_INFORMATION", 0x10, 0x40}, {"$ATTRIBUTE_LIST", 0x20, 0x80}, {"$FILE_NAME", 0x30, 0x42}, {"$VOLUME_VERSION", 0x40, 0x40}, {"$SECURITY_DESCRIPTOR", 0x50, 0x80},
		{"$VOLUME_NAME", 0x60, 0x40}, {"$VOLUME_INFORMATION", 0x70, 0x40}, {"$DATA", 0x80, 0}, {"$INDEX_ROOT", 0x90, 0x40}, {"$INDEX_ALLOCATION", 0xa0, 0x80}, {"$BITMAP", 0xb0, 0x80}, {"$EA_INFORMATION", 0xd0, 0x40}, {"$EA", 0xe0, 0}}
	for i, k := range kinds {
		e := at(defs)[i*160:]
		copy(e, wide(k.name))
		le.PutUint32(e[0x80:], k.kind)
		le.PutUint32(e[0x8c:], k.flags)
		le.PutUint64(e[0x98:], 1<<63-1)
	}
	info := func(folder bool) []byte {
		c := make([]byte, 48)
		for i := range 4 {
			le.PutUint64(c[8*i:], 133000000000000000)
		}
		le.PutUint32(c[32:], 6)
		return inRecord(0x10, "", c)
	}
	name := func(s string, size int, folder bool) []byte {
		c := make([]byte, 66)
		le.PutUint64(c, 5|5<<48)
		for i := range 4 {
			le.PutUint64(c[8+8*i:], 133000000000000000)
		}
		le.PutUint64(c[40:], uint64(size+4095)/4096*4096)
		le.PutUint64(c[48:], uint64(size))
		if le.PutUint32(c[56:], 6); folder {
			le.PutUint32(c[56:], 0x10000006)
		}
		c[64], c[65] = byte(len(wide(s))/2), 3
		return inRecord(0x30, "", append(c, wide(s)...))
	}
	root := make([]byte, 48) // an index without any name in it
	le.PutUint32(root, 0x30)
	le.PutUint32(root[4:], 1)
	le.PutUint32(root[8:], 4096)
	root[12] = 1
	le.PutUint32(root[16:], 16)
	le.PutUint32(root[20:], 32)
	le.PutUint32(root[24:], 32)
	le.PutUint16(root[32+8:], 16)
	le.PutUint16(root[32+12:], 2)
	version := make([]byte, 12)
	version[8], version[9] = 1, 2
	none := func() []byte { return inRecord(0x80, "", nil) }
	all := [][]byte{
		record(0, 1, info(false), name("$MFT", 32768, false), onDisk(0x80, "", mft, 8, 32768), onDisk(0xb0, "", bits, 1, 8)),
		record(1, 1, info(false), name("$MFTMirr", 4096, false), onDisk(0x80, "", mirror, 1, 4096)),
		record(2, 1, info(false), name("$LogFile", logSize*4096, false), onDisk(0x80, "", log, logSize, logSize*4096)),
		record(3, 1, info(false), name("$Volume", 0, false), inRecord(0x60, "", wide("Test")), inRecord(0x70, "", version), none()),
		record(4, 1, info(false), name("$AttrDef", len(kinds)*160+160, false), onDisk(0x80, "", defs, 1, len(kinds)*160+160)),
		record(5, 3, info(true), name(".", 0, true), inRecord(0x90, "$I30", root)),
		record(6, 1, info(false), name("$Bitmap", (clusters+63)/64*8, false), onDisk(0x80, "", bitmap, 1, (clusters+63)/64*8)),
		record(7, 1, info(false), name("$Boot", 8192, false), onDisk(0x80, "", 0, 2, 8192)),
		record(8, 1, info(false), name("$BadClus", 0, false), none(), onDisk(0x80, "$Bad", 0, clusters-1, (clusters-1)*4096)),
		record(9, 1, info(false), name("$Quota", 0, false), none()),
		record(10, 1, info(false), name("$UpCase", 131072, false), onDisk(0x80, "", letters, 32, 131072)),
	}
	// The file at the very beginning is the only one that a 0 is right for
	boot := all[7]
	i := bytes.Index(boot, []byte{0x04, 2, 0, 0, 0, 0})
	copy(boot[i:], []byte{0x11, 2, 0, 0, 0, 0})
	for i := range 32 {
		r := record(i, 0)
		if i < len(all) {
			r = all[i]
		} else if i < 24 {
			r = record(i, 1, info(false), none())
		}
		copy(at(mft)[i*1024:], r)
	}
	copy(at(mirror), at(mft)[:4096])
	return disk
}

func TestEmpty(t *testing.T) {
	disk := emptyDisk(4096)
	if out := os.Getenv("EMPTY"); out != "" {
		disk = emptyDisk(32768)
		if err := os.WriteFile(out, disk, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	d, err := Open(bytes.NewReader(disk), int64(len(disk)))
	if err != nil {
		t.Fatal(err)
	}
	if all, err := d.List(""); err != nil || len(all) != 0 {
		t.Fatal(all, err)
	}
	if n, err := d.Free(); err != nil || n < 10<<20 || n > int64(len(disk))-(2<<20) {
		t.Fatal(n, err)
	}
	if is, err := d.Check(); err != nil || is {
		t.Fatal(is, err)
	}
	if _, err := Look(d); !errors.Is(err, ErrMissing) {
		t.Fatal(err)
	}
}

// Without its first sector a disk still has a spare one
func TestSpare(t *testing.T) {
	disk := emptyDisk(4096)
	size := int64(len(disk))
	dead := hurt{bytes.NewReader(disk), 0, 512}
	if d, err := Open(dead, size); err != nil || !d.spared || !HasSpare(dead, size) {
		t.Fatal("it does not find the spare one:", err)
	} else if all, err := d.List(""); err != nil || len(all) != 0 {
		t.Error(all, err)
	}
	if _, err := Open(dead, size-512); err == nil || HasSpare(dead, size-4096) || HasSpare(dead, 100) || HasSpare(dead, 0) {
		t.Error("it finds one that belongs to another part")
	}
	clear(disk[:512])
	if d, err := Open(bytes.NewReader(disk), size); err != nil || !d.spared {
		t.Error("overwritten:", err)
	}
	clear(disk[size-512:])
	if _, err := Open(bytes.NewReader(disk), size); !errors.Is(err, ErrOther) || HasSpare(bytes.NewReader(disk), size) {
		t.Error("there is none:", err)
	}
	if s := strings.Join(Report{Name: "Windows 7", Free: -1, Headless: true}.Words(time.Now()), " "); !strings.Contains(s, "very first sector") {
		t.Error(s)
	}
}

// The driver of the kernel has filled this disk, and has read everything back. Now we
// must find the same, see tools/windows-test.sh.
func TestFilled(t *testing.T) {
	if os.Getenv("FILLED") == "" {
		t.Skip("tools/windows-test.sh runs this one")
	}
	f, err := os.Open(os.Getenv("FILLED"))
	if err != nil {
		t.Fatal(err)
	}
	size, _ := f.Seek(0, io.SeekEnd)
	d, err := Open(f, size)
	if err != nil {
		t.Fatal(err)
	}
	said, err := os.Open(os.Getenv("SAID"))
	if err != nil {
		t.Fatal(err)
	}
	files, folders, runs, lists, free := 0, map[string]int{}, 0, 0, int64(-1)
	for l := bufio.NewScanner(said); l.Scan(); {
		what, rest, _ := strings.Cut(strings.TrimSpace(l.Text()), " ")
		if what == "FREE" {
			free, _ = strconv.ParseInt(rest, 10, 64)
		}
		if what != "F" {
			continue
		}
		part := strings.SplitN(rest, " ", 3)
		name, err := strconv.Unquote(part[2])
		if err != nil {
			t.Fatal(l.Text())
		}
		files++
		folders[name[:strings.LastIndex(name, "/")]]++
		s, err := d.Content(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		h := sha256.New()
		n, err := io.Copy(h, io.NewSectionReader(s, 0, s.Size))
		if got := hex.EncodeToString(h.Sum(nil)); err != nil || fmt.Sprint(n) != part[1] || got != part[0] {
			t.Errorf("%s: %d bytes %s, %v, but it has %s bytes %s", name, n, got[:8], err, part[1], part[0][:8])
		}
		runs = max(runs, len(s.runs))
		if e, _ := d.Find(name); e.ref != 0 {
			if all, _ := d.file(e.ref); len(all) > 0 {
				if _, err := d.stream(all, 0x20, ""); err == nil {
					lists++
				}
			}
		}
	}
	for folder, n := range folders {
		all, err := d.List(folder)
		have := 0
		for _, e := range all {
			if !e.Folder {
				have++
			}
		}
		if err != nil || have != n {
			t.Errorf("%s has %d files here, %d there, %v", folder, have, n, err)
		}
	}
	if n, err := d.Free(); err != nil || n != free {
		t.Errorf("free are %d here, %d there, %v", n, free, err)
	}
	// A damaged piece of a folder takes some names with it, but nobody says that they are not there
	b, err := io.ReadAll(io.NewSectionReader(f, 0, size))
	if err != nil {
		t.Fatal(err)
	}
	hurt, pieces := "", 0
	for folder, n := range folders {
		if hurt == "" || n > folders[hurt] {
			hurt = folder
		}
	}
	of, err := d.Find(hurt)
	if err != nil {
		t.Fatal(err)
	}
	for o := 0; o+4096 <= len(b); o += 512 {
		if n := raw(b[o : o+4096]); string(n[:4]) == "INDX" && n.u32(24) < 4000 && number(n.i64(24+int(n.u32(24))+16)) == number(of.ref) {
			if pieces++; pieces%3 == 2 {
				copy(b[o:], "BAAD")
			}
		}
	}
	if d, err = Open(bytes.NewReader(b), size); err != nil {
		t.Fatal(err)
	}
	all, err := d.List(hurt)
	_, gone := d.Find(hurt + "/nobody")
	if err != nil || len(all) == 0 || len(all) >= folders[hurt] || !errors.Is(gone, ErrHurt) {
		t.Errorf("a damaged folder: %d of %d, %v, %v", len(all), folders[hurt], err, gone)
	}
	t.Logf("%d files in %d folders, up to %d runs, %d with a list of records, the list of all files has %d runs, %d bytes free", files, len(folders), runs, lists, len(d.mft.runs), free)
	if files < 1000 || runs < 200 || lists == 0 {
		t.Error("that was too easy")
	}
}

func FuzzDisk(f *testing.F) {
	whole := emptyDisk(1024)
	f.Add(4*4096+5*1024, []byte{1})
	f.Fuzz(func(t *testing.T, at int, with []byte) {
		if at < 0 || at > len(whole) {
			return
		}
		disk := bytes.Clone(whole)
		copy(disk[at:], with)
		quick(t, func() {
			if d, err := Open(bytes.NewReader(disk), int64(len(disk))); err == nil {
				d.List("")
				d.Free()
				d.Check()
				Look(d)
				c := NewCopy(io.Discard)
				if err := errors.Join(c.Add(d, ""), c.Close()); err != nil {
					t.Error(err)
				}
			}
		})
	})
}
