package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

const efiVars = "/sys/firmware/efi/efivars"

// startEntry does it in this computer, for the disk where BytesOS is now. The list
// is open for writing only as long as that takes.
func startEntry(disk string) error {
	if w := text("/sys/firmware/efi/fw_platform_size"); w != "64" {
		return nil // it starts the old way, by the first sector
	}
	f, err := os.Open("/dev/" + disk)
	if err != nil {
		return err
	}
	defer f.Close()
	first := make([]byte, sector)
	if _, err := f.ReadAt(first, 0); err != nil {
		return err
	}
	parts, err := partitions(first)
	if err != nil || len(parts) == 0 {
		return errors.Join(errors.New("BytesOS is not on this disk"), err)
	}
	changed := false
	err = changeStartList(func(put func(string, []byte) error) (err error) {
		changed, err = startFirst(efiVars, parts[0], put)
		return err
	})
	if err != nil {
		return err
	}
	if changed {
		note("BytesOS stands first in the computer's start list now")
	}
	return nil
}

// changeStartList opens the list for one change
func changeStartList(do func(put func(name string, b []byte) error) error) error {
	if err := syscall.Mount("", efiVars, "", syscall.MS_REMOUNT, ""); err != nil {
		return err
	}
	defer func() {
		if err := syscall.Mount("", efiVars, "", syscall.MS_REMOUNT|syscall.MS_RDONLY, ""); err != nil {
			note("the start list stays open: %v", err)
		}
	}()
	if err := do(func(name string, b []byte) error {
		f, err := os.OpenFile(filepath.Join(efiVars, name), os.O_WRONLY|os.O_CREATE, 0o600)
		if err != nil {
			return err
		}
		_, err = f.Write(b) // all of it at once, or the BIOS does not take it
		return errors.Join(err, f.Close())
	}); err != nil {
		return fmt.Errorf("the computer's start list: %w", err)
	}
	return nil
}
