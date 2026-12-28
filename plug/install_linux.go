package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

const (
	blkflsbuf  = 0x1261
	blkrrpart  = 0x125f
	blkgetsize = 0x80081272 // in bytes
)

type realDisk struct{ *os.File }

func (d realDisk) Forget() error { return control(d.File, blkflsbuf, 0) }

func control(f *os.File, what, value uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), what, value); e != 0 {
		return e
	}
	return nil
}

// onDisk opens this one disk for writing, for this one job. It locks itself
// again when the job is done, also when it failed.
func (h *hardware) onDisk(name, model string, gb int, do func(d disk, size int64) error) error {
	list, _ := disks("/")
	found := false
	for _, d := range list {
		found = found || d.Name == name && d.Model == model && d.GB == gb
	}
	if !found {
		return fmt.Errorf("there is no disk %q any more that is a %s with %d GB", name, model, gb)
	}
	if s := number("/sys/block", name, "queue/logical_block_size"); s != sector {
		return fmt.Errorf("its sectors have %d bytes, I can only do %d", s, sector)
	}
	if !h.opened.CompareAndSwap(nil, &name) {
		return errors.New("another disk is being written")
	}
	f, err := os.OpenFile("/dev/"+name, os.O_RDONLY, 0)
	if err != nil {
		h.opened.Store(nil)
		return err
	}
	h.redraw()
	defer func() {
		h.did.Store(&name)
		h.opened.Store(nil)
		h.lock()
		control(f, blkrrpart, 0) // the kernel reads the new table
		h.lock()
		f.Close()
		select { // look at everything again
		case h.changed <- true:
		default:
		}
	}()
	var size int64
	if err := control(f, blkgetsize, uintptr(unsafe.Pointer(&size))); err != nil {
		return err
	}
	off := int32(0)
	if err := control(f, blkroset, uintptr(unsafe.Pointer(&off))); err != nil {
		return fmt.Errorf("the disk cannot be unlocked: %w", err)
	}
	w, err := os.OpenFile("/dev/"+name, os.O_RDWR|syscall.O_EXCL, 0) // nobody else uses it
	if err != nil {
		return err
	}
	defer w.Close()
	return do(realDisk{w}, size)
}

// installed finds the disk that BytesOS is installed on.
func installed() (name string, own Own) {
	list, _ := os.ReadDir("/sys/block")
	for _, e := range list {
		if !isDisk("/sys", e.Name()) {
			continue
		}
		f, err := os.Open(filepath.Join("/dev", e.Name()))
		if err != nil {
			continue
		}
		o, err := ownOf(f)
		f.Close()
		if err == nil {
			return e.Name(), o
		}
	}
	return "", Own{}
}
