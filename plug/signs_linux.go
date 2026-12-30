package main

import (
	"encoding/binary"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"bytesos/cable"
)

// speaker tells the phone how far this computer has come, long before the network card works: each one
// is a place on the phone's drive that is read, see ../cable/signs.go. Only the phone's drive is
// asked, and only until the first look at the computer is done. If anything about it does
// not work, there are none, and all goes on.
type speaker struct {
	mu   sync.Mutex
	on   *alone
	free func()
	left int           // so many times it may still be looked for in vain
	lost time.Duration // so long the computer has waited for a drive that does not answer
	last time.Time     // when that was
}

// inVain is how long all of that may keep a computer from starting. A single command that nobody
// answers can take 13 seconds
const inVain = 30 * time.Second

// find waits for the phone, but not long: a USB port needs a second or two for that
func (s *speaker) find(most time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.left = 10
	for began := time.Now(); !s.open() && time.Since(began) < most; {
		time.Sleep(100 * time.Millisecond)
	}
}

func (s *speaker) open() bool {
	want, by := "1d6b:0104", "BytesOS"
	for _, w := range strings.Fields(text("/proc/cmdline")) { // for tests in a virtual computer
		if v, ok := strings.CutPrefix(w, "plug.drive="); ok {
			want, by = v, ""
		}
	}
	for _, a := range drives("/sys", want, by) {
		if free, err := a.take(); err == nil {
			// After a start the first command is refused once: that is how a drive says
			// that it was reset
			for n, began := 0, time.Now(); n < 4 && time.Since(began) < inVain/3; n++ {
				if err = a.command([]byte{0, 0, 0, 0, 0, 0}, nil); err == nil {
					s.on, s.free = &a, free
					return true
				} else if err != errRefused { // each of these takes seconds
					n += 2
				}
			}
			free()
		}
	}
	return false
}

func (s *speaker) say(sign int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sign < 0 {
		return
	}
	c := []byte{0x28, 0, 0, 0, 0, 0, 0, 0, 1, 0} // read one sector
	binary.BigEndian.PutUint32(c[2:], uint32((cable.SignsAt+int64(sign)*cable.SignStep)/sector))
	vain := func(began time.Time) {
		if s.lost += time.Since(began); s.lost >= inVain {
			s.left = 0
		}
	}
	for range 2 {
		if s.on == nil { // an old port may need some seconds until the phone is there
			if s.left <= 0 || time.Since(s.last) < time.Second {
				return
			}
			if began := time.Now(); !s.open() {
				s.left, s.last = s.left-1, time.Now()
				vain(began)
				return
			}
		}
		if began := time.Now(); s.on.command(c, make([]byte, sector)) == nil {
			return
		} else {
			vain(began)
		}
		s.shut()    // the drive may have come back at another port of the same socket, when a faster driver took over
		s.left -= 3 // it can take some seconds until we know that, and the computer waits
	}
}

func (s *speaker) shut() {
	if s.on != nil {
		s.free()
		s.on = nil
	}
}

// end lets go of the drive, so that others can use it
func (s *speaker) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shut()
	s.left = 0
}

// hosts are the drivers for the USB ports themselves, the fast ones first: a slow one would take a device
// that it has to give back a moment later
var hosts = []string{"xhci_pci", "ehci_pci", "ohci_pci", "uhci_hcd"}

// ports wakes the USB ports before everything else, because the phone hears us through them
func (h *hardware) ports() {
	var there []string
	list, _ := os.ReadDir("/sys/bus/pci/devices")
	for _, e := range list {
		if m := text("/sys/bus/pci/devices", e.Name(), "modalias"); strings.Contains(m, "bc0Csc03") {
			there = append(there, h.x.drivers(m)...)
		}
	}
	for _, m := range hosts {
		if slices.Contains(there, m) {
			h.load(m)
		}
	}
}

// insert gives a driver to the kernel. One that does not come back is left behind: the others are
// still wanted. It keeps its thread, and whoever starts this computer the next time leaves it out
func (h *hardware) insert(f *os.File, line []byte, flags int, name string) (e syscall.Errno, back bool) {
	n := slices.Index(h.x.all, name)
	h.signs.say(cable.SignBegins(n))
	hangForTest("plug.hang=", name)
	hangForTest("plug.fall=", name)
	came := make(chan syscall.Errno, 1)
	go func() {
		hangForTest("plug.slow=", name)
		_, _, e := syscall.Syscall(sysFinitModule, f.Fd(), uintptr(unsafe.Pointer(&line[0])), uintptr(flags))
		f.Close()
		came <- e
	}()
	h.mu.Lock()
	most := longest
	if len(h.stuck) > 0 {
		most = shorter
	}
	h.mu.Unlock()
	began, late := time.Now(), time.NewTimer(most)
	defer late.Stop()
	select {
	case e = <-came:
		h.signs.say(cable.SignDone(n))
		return e, true
	case <-late.C:
	}
	h.mu.Lock()
	h.stuck = append(h.stuck, stuck{name, began})
	h.mu.Unlock()
	note("the driver %s does not come back, I go on without it", name)
	go func() {
		<-came
		h.mu.Lock()
		h.stuck = slices.DeleteFunc(h.stuck, func(s stuck) bool { return s.name == name })
		if h.last = time.Now(); h.quiet { // what we have said about this computer is not true any more
			select {
			case h.changed <- true:
			default:
			}
		}
		h.mu.Unlock()
		h.signs.say(cable.SignDone(n))
		note("the driver %s has come back late", name)
	}()
	return 0, false
}

// how is the way that this computer should start with from now on
func (h *hardware) how() cable.Way {
	w := cable.WayOf(text("/proc/cmdline"))
	h.mu.Lock()
	defer h.mu.Unlock()
	return without(w, h.stuck, time.Now())
}

// hangForTest: tools/howfar-test.sh lets a virtual computer stand still. plug.hang=start does it before the
// first sign, unless it starts another way, plug.hang=NAME at this driver, and with plug.slow=NAME only
// the driver does not come back. With plug.fall=NAME the computer starts again at once.
func hangForTest(word, at string) {
	line := text("/proc/cmdline")
	if strings.Contains(" "+line+" ", " "+word+at+" ") && (at != "start" || cable.WayOf(line).Number == 1) {
		if word == "plug.fall=" {
			time.Sleep(3 * time.Second) // so that the phone hears where
			syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART)
		}
		select {}
	}
}
