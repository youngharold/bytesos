package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// Some computers start only a file with the name that the one of Windows has, whatever their start list
// says. Many of HP from about 2012 on are known for that. Our own start files lie in the usual place and there
// is a line in the list, but on such a computer that is of no use: BytesOS would be on its disk, and it would not
// start without the phone. So on a disk that BytesOS has for itself the same files lie under that name as well.
// Each one looks for the next one in its own folder, and the last one finds its menu where it always is.

// entry is one name in a folder
type entry struct {
	name  string
	e     []byte
	first int
	size  int
}

// list reads a folder
func (v *volume) list(folder int) (all []entry, err error) {
	chain, err := v.chain(folder)
	if err != nil {
		return nil, err
	}
	var long string
	for _, c := range chain {
		for b := v.at(c); len(b) >= 32; b = b[32:] {
			e := b[:32]
			switch {
			case e[0] == 0:
				return all, nil
			case e[0] == 0xe5:
				long = ""
				continue
			case e[11] == 0x0f:
				if len(long) > 255 {
					return nil, errors.New("the file system of the drive is damaged")
				}
				long = lettersOf(e) + long
				continue
			}
			name := strings.TrimRight(string(e[:8]), " ")
			if x := strings.TrimRight(string(e[8:11]), " "); x != "" {
				name += "." + x
			}
			if long != "" {
				name = long
			}
			le := binary.LittleEndian
			all = append(all, entry{name, e, int(le.Uint16(e[20:]))<<16 | int(le.Uint16(e[26:])), int(le.Uint32(e[28:]))})
			long = ""
		}
	}
	return all, nil
}

// lettersOf are those of one piece of a long name
func lettersOf(e []byte) (s string) {
	for _, r := range [][2]int{{1, 11}, {14, 26}, {28, 32}} {
		for i := r[0]; i < r[1]; i += 2 {
			c := binary.LittleEndian.Uint16(e[i:])
			if c == 0 || c == 0xffff {
				return
			}
			s += string(rune(c))
		}
	}
	return
}

func (v *volume) in(folder int, name string) (entry, bool) {
	all, err := v.list(folder)
	if err != nil {
		return entry{}, false
	}
	for _, x := range all {
		if strings.EqualFold(x.name, name) {
			return x, true
		}
	}
	return entry{}, false
}

func (v *volume) put(cluster, next int) {
	for _, f := range v.fats {
		binary.LittleEndian.PutUint32(v.b[f+4*cluster:], uint32(next))
	}
}

const lastCluster = 0x0fffffff

// store writes b into free places and says where it begins
func (v *volume) store(b []byte) (first int, err error) {
	var free []int
	want := max(1, (len(b)+v.cluster-1)/v.cluster)
	for c := 2; c < v.entries && len(free) < want; c++ {
		if binary.LittleEndian.Uint32(v.b[v.fats[0]+4*c:])&lastCluster == 0 {
			free = append(free, c)
		}
	}
	if len(free) < want {
		return 0, errors.New("the drive has no room for a second name")
	}
	for i, c := range free {
		at := v.at(c)
		clear(at[copy(at, b[min(i*v.cluster, len(b)):]):])
		if next := lastCluster; i+1 < want {
			v.put(c, free[i+1])
		} else {
			v.put(c, next)
		}
	}
	return free[0], nil
}

// nameLine is a name of the old kind in a folder: eight letters and three
func nameLine(name string, kind byte, first, size int, when []byte) []byte {
	e := make([]byte, 32)
	copy(e, name)
	e[11] = kind
	if len(when) == 32 {
		copy(e[13:20], when[13:20])
		copy(e[22:26], when[22:26])
	}
	le := binary.LittleEndian
	le.PutUint16(e[20:], uint16(first>>16))
	le.PutUint16(e[26:], uint16(first))
	le.PutUint32(e[28:], uint32(size))
	return e
}

func (v *volume) folder(parent int, when []byte, lines ...[]byte) (first int, err error) {
	b := append(nameLine(".          ", 0x10, 0, 0, when), nameLine("..         ", 0x10, parent, 0, when)...)
	for _, l := range lines {
		b = append(b, l...)
	}
	if first, err = v.store(b); err != nil {
		return
	}
	at := v.at(first)
	binary.LittleEndian.PutUint16(at[20:], uint16(first>>16)) // it names itself first
	binary.LittleEndian.PutUint16(at[26:], uint16(first))
	return
}

// place finds where new lines of a folder go: behind its last name, or, when at is too late for them, into
// a new place behind this one
func (v *volume) place(folder, size int) (cluster, at int, err error) {
	bad := errors.New("the file system of the drive is damaged")
	chain, err := v.chain(folder)
	if err != nil || len(chain) == 0 {
		return 0, 0, bad
	}
	for i, c := range chain {
		b := v.at(c)
		for at := 0; at+32 <= len(b); at += 32 {
			if b[at] != 0 { // behind the last name there is nothing more
				continue
			}
			if at+size > len(b) && i < len(chain)-1 { // and nobody knows what lies there
				return 0, 0, bad
			}
			return c, at, nil
		}
	}
	return chain[len(chain)-1], v.cluster, nil
}

// add puts lines that belong together into a folder
func (v *volume) add(folder int, lines []byte) error {
	c, at, err := v.place(folder, len(lines))
	if err != nil {
		return err
	}
	b := v.at(c)
	if end := at + len(lines); end <= len(b) {
		if copy(b[at:], lines); end < len(b) {
			b[end] = 0 // now the end is here
		}
		return nil
	}
	next, err := v.store(lines)
	if err != nil {
		return err
	}
	for ; at < len(b); at += 32 { // up to the new place these count as erased
		b[at] = 0xe5
	}
	v.put(c, next)
	return nil
}

func longName(name, short string) []byte {
	var sum byte
	for _, c := range []byte(short) {
		sum = sum>>1 | sum<<7
		sum += c
	}
	e := make([]byte, 32)
	e[0], e[11], e[13] = 0x41, 0x0f, sum
	i := 0
	for _, r := range [][2]int{{1, 11}, {14, 26}, {28, 32}} {
		for at := r[0]; at < r[1]; at += 2 {
			c := uint16(0xffff)
			if i < len(name) {
				c = uint16(name[i])
			} else if i == len(name) {
				c = 0
			}
			binary.LittleEndian.PutUint16(e[at:], c)
			i++
		}
	}
	return e
}

// startFiles are those that belong together. The first one starts the second one. When somebody has asked it
// to trust another key, and never finished that, it wants the third one first. Without it the computer goes off
var startFiles = []struct{ name, second string }{
	{"BOOTX64.EFI", "BOOTMGFWEFI"},
	{"grubx64.efi", "GRUBX64 EFI"},
	{"mmx64.efi", "MMX64   EFI"},
}

// secondName gives the start files the name of Windows as well. Nothing is changed when it fails
func (v *volume) secondName() error {
	efi, ok := v.in(v.root, "EFI")
	boot, ok2 := v.in(efi.first, "BOOT")
	if !ok || !ok2 {
		return errors.New("the drive has no start files")
	}
	if _, is := v.in(efi.first, "Microsoft"); is {
		return nil
	}
	const short = "MICROS~1   "
	name := longName("Microsoft", short)
	if _, _, err := v.place(efi.first, len(name)+32); err != nil {
		return err
	}
	type file struct {
		entry
		b []byte
	}
	var files []file
	need := 6 // two folders, and what is left over at the ends
	for i, n := range startFiles {
		f, ok := v.in(boot.first, n.name)
		if !ok && i < 2 {
			return fmt.Errorf("the drive has no %s", n.name)
		}
		var b []byte
		chain, err := v.chain(f.first)
		if ok && err != nil {
			return err
		}
		for _, c := range chain {
			b = append(b, v.at(c)...)
		}
		if len(b) < f.size {
			return errors.New("the file system of the drive is damaged")
		}
		need += len(chain)
		files = append(files, file{f, b[:f.size]})
	}
	if v.free() < need {
		return errors.New("the drive has no room for a second name")
	}
	var lines [][]byte
	for i, f := range files {
		if f.e == nil {
			continue
		}
		at, err := v.store(f.b)
		if err != nil {
			return err
		}
		lines = append(lines, nameLine(startFiles[i].second, 0x20, at, f.size, f.e))
	}
	own, err := v.folder(efi.first, efi.e, nameLine("BOOT       ", 0x10, 0, 0, efi.e))
	if err != nil {
		return err
	}
	in, err := v.folder(own, efi.e, lines...)
	if err != nil {
		return err
	}
	copy(v.at(own)[64:], nameLine("BOOT       ", 0x10, in, 0, efi.e))
	return v.add(efi.first, append(name, nameLine(short, 0x10, own, 0, efi.e)...))
}

func (v *volume) free() (n int) {
	for c := 2; c < v.entries; c++ {
		if binary.LittleEndian.Uint32(v.b[v.fats[0]+4*c:])&lastCluster == 0 {
			n++
		}
	}
	return
}

// count: the volume also says how much is free, in two places. That is only a hint, and nobody knows it now
func (v *volume) count() {
	for _, s := range []int{1, 7} {
		if (s+1)*sector > len(v.b) {
			return
		}
		if b := v.b[s*sector : (s+1)*sector]; string(b[:4]) == "RRaA" && string(b[484:488]) == "rrAa" {
			binary.LittleEndian.PutUint32(b[488:], 0xffffffff)
			binary.LittleEndian.PutUint32(b[492:], 0xffffffff)
		}
	}
}
