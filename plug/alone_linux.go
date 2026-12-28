package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Some BIOSes start only from a device that is a drive and nothing else. The
// phone is then only that, and has no network card. Once this runs the drive is
// not needed any more: it is ejected, and the phone takes that as the sign to
// come back with everything.

const (
	usbBulk  = 0xc0185502
	usbClaim = 0x8004550f
	usbFree  = 0x80045510
)

func (a *alone) bulk(ep uint32, b []byte) (int, error) {
	r := struct {
		ep, len, timeout uint32
		_                uint32
		data             unsafe.Pointer // so that it follows when Go moves the buffer
	}{ep: ep, len: uint32(len(b)), timeout: 2000, data: unsafe.Pointer(&b[0])}
	n, _, e := syscall.Syscall(syscall.SYS_IOCTL, a.f.Fd(), usbBulk, uintptr(unsafe.Pointer(&r)))
	runtime.KeepAlive(b)
	if e != 0 {
		return 0, e
	}
	return int(n), nil
}

// command sends one that moves no data and reads whether it worked
func (a *alone) command(c [6]byte) error {
	a.tag++
	b := make([]byte, 31)
	copy(b, "USBC")
	binary.LittleEndian.PutUint32(b[4:], a.tag)
	b[14] = 6
	copy(b[15:], c[:])
	if _, err := a.bulk(a.out, b); err != nil {
		return err
	}
	s := make([]byte, 13)
	n, err := a.bulk(a.in, s)
	if err != nil {
		return err
	}
	if n != 13 || string(s[:4]) != "USBS" || binary.LittleEndian.Uint32(s[4:]) != a.tag {
		return errors.New("no answer that belongs to it")
	}
	if s[12] != 0 {
		return errors.New("refused")
	}
	return nil
}

func (a *alone) eject() (err error) {
	if a.f, err = os.OpenFile(a.file, os.O_RDWR, 0); err != nil {
		return err
	}
	defer a.f.Close()
	n := uint32(a.number)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, a.f.Fd(), usbClaim, uintptr(unsafe.Pointer(&n))); e != 0 {
		return e
	}
	defer syscall.Syscall(syscall.SYS_IOCTL, a.f.Fd(), usbFree, uintptr(unsafe.Pointer(&n)))
	// After a start the first command is refused once: that is how a drive says
	// that it was reset
	for range 4 {
		a.command([6]byte{0x1e}) // it may be taken out
		if err = a.command([6]byte{0x1b, 0, 0, 0, 2}); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

// takeOver ejects every plug that is only a drive, each of them once, or a few
// times when it does not listen.
func takeOver(done map[string]int) {
	want, by := "1d6b:0104", "BytesOS"
	for _, w := range strings.Fields(text("/proc/cmdline")) { // for tests in a virtual computer
		if v, ok := strings.CutPrefix(w, "plug.drive="); ok {
			want, by = v, ""
		}
	}
	for _, a := range onlyDrives("/sys", want, by) {
		if done[a.name] >= 5 {
			continue
		}
		done[a.name]++
		err := a.eject()
		if err == nil {
			done[a.name] = 5
		}
		note("the plug was only a drive: ejected, %v", err)
	}
}

func note(f string, v ...any) {
	if k, err := os.OpenFile("/dev/kmsg", os.O_WRONLY, 0); err == nil {
		fmt.Fprintf(k, "<5>plug: "+f+"\n", v...)
		k.Close()
	}
}
