// Fill is the first program of a virtual computer in tools/windows-test.sh. The driver of
// the kernel fills a disk there, and then says what is on it.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const manyNames = 3400

func must(err error) {
	if err != nil {
		fmt.Println("FAIL", err)
		syscall.Sync()
		syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF)
	}
}

func main() {
	os.MkdirAll("/dev", 0o755)
	os.MkdirAll("/d", 0o755)
	syscall.Mount("dev", "/dev", "devtmpfs", 0, "")
	all, _ := filepath.Glob("/m/*.ko")
	for _, m := range all {
		f, err := os.Open(m)
		must(err)
		none := []byte{0}
		if _, _, e := syscall.Syscall(313, f.Fd(), uintptr(unsafe.Pointer(&none[0])), 0); e != 0 { // finit_module
			must(fmt.Errorf("%s: %w", m, e))
		}
	}
	if os.Getenv("marked") != "" { // the driver must see the mark that ours has set, and then it writes nothing
		if err := syscall.Mount("/dev/vda", "/d", "ntfs3", 0, ""); err == nil {
			must(errors.New("the driver does not see the mark"))
		}
		b := make([]byte, 1<<20)
		n, err := syscall.Klogctl(3, b)
		must(err)
		if !strings.Contains(string(b[:n]), "volume is dirty") {
			must(errors.New("the driver has another reason"))
		}
		must(syscall.Mount("/dev/vda", "/d", "ntfs3", syscall.MS_RDONLY, ""))
		_, err = os.ReadFile("/d/Windows/System32/config/SOFTWARE")
		must(err)
		fmt.Println("ok   the driver of the kernel sees the mark too, and reads the files")
		end()
	}
	must(syscall.Mount("/dev/vda", "/d", "ntfs3", 0, ""))
	fmt.Println("STEP mounted")
	if _, err := os.Stat("/files"); err == nil { // only these, then it is over
		must(os.CopyFS("/d", os.DirFS("/files")))
		end()
	}
	r := rand.New(rand.NewSource(1))
	noise := func(n int) []byte { b := make([]byte, n); r.Read(b); return b }
	words := func(n int) []byte {
		var b bytes.Buffer
		for b.Len() < n {
			fmt.Fprintf(&b, "%d green bottles hanging on wall %d. ", r.Intn(50), r.Intn(9))
		}
		return b.Bytes()[:n]
	}
	put := func(name string, b []byte) {
		must(os.MkdirAll(filepath.Dir("/d/"+name), 0o755))
		must(os.WriteFile("/d/"+name, b, 0o644))
	}
	for _, n := range []int{0, 1, 600, 900, 4095, 4096, 4097, 70000} {
		put(fmt.Sprintf("Windows/System32/config/Size%d", n), noise(n))
	}
	// What belongs to people. What must stay behind has "leave" in its name, or lies in Windows
	for _, n := range []string{"Users/Zoë/AppData/Roaming/Thunderbird/Profiles/ab.default/Mail/Local Folders/Inbox", "Users/Zoë/AppData/Local/Microsoft/Outlook/zoe.ost", "Users/Zoë/AppData/Local/Microsoft/leave.dat",
		"Users/Zoë/AppData/Roaming/Thunderbird/Profiles/ab.default/leave.json", "Users/Default/leave.txt", "Users/a list.txt", "Program Files/Word/leave.exe", "ProgramData/leave.dat", "$WINDOWS.~BT/leave.bin", "$Recycle.Bin/leave.txt",
		"$Money.xls", "Windows.old/Users/Ann/letter.txt", "Windows.old/Windows/leave.dll", "found.000/dir0000.chk/rescued.doc", "About this copy.TXT",
		"Documents and Settings/All Users/Documents/family.doc", "Documents and Settings/All Users/Application Data/leave.dat", "Documents and Settings/Default User/leave.txt"} {
		put(n, words(300+len(n)))
	}
	for i := range manyNames { // more than a folder on FAT32 can take, because the names are long
		put(fmt.Sprintf("Users/Zoë/Many/%04d %s", i, strings.Repeat("x", 235)), words(100+i%50))
	}
	put("Users/Zoë/Straße "+strings.Repeat("ü", 200)+".txt", words(5000))
	for i := range 3000 {
		put(fmt.Sprintf("Windows/WinSxS/Component-%04d-of-Many.manifest", i), words(20+i))
	}
	for i := 0; i < 3000; i += 2 { // what is gone must stay gone
		must(os.Remove(fmt.Sprintf("/d/Windows/WinSxS/Component-%04d-of-Many.manifest", i)))
	}
	// Two that grow in turns, so both lie in many pieces
	a, err := os.Create("/d/pieces-a")
	must(err)
	b, err := os.Create("/d/pieces-b")
	must(err)
	for range 700 {
		for _, f := range []*os.File{a, b} {
			_, err := f.Write(noise(4096))
			must(err)
			must(f.Sync())
		}
	}
	a.Close()
	b.Close()
	special := func(name string, mode uint32, fill func(*os.File)) {
		f, err := os.Create("/d/" + name)
		must(err)
		must(syscall.Setxattr("/d/"+name, "system.ntfs_attrib", binary.LittleEndian.AppendUint32(nil, 0x20|mode), 0))
		fill(f)
		must(f.Close())
	}
	// This driver can hang when it reads a packed file (seen with Linux 6.12.122), so for
	// those we say what we have written
	written := map[string]bool{}
	packed := func(name string, b []byte) {
		special(name, 0x800, func(f *os.File) { _, err := f.Write(b); must(err) })
		fmt.Printf("F %x %d %q\n", sha256.Sum256(b), len(b), "/"+name)
		written["/d/"+name] = true
	}
	packed("packed-words", words(1000000))
	packed("packed-noise", noise(300000))
	var mixed []byte
	for i := range 40 {
		mixed = append(append(append(mixed, words(30000+i)...), noise(20000+i)...), make([]byte, 70000)...)
	}
	packed("packed-mixed", mixed)
	special("holes", 0x200, func(f *os.File) {
		for i := range 20 {
			f.WriteAt(noise(5000), int64(i)*300000+7)
		}
		f.Truncate(7000000)
	})
	special("longer", 0, func(f *os.File) { f.Write(noise(10000)); f.Truncate(900000) })
	fmt.Println("STEP filled")
	must(syscall.Unmount("/d", 0))
	must(syscall.Mount("/dev/vda", "/d", "ntfs3", syscall.MS_RDONLY, ""))
	must(filepath.WalkDir("/d", func(p string, e fs.DirEntry, err error) error {
		if err != nil || !e.Type().IsRegular() || written[p] {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		fmt.Printf("F %x %d %q\n", sha256.Sum256(b), len(b), strings.TrimPrefix(p, "/d"))
		return nil
	}))
	var s syscall.Statfs_t
	must(syscall.Statfs("/d", &s))
	fmt.Println("FREE", int64(s.Bfree)*s.Bsize)
	end()
}

func end() {
	must(syscall.Unmount("/d", 0))
	fmt.Println("DONE")
	syscall.Sync()
	syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF)
}
