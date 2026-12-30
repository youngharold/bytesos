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
	fd, e := f.Fd(), syscall.Errno(0)
	if b != nil { // the place of b has to be asked for in the call itself
		_, _, e = syscall.Syscall(syscall.SYS_IOCTL, fd, req, uintptr(unsafe.Pointer(&b[0])))
	} else {
		_, _, e = syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	}
	if e != 0 {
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
func (p *panel) show(c *canvas) error { return p.send(c, c.changes(p.old)) }

func (p *panel) send(c *canvas, all [][2]int) error {
	for _, l := range all {
		if err := p.write(c.pix, l[0], l[1]); err != nil {
			return err
		}
	}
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

// openPower finds the button at the side
func openPower() (*os.File, error) {
	all, _ := filepath.Glob("/dev/input/event*")
	for _, dev := range all {
		f, err := os.Open(dev)
		if err != nil {
			continue
		}
		can := make([]byte, 96) // a bit for each key
		if control(f, 2<<30|uintptr(len(can))<<16|'E'<<8|(0x20+evKey), can, 0) == nil && can[keyPower/8]>>(keyPower%8)&1 == 1 {
			return f, nil
		}
		f.Close()
	}
	return nil, errors.New("no button at the side found")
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
			g := &fingers{maxX: most(absX), maxY: most(absY), w: w, h: h}
			g.again = func() {
				b := make([]byte, 24)
				if control(f, get(0x40+absSlot, 24), b, 0) == nil {
					g.slot = int(int32(binary.LittleEndian.Uint32(b)))
				}
				for code, at := range map[uint32]*[mostFingers]int{absX: &g.x, absY: &g.y} {
					b := make([]byte, 4*(1+mostFingers)) // the kernel has a place for each finger
					binary.LittleEndian.PutUint32(b, code)
					if control(f, get(0x0a, uintptr(len(b))), b, 0) == nil {
						for i := range at {
							at[i] = int(int32(binary.LittleEndian.Uint32(b[4+4*i:])))
						}
					}
				}
			}
			return f, g, nil
		}
		f.Close()
	}
	return nil, nil, fmt.Errorf("no touch screen found")
}

// tie ends the program when this one ends.
// group gives a program and its helpers a group of their own, which ends together. When
// this program dies, it is asked to end, so that it can still switch things off.
func group(c *exec.Cmd) {
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGTERM}
}

func endGroup(c *exec.Cmd) { syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }

func tie(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL} }

// stored says whether what is written into this folder is still there after a restart. When
// the storage is away, its folder is only one in the memory: nobody should read or write there.
func stored(dir string) error {
	for ; dir != "/" && dir != "."; dir = filepath.Dir(dir) {
		if _, err := os.Stat(dir); err == nil {
			break
		}
	}
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return err
	}
	if s.Type == 0x858458f6 || s.Type == 0x01021994 { // ramfs, tmpfs
		return errors.New("the storage is not there")
	}
	return nil
}

// onlyOn ties a listener to one network card. Else a computer on the cable could reach the address
// of the Wi-Fi, too.
func onlyOn(card string) func(_, _ string, c syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) (err error) {
		if e := c.Control(func(fd uintptr) {
			err = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, card)
		}); e != nil {
			return e
		}
		return
	}
}
