// SPDX-License-Identifier: GPL-2.0-only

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
	loopFree      = 0x4c82 // LOOP_CTL_GET_FREE
	loopConfigure = 0x4c0a
	loopReadOnly  = 1
	loopGoesAway  = 4 // when nobody uses it any more
	loopDirect    = 16
	dontNeed      = 4 // POSIX_FADV_DONTNEED
)

// loopConfig is struct loop_config of linux/loop.h
type loopConfig struct {
	fd, block              uint32
	device, inode, rdevice uint64
	offset, sizelimit      uint64
	number, crypt, keySize uint32
	flags                  uint32
	fileName, cryptName    [64]byte
	key                    [32]byte
	init                   [2]uint64
	reserved               [8]uint64
}

// window is a device that shows a piece of this file, and only to read. It goes away
// when the last one who uses it has closed it.
func window(f *os.File, at, size int64, flags uint32) (*os.File, error) {
	c, err := os.OpenFile("/dev/loop-control", os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	n, _, e := syscall.Syscall(syscall.SYS_IOCTL, c.Fd(), loopFree, 0)
	if e != 0 {
		return nil, e
	}
	l, err := os.Open(fmt.Sprintf("/dev/loop%d", n))
	if err != nil {
		return nil, err
	}
	how := loopConfig{fd: uint32(f.Fd()), block: stayBlock, offset: uint64(at), sizelimit: uint64(size), flags: loopReadOnly | loopGoesAway | flags}
	if err := control(l, loopConfigure, uintptr(unsafe.Pointer(&how))); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// lay makes a file system out of one file on the own disk, see stays.go. The disk stays locked.
func (h *hardware) lay(sum string, p lies) (path string, hide func(), err error) {
	h.windows.Lock()
	defer h.windows.Unlock()
	h.load("loop")
	h.load("crc32c_generic") // erofs does not start without it, and its list does not say so
	h.load("erofs")
	name, _, err := h.own()
	if err != nil || name == "" {
		return "", nil, errors.Join(err, errors.New("its disk is not there"))
	}
	d, err := os.Open("/dev/" + name)
	if err != nil {
		return "", nil, err
	}
	defer d.Close()
	dir := filepath.Join("/run/work/stays", sum)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", nil, err
	}
	first, err := os.CreateTemp("/run/work", "stay")
	if err != nil {
		return "", nil, err
	}
	defer first.Close()
	defer os.Remove(first.Name())
	if _, err := first.Write(stayImage(p.Size)); err != nil {
		return "", nil, err
	}
	// Straight from the disk, else its bytes would be in the memory twice
	bytes, err := window(d, p.At, wholeBlocks(p.Size), loopDirect)
	if err != nil {
		return "", nil, fmt.Errorf("the disk has no window: %w", err)
	}
	defer bytes.Close()
	begin, err := window(first, 0, stayBlock, 0)
	if err != nil {
		return "", nil, fmt.Errorf("no window: %w", err)
	}
	defer begin.Close()
	if err := syscall.Mount(begin.Name(), dir, "erofs", syscall.MS_RDONLY|syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, "device="+bytes.Name()); err != nil {
		os.Remove(dir)
		return "", nil, fmt.Errorf("the file on the disk cannot be shown: %w", err)
	}
	return filepath.Join(dir, stayName), func() {
		syscall.Unmount(dir, syscall.MNT_DETACH)
		os.Remove(dir)
	}, nil
}

func forgetPages(path string) {
	if f, err := os.Open(path); err == nil {
		syscall.Syscall6(syscall.SYS_FADVISE64, f.Fd(), 0, 0, dontNeed, 0, 0)
		f.Close()
	}
}
