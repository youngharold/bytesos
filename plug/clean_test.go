package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The drive that was built last, with the two files of a stick put on it by the
// tools that make-stick.sh uses
func TestForDisk(t *testing.T) {
	for _, p := range []string{"mcopy", "mdir", "fsck.fat"} {
		if _, err := exec.LookPath(p); err != nil {
			t.Skip("needs mtools and dosfstools")
		}
	}
	plain, err := os.ReadFile(os.Getenv("PLUG_IMAGE"))
	if err != nil {
		t.Skip("needs PLUG_IMAGE")
	}
	dir := t.TempDir()
	stick := filepath.Join(dir, "stick.img")
	run := func(name string, a ...string) string {
		t.Helper()
		b, err := exec.Command(name, a...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v %s", name, a, err, b)
		}
		return string(b)
	}
	secret := bytes.Repeat([]byte("the key of the Wi-Fi. "), 900)
	os.WriteFile(stick, plain, 0o600)
	os.WriteFile(filepath.Join(dir, "home.cfg"), []byte("set whose=plug.home=somebody\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "wifi.cpio"), secret, 0o600)
	os.WriteFile(filepath.Join(dir, "Another long name of a file.txt"), []byte("stays"), 0o600)
	run("mcopy", "-i", stick+"@@1M", filepath.Join(dir, "home.cfg"), filepath.Join(dir, "wifi.cpio"), filepath.Join(dir, "Another long name of a file.txt"), "::/")
	b, _ := os.ReadFile(stick)
	if !bytes.Contains(b, secret[:400]) {
		t.Fatal("the test is wrong: no key on the stick")
	}
	if err := forDisk(b); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(b, []byte("the key of the Wi-Fi")) || bytes.Contains(b, []byte("plug.home=somebody")) {
		t.Error("something of the stick is still there")
	}
	os.WriteFile(stick, b, 0o600)
	list := run("mdir", "-b", "-i", stick+"@@1M", "::/")
	if strings.Contains(list, "home.cfg") || strings.Contains(list, "wifi.cpio") || !strings.Contains(list, "Another long name of a file.txt") || !strings.Contains(list, "README.txt") {
		t.Error(list)
	}
	part := filepath.Join(dir, "part")
	os.WriteFile(part, b[1<<20:], 0o600)
	if out, err := exec.Command("fsck.fat", "-n", part).CombinedOutput(); err != nil && !strings.Contains(string(out), "Free cluster summary wrong") {
		t.Errorf("%v %s", err, out)
	}
	was := run("mdir", "-/", "-b", "-i", stick+"@@1M", "::/")
	for _, f := range []string{"/plug/kernel", "/plug/system", "/EFI/BOOT/BOOTX64.EFI", "/EFI/debian/grub.cfg"} {
		if !strings.Contains(was, f) {
			t.Error("missing: ", f)
			continue
		}
		run("mcopy", "-n", "-i", stick+"@@1M", "::"+f, filepath.Join(dir, "a"))
		orig := filepath.Join(dir, "plain.img")
		os.WriteFile(orig, plain, 0o600)
		run("mcopy", "-n", "-i", orig+"@@1M", "::"+f, filepath.Join(dir, "b"))
		x, _ := os.ReadFile(filepath.Join(dir, "a"))
		y, _ := os.ReadFile(filepath.Join(dir, "b"))
		if len(x) == 0 || !bytes.Equal(x, y) {
			t.Error(f, "is different")
		}
		os.Remove(filepath.Join(dir, "a"))
		os.Remove(filepath.Join(dir, "b"))
	}
	// An image without those files stays as it is
	once := bytes.Clone(plain)
	if err := forDisk(once); err != nil {
		t.Fatal(err)
	}
	same := bytes.Clone(once)
	if err := forDisk(same); err != nil || !bytes.Equal(same, once) {
		t.Error("changed for nothing", err)
	}
}

// Whatever lies on a drive, it must not take the first program down
func TestDamagedDrive(t *testing.T) {
	const n = 4 << 20
	b := make([]byte, n)
	le := binary.LittleEndian
	p := b[446:]
	p[4] = 0x0c
	le.PutUint32(p[8:], firstPart)
	le.PutUint32(p[12:], n/sector-firstPart)
	b[510], b[511] = 0x55, 0xaa
	copy(b[markAt:], mark)
	f := b[firstPart*sector:]
	le.PutUint16(f[11:], sector)
	f[13], f[16] = 1, 2
	le.PutUint16(f[14:], 32)
	le.PutUint32(f[36:], 50)
	le.PutUint32(f[44:], 2)
	copy(f[82:], "FAT32   ")
	f[510], f[511] = 0x55, 0xaa
	table, data := 32*sector, (32+100)*sector
	le.PutUint32(f[table+8:], 0x0fffffff)
	e := f[data:]
	copy(e, "HOME    CFG")
	le.PutUint16(e[26:], 3)
	le.PutUint32(f[table+12:], 0x0fffffff)
	good := bytes.Clone(b)
	if err := forDisk(good); err != nil || good[firstPart*sector+data] != 0xe5 {
		t.Fatal("the test is wrong: ", err)
	}
	seed, x := uint64(1), make([]byte, n)
	next := func(n int) int { seed = seed*6364136223846793005 + 1442695040888963407; return int(seed>>33) % n }
	for range 20000 {
		c := f[:512]
		at, old := next(64), byte(0)
		if next(2) == 0 {
			c, at = f[table:table+64], next(64)
		}
		if next(4) == 0 {
			c, at = e[:64], next(64)
		}
		old = c[at]
		c[at] = byte(next(256))
		copy(x, b[:firstPart*sector+data+4096])
		forDisk(x)
		c[at] = old
	}
	for _, short := range []int{0, 100, 512, firstPart * sector, firstPart*sector + 100} {
		forDisk(bytes.Clone(b[:short]))
	}
}

func TestTidy(t *testing.T) {
	// 512 bytes for each cluster, one table of one sector
	b := make([]byte, 100*sector)
	copy(b[82:], "FAT32   ")
	b[12], b[13], b[14], b[16], b[36], b[44], b[510], b[511] = 2, 1, 1, 1, 1, 2, 0x55, 0xaa
	v, err := openVolume(b)
	if err != nil {
		t.Fatal(err)
	}
	copy(v.at(3), "a file that stays")
	copy(v.at(4), "the key of a Wi-Fi")
	copy(v.at(v.entries-1), "the end")
	b[v.fats[0]+4*2], b[v.fats[0]+4*3] = 0xff, 0xff
	v.tidy()
	if s := string(b); !strings.Contains(s, "that stays") || strings.Contains(s, "Wi-Fi") || strings.Contains(s, "the end") {
		t.Error("what is free must be empty, and nothing else")
	}
}
