//go:build !windows

package main

import (
	"io/fs"
	"os"
	"time"
)

func born(fs.FileInfo) time.Time { return time.Time{} }

func itself(_ *os.Root, dir string) bool {
	i, err := os.Lstat(dir)
	return err == nil && i.IsDir()
}
