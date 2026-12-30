package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// drive opens the drive that started this computer, for a disk that gets BytesOS at
// the computer's own screen, or for the AI that it carries. Nothing else needs it: the
// system runs from memory, and other people's sticks are not our business. So the
// driver for such drives is loaded here, when somebody has asked for it, and done
// takes it out again. One at a time. fits says whether it is the one.
func (h *hardware) drive(fits func(*os.File) error) (f *os.File, done func(), err error) {
	drivers := []string{"usb_storage", "uas"}
	h.stick.Lock()
	for _, m := range drivers {
		h.load(m)
	}
	done = sync.OnceFunc(func() {
		if f != nil {
			f.Close()
		}
		for _, m := range slices.Backward(drivers) {
			h.unload(m)
		}
		h.stick.Unlock()
	})
	why := errors.New("I do not find the drive that started this computer, or it cannot be read")
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		list, _ := os.ReadDir("/sys/block")
		for _, e := range list {
			if n := e.Name(); isDisk("/sys", n) && !built("/sys", n) {
				f, err = os.Open(filepath.Join("/dev", n))
				if err != nil {
					continue
				}
				if err = fits(f); err == nil {
					return f, done, nil
				}
				if f.Close(); !errors.Is(err, errNotOurs) { // it is the one, and something is wrong with it
					why = err
				}
				f = nil
			}
		}
	}
	done()
	return nil, nil, why
}

// ownDrive reads the image of the system on it
func (h *hardware) ownDrive() (b []byte, err error) {
	_, done, err := h.drive(func(f *os.File) (err error) { b, err = readDrive(f); return err })
	if err != nil {
		return nil, err
	}
	defer done()
	return b, nil
}

// unload takes a driver out again, so that load can bring it back
func (h *hardware) unload(name string) {
	h.loading.Lock()
	defer h.loading.Unlock()
	b, err := syscall.BytePtrFromString(name)
	if err != nil {
		return
	}
	for range 20 { // whoever still looks at the drive needs a moment
		_, _, e := syscall.Syscall(syscall.SYS_DELETE_MODULE, uintptr(unsafe.Pointer(b)), syscall.O_NONBLOCK, 0)
		if e == 0 || e == syscall.ENOENT {
			h.mu.Lock()
			delete(h.tried, "module "+h.x.File[name])
			h.mu.Unlock()
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	note("the driver %s stays", name)
}

// readDrive gives the image on a drive
func readDrive(f *os.File) ([]byte, error) {
	first := make([]byte, sector)
	if _, err := io.ReadFull(f, first); err != nil {
		return nil, errNotOurs
	}
	parts, err := partitions(first)
	if err != nil || len(parts) != 1 || parts[0].from != firstPart || parts[0].sectors < 1 {
		return nil, errNotOurs
	}
	length := (parts[0].from + parts[0].sectors) * sector
	if length > mostSystem {
		return nil, errNotOurs
	}
	if n := memory(text("/proc/meminfo")); int64(n)<<20/2 < length {
		return nil, fmt.Errorf("that needs more memory than the %d MB of this computer", n)
	}
	b := make([]byte, length)
	copy(b, first)
	if _, err := io.ReadFull(f, b[sector:]); err != nil {
		return nil, fmt.Errorf("the stick cannot be read: %w", err)
	}
	// The start menu says which one it was. A second stick may have another BytesOS
	for _, w := range strings.Fields(text("/proc/cmdline")) {
		if strings.HasPrefix(w, buildMark) && !bytes.Contains(b, []byte(" "+w+" ")) {
			return nil, errNotOurs
		}
	}
	return b, nil
}
