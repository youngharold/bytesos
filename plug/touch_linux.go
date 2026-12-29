package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// finger listens to a device that has just come, if it is a touch screen. Somebody who
// takes it for itself alone also takes it away from the kernel's mouse, which would make
// a jump of the arrow and a press of whatever lies there out of every touch.
func (h *hardware) finger(dev string) {
	n := strings.TrimPrefix(dev, "input/event")
	if n == dev || strings.Trim(n, "0123456789") != "" || h.touched == nil {
		return
	}
	from := filepath.Join("/sys/class/input", "event"+n, "device")
	is, many := touchScreen(text(from, "properties"), text(from, "capabilities/abs"), text(from, "capabilities/key"))
	if !is {
		return
	}
	f, err := os.Open(filepath.Join("/dev", dev))
	if err != nil {
		note("a touch screen: %v", err)
		return
	}
	defer f.Close()
	const alone, fingers = 0x40044590, 0x8008450a
	if e := call(syscall.SYS_IOCTL, f.Fd(), alone, 1); e != nil { // it is listened to already
		return
	}
	p := &pane{many: many}
	see := func(code int) (now int, s span) {
		var b [24]byte // value, minimum, maximum, and three more
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), uintptr(0x80184540+code), uintptr(unsafe.Pointer(&b[0]))); e != 0 {
			return 0, span{}
		}
		at := func(i int) int { return int(int32(binary.LittleEndian.Uint32(b[4*i:]))) }
		return at(0), span{at(1), at(2)}
	}
	first := func(code uint32) int { // of the first finger, the kernel has a place for each of them
		b := [2]uint32{code}
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), fingers, uintptr(unsafe.Pointer(&b[0]))); e != 0 {
			return 0
		}
		return int(int32(b[1]))
	}
	again := func() {
		if p.torn = false; many {
			p.slot, _ = see(mtSlot)
			_, p.x = see(mtX)
			_, p.y = see(mtY)
			p.px, p.py = first(mtX), first(mtY)
		} else {
			p.px, p.x = see(absX)
			p.py, p.y = see(absY)
		}
	}
	again()
	note("it has a touch screen: %d x %d", p.x.to-p.x.from+1, p.y.to-p.y.from+1)
	// Drawing takes its time on an old computer, and the kernel does not wait for whoever reads
	do := make(chan touch, 64)
	defer close(do)
	go func() {
		for t := range do {
			h.touched(t)
		}
	}()
	do <- touch{Kind: "here"}
	b := make([]byte, 64*inputEvent)
	for {
		n, err := f.Read(b)
		if err != nil || n == 0 {
			return
		}
		for _, t := range p.read(b[:n]) {
			do <- t
		}
		if p.torn {
			again()
		}
	}
}
