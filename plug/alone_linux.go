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
	usbClear = 0x80045515
	usbAsk   = 0xc0185500
)

var errRefused = errors.New("refused")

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

// command sends one, reads what it asks for, and whether it worked. When the drive was too slow and we did
// not wait for its answer, it stands there with that and takes nothing new: then both begin anew
func (a *alone) command(c, data []byte) error {
	err := a.ask(c, data)
	if err != nil && err != errRefused {
		a.anew()
	}
	return err
}

func (a *alone) ask(c, data []byte) error {
	a.tag++
	b := make([]byte, 31)
	copy(b, "USBC")
	binary.LittleEndian.PutUint32(b[4:], a.tag)
	b[14] = byte(len(c))
	copy(b[15:], c)
	if len(data) > 0 {
		binary.LittleEndian.PutUint32(b[8:], uint32(len(data)))
		b[12] = 0x80 // from the drive to us
	}
	if _, err := a.bulk(a.out, b); err != nil {
		return err
	}
	some := false // of the data
	for range 4 {
		s := make([]byte, max(len(data), 13))
		n, err := a.bulk(a.in, s)
		switch {
		case err == syscall.EPIPE: // it says no like that, and then why
			a.unblock(a.in)
		case err != nil:
			return err
		case n == 13 && string(s[:4]) == "USBS":
			if binary.LittleEndian.Uint32(s[4:]) != a.tag {
				continue // the answer to something that nobody waited for any longer
			}
			if s[12] != 0 {
				return errRefused
			}
			if len(data) > 0 && !some {
				return errors.New("less than it should be")
			}
			return nil
		case len(data) > 0 && n == len(data):
			some = copy(data, s) == n
		}
	}
	return errors.New("no answer that belongs to it")
}

// anew is the "reset recovery" that every USB drive knows
func (a *alone) anew() {
	r := struct {
		kind, ask          uint8
		value, index, size uint16
		timeout            uint32
		_                  uint32
		data               unsafe.Pointer
	}{kind: 0x21, ask: 0xff, index: uint16(a.number), timeout: 1000}
	syscall.Syscall(syscall.SYS_IOCTL, a.f.Fd(), usbAsk, uintptr(unsafe.Pointer(&r)))
	a.unblock(a.in)
	a.unblock(a.out)
}

// unblock lets the drive talk again there after it has refused something
func (a *alone) unblock(ep uint32) {
	syscall.Syscall(syscall.SYS_IOCTL, a.f.Fd(), usbClear, uintptr(unsafe.Pointer(&ep)))
}

// take is for as long as somebody talks to it, and free ends that
func (a *alone) take() (free func(), err error) {
	if a.f, err = os.OpenFile(a.file, os.O_RDWR, 0); err != nil {
		return nil, err
	}
	n := uint32(a.number)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, a.f.Fd(), usbClaim, uintptr(unsafe.Pointer(&n))); e != 0 {
		a.f.Close()
		return nil, e
	}
	return func() {
		syscall.Syscall(syscall.SYS_IOCTL, a.f.Fd(), usbFree, uintptr(unsafe.Pointer(&n)))
		a.f.Close()
	}, nil
}

func (a *alone) eject() error {
	free, err := a.take()
	if err != nil {
		return err
	}
	defer free()
	// After a start the first command is refused once: that is how a drive says
	// that it was reset
	for n, began := 0, time.Now(); n < 4 && time.Since(began) < inVain/3; n++ {
		a.command([]byte{0x1e, 0, 0, 0, 0, 0}, nil) // it may be taken out
		if err = a.command([]byte{0x1b, 0, 0, 0, 2, 0}, nil); err == nil {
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
		began := time.Now()
		err := a.eject()
		if err == nil || time.Since(began) > inVain/3 && done[a.name] > 1 { // others wait for us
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
