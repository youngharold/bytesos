//go:build !windows

package main

import (
	"io/fs"
	"os"
	"time"
)

func born(fs.FileInfo) time.Time { return time.Time{} }

func straight(dir string) bool {
	i, err := os.Lstat(dir)
	return err == nil && i.IsDir()
}

func itself(*os.Root, string) bool { return true }
