package windows

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"strings"
	"testing"
)

// hurt is a disk with a place that cannot be read
type hurt struct {
	r        io.ReaderAt
	from, to int64
}

func (h hurt) ReadAt(p []byte, off int64) (int, error) {
	if off < h.to && off+int64(len(p)) > h.from {
		return 0, errors.New("input/output error")
	}
	return h.r.ReadAt(p, off)
}

func TestPour(t *testing.T) {
	all := bytes.Repeat([]byte("0123456789abcdef"), 200000) // a little more than 3 pieces of 1 MB
	for _, c := range []struct{ from, to, bad int64 }{{0, 0, 0}, {1<<20 + 5, 1<<20 + 6, piece}, {piece - 1, piece + 1, 2 * piece}, {3199999, 3200000, 3200000 % piece}, {0, 3200000, 3200000}} {
		var got bytes.Buffer
		bad, err := pour(&got, hurt{bytes.NewReader(all), c.from, c.to}, int64(len(all)))
		if err != nil || bad != c.bad || got.Len() != len(all) {
			t.Errorf("%v: %d bytes are lost, %d there, %v", c, bad, got.Len(), err)
		}
		if n := bytes.Count(got.Bytes(), []byte{0}); int64(n) != c.bad {
			t.Errorf("%v: %d bytes are empty", c, n)
		}
	}
}

func TestSave(t *testing.T) {
	from := os.Getenv("FILLED")
	if from == "" {
		t.Skip("tools/windows-test.sh runs this one")
	}
	f, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	i, _ := f.Stat()
	d, err := Open(f, i.Size())
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	c := NewCopy(&b)
	if err := errors.Join(c.Add(d, "Disk 2/"), c.Close()); err != nil {
		t.Fatal(err)
	}
	r, names, last := tar.NewReader(&b), 0, ""
	for {
		h, err := r.Next()
		if err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		all, err := io.ReadAll(r)
		if err != nil || int64(len(all)) != h.Size {
			t.Fatal(h.Name, err)
		}
		if names++; !strings.HasPrefix(h.Name, "Disk 2/") {
			last = h.Name + "\n" + string(all)
		}
	}
	if t.Log(last); names != 3417 || !strings.HasPrefix(last, About) || !strings.Contains(last, "3416 files") || !strings.Contains(last, "Disk 2/Program Files, ") || !strings.Contains(last, "Everything could be read.") {
		t.Error(names, "files")
	}
}

// A disk can say that a file is as large as it likes
func TestTooLarge(t *testing.T) {
	c := Copy{most: 1 << 40, bytes: 1 << 30}
	if n := int64(1<<63 - 1); !(n > c.most-c.bytes) {
		t.Error("it would never end")
	}
}

func TestEntries(t *testing.T) {
	name := func(s string) raw {
		b := make(raw, (16+66+2*len(s)+7)&^7)
		b[8], b[16+64] = byte(len(b)), byte(len(s))
		for i := range s {
			b[16+66+2*i] = s[i]
		}
		return b
	}
	block := func(change func(second raw)) raw {
		one, two, last := name("one"), name("two"), make(raw, 16)
		last[8], last[12] = 16, 2
		change(two)
		b := append(append(append(make(raw, 16), one...), two...), last...)
		b[0], b[4] = 16, byte(len(b))
		return append(b, make(raw, 200)...)
	}
	for what, c := range map[string]struct {
		change func(raw)
		n      int
		bad    bool
	}{"good": {func(raw) {}, 2, false}, "too long": {func(b raw) { b[9] = 0x7f }, 1, true}, "a length of 0": {func(b raw) { b[8] = 0 }, 1, true}} {
		if all, err := entries(block(c.change), nil); len(all) != c.n || (err != nil) != c.bad || all[0].Name != "one" {
			t.Errorf("%s: %v %v", what, all, err)
		}
	}
}
