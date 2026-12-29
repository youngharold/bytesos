package main

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// The second repair: a Windows that is well, and a computer that has forgotten where it is.
// After an empty battery or a new BIOS the start list can be empty. Most computers then look
// only for a file with a fixed name, and many say that there is nothing to start. Here
// Windows gets its line back. Nothing is written on a disk.

const (
	windowsTitle = "Windows Boot Manager"
	windowsFile  = `\EFI\Microsoft\Boot\bootmgfw.efi`
	windowsBook  = `\EFI\Microsoft\Boot\BCD` // what bootmgfw.efi reads first
)

// slashes is such a name as windows.Starts wants it
func slashes(s string) string { return strings.ReplaceAll(strings.Trim(s, `\`), `\`, "/") }

func mayRelist(part string) string {
	return sheet("Windows is not in the start list", "The files with which Windows starts are on "+part+", and I find no line for them in the start list of this computer. After an empty battery or a new BIOS it can be gone, and then the computer says that there is nothing to start. When Windows still starts, all is well, and you need nothing here.\n\n"+
		"I can put Windows at the top of that list. The list is in the computer itself. Nothing is written on a disk, and what stands in the list already stays below it.",
		"Type the word repair and press Enter to do it. Esc goes back, and nothing is changed.")
}

func relisted() string {
	return sheet("Windows is in the start list again", "It stands at the top, and I have read the list again.\n\nNow take the stick or the phone out and start the computer again.", "Press Enter to go back.")
}

// startPart is a part of a disk from which a computer starts the new way
type startPart struct {
	n             int
	from, sectors int64 // in sectors of the disk
	id            [16]byte
}

// startParts finds them in the table of a disk
func startParts(table []byte, block int) (all []startPart) {
	le := binary.LittleEndian
	if len(table) < tableSize || block != 512 && block != 4096 {
		return nil
	}
	h := table[block:]
	at, many, size := le.Uint64(h[72:]), le.Uint32(h[80:]), le.Uint32(h[84:])
	if string(h[:8]) != "EFI PART" || at > 8 || size != 128 {
		return nil
	}
	for i := range int(min(many, 128)) {
		e := table[min(int(at)*block+i*128, len(table)):]
		if len(e) < 128 {
			break
		}
		if from, to := int64(le.Uint64(e[32:])), int64(le.Uint64(e[40:])); hex.EncodeToString(e[:16]) == "28732ac11ff8d211ba4b00a0c93ec93b" && from > 0 && to >= from {
			all = append(all, startPart{i + 1, from, to - from + 1, [16]byte(e[16:32])})
		}
	}
	return
}

func windowsLine(p startPart) []byte {
	le := binary.LittleEndian
	disk := le.AppendUint32([]byte{4, 1, 42, 0}, uint32(p.n))
	disk = le.AppendUint64(disk, uint64(p.from))
	disk = le.AppendUint64(disk, uint64(p.sectors))
	disk = append(disk, p.id[:]...)
	disk = append(disk, 2, 2) // it has the new kind of table, and is known by its number
	name := utf16z(windowsFile)
	file := le.AppendUint16([]byte{4, 4}, uint16(4+len(name)))
	way := slices.Concat(disk, file, name, []byte{0x7f, 0xff, 4, 0})
	b := le.AppendUint32(nil, 1)
	b = le.AppendUint16(b, uint16(len(way)))
	return slices.Concat(b, utf16z(windowsTitle), way)
}

// lines are the lines of the start list with their numbers, those in use or all of them. A BIOS
// that has no order uses all.
func lines(dir string, all bool) (list map[string][]byte, err error) {
	list = map[string][]byte{}
	order, err := os.ReadFile(filepath.Join(dir, "BootOrder"+startVars))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	used := map[string]bool{}
	for i := 4; i+1 < len(order); i += 2 {
		used[fmt.Sprintf("Boot%02X%02X", order[i+1], order[i])] = true
	}
	names, err := filepath.Glob(filepath.Join(dir, "Boot[0-9A-F][0-9A-F][0-9A-F][0-9A-F]"+startVars))
	if err != nil {
		return nil, err
	}
	for _, f := range names {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		n := filepath.Base(f)[:8]
		if len(b) >= 10 && (all || b[4]&1 != 0 && (used[n] || len(used) == 0)) {
			list[n] = b[4:]
		}
	}
	return list, nil
}

// canStart says whether the list has a line in use that leads to one of these parts, whatever
// it starts there, or to BytesOS. Then the computer has not forgotten how to start, and
// somebody may have chosen the order.
func canStart(dir string, parts []startPart) (bool, error) {
	all, err := lines(dir, false)
	for _, l := range all {
		if bytes.HasPrefix(l[6:], utf16z("BytesOS")) || slices.ContainsFunc(parts, func(p startPart) bool { return bytes.Contains(l, p.id[:]) }) {
			return true, nil
		}
	}
	return false, err
}

// lineOf is the line for the Windows of this part: its own one, when there is one that
// somebody has switched off or that no order names, or else a new one
func lineOf(dir string, p startPart) ([]byte, error) {
	all, err := lines(dir, true)
	if err != nil {
		return nil, err
	}
	for _, n := range slices.Sorted(maps.Keys(all)) {
		name, l := utf16z(windowsFile), all[n]
		if !bytes.Contains(l, p.id[:]) {
			continue
		}
		for k := range l { // large and small letters are the same there
			if len(l)-k >= len(name) && bytes.EqualFold(l[k:k+len(name)], name) {
				l = bytes.Clone(l)
				l[0] |= 1
				return l, nil
			}
		}
	}
	return windowsLine(p), nil
}

// isFirst reads the list again after a change
func isFirst(dir string, line []byte) error {
	order, err := os.ReadFile(filepath.Join(dir, "BootOrder"+startVars))
	if err != nil {
		return err
	}
	if len(order) < 6 {
		return errors.New("the computer has not kept the order")
	}
	if b, err := os.ReadFile(filepath.Join(dir, fmt.Sprintf("Boot%02X%02X", order[5], order[4])+startVars)); err != nil || len(b) < 4 || !bytes.Equal(b[4:], line) {
		return errors.Join(errors.New("the computer has not kept the line"), err)
	}
	return nil
}
