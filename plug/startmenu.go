package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"unicode/utf16"
)

// Computers that start the new way (UEFI) keep a list of what they can start.
// Most also look for a file with a fixed name on every disk, but some do that only
// on sticks. So an installation gets a line of its own there, before the others.
// The others stay as they are.

const (
	startVars  = "-8be4df61-93ca-11d2-aa0d-00e098032b8c"
	startFile  = `\EFI\BOOT\BOOTX64.EFI`
	startAttrs = 7 // it stays, and the BIOS as well as the system may read it
)

func utf16z(s string) (b []byte) {
	for _, c := range append(utf16.Encode([]rune(s)), 0) {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	return b
}

// startLine is one line of the list: on the disk with our mark, in the partition p,
// the file with the fixed name.
func startLine(p part) []byte {
	le := binary.LittleEndian
	disk := []byte{4, 1, 42, 0, 1, 0, 0, 0} // a partition of a disk, the first one
	disk = le.AppendUint64(disk, uint64(p.from))
	disk = le.AppendUint64(disk, uint64(p.sectors))
	disk = append(disk, mark...)
	disk = append(disk, make([]byte, 12)...)
	disk = append(disk, 1, 1) // it has the old kind of table, and is known by its mark

	name := utf16z(startFile)
	file := le.AppendUint16([]byte{4, 4}, uint16(4+len(name)))
	way := slices.Concat(disk, file, name, []byte{0x7f, 0xff, 4, 0})

	b := le.AppendUint32(nil, 1) // it is in use
	b = le.AppendUint16(b, uint16(len(way)))
	return slices.Concat(b, utf16z("BytesOS"), way)
}

// startFirst puts our line into the list in dir and at its top.
func startFirst(dir string, p part, put func(name string, b []byte) error) (changed bool, err error) {
	return lineFirst(dir, "BytesOS", startLine(p), put)
}

// lineFirst puts a line into the list and at its top. With a title, another line that has it
// may be used again. Without one, only the same line, that somebody may have switched off. It
// writes nothing that is there already: this memory wears out, and it is small.
func lineFirst(dir, title string, line []byte, put func(name string, b []byte) error) (changed bool, err error) {
	read := func(name string) ([]byte, error) {
		b, err := os.ReadFile(filepath.Join(dir, name+startVars))
		if err == nil && len(b) < 4 {
			return nil, fmt.Errorf("%s is broken", name)
		}
		if err != nil {
			return nil, err
		}
		return b[4:], nil // before it stands who may read it
	}
	write := func(name string, b []byte) error {
		if err := put(name+startVars, append([]byte{startAttrs, 0, 0, 0}, b...)); err != nil {
			return err
		}
		if now, err := read(name); err != nil || !bytes.Equal(now, b) {
			return errors.Join(errors.New("the start list does not keep what I wrote"), err)
		}
		return nil
	}
	order, err := read("BootOrder")
	if err != nil && !errors.Is(err, os.ErrNotExist) || len(order)%2 != 0 {
		return false, errors.Join(errors.New("I do not understand the start list"), err)
	}
	ours := -1
	list, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	taken, same := map[int]bool{}, false
	for i := 0; i < len(order); i += 2 {
		taken[int(binary.LittleEndian.Uint16(order[i:]))] = true
	}
	head, others := utf16z(title), []int{}
	for _, f := range list {
		var n int
		if name := f.Name(); len(name) != 8+len(startVars) || name[8:] != startVars {
			continue
		} else if _, err := fmt.Sscanf(name[:8], "Boot%04X", &n); err != nil || fmt.Sprintf("Boot%04X", n) != name[:8] {
			continue
		}
		taken[n] = true
		b, err := read(f.Name()[:8])
		if err != nil || len(b) < 6 {
			continue
		}
		if title != "" && !bytes.HasPrefix(b[6:], head) || title == "" && !bytes.Equal(b[1:], line[1:]) {
			if b[0]&1 != 0 {
				others = append(others, n)
			}
			continue
		}
		if ours < 0 || !same && bytes.Equal(b, line) { // one of an earlier installation can be used again
			ours, same = n, bytes.Equal(b, line)
		}
	}
	if len(order) == 0 { // this BIOS has lines but no order yet. With ours alone the others would be gone
		slices.Sort(others)
		for _, n := range others {
			order = binary.LittleEndian.AppendUint16(order, uint16(n))
		}
	}
	for n := 0; ours < 0 && n < 0x10000; n++ {
		if !taken[n] {
			ours = n
		}
	}
	if ours < 0 {
		return false, errors.New("the start list is full")
	}
	name := fmt.Sprintf("Boot%04X", ours)
	if b, err := read(name); err != nil || !bytes.Equal(b, line) {
		if err := write(name, line); err != nil {
			return true, err
		}
		changed = true
	}
	next := binary.LittleEndian.AppendUint16(nil, uint16(ours))
	for i := 0; i < len(order); i += 2 {
		if !bytes.Equal(order[i:i+2], next[:2]) {
			next = append(next, order[i:i+2]...)
		}
	}
	if now, _ := read("BootOrder"); !bytes.Equal(next, now) {
		if err := write("BootOrder", next); err != nil {
			return true, err
		}
		changed = true
	}
	return changed, nil
}

// startedByLine says whether the BIOS has started this system by our own line
func startedByLine(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, "BootCurrent"+startVars))
	if err != nil || len(b) != 6 {
		return false
	}
	l, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("Boot%04X", binary.LittleEndian.Uint16(b[4:]))+startVars))
	return err == nil && len(l) > 10 && bytes.HasPrefix(l[10:], utf16z("BytesOS"))
}
