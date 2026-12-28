package main

import (
	"io/fs"
	"syscall"
	"time"
)

func born(i fs.FileInfo) time.Time {
	if d, ok := i.Sys().(*syscall.Win32FileAttributeData); ok {
		return time.Unix(0, d.CreationTime.Nanoseconds())
	}
	return time.Time{}
}
