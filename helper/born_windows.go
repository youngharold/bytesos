package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func born(i fs.FileInfo) time.Time {
	if d, ok := i.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.CreationTime.Nanoseconds())
	}
	return time.Time{}
}

// itself says whether the open folder root lies where dir says. Whoever owns a
// folder can turn it, or one above it, into a way to somewhere else.
func itself(root *os.Root, dir string) bool {
	f, err := root.Open(".")
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]uint16, 32<<10)
	n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &b[0], uint32(len(b)), 0)
	if err != nil || int(n) >= len(b) {
		return false
	}
	return strings.EqualFold(strings.TrimPrefix(windows.UTF16ToString(b[:n]), `\\?\`), filepath.Clean(dir))
}
