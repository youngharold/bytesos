// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"os"
	"path/filepath"
	"testing"
)

// A folder in the memory is no storage: what it says would be the end of all programs
func TestStored(t *testing.T) {
	if err := stored("/dev/shm/programs"); err == nil {
		t.Error("the memory is no storage")
	}
	dir := filepath.Join(os.Getenv("STORAGE"), "programs")
	if err := stored(dir); err != nil {
		t.Error(dir, err)
	}
	if h, err := newShelf("/dev/shm/programs", noRoom{}); h != nil || err == nil {
		t.Error("programs in the memory")
	}
	if _, err := os.Stat("/dev/shm/programs"); err == nil {
		t.Error("it has made the folder")
	}
}
