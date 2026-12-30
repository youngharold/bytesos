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
	// Some computers start only what has the name of Windows
	for first, second := range map[string]string{"/EFI/BOOT/BOOTX64.EFI": "/EFI/Microsoft/BOOT/BOOTMGFW.EFI", "/EFI/BOOT/grubx64.efi": "/EFI/Microsoft/BOOT/GRUBX64.EFI", "/EFI/BOOT/mmx64.efi": "/EFI/Microsoft/BOOT/MMX64.EFI"} {
		var is [2][]byte
		for i, f := range []string{first, second} {
			to := filepath.Join(dir, "is")
			run("mcopy", "-n", "-i", stick+"@@1M", "::"+f, to)
			is[i], _ = os.ReadFile(to)
			os.Remove(to)
		}
		if len(is[0]) < 100000 || !bytes.Equal(is[0], is[1]) {
			t.Errorf("%s has %d bytes and %s %d, and they must be the same", first, len(is[0]), second, len(is[1]))
		}
	}
	if out, _ := exec.Command("fsck.fat", "-n", "-v", part).CombinedOutput(); strings.Contains(string(out), "wrong") || strings.Contains(string(out), "Bad") || strings.Contains(string(out), "rphan") {
		t.Errorf("%s", out)
	}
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

// smallDrive has start files as a drive has them, and room for so many more places
func smallDrive(t *testing.T, room int) *volume {
	t.Helper()
	const places = 200
	b := make([]byte, (1+2+places)*sector) // one sector, a table of two, and places of one sector
	copy(b[82:], "FAT32   ")
	b[12], b[13], b[14], b[16], b[36], b[44], b[510], b[511] = 2, 1, 1, 1, 2, 2, 0x55, 0xaa
	v, err := openVolume(b)
	if err != nil {
		t.Fatal(err)
	}
	v.put(2, lastCluster)
	shim, menu := bytes.Repeat([]byte("shim"), 700), bytes.Repeat([]byte("menu."), 1000)
	x, _ := v.store(shim)
	y, _ := v.store(menu)
	z, _ := v.store([]byte(strings.Repeat("keys", 200)))
	boot, err := v.folder(3, nil, nameLine("BOOTX64 EFI", 0x20, x, len(shim), nil), nameLine("GRUBX64 EFI", 0x20, y, len(menu), nil), nameLine("MMX64   EFI", 0x20, z, 800, nil))
	if err != nil {
		t.Fatal(err)
	}
	efi, err := v.folder(0, nil, nameLine("BOOT       ", 0x10, boot, 0, nil))
	if err != nil {
		t.Fatal(err)
	}
	if err := v.add(2, nameLine("EFI        ", 0x10, efi, 0, nil)); err != nil {
		t.Fatal(err)
	}
	for c := 2; c < v.entries && v.free() > room; c++ {
		if binary.LittleEndian.Uint32(v.b[v.fats[0]+4*c:]) == 0 {
			v.put(c, lastCluster)
		}
	}
	return v
}

func TestSecondName(t *testing.T) {
	v := smallDrive(t, 60)
	if err := v.secondName(); err != nil {
		t.Fatal(err)
	}
	efi, _ := v.in(v.root, "efi")
	ms, ok := v.in(efi.first, "microsoft")
	boot, ok2 := v.in(ms.first, "boot")
	if !ok || !ok2 {
		t.Fatal("no such folder")
	}
	up, _ := v.in(boot.first, "..")
	self, _ := v.in(boot.first, ".")
	if up.first != ms.first || self.first != boot.first {
		t.Error("the folders do not know each other", up.first, ms.first, self.first, boot.first)
	}
	used := map[int]bool{}
	for name, want := range map[string]string{"bootmgfw.efi": strings.Repeat("shim", 700), "grubx64.efi": strings.Repeat("menu.", 1000), "mmx64.efi": strings.Repeat("keys", 200)} {
		f, ok := v.in(boot.first, name)
		all, err := v.chain(f.first)
		var is []byte
		for _, c := range all {
			if is = append(is, v.at(c)...); used[c] {
				t.Error("two files in one place")
			}
			used[c] = true
		}
		if !ok || err != nil || f.size != len(want) || string(is[:f.size]) != want {
			t.Error(name, ok, err, f.size)
		}
	}
	before := bytes.Clone(v.b)
	if err := v.secondName(); err != nil || !bytes.Equal(before, v.b) {
		t.Error("a second time changes something", err)
	}
	for room := range 30 { // without enough room all stays as it was
		v := smallDrive(t, room)
		before := bytes.Clone(v.b)
		if err := v.secondName(); err != nil && !bytes.Equal(before, v.b) {
			t.Error("half done with room for", room, err)
		} else if err == nil && room < 18 {
			t.Error("the test is wrong: enough room with", room)
		}
	}
}

// What is odd in a folder leaves the drive as it was, and what lies behind the end of one does not come back
func TestSecondNameOddFolder(t *testing.T) {
	v := smallDrive(t, 60)
	efi, _ := v.in(v.root, "EFI")
	for i := range 12 {
		v.add(efi.first, nameLine("FILE"+string(rune('A'+i))+"      ", 0x20, 0, 0, nil))
	}
	b := v.at(efi.first)
	copy(b[15*32+1:], "old bytes") // there is one line left, and the folder goes on nevertheless
	next, _ := v.store(nameLine("OLD        ", 0x20, 0, 0, nil))
	v.put(efi.first, next)
	before := bytes.Clone(v.b)
	if err := v.secondName(); err == nil || !bytes.Equal(before, v.b) {
		t.Error("it must refuse, and change nothing: ", err)
	}
	v = smallDrive(t, 60)
	efi, _ = v.in(v.root, "EFI")
	for i := range 10 {
		copy(v.at(efi.first)[32*(4+i):], nameLine("OLD        ", 0x20, 0, 0, nil)) // line 3 is the end
	}
	if err := v.secondName(); err != nil {
		t.Fatal(err)
	}
	if all, _ := v.list(efi.first); len(all) != 4 {
		t.Error("old names are back", len(all))
	}
	// Without the third file the other two are enough
	v = smallDrive(t, 60)
	efi, _ = v.in(v.root, "EFI")
	boot, _ := v.in(efi.first, "BOOT")
	keys, _ := v.in(boot.first, "mmx64.efi")
	keys.e[0] = 0xe5
	if err := v.secondName(); err != nil {
		t.Fatal(err)
	}
	ms, _ := v.in(efi.first, "Microsoft")
	boot, _ = v.in(ms.first, "BOOT")
	if all, _ := v.list(boot.first); len(all) != 4 {
		t.Error(len(all), "names, and there should be two files")
	}
	for n := 1; n < 12; n++ { // very small ones
		b := bytes.Clone(v.b[:n*sector])
		b[36] = 1
		if v, err := openVolume(b); err == nil {
			v.secondName()
			v.count()
		}
	}
}

// A folder whose first place is full gets another one
func TestSecondNameFullFolder(t *testing.T) {
	for many := range 20 {
		v := smallDrive(t, 60)
		efi, _ := v.in(v.root, "EFI")
		for i := range many {
			if err := v.add(efi.first, nameLine("FILE"+string(rune('A'+i))+"      ", 0x20, 0, 0, nil)); err != nil {
				t.Fatal(err)
			}
		}
		if err := v.secondName(); err != nil {
			t.Fatal(many, err)
		}
		ms, ok := v.in(efi.first, "Microsoft")
		if b, ok2 := v.in(ms.first, "BOOT"); !ok || !ok2 || b.first == 0 {
			t.Error("not there with", many)
		}
		if all, _ := v.list(efi.first); len(all) != many+4 {
			t.Error(many, "files, and now", len(all))
		}
	}
}

func TestDamagedSecondName(t *testing.T) {
	good := bytes.Clone(smallDrive(t, 60).b)
	seed := uint64(7)
	next := func(n int) int { seed = seed*6364136223846793005 + 1442695040888963407; return int(seed>>33) % n }
	b := make([]byte, len(good))
	for range 100000 {
		copy(b, good)
		for range 1 + next(3) {
			b[next(60*sector)] = byte(next(256))
		}
		if v, err := openVolume(b); err == nil {
			v.secondName()
			v.count()
		}
	}
}
