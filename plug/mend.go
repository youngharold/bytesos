package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"

	"bytesos/windows"
)

// The first repair: a part of a disk whose first sector is gone. Windows cannot open it
// without that one, and says that the disk has to be formatted. But it keeps a spare one
// at the very end. Exactly this sector is written, and nothing else.

var (
	errWell    = errors.New("its first sector is as it should be")
	errNotSure = errors.New("I am not sure enough what is there now, so I do not touch it")
	errDead    = errors.New("this place of the disk is broken for good. I have written the sector, and the disk still cannot read it. Save the files, and put in another disk")
)

// oneSector reads and writes the disk itself, with nothing of it kept in memory
type oneSector interface {
	io.ReaderAt
	io.WriterAt
}

// The start code that Windows writes behind the first sector begins with the name of what
// it looks for: BOOTMGR, and NTLDR in Windows XP
var startCodes = [][]byte{append([]byte{7, 0}, utf16z("BOOTMGR")[:14]...), append([]byte{5, 0}, utf16z("NTLDR")[:10]...)}

// others leave the start code of an old Windows where it is, and write their own mark behind it
var others = map[int]string{1024: "\x10\x20\xf5\xf2", 4086: "SWAPSPACE2", 4096: "\xfc\x4e\x2b\xa9", 4096 + 24: "\xc6\x85\x73\xf6\x4e\x1a\x45\xca", 0x8000: "JFS1", 0x10034: "ReIsEr"}

// headless finds out whether the first sector of this part is gone, and nothing but that.
// was is what lies there, or nil when nobody can read it, and now is what belongs there.
//
// Parts of a disk get another use, and the spare sector of the old Windows at the end may
// survive that for years. So it is not enough that this one is good. What lies behind the
// first sector has to be from Windows as well: its start code, or nothing at all. Every other
// system has something of its own there, and encrypted disks look like noise.
func headless(raw io.ReaderAt, start, size int64, sector int) (was, now []byte, err error) {
	if sector != 512 && sector != 4096 || start%int64(sector) != 0 || size < 1<<20 {
		return nil, nil, errNotSure
	}
	head, dead := make([]byte, 0x11000), map[int]bool{} // one by one, so that a dead one hides only itself
	for at := 0; at < len(head); at += sector {
		if _, err := raw.ReadAt(head[at:at+sector], start+int64(at)); err != nil {
			clear(head[at : at+sector])
			dead[at] = true
		}
		if at == sector && dead[0] && dead[sector] { // the place beside it is broken as well
			return nil, nil, errNotSure
		}
	}
	if !dead[0] {
		was = head[:sector]
	}
	switch k := filesystem(head); {
	case k == "Windows":
		return was, nil, errWell
	case k != "":
		return was, nil, fmt.Errorf("something else is there now: %s", k)
	}
	code := !dead[sector] && sector == 512 && slices.ContainsFunc(startCodes, func(c []byte) bool { return bytes.HasPrefix(head[sector:], c) })
	for at := sector; at < 8192 && !code; at += sector {
		if dead[at] || len(bytes.Trim(head[at:at+sector], "\x00")) > 0 {
			return was, nil, errNotSure
		}
	}
	for at, mark := range others { // F2FS, swap, RAID, bcache, JFS and ReiserFS
		if bytes.HasPrefix(head[at:], []byte(mark)) {
			return was, nil, errNotSure
		}
	}
	zfs := make([]byte, 4096) // it leaves the beginning empty
	for at := int64(128 << 10); at < 256<<10; at += int64(len(zfs)) {
		if _, err := raw.ReadAt(zfs, start+at); err == nil {
			for i := 0; i < len(zfs); i += 1024 {
				if m := binary.LittleEndian.Uint64(zfs[i:]); m == 0xbab10c || m == 0x0cb1ba00<<32 {
					return was, nil, errNotSure
				}
			}
		}
	}
	now, err = windows.First(section{raw, start, size}, size)
	if err != nil || len(now) != sector {
		return was, nil, errNotSure
	}
	return was, now, nil
}

// section reads one part of a disk in whole pages, as the disk itself wants it
type section struct {
	raw         io.ReaderAt
	start, size int64
}

func (s section) ReadAt(b []byte, at int64) (int, error) {
	if at < 0 || at+int64(len(b)) > s.size {
		return 0, io.ErrUnexpectedEOF
	}
	return s.raw.ReadAt(b, s.start+at)
}

// mendHead brings the first sector of a part back. moved says that the copy is from another
// place on the disk.
func mendHead(raw oneSector, start, size int64, sector int, log func(string)) (moved bool, err error) {
	was, now, err := headless(raw, start, size, sector)
	if err != nil {
		return false, err
	}
	moved = int64(binary.LittleEndian.Uint32(now[0x1c:])) != start/int64(sector)
	if was == nil {
		log("nobody could read it before")
	} else if was = bytes.Clone(was); len(bytes.Trim(was, "\x00")) == 0 {
		log("it was empty before")
	} else { // before anything is written, and in pieces, because the log takes only short lines
		s := base64.StdEncoding.EncodeToString(was)
		for i := 0; i < len(s); i += 600 {
			log(fmt.Sprintf("before, from letter %d: %s", i, s[i:min(i+600, len(s))]))
		}
	}
	b := make([]byte, sector)
	_, wrong := raw.WriteAt(now, start)
	_, blind := raw.ReadAt(b, start)
	switch {
	case blind == nil && bytes.Equal(b, now):
		return moved, nil
	case wrong == nil && was == nil:
		return moved, errDead
	case was == nil:
		return moved, fmt.Errorf("the disk does not take it: %w", wrong)
	case blind != nil || !bytes.Equal(b, was): // it has not worked, so what was there goes back
		if _, back := raw.WriteAt(was, start); back != nil {
			wrong = errors.Join(wrong, back)
		}
	}
	return moved, errors.Join(errors.New("the disk has not kept what I wrote"), wrong, blind)
}

func mayMend(part string, failing bool) string {
	if failing {
		return sheet("I do not repair this disk", "The first sector of "+part+" is gone, and Windows keeps a good copy of it. But the disk itself warns that it will fail soon. Each further hour can cost files.",
			"Save its files now, with F, and put in another disk. Press Enter to go back.")
	}
	return sheet("I can repair this", "The first sector of "+part+" is gone. Without it Windows cannot open this part of the disk and wants to format it.\n\n"+
		"Windows keeps a good copy of it at the very end. I would write this one sector to the beginning, and nothing else. No file is touched.\n\n"+
		"Save the files first, with F. A disk that loses a sector may lose more.",
		"Type the word repair and press Enter to do it. Esc goes back, and nothing is changed.")
}

func mended(part string, moved bool) string {
	more := ""
	if moved {
		more = "The copy may be from a time when this part lay elsewhere on the disk. The files can be read again, but an older computer may still not start Windows from it.\n\n"
	}
	return sheet("The first sector is back", "I have written it to "+part+" and read it again. It is the same as the copy. Nothing else was changed.\n\n"+more+
		"Now take the stick or the phone out and start the computer again. If Windows wants to check its disk, let it finish, even when it takes hours.",
		"Press Enter to go back.")
}
