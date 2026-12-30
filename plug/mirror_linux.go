// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"cmp"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"
	"time"
	"unsafe"

	"bytesos/view"
)

// framebuffer is the screen that everything is drawn on. An old computer without a graphics chip
// that the kernel knows has another one first, with a few colours in a kind of memory of its own,
// and only letters can be seen there. It is empty when there is none to draw on.
func framebuffer() string {
	for i := range 4 {
		name := fmt.Sprint("/dev/fb", i)
		if g, err := openGlass(name); err == nil {
			g.f.Close()
			return name
		}
	}
	return ""
}

// glass is the memory of the screen, to read
type glass struct {
	points
	f *os.File
	b []byte
}

func openGlass(name string) (*glass, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	g := &glass{f: f}
	var v [40]uint32 // struct fb_var_screeninfo
	var s [80]byte   // struct fb_fix_screeninfo, line_length is behind the name, an address, five numbers and three small ones
	for _, a := range []struct {
		n  uintptr
		to unsafe.Pointer
	}{{0x4600, unsafe.Pointer(&v)}, {0x4602, unsafe.Pointer(&s)}} {
		if err := call(syscall.SYS_IOCTL, f.Fd(), a.n, uintptr(a.to)); err != nil {
			f.Close()
			return nil, err
		}
	}
	g.points = points{w: int(v[0]), h: int(v[1]), x: int(v[4]), y: int(v[5]), bytes: int(v[6]) / 8, line: int(*(*uint32)(unsafe.Pointer(&s[48]))),
		r: [2]uint32{v[8], v[9]}, g: [2]uint32{v[11], v[12]}, b: [2]uint32{v[14], v[15]}}
	if err := g.check(); err != nil {
		f.Close()
		return nil, err
	}
	return g, nil
}

func (g *glass) look(pix []uint32) error {
	if g.b == nil {
		g.b = make([]byte, g.size())
	}
	if _, err := io.ReadFull(io.NewSectionReader(g.f, int64(g.y*g.line), int64(len(g.b))), g.b); err != nil {
		return err
	}
	g.read(g.b, pix)
	return nil
}

// showOn gives the picture to the phone, and does here what somebody does there
func (h *hardware) showOn(f *face) func(ctx context.Context, c net.Conn, r io.Reader) error {
	return func(ctx context.Context, c net.Conn, r io.Reader) error {
		if framebuffer() == "" {
			h.pretendScreen(f)
		}
		g, err := openGlass(cmp.Or(framebuffer(), "/dev/fb0"))
		if err != nil {
			note("the phone wants to show this screen: %v", err)
			return err
		}
		defer g.f.Close()
		note("the phone shows this screen, %d x %d points", g.w, g.h)
		f.touch(touch{Kind: "here"})
		hand := &hands{w: g.w, h: g.h, typed: f.typed, touch: f.touch}
		here := &view.Here{Name: "BytesOS", W: g.w, H: g.h, Look: g.look, Point: hand.point, Key: hand.key}
		hand.old = func() bool { return here.Seen().Before(f.since()) }
		defer func() {
			if hand.down && !hand.void {
				f.touch(touch{Kind: "lost"})
			}
		}()
		err = here.Serve(ctx, c, r)
		note("the phone shows it no longer: %v", err)
		return err
	}
}

// pretendScreen is for a computer that has none, or one that shows only letters: a picture that
// lies in the memory. From then on that is where everything is drawn, so letters on a real one
// stop. That is why it comes only when somebody wants to see it on the phone.
func (h *hardware) pretendScreen(f *face) {
	h.loadWith("vfb", "vfb_enable=1 videomemorysize=4194304 mode_option=1280x800-32")
	for range 40 {
		if name := framebuffer(); name != "" {
			note("this computer has a pretended screen now")
			lettersTo(name)
			f.gotScreen()
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// lettersTo brings the letters there too, when another one is the first
func lettersTo(name string) {
	n := name[len(name)-1] - '0'
	if n == 0 {
		return
	}
	f, err := os.Open(name)
	if err != nil {
		return
	}
	defer f.Close()
	var b [8]byte // struct fb_con2fbmap
	binary.NativeEndian.PutUint32(b[:], 1)
	binary.NativeEndian.PutUint32(b[4:], uint32(n))
	if err := call(syscall.SYS_IOCTL, f.Fd(), 0x4610, uintptr(unsafe.Pointer(&b))); err != nil {
		note("the letters stay on the other screen: %v", err)
	}
}
