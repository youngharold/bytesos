package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"

	"bytesos/windows"
)

// The third repair: Windows can mend its own file system, and does that before it starts
// when one bit says so. BytesOS sets this bit, and Windows does the work. Nobody knows its
// file system better.
//
// The helper has said where the bit is, and it reads disks that somebody may have prepared.
// So nothing is written unless everything around that place is what belongs there.

var errMarked = errors.New("Windows knows already that it has to check this disk")

// marks says whether this is the description of the disk itself, with the bit in this byte
func marks(b []byte, bit int) bool {
	le, from := binary.LittleEndian, bit-34 // where the property with that bit begins
	return len(b) >= 1024 && from >= 0x30 && from%8 == 0 && bit+2 <= len(b) && bit%512 < 510 &&
		string(b[:4]) == "FILE" && le.Uint32(b[0x2c:]) == 3 && le.Uint16(b[0x16:])&3 == 1 &&
		le.Uint32(b[from:]) == 0x70 && le.Uint32(b[from+4:]) == 0x28 && b[from+8] == 0 && b[from+9] == 0 &&
		le.Uint32(b[from+16:]) == 12 && le.Uint16(b[from+20:]) == 24 &&
		le.Uint64(b[from+24:]) == 0 && b[from+32] == 3
}

// askCheck sets the bit, in one sector, and then in the one of the copy.
func askCheck(raw oneSector, start, size int64, sector int, m windows.Mark, log func(string)) error {
	if sector != 512 && sector != 4096 || start%int64(sector) != 0 || m.Size != 1024 && m.Size != 4096 || m.Size%sector != 0 || len(m.At) < 1 || len(m.At) > 2 {
		return errNotSure
	}
	was := make([][]byte, len(m.At))
	for i, at := range m.At {
		if at < 8192 || at%int64(sector) != 0 || at > size-int64(m.Size) {
			return errNotSure
		}
		was[i] = make([]byte, m.Size)
		if _, err := raw.ReadAt(was[i], start+at); err != nil {
			return err
		} else if !marks(was[i], m.Bit) || !bytes.Equal(was[i], was[0]) {
			return errNotSure
		}
	}
	if was[0][m.Bit]&1 != 0 {
		return errMarked
	}
	from := m.Bit / sector * sector
	for i, at := range m.At {
		now, b := bytes.Clone(was[i][from:from+sector]), make([]byte, sector)
		now[m.Bit-from] |= 1
		log(fmt.Sprintf("byte %d: %d becomes %d", start+at+int64(m.Bit), was[i][m.Bit], now[m.Bit-from]))
		_, wrong := raw.WriteAt(now, start+at+int64(from))
		_, blind := raw.ReadAt(b, start+at+int64(from))
		if blind == nil && bytes.Equal(b, now) {
			continue
		}
		if _, err := raw.WriteAt(was[i][from:from+sector], start+at+int64(from)); err != nil {
			wrong = errors.Join(wrong, err)
		}
		if i > 0 { // Windows reads the first one, and mends the copy itself
			log(fmt.Sprintf("the copy: %v", errors.Join(wrong, blind)))
			continue
		}
		return errors.Join(errors.New("the disk has not kept what I wrote"), wrong, blind)
	}
	return nil
}

// noCheck says why such a check could be the end of this disk, or nothing
func noCheck(health string, frail bool) string {
	switch {
	case health == "failing":
		return "This disk warns that it will fail soon."
	case frail && health != "good":
		return "Places on a disk could not be read, and this one does not say that it is well."
	}
	return ""
}

// leaveAll says why nobody may change a disk of this computer now, or nothing. A Windows
// that sleeps remembers all of them as they were, and not only its own.
func leaveAll(asleep, unknown bool) string {
	switch {
	case asleep:
		return "A Windows on this computer sleeps, and it remembers all disks as they were."
	case unknown:
		return "I cannot look into all parts of its disks, so I do not know whether a Windows sleeps there. That one would remember all disks as they were."
	}
	return ""
}

func mayCheck(part, why, no string) string {
	if no != "" {
		return sheet("This disk needs more than a check", "It is about "+part+". "+why+"\n\nA check could mend that, but it reads and writes a lot. "+no+" The check could be its end, so I do not offer it.",
			"Save its files now, with F, and think of another disk. Press Enter to go back.")
	}
	return sheet("Windows can check its own disk", why+"\n\nWindows can mend such errors itself, early in its start. "+
		"I would set the mark on "+part+" that tells it to do so at its next start. That is one bit, and the same one in the copy that Windows keeps of it. Nothing else is changed.\n\n"+
		"Such a check can take from minutes to hours, and nobody should switch the computer off then. What it cannot mend it removes. So save the files first, with F.",
		"Type the word repair and press Enter to do it. Esc goes back, and nothing is changed.")
}

func willCheck(part string) string {
	return sheet("Windows will check its disk", "The mark is on "+part+", and I have read it again.\n\n"+
		"Now take the stick or the phone out and start the computer again. Windows checks its disk early in its start. If it offers to skip that, do not press a key. Let it finish, even when it takes hours.\n\n"+
		"If Windows does not get that far, nothing is checked and nothing is worse than before.",
		"Press Enter to go back.")
}

// whyCheck says it in one sentence
func whyCheck(r windows.Report) string {
	if r.Torn {
		return "The list of a folder is damaged there."
	}
	return "Windows has written down that the file system there had errors. If it has checked that disk since then, there is no need for another check."
}
