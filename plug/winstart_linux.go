package main

import (
	"context"
	"fmt"
	"path/filepath"
)

// lost is a Windows with all it needs to start, that this computer does not have in its list
type lost struct {
	name string // for people
	part startPart
}

// unlisted looks for them. The helper reads the part of the disk with the start files, and the
// first program only the table of the disk. When the list leads to any of the disks inside,
// there is nothing to repair: an old disk may still have a Windows that nobody wants back.
func (h *hardware) unlisted(ctx context.Context) (all []lost) {
	if text("/sys/firmware/efi/fw_platform_size") != "64" || !h.alone() {
		return nil
	}
	defer h.looks.Add(-1)
	inside, _ := disks("/")
	var parts []startPart
	var where [][2]string // which part of a disk it is, and its name
	for _, d := range inside {
		if !built("/sys", d.Name) {
			continue
		}
		table := make([]byte, tableSize)
		f, err := h.open(ctx, d.Name)
		if err != nil {
			continue
		}
		f.ReadAt(table, 0)
		f.Close()
		block := number("/sys/block", d.Name, "queue/logical_block_size")
		for _, p := range startParts(table, block) {
			part := partAtSector(d.Name, p.from*int64(block/512))
			parts, where = append(parts, p), append(where, [2]string{part, fmt.Sprintf("%s (%d GB %s, %s)", part, d.GB, d.Kind, d.Model)})
		}
	}
	if yes, err := canStart(efiVars, parts); yes || err != nil {
		if err != nil {
			note("the start list: %v", err)
		}
		return nil
	}
	for i, p := range parts {
		if where[i][0] == "" {
			continue
		}
		if a, err := h.askInside(ctx, where[i][0], "starts"); err != nil {
			note("reading %s: %v", where[i][0], err)
		} else if a.Starts {
			all = append(all, lost{where[i][1], p})
		}
	}
	return
}

// partAtSector is the part of this disk that begins there, in sectors of 512 bytes
func partAtSector(disk string, from int64) string {
	all, _ := filepath.Glob(filepath.Join("/sys/block", disk, disk+"*"))
	for _, p := range all {
		if s := text(p, "start"); s != "" && int64(number(p, "start")) == from {
			return filepath.Base(p)
		}
	}
	return ""
}

// relistHere asks the person at the screen whether Windows shall stand in that list again
func (h *hardware) relistHere(f *face, all []lost) error {
	for _, l := range all {
		if !isYes(f.ask(mayRelist(l.name), patience, nil), "repair") {
			continue
		}
		if !h.job.TryLock() { // somebody is just putting BytesOS into the same list
			return errBusy
		}
		err := changeStartList(func(put func(string, []byte) error) error {
			line, err := lineOf(efiVars, l.part)
			if err != nil {
				return err
			}
			changed, err := lineFirst(efiVars, "", line, put)
			note("Windows on %s in the start list: changed %v, %v", l.name, changed, err)
			if err != nil {
				return err
			}
			return isFirst(efiVars, line)
		})
		h.job.Unlock()
		if err != nil {
			return err
		}
		f.ask(relisted(), patience, nil)
		return nil
	}
	return nil
}
