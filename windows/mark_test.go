package windows

import (
	"bytes"
	"io"
	"os"
	"testing"
)

func TestMark(t *testing.T) {
	disk := emptyDisk(4096)
	open := func(b []byte) *Disk {
		t.Helper()
		d, err := Open(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	m, err := open(disk).Mark()
	if err != nil || len(m.At) != 2 || m.Size != 1024 {
		t.Fatal(m, err)
	}
	for i, at := range m.At {
		if b := raw(disk[at:]); string(b[:4]) != "FILE" || b.u32(0x2c) != 3 || at%4096 != 3072 {
			t.Error("not the description of the disk:", i, at)
		}
	}
	one := bytes.Clone(disk)
	one[m.At[0]+int64(m.Bit)] |= 1
	if is, err := open(one).Check(); err != nil || !is {
		t.Error("the bit is not the one that Check reads:", is, err)
	}
	if again, err := open(one).Mark(); err != nil || len(again.At) != 1 || again.At[0] != m.At[0] {
		t.Error("a copy that differs does not count:", again, err)
	}
	if file := os.Getenv("MARK"); file != "" { // for tools/windows-test.sh
		f, err := os.OpenFile(file, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		size, _ := f.Seek(0, io.SeekEnd)
		d, err := Open(f, size)
		if err != nil {
			t.Fatal(err)
		}
		if m, err = d.Mark(); err != nil || len(m.At) != 2 {
			t.Fatal(m, err)
		}
		for _, at := range m.At {
			f.WriteAt([]byte{1}, at+int64(m.Bit))
		}
	}
}

func TestNeedsCheck(t *testing.T) {
	dead := Trouble{Rank: dying}
	for _, c := range []struct {
		r    Report
		want bool
	}{
		{Report{}, false}, {Report{Torn: true}, true}, {Report{Errors: true}, true}, {Report{Errors: true, Troubles: []Trouble{{Rank: 5}, {Rank: ofFiles}}}, true},
		{Report{Troubles: []Trouble{{Rank: ofFiles}}}, false}, {Report{Torn: true, Unsure: true}, false}, {Report{Errors: true, Unsure: true}, false},
		{Report{Troubles: []Trouble{{Rank: 5}, {Rank: 8}}}, false}, {Report{Torn: true, Asleep: true}, false}, {Report{Torn: true, Check: true}, false},
		{Report{Torn: true, Headless: true}, false}, {Report{Errors: true, Troubles: []Trouble{dead, {Rank: ofFiles}}}, false},
	} {
		if got := c.r.NeedsCheck(); got != c.want {
			t.Errorf("%+v: %v", c.r, got)
		}
	}
}
