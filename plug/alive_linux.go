package main

import (
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// Nobody sits in front of an old computer in a cupboard. Most of them have a
// small clock in their chipset that starts the machine again when nobody winds
// it. This program winds it, so a system that stands still comes back by itself.
const (
	setTimeout = 0xc0045706 // WDIOC_SETTIMEOUT
	windEvery  = 5 * time.Second
)

// alive winds the clock for as long as this program runs. go is asked each time.
func alive(goes func() bool) {
	var f *os.File
	for i := 0; f == nil; i++ { // its driver comes a little later than this program
		var err error
		if f, err = os.OpenFile("/dev/watchdog0", os.O_WRONLY|syscall.O_CLOEXEC, 0); err == nil {
			break
		}
		if i == 60 {
			note("this computer has no clock that starts it again, or its driver takes long")
		}
		time.Sleep(time.Duration(min(i/60+1, 10)) * time.Second)
	}
	// Most of them restart the computer only when the time is over for the second time
	s := int32(30)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), setTimeout, uintptr(unsafe.Pointer(&s))); e == 0 {
		note("%s starts this computer again when it stands still for %d s", strings.TrimSpace(text("/sys/class/watchdog/watchdog0/identity")), s)
	}
	for {
		if goes() {
			f.Write([]byte{0})
		}
		time.Sleep(windEvery)
	}
}
