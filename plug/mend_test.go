package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"testing"
)

// tray is a disk in memory. dead cannot be read until somebody writes there, or never
// again when it is gone
type tray struct {
	b      []byte
	dead   int64
	gone   bool
	no     bool // it takes nothing
	half   bool
	writes []int64
}

func (d *tray) ReadAt(b []byte, at int64) (int, error) {
	if d.dead >= 0 && at <= d.dead && at+int64(len(b)) > d.dead {
		return 0, io.ErrUnexpectedEOF
	}
	return bytes.NewReader(d.b).ReadAt(b, at)
}

func (d *tray) WriteAt(b []byte, at int64) (int, error) {
	if d.no {
		return 0, io.ErrClosedPipe
	}
	d.writes = append(d.writes, at, int64(len(b)))
	if d.half { // only this once
		d.half = false
		b = b[:len(b)/2]
	}
	if at == d.dead && !d.gone {
		d.dead = -1
	}
	return copy(d.b[at:], b), nil
}

const partAt, partLong = 1 << 20, 4 << 20

func aPart(sector int) *tray {
	d := &tray{b: bytes.Repeat([]byte("other"), 2<<20), dead: -1}
	p := d.b[partAt:][:partLong]
	clear(p)
	copy(p[3:], "NTFS    ")
	binary.LittleEndian.PutUint16(p[0x0b:], uint16(sector))
	p[0x0d] = byte(4096 / sector)
	binary.LittleEndian.PutUint64(p[0x28:], uint64(partLong/sector-1))
	binary.LittleEndian.PutUint64(p[0x30:], 100)
	binary.LittleEndian.PutUint64(p[0x38:], 2)
	p[510], p[511] = 0x55, 0xaa
	copy(p[len(p)-sector:], p[:512])
	copy(p[100*4096:], "FILE0")
	copy(p[2*4096:], "FILE0")
	return d
}

func TestMendHead(t *testing.T) {
	code := func(d *tray, s string) { copy(d.b[partAt+512:], append([]byte{byte(len(s)), 0}, utf16z(s)...)) }
	for _, sector := range []int{512, 4096} {
		for what, hurt := range map[string]func(d *tray){
			"empty":      func(d *tray) { clear(d.b[partAt:][:sector]) },
			"nonsense":   func(d *tray) { copy(d.b[partAt:], strings.Repeat("?", sector)) },
			"unreadable": func(d *tray) { d.dead = partAt },
		} {
			for _, start := range []string{"", "BOOTMGR", "NTLDR"} {
				if start != "" && sector != 512 {
					continue
				}
				d := aPart(sector)
				if start != "" {
					code(d, start)
				}
				want := bytes.Clone(d.b)
				hurt(d)
				before, log := bytes.Clone(d.b[partAt:][:sector]), ""
				if was, _, err := headless(d, partAt, partLong, sector); err != nil || what == "unreadable" && was != nil || what != "unreadable" && !bytes.Equal(was, before) || len(d.writes) != 0 {
					t.Errorf("%s: it was %.20q, %v", what, was, err)
				}
				moved, err := mendHead(d, partAt, partLong, sector, func(s string) {
					if len(d.writes) != 0 || len(s) > 700 {
						t.Error("too late, or too long for the log")
					}
					log += s[strings.LastIndex(s, " ")+1:]
				})
				if err != nil || !moved || !bytes.Equal(d.b, want) || len(d.writes) != 2 || d.writes[1] != int64(sector) {
					t.Errorf("%s, %d, %q: %v, writes %v, equal %v", what, sector, start, err, d.writes, bytes.Equal(d.b, want))
				}
				if b, err := base64.StdEncoding.DecodeString(log); what == "nonsense" && (err != nil || !bytes.Equal(b, before)) {
					t.Errorf("the log has kept %d bytes, %v", len(b), err)
				}
			}
		}
	}
	gone := func(d *tray) { clear(d.b[partAt:][:512]) }
	at := func(o int, s string) func(d *tray) { return func(d *tray) { gone(d); copy(d.b[partAt+o:], s) } }
	noise := func(d *tray) { gone(d); rand.Read(d.b[partAt+512 : partAt+8192]) }
	for what, c := range map[string]struct {
		hurt func(d *tray)
		err  error
	}{
		"well":                                 {func(d *tray) {}, errWell},
		"no spare":                             {func(d *tray) { gone(d); clear(d.b[partAt+partLong-4096:][:4096]) }, errNotSure},
		"no table":                             {func(d *tray) { gone(d); clear(d.b[partAt+100*4096:][:4096]) }, errNotSure},
		"no copy of it":                        {func(d *tray) { gone(d); clear(d.b[partAt+2*4096:][:4096]) }, errNotSure},
		"table elsewhere":                      {func(d *tray) { gone(d); d.b[partAt+partLong-512+0x37] = 0x80 }, errNotSure},
		"encrypted":                            {func(d *tray) { copy(d.b[partAt+3:], "-FVE-FS-") }, nil},
		"ext4":                                 {at(0x438, "\x53\xef"), nil},
		"exFAT":                                {at(1022, "\x55\xaa"), errNotSure},
		"exFAT, its copy":                      {at(12*512+3, "EXFAT   "), errNotSure},
		"FAT32":                                {at(512, "RRaA"), errNotSure},
		"FAT16":                                {at(512, "\xf8\xff\xff\xff"), errNotSure},
		"XFS":                                  {at(512, "XAGF"), errNotSure},
		"LUKS2":                                {at(4096, `{"keyslots":`), errNotSure},
		"swap":                                 {at(4086, "SWAPSPACE2"), errNotSure},
		"LVM":                                  {at(512, "LABELONE"), errNotSure},
		"RAID":                                 {at(4096, "\xfc\x4e\x2b\xa9"), errNotSure},
		"F2FS":                                 {at(1024, "\x10\x20\xf5\xf2"), errNotSure},
		"ZFS":                                  {at(130<<10, "\x0c\xb1\xba\x00\x00\x00\x00\x00"), errNotSure},
		"ZFS from a Mac":                       {at(130<<10, "\x00\x00\x00\x00\x00\xba\xb1\x0c"), errNotSure},
		"noise":                                {noise, errNotSure},
		"well, but the one beside it is dead":  {func(d *tray) { d.dead = partAt + 512 }, errWell},
		"other, and the one beside it is dead": {func(d *tray) { copy(d.b[partAt+3:], "EXFAT   "); d.dead = partAt + 512 }, nil},
		"gone, and the one beside it is dead":  {func(d *tray) { gone(d); d.dead = partAt + 512 }, errNotSure},
		"ext4 with a dead beginning":           {func(d *tray) { at(0x438, "\x53\xef")(d); d.dead = partAt }, nil},
	} {
		d := aPart(512)
		c.hurt(d)
		before := bytes.Clone(d.b)
		if _, err := mendHead(d, partAt, partLong, 512, func(string) {}); err == nil || c.err != nil && !errors.Is(err, c.err) || len(d.writes) != 0 || !bytes.Equal(d.b, before) {
			t.Errorf("%s: %v, writes %v", what, err, d.writes)
		}
	}
	for o, mark := range others { // with the start code of the old Windows still there
		d := aPart(512)
		code(d, "BOOTMGR")
		at(o, mark)(d)
		if _, err := mendHead(d, partAt, partLong, 512, func(string) {}); !errors.Is(err, errNotSure) || len(d.writes) != 0 {
			t.Errorf("the mark at %d: %v", o, err)
		}
	}
	d := aPart(512)
	d.dead, d.gone = partAt, true
	if _, err := mendHead(d, partAt, partLong, 512, func(string) {}); !errors.Is(err, errDead) {
		t.Error("a place that stays dead:", err)
	}
	d = aPart(512)
	d.dead, d.gone, d.no = partAt, true, true
	if _, err := mendHead(d, partAt, partLong, 512, func(string) {}); err == nil || errors.Is(err, errDead) || strings.Contains(err.Error(), "I have written") {
		t.Error("a disk that takes nothing:", err)
	}
	for _, no := range []bool{true, false} { // it keeps only half of it, or nothing
		d = aPart(512)
		copy(d.b[partAt:], strings.Repeat("?", 512))
		before := bytes.Clone(d.b)
		d.no, d.half = no, !no
		if _, err := mendHead(d, partAt, partLong, 512, func(string) {}); err == nil || !bytes.Equal(d.b, before) {
			t.Error("everything should be as before:", err, bytes.Equal(d.b, before))
		}
	}
}
