package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"syscall"

	"bytesos/windows"
)

// ailing is a Windows that has a reason to check its disk
type ailing struct {
	part, why string
	mark      windows.Mark
	frail     bool
	disk      string // the ID of its disk when this was found out
	at        int    // its place among all that was found
}

func (h *hardware) mark(s ailing, d Disk) error {
	if !h.job.TryLock() {
		return errBusy
	}
	defer h.job.Unlock()
	h.mending.Store(true) // so that nobody restarts this computer now
	defer h.again()
	defer h.mending.Store(false)
	_, err := h.write(d.Name, d.ID, func(w disk, all int64) error {
		start, size, sector, err := placeOf(s.part, d.Name)
		if err != nil || start+size > all {
			return fmt.Errorf("%s is not there any more", s.part)
		}
		f, err := os.OpenFile("/dev/"+d.Name, os.O_RDWR|syscall.O_DIRECT|syscall.O_SYNC, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		err = askCheck(watched{straight{f}, func() { h.did.Store(&d.Name) }}, start, size, sector, s.mark, func(l string) { note("the mark on %s: %s", s.part, l) })
		note("the mark on %s is set: %v", s.part, err)
		return errors.Join(err, w.Forget())
	})
	return err
}

// markHere asks the person at the screen, for each Windows that has such a reason
func (h *hardware) markHere(f *face, ill []ailing) {
	all, _ := disks("/")
	for _, s := range ill {
		i := slices.IndexFunc(all, func(d Disk) bool { return d.Name == wholeOf("/sys", s.part) })
		if i < 0 || all[i].ID == "" || all[i].ID != s.disk { // another disk is there now
			note("the disk of %s has changed, so it gets no mark", s.part)
			continue
		}
		d := all[i]
		name := fmt.Sprintf("%s (%d GB %s, %s)", s.part, d.GB, d.Kind, d.Model)
		no := noCheck(d.Health, s.frail)
		if said := f.ask(mayCheck(name, s.why, no), patience, nil); no != "" || !isYes(said, "repair") {
			continue
		}
		end := f.hold(sheet("One moment", "I set the mark and read it again."))
		err := h.mark(s, d)
		if end(); err != nil {
			f.ask(sheet("That did not work", "On "+s.part+": "+plainText(err.Error())+".", "Press Enter to go on."), patience, nil)
			continue
		}
		f.ask(willCheck(name), patience, nil)
	}
}
