package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"strings"
	"testing"

	"bytesos/windows"
)

// aBook is the description of the disk itself, as Windows writes it
func aBook(size int) []byte {
	le, b := binary.LittleEndian, make([]byte, size)
	copy(b, "FILE")
	le.PutUint16(b[0x14:], 0x38)
	le.PutUint16(b[0x16:], 1)
	le.PutUint32(b[0x2c:], 3)
	p := b[0x138:]
	le.PutUint32(p, 0x70)
	le.PutUint32(p[4:], 0x28)
	le.PutUint32(p[16:], 12)
	le.PutUint16(p[20:], 24)
	p[32], p[33] = 3, 1
	return b
}

func TestAskCheck(t *testing.T) {
	const bit = 0x138 + 34
	for _, sector := range []int{512, 4096} {
		size := max(1024, sector)
		fresh := func() (*tray, windows.Mark) {
			d, m := aPart(sector), windows.Mark{At: []int64{1 << 20, 3 << 20}, Size: size, Bit: bit}
			for _, at := range m.At {
				copy(d.b[partAt+at:], aBook(size))
			}
			return d, m
		}
		do := func(d *tray, m windows.Mark) error {
			return askCheck(d, partAt, partLong, sector, m, func(string) {})
		}
		d, m := fresh()
		was := bytes.Clone(d.b)
		if err := do(d, m); err != nil {
			t.Fatal(sector, err)
		}
		for i := range d.b {
			want := was[i]
			if i == partAt+1<<20+bit || i == partAt+3<<20+bit {
				want = 1
			}
			if d.b[i] != want {
				t.Fatal("another byte has changed:", sector, i)
			}
		}
		if len(d.writes) != 4 || d.writes[1] != int64(sector) || d.writes[3] != int64(sector) {
			t.Error("one sector each:", d.writes)
		}
		if n := len(d.writes); !errors.Is(do(d, m), errMarked) || len(d.writes) != n {
			t.Error("a second time nothing is written")
		}
		// What is not exactly that stays as it is
		for name, change := range map[string]func(d *tray, m *windows.Mark){
			"no place":            func(d *tray, m *windows.Mark) { m.At = nil },
			"three places":        func(d *tray, m *windows.Mark) { m.At = append(m.At, 1<<20) },
			"the first sector":    func(d *tray, m *windows.Mark) { m.At[0] = 0 },
			"before the part":     func(d *tray, m *windows.Mark) { m.At[0] = -partAt },
			"behind the part":     func(d *tray, m *windows.Mark) { m.At[1] = partLong - 512 },
			"in between":          func(d *tray, m *windows.Mark) { m.At[0] += 8 },
			"another size":        func(d *tray, m *windows.Mark) { m.Size = 2048 },
			"a huge bit":          func(d *tray, m *windows.Mark) { m.Bit = 1 << 40 },
			"a negative bit":      func(d *tray, m *windows.Mark) { m.Bit = -1 },
			"the byte beside it":  func(d *tray, m *windows.Mark) { m.Bit++ },
			"another file":        func(d *tray, m *windows.Mark) { d.b[partAt+m.At[0]+0x2c] = 4 },
			"no file":             func(d *tray, m *windows.Mark) { d.b[partAt+m.At[0]] = 'B' },
			"a file that is gone": func(d *tray, m *windows.Mark) { d.b[partAt+m.At[0]+0x16] = 0 },
			"an old version":      func(d *tray, m *windows.Mark) { d.b[partAt+m.At[0]+bit-2] = 1 },
			"another property":    func(d *tray, m *windows.Mark) { d.b[partAt+m.At[0]+bit-34] = 0x80 },
			"another copy":        func(d *tray, m *windows.Mark) { d.b[partAt+m.At[1]+0x100] = 9 },
			"a place that is dead": func(d *tray, m *windows.Mark) {
				d.dead, d.gone = partAt+m.At[0], true
			},
		} {
			d, m := fresh()
			change(d, &m)
			was := bytes.Clone(d.b)
			if err := do(d, m); err == nil || len(d.writes) != 0 || !bytes.Equal(d.b, was) {
				t.Errorf("%s (%d): %v %v", name, sector, err, d.writes)
			}
		}
		if d, m := fresh(); true { // the disk takes only a half, then what was there comes back
			copy(d.b[partAt+m.At[0]+0x180:], "something else")
			copy(d.b[partAt+m.At[1]+0x180:], "something else")
			d.half = true
			was := bytes.Clone(d.b)
			if err := do(d, m); err == nil && sector == 512 || err != nil && !bytes.Equal(d.b, was) {
				t.Error("half a sector:", sector, err)
			}
		}
		if d, m := fresh(); true {
			d.no = true
			was := bytes.Clone(d.b)
			if err := do(d, m); err == nil || !bytes.Equal(d.b, was) {
				t.Error("a disk that takes nothing:", err)
			}
		}
	}
}

func TestNoCheck(t *testing.T) {
	for _, c := range []struct {
		health string
		frail  bool
		want   bool
	}{
		{"good", false, true}, {"good", true, true}, {"worn", false, true}, {"worn", true, false},
		{"unknown", false, true}, {"unknown", true, false}, {"failing", false, false}, {"failing", true, false},
	} {
		no := noCheck(c.health, c.frail)
		if (no == "") != c.want {
			t.Errorf("%+v: %s", c, no)
		}
		if page := mayCheck("sda2", "Why.", no); strings.Contains(page, "word repair") != c.want {
			t.Errorf("%+v: %s", c, page)
		}
	}
	if leaveAll(false, false) != "" || leaveAll(true, false) == "" || leaveAll(false, true) == "" || leaveAll(true, true) != leaveAll(true, false) {
		t.Error("a Windows that sleeps or may sleep")
	}
}
