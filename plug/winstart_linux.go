package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
)

// lost is a Windows with all it needs to start, that this computer does not have in its list
type lost struct {
	name string // for people
	part startPart
}

// unlisted looks for them, and is back as soon as ctx ends, also when a disk hangs
func (h *hardware) unlisted(ctx context.Context) []lost {
	if text("/sys/firmware/efi/fw_platform_size") != "64" || !h.alone() {
		return nil
	}
	done := make(chan []lost, 1)
	go func() {
		defer h.looks.Add(-1)
		defer func() { // nothing on a disk may end the first program
			if x := recover(); x != nil {
				note("the start list: %v", x)
				done <- nil
			}
		}()
		all, err := h.forgotten(ctx)
		if err != nil {
			note("the start list stays as it is: %v", err)
		}
		done <- all
	}()
	select {
	case all := <-done:
		return all
	case <-ctx.Done():
		return nil
	}
}

// forgotten: the helper reads the part of a disk with the start files, and the first program
// only the table of the disk. When this computer may still start anything from a disk inside,
// there is nothing to repair: an old disk may have a Windows that nobody wants back.
func (h *hardware) forgotten(ctx context.Context) (all []lost, err error) {
	ways, err := canStart(efiVars)
	if err != nil || ways&toDisk != 0 {
		return nil, err
	}
	if hidden("/sys") != "" {
		return nil, errors.New("this computer may have a disk that I cannot see")
	}
	inside, _ := disks("/")
	var parts []lost
	var where []string
	for _, d := range inside {
		if !built("/sys", d.Name) {
			continue
		}
		if isOwn("/dev/" + d.Name) {
			return nil, errors.New("BytesOS is on " + d.Name)
		}
		if d.Raid {
			return nil, errors.New(d.Name + " is a part of a RAID")
		}
		table := make([]byte, tableSize)
		f, err := h.open(ctx, d.Name)
		if err != nil {
			return nil, err
		}
		_, err = f.ReadAt(table, 0)
		f.Close()
		if err != nil {
			return nil, err
		}
		block := number("/sys/block", d.Name, "queue/logical_block_size")
		if startsOld(table, block) || ways&(perhaps|oldWay) != 0 && !known(table, block) {
			return nil, errors.New("a line may lead to " + d.Name)
		}
		for _, p := range startParts(table, block) {
			part := partAtSector(d.Name, p.from*int64(block/512))
			if part == "" {
				return nil, errors.New("the table of " + d.Name + " does not fit")
			}
			parts, where = append(parts, lost{fmt.Sprintf("%s (%d GB %s, %s)", part, d.GB, d.Kind, d.Model), p}), append(where, part)
		}
	}
	for i, p := range parts {
		a, err := h.askInside(ctx, where[i], "starts")
		if err != nil {
			return nil, err
		}
		if a.Fixed && (ways&perhaps != 0 || !a.Starts) { // then a line for the whole disk is enough, and many need none
			return nil, errors.New("the computer finds something to start on " + where[i])
		}
		if a.Starts {
			all = append(all, p)
		}
	}
	return all, nil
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
			if ways, err := canStart(efiVars); err != nil || ways&toDisk != 0 { // the question may have stood there for long
				return errors.Join(errors.New("the start list has changed meanwhile. Please check again"), err)
			}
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
