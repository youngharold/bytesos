// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

func control(f *os.File, req uintptr, b []byte, arg uintptr) error {
	if b != nil {
		arg = uintptr(unsafe.Pointer(&b[0]))
	}
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), req, arg); e != 0 {
		return e
	}
	return nil
}

// panel is the device's screen.
type panel struct {
	f, tty *os.File
	w, h   int
	step   int // points from one line to the next
	old    []uint32
	line   []byte
}

func openPanel(dev, tty string) (*panel, error) {
	f, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	const varInfo, fixInfo, setMode, graphics = 0x4600, 0x4602, 0x4B3A, 1
	v, x := make([]byte, 160), make([]byte, 80)
	if err = control(f, varInfo, v, 0); err == nil {
		err = control(f, fixInfo, x, 0)
	}
	n := func(b []byte, at int) int { return int(binary.LittleEndian.Uint32(b[at:])) }
	p := &panel{f: f, w: n(v, 0), h: n(v, 4), step: n(x, 48) / 4}
	if err == nil && (n(v, 24) != 32 || n(v, 32) != 16 || n(v, 56) != 0 || p.step < p.w || p.w < 320 || p.h < 320) {
		err = fmt.Errorf("a screen of %dx%d with %d bits is not supported yet", p.w, p.h, n(v, 24))
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	// From now on the kernel's own messages stay out of the picture
	if p.tty, err = os.OpenFile(tty, os.O_RDWR|syscall.O_NOCTTY, 0); err == nil {
		control(p.tty, setMode, nil, graphics)
	}
	p.old = make([]uint32, p.w*p.h)
	return p, nil
}

// show sends only the lines that have changed. The screen keeps its picture by
// itself, so the rest costs nothing.
func (p *panel) show(pix []uint32) error {
	same := func(y int) bool {
		a, b := pix[y*p.w:(y+1)*p.w], p.old[y*p.w:(y+1)*p.w]
		return string(raw(a)) == string(raw(b))
	}
	for y := 0; y < p.h; {
		if same(y) {
			y++
			continue
		}
		from := y
		for y < p.h && !same(y) {
			y++
		}
		if err := p.write(pix, from, y); err != nil {
			return err
		}
	}
	copy(p.old, pix)
	return nil
}

func (p *panel) write(pix []uint32, from, to int) error {
	if p.step == p.w {
		_, err := p.f.WriteAt(raw(pix[from*p.w:to*p.w]), int64(from*p.w*4))
		return err
	}
	for y := from; y < to; y++ {
		if _, err := p.f.WriteAt(raw(pix[y*p.w:(y+1)*p.w]), int64(y*p.step*4)); err != nil {
			return err
		}
	}
	return nil
}

func raw(p []uint32) []byte { return unsafe.Slice((*byte)(unsafe.Pointer(&p[0])), 4*len(p)) }

func (p *panel) close() {
	const setMode, text = 0x4B3A, 0
	if p.tty != nil {
		control(p.tty, setMode, nil, text)
		p.tty.Close()
	}
	p.f.Close()
}

// lines runs a program and hands over each line it prints. The program ends with
// this one, so that the next one finds the sensor free.
func lines(program string, take func(string)) error {
	runtime.LockOSThread() // the signal below comes when this thread ends
	defer runtime.UnlockOSThread()
	c := exec.Command(program)
	c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	c.Stderr = os.Stderr
	out, err := c.StdoutPipe()
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		return err
	}
	for r := bufio.NewScanner(out); r.Scan(); {
		take(r.Text())
	}
	if err = c.Wait(); err == nil {
		err = errors.New("ended")
	}
	return err
}

// openTouch finds the first device that knows where a finger is.
func openTouch(w, h int) (*os.File, *fingers, error) {
	all, _ := filepath.Glob("/dev/input/event*")
	for _, dev := range all {
		f, err := os.Open(dev)
		if err != nil {
			continue
		}
		get := func(nr, size uintptr) uintptr { return 2<<30 | size<<16 | 'E'<<8 | nr }
		can := make([]byte, 8)
		if control(f, get(0x20+evAbs, 8), can, 0) == nil && binary.LittleEndian.Uint64(can)>>absX&3 == 3 {
			most := func(axis uintptr) int {
				b := make([]byte, 24)
				control(f, get(0x40+axis, 24), b, 0)
				return int(int32(binary.LittleEndian.Uint32(b[8:])))
			}
			return f, &fingers{maxX: most(absX), maxY: most(absY), w: w, h: h}, nil
		}
		f.Close()
	}
	return nil, nil, fmt.Errorf("no touch screen found")
}

// tie ends the program when this one ends.
func tie(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} }
