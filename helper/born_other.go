//go:build !windows

package main

import (
	"io/fs"
	"time"
)

func born(fs.FileInfo) time.Time { return time.Time{} }
