package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
)

// straight goes to the disk itself. Through the memory of the kernel, 4096 bytes would be
// read and written for one sector, and beside a dead one that fails.
type straight struct{ f *os.File }

func (s straight) page(do func(page []byte) error) error {
	p, err := syscall.Mmap(-1, 0, 4096, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_ANON|syscall.MAP_PRIVATE)
	if err != nil {
		return err
	}
	defer syscall.Munmap(p)
	return do(p)
}

func (s straight) ReadAt(b []byte, at int64) (n int, err error) {
	err = s.page(func(p []byte) error {
		n, err = s.f.ReadAt(p[:len(b)], at)
		copy(b, p[:n])
		return err
	})
	return
}

func (s straight) WriteAt(b []byte, at int64) (n int, err error) {
	err = s.page(func(p []byte) error {
		n, err = s.f.WriteAt(p[:copy(p, b)], at)
		return err
	})
	return
}

// wholeOf is the disk that this part belongs to
func wholeOf(sys, part string) string {
	p, err := filepath.EvalSymlinks(filepath.Join(sys, "class/block", part))
	if err != nil {
		return ""
	}
	if text(p, "partition") == "" {
		return part
	}
	return filepath.Base(filepath.Dir(p))
}

// watched says when something is written, so that nobody says afterwards that nothing was
type watched struct {
	straight
	wrote func()
}

func (w watched) WriteAt(b []byte, at int64) (int, error) {
	w.wrote()
	return w.straight.WriteAt(b, at)
}

// placeOf is where a part lies on its disk. A whole disk without a table is not for us: the
// table may be what is gone.
func placeOf(part, disk string) (start, size int64, sector int, err error) {
	start, size = int64(number("/sys/class/block", part, "start"))*512, int64(number("/sys/class/block", part, "size"))*512
	sector = number("/sys/block", disk, "queue/logical_block_size")
	if part == disk || wholeOf("/sys", part) != disk || size <= 0 || start <= 0 {
		err = errNotSure
	}
	return
}

// mendable says whether the first sector of this part is gone and can come back. It reads the
// disk itself, and a dying one can take its time.
func (h *hardware) mendable(ctx context.Context, part string) bool {
	done := make(chan error, 1)
	h.looks.Add(1)
	go func() {
		defer h.looks.Add(-1)
		disk := wholeOf("/sys", part)
		start, size, sector, err := placeOf(part, disk)
		if err == nil {
			var f *os.File
			if f, err = os.OpenFile("/dev/"+disk, os.O_RDONLY|syscall.O_DIRECT, 0); err == nil {
				_, _, err = headless(straight{f}, start, size, sector)
				f.Close()
			}
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			note("the first sector of %s: %v", part, err)
		}
		return err == nil
	case <-ctx.Done():
		return false
	}
}

func (h *hardware) mend(part string, d Disk) (moved bool, err error) {
	if !h.job.TryLock() {
		return false, errBusy
	}
	defer h.job.Unlock()
	h.mending.Store(true) // so that nobody restarts this computer now
	defer h.again()
	defer h.mending.Store(false)
	_, err = h.write(d.Name, d.ID, func(w disk, all int64) error {
		start, size, sector, err := placeOf(part, d.Name)
		if err != nil || start+size > all {
			return fmt.Errorf("%s is not there any more", part)
		}
		f, err := os.OpenFile("/dev/"+d.Name, os.O_RDWR|syscall.O_DIRECT|syscall.O_SYNC, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		moved, err = mendHead(watched{straight{f}, func() { h.did.Store(&d.Name) }}, start, size, sector, func(s string) { note("the first sector of %s: %s", part, s) })
		note("the first sector of %s is written: %v", part, err)
		return errors.Join(err, w.Forget())
	})
	return
}

// mendHere asks the person at the screen, for each part that has lost its first sector
func (h *hardware) mendHere(f *face, parts []string) {
	all, _ := disks("/")
	for _, part := range parts {
		i := slices.IndexFunc(all, func(d Disk) bool { return d.Name == wholeOf("/sys", part) })
		if i < 0 || all[i].ID == "" {
			continue
		}
		d := all[i]
		name := fmt.Sprintf("%s (%d GB %s, %s)", part, d.GB, d.Kind, d.Model)
		failing := d.Health == "failing"
		if said := f.ask(mayMend(name, failing), patience, nil); failing || !isYes(said, "repair") {
			continue
		}
		end := f.hold(sheet("One moment", "I write one sector and read it again."))
		moved, err := h.mend(part, d)
		if end(); err != nil {
			f.ask(sheet("That did not work", "On "+part+": "+plainText(err.Error())+".", "Press Enter to go on."), patience, nil)
			continue
		}
		f.ask(mended(name, moved), patience, nil)
	}
}
