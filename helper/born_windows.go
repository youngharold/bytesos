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

// straight says whether each part of the way to dir is a real folder. Whoever owns
// a folder can turn it into a way to somewhere else, even to another computer, so
// this looks at one after the other before anything is opened.
func straight(dir string) bool {
	top := filepath.VolumeName(dir) + `\`
	rest, ok := strings.CutPrefix(filepath.Clean(dir), top)
	if !ok {
		return false
	}
	p := top
	for _, name := range strings.Split(rest, `\`) {
		p = filepath.Join(p, name)
		if i, err := os.Lstat(p); err != nil || !i.IsDir() { // to Go a junction is no folder
			return false
		}
	}
	return true
}

// itself says whether the open folder root lies where dir says, in case somebody
// has changed the way since straight has looked.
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
