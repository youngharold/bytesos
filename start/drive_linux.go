// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"errors"
	"os"
	"syscall"
	"unsafe"

	"bytesos/cable"
)

// drive is the file that a computer reads as a drive. Nothing is read here, only asked which parts
// of it lie in the memory.
type drive struct {
	f    *os.File
	all  []byte
	in   []byte
	page int
	n    int   // so many pages of it matter
	from int64 // where it begins in the file
}

// openDrive looks at size bytes of it. from is at a full 2 MB
func openDrive(name string, from int64, size int) (*drive, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	is, err := f.Stat()
	if err == nil && is.Size() < from+int64(size) {
		err = errors.New("the drive is too short")
	}
	d := &drive{f: f, page: os.Getpagesize(), from: from}
	d.n = (size + d.page - 1) / d.page
	// The kernel keeps some pages together, and lets go of them only together. So this goes on to
	// where no such piece can reach over the end, up to 2 MB
	const most = 2 << 20
	if err == nil {
		size = int(min(is.Size()-from, int64(size+most-1)/most*most))
	}
	if err == nil {
		d.all, err = syscall.Mmap(int(f.Fd()), from, size, syscall.PROT_READ, syscall.MAP_SHARED)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	d.in = make([]byte, (size+d.page-1)/d.page)
	// Whoever has checked the drive has read all of it. If that does not go away, nobody can tell
	// what a computer reads
	if _, err = d.look(); err == nil {
		if _, err = d.look(); err == nil {
			n := 0
			for _, b := range d.in {
				n += int(b & 1)
			}
			if n > d.n/20 {
				err = errors.New("the memory does not let go of the drive")
			}
		}
	}
	if err != nil {
		d.close()
		return nil, err
	}
	return d, nil
}

// look says what of it is there, and throws exactly that out
func (d *drive) look() ([]byte, error) {
	if _, _, e := syscall.Syscall(syscall.SYS_MINCORE, uintptr(unsafe.Pointer(&d.all[0])), uintptr(len(d.all)), uintptr(unsafe.Pointer(&d.in[0]))); e != 0 {
		return nil, e
	}
	for i := 0; i < len(d.in); i++ {
		if d.in[i]&1 == 0 {
			continue
		}
		from := i
		for i < len(d.in) && d.in[i]&1 != 0 {
			i++
		}
		if e := forget(d.f, d.from+int64(from*d.page), int64((i-from)*d.page)); e != 0 {
			return nil, e
		}
	}
	return d.in[:d.n], nil
}

func forget(f *os.File, from, size int64) syscall.Errno {
	const notNeeded = 4 // POSIX_FADV_DONTNEED
	_, _, e := syscall.Syscall6(syscall.SYS_FADVISE64, f.Fd(), uintptr(from), uintptr(size), notNeeded, 0, 0)
	return e
}

// putWay writes how the next start goes. Its page leaves the memory again at once, or it would
// look as if the computer had read it
func putWay(name string, at int64, w cable.Way) error {
	f, err := os.OpenFile(name, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = w.Put(f, at); err == nil {
		err = f.Sync()
	}
	page := int64(os.Getpagesize())
	forget(f, at/page*page, page)
	return err
}

func (d *drive) close() {
	syscall.Munmap(d.all)
	d.f.Close()
}
