// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// watchPort says each time that a computer takes this device on the cable, also when it does so twice
// before anybody looks again. The kernel tells those who wait for it. It also calls taken when it begins
// to listen, because nobody knows what was before.
func watchPort(root string, end <-chan struct{}, taken func()) {
	for {
		all, _ := filepath.Glob(filepath.Join(root, "sys/class/udc/*/state"))
		if len(all) > 0 {
			if f, err := os.Open(all[0]); err == nil {
				listen(f, end, taken)
				f.Close()
			}
		}
		select {
		case <-end:
			return
		case <-time.After(time.Second):
		}
	}
}

func listen(f *os.File, end <-chan struct{}, taken func()) {
	const pri, bad = 0x2, 0x8 // POLLPRI, POLLERR
	b := make([]byte, 32)
	for first := true; ; first = false {
		n, err := f.ReadAt(b, 0) // whoever has not read it hears of no change
		if err != nil && err != io.EOF {
			return
		}
		if first || strings.TrimSpace(string(b[:n])) == "configured" {
			taken()
		}
		for came := false; !came; {
			select {
			case <-end:
				return
			default:
			}
			p := struct {
				fd      int32
				events  int16
				revents int16
			}{int32(f.Fd()), pri | bad, 0}
			most := syscall.Timespec{Sec: 5}
			r, _, e := syscall.Syscall6(syscall.SYS_PPOLL, uintptr(unsafe.Pointer(&p)), 1, uintptr(unsafe.Pointer(&most)), 0, 0, 0)
			if e != 0 && e != syscall.EINTR {
				return
			}
			came = e == 0 && r > 0
		}
	}
}
