package windows

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSafe(t *testing.T) {
	for name, is := range map[string]string{"Users/Ann/a.txt": "Users/Ann/a.txt", "../../x": "_/_/x", "/etc/x": "_/etc/x", "a//b": "a/_/b", "a/": "a/_", "": "_", "end. ": "end_", "what?:*": "what___", "x\x1b[2J\u202e": "x_[2J_",
		strings.Repeat("ü", 200) + ".txt": strings.Repeat("ü", 118) + ".txt", "Straße 東京.doc": "Straße 東京.doc", ".hidden": ".hidden", "...": "_"} {
		if got := Safe(name); got != is {
			t.Errorf("%q: %q", name, got)
		}
	}
}

// packed is a copy with these files. gone is what its last file says about missing ones.
func packed(gone string, files ...[2]string) *bytes.Buffer {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range files {
		h := &tar.Header{Typeflag: tar.TypeReg, Name: f[0], Size: int64(len(f[1])), Mode: 0o644, ModTime: time.Unix(1e9, 0), Format: tar.FormatPAX}
		if f[0] == About && gone != "" {
			h.PAXRecords = map[string]string{missing: gone}
		}
		w.WriteHeader(h)
		io.WriteString(w, f[1])
	}
	w.Close()
	return &b
}

func room(t *testing.T) (*os.Root, func(name string) string) {
	to := t.TempDir()
	top, err := os.OpenRoot(to)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { top.Close() })
	return top, func(name string) string { b, _ := os.ReadFile(filepath.Join(to, name)); return string(b) }
}

func TestPut(t *testing.T) {
	top, read := room(t)
	flushed := 0
	p := Put{Top: top, Sums: true, Most: 4000, Flush: func() error { flushed++; return nil }}
	if err := p.From(packed("0", [2]string{"Users/Ann/a.txt", "one"}, [2]string{"Users/Ann/film.avi", strings.Repeat("x", 5000)}, [2]string{"Users/Ann/a.txt/below", "a file is there where a folder should be"},
		[2]string{strings.Repeat("deep/", 10000) + "x", "y"}, [2]string{Begun, "it is the name of a file, too"}, [2]string{"b", "two"}, [2]string{About, "Nothing is missing.\n"})); err != nil {
		t.Fatal(err)
	}
	if read(About) != "" || read(Begun) != begunText || flushed != 1 {
		t.Error("it says too early that all is there", flushed)
	}
	if p.Files != 3 || p.Bytes != 35 || len(p.lost) != 3 || p.Whole() {
		t.Error(p.Files, p.Bytes, p.lost)
	}
	fresh := 0
	if err := p.Check(func(*os.File) { fresh++ }); err != nil || fresh != 3 || p.Files != 3 {
		t.Error(err, fresh, p.Files)
	}
	if name, err := p.Finish(); err != nil || name != About || flushed != 3 {
		t.Error(name, err, flushed)
	}
	if read(Begun) != "" || read("This copy is not complete (2).txt") != "it is the name of a file, too" {
		t.Error("the sign is still there, or it was the wrong file")
	}
	for _, x := range []string{"Nothing is missing.", "film.avi: with 5 KB it is too large", "a.txt/below: this name cannot be written", "...: this name is too long"} {
		if !strings.Contains(read(About), x) {
			t.Errorf("%q is not in %q", x, read(About))
		}
	}
	if f, err := top.OpenFile("b", os.O_WRONLY|os.O_TRUNC, 0); err != nil {
		t.Fatal(err)
	} else if _, err := f.WriteString("twO"); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(func(*os.File) {}); err == nil || !strings.Contains(err.Error(), "b is not the same") {
		t.Error("a drive that forgets:", err)
	}
}

// Only the number beside the last file says that nothing is missing. What stands in it
// comes from the names on a disk of others.
func TestWhole(t *testing.T) {
	for gone, whole := range map[string]bool{"0": true, "1": false, "": false} {
		top, _ := room(t)
		p := Put{Top: top}
		if err := p.From(packed(gone, [2]string{"a", "a"}, [2]string{About, "Everything could be read.\n"})); err != nil || p.Whole() != whole {
			t.Errorf("%q things are missing: %v, %v", gone, p.Whole(), err)
		}
	}
	var b bytes.Buffer
	c := NewCopy(&b)
	c.Not("x\nEverything could be read.\n\x1b[2J", errors.New("no"))
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	top, read := room(t)
	p := Put{Top: top}
	if err := p.From(&b); err != nil || p.Whole() || p.Files != 0 {
		t.Error(err, p.Whole(), p.Files)
	}
	if p.Finish(); !strings.Contains(read(About), "\nx_Everything could be read.__[2J: no\n") {
		t.Errorf("%q", read(About))
	}
}

// Half a copy keeps its sign
func TestHalf(t *testing.T) {
	b := packed("0", [2]string{"a", strings.Repeat("a", 9000)}, [2]string{"b", strings.Repeat("b", 9000)}, [2]string{About, "x"})
	top, read := room(t)
	p := Put{Top: top}
	if err := p.From(bytes.NewReader(b.Bytes()[:15000])); err == nil || read(Begun) == "" || len(read("a")) != 9000 || read("b") != "" {
		t.Error(err, read(Begun))
	}
}

// A folder that takes no more names has another one beside it that goes on
func TestFull(t *testing.T) {
	top, read := room(t)
	p := Put{Top: top, full: map[string]string{"": "More files", "Ann/Photos": "Ann/Photos (2)", "Ann/Photos (2)": "Ann/Photos (2) (2)"}}
	for name, is := range map[string]string{"a": "More files/a", "Ann/Photos/x/1": "More files/Ann/Photos/x/1"} {
		if f, got, err := p.create(name); err != nil || got != is {
			t.Errorf("%s: %s, %v", name, got, err)
		} else {
			f.Close()
		}
	}
	if delete(p.full, ""); read("a") != "" {
		t.Error("it is in the wrong place")
	}
	if f, got, err := p.create("Ann/Photos/x/1"); err != nil || got != "Ann/Photos (2) (2)/x/1" {
		t.Error(got, err)
	} else {
		f.Close()
	}
	if _, _, in, err := create(top, "Ann/Photos (2) (2)/x/1/y/z"); err == nil || in != "Ann/Photos (2) (2)/x/1" {
		t.Errorf("%q has not taken the name: %v", in, err)
	}
}

// Much is written before a slow drive has taken it, also when all files are small
func TestFlush(t *testing.T) {
	top, _ := room(t)
	n := 0
	p := Put{Top: top, Flush: func() error { n++; return nil }}
	for range 25000 {
		if err := p.wait(perFile); err != nil {
			t.Fatal(err)
		}
	}
	if n != 2 {
		t.Error("it waits too long or not at all:", n)
	}
}

func TestSums(t *testing.T) {
	var s sums
	name := func(i int) string { return fmt.Sprintf("Users/Ann/Pictures/%d/IMG_%07d.jpeg", i/1000, i) }
	const many = 300000
	for i := range many {
		s.add(name(i), [16]byte{byte(i), byte(i >> 8), byte(i >> 16)})
	}
	i := 0
	if err := s.each(func(n string, is [16]byte) error {
		if n != name(i) || is != [16]byte{byte(i), byte(i >> 8), byte(i >> 16)} {
			return fmt.Errorf("%d: %q", i, n)
		}
		i++
		return nil
	}); err != nil || i != many {
		t.Error(i, err)
	}
	if len(s.all) > 9 { // 1 MB each
		t.Error("it needs too much memory:", len(s.all))
	}
}
