package main

import (
	"os"
	"syscall"
	"unsafe"
)

// letters are those of the console
type letters struct {
	tty   *os.File
	plain []byte // as the kernel has chosen them
	count int
	large bool // now
}

type fontOp struct {
	op, flags, width, height, count uint32
	data                            unsafe.Pointer
}

const (
	kdFontOp         = 0x4b72
	fontSet, fontGet = 0, 1
	winSize          = 0x5413
)

func (l *letters) put(b []byte, w, h int) bool {
	o := fontOp{op: fontSet, width: uint32(w), height: uint32(h), count: uint32(l.count), data: unsafe.Pointer(&b[0])}
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, l.tty.Fd(), kdFontOp, uintptr(unsafe.Pointer(&o)))
	return e == 0
}

// size makes them large for a page with so many lines, if that has room
func (l *letters) size(large bool, wide, lines int) {
	if l.large {
		if large {
			if c, r := l.room(); c >= wide && r >= lines {
				return
			}
		}
		l.large = !l.put(l.plain, 8, 16)
		if !large || l.large {
			return
		}
	}
	if !large {
		return
	}
	b := make([]byte, 512*letterRows*2)
	o := fontOp{op: fontGet, width: 16, height: letterRows, count: 512, data: unsafe.Pointer(&b[0])}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, l.tty.Fd(), kdFontOp, uintptr(unsafe.Pointer(&o))); e != 0 || o.width != 8 || o.height != 16 || o.count < 1 || o.count > 512 {
		return // it has large ones already, or none that can be changed
	}
	if c, r := l.room(); c/2 < wide || r/2 < lines {
		return
	}
	l.plain, l.count = b[:o.count*letterRows], int(o.count)
	l.large = l.put(doubled(l.plain, l.count), 16, 32)
}

// room is how many letters the screen has beside each other, and how many lines
func (l *letters) room() (columns, rows int) {
	var s [4]uint16
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, l.tty.Fd(), winSize, uintptr(unsafe.Pointer(&s))); e != 0 {
		return 0, 0
	}
	return int(s[1]), int(s[0])
}

// most is the room for large letters
func (l *letters) most() (columns, rows int) {
	if columns, rows = l.room(); l.large || columns < 2*(wide+4) {
		return
	}
	return columns / 2, rows / 2
}

// picture is how many points a screen has. A computer without it says nothing.
func picture(name string) (points [2]int) {
	f, err := os.Open(name)
	if err != nil {
		return
	}
	defer f.Close()
	var v [40]uint32
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), 0x4600, uintptr(unsafe.Pointer(&v))); e == 0 { // FBIOGET_VSCREENINFO
		points = [2]int{int(v[0]), int(v[1])}
	}
	return
}
