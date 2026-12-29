package main

import (
	"archive/tar"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/windows"
)

func archive(t *testing.T, files ...[2]string) []byte {
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for _, f := range files {
		h := &tar.Header{Typeflag: tar.TypeReg, Name: f[0], Size: int64(len(f[1])), Mode: 0o644, ModTime: time.Unix(1e9, 0), Format: tar.FormatPAX}
		if f[1] == "LINK" {
			h = &tar.Header{Typeflag: tar.TypeSymlink, Name: f[0], Linkname: "/etc"}
			f[1] = ""
		}
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, f[1])
	}
	w.Close()
	return b.Bytes()
}

func saved(t *testing.T, from []byte) (string, string, error) {
	to, said := filepath.Join(t.TempDir(), "copy"), &strings.Builder{}
	err := save(func(method, what string, _ io.Reader, _ int64, w io.Writer) error {
		if method != "GET" || what != "/files" {
			t.Error(method, what)
		}
		_, err := io.Copy(w, bytes.NewReader(from))
		return err
	}, to, said)
	return to, said.String(), err
}

func TestSave(t *testing.T) {
	long := strings.Repeat("ü", 200) + ".txt"
	all := archive(t, [2]string{"Users/Ann/Desktop/a.txt", "one"}, [2]string{"../../out.txt", "two"}, [2]string{"/etc/three", "three"}, [2]string{"Users/Ann/Desktop/a.txt", "again"},
		[2]string{"Users/Ann/x\x1b[2J\u202e.txt", "strange"}, [2]string{"Users/Ann/" + long, "long"}, [2]string{windows.About, "all is well"})
	to, said, err := saved(t, all)
	if err != nil {
		t.Fatal(err)
	}
	for name, is := range map[string]string{"Users/Ann/Desktop/a.txt": "one", "_/_/out.txt": "two", "_/etc/three": "three", "Users/Ann/Desktop/a (2).txt": "again", "Users/Ann/x_[2J_.txt": "strange", "Users/Ann/" + strings.Repeat("ü", 118) + ".txt": "long", windows.About: "all is well"} {
		if b, err := os.ReadFile(filepath.Join(to, name)); err != nil || string(b) != is {
			t.Errorf("%s: %q, %v", name, b, err)
		}
	}
	if i, _ := os.Stat(filepath.Join(to, "Users/Ann/Desktop/a.txt")); i == nil || i.ModTime().Unix() != 1e9 {
		t.Error("it has another time")
	}
	if !strings.Contains(said, "6 files") {
		t.Error(said)
	}
	if err := save(nil, to, io.Discard); err == nil {
		t.Error("it writes into a folder with files")
	}
}

func TestSaveBroken(t *testing.T) {
	all := archive(t, [2]string{"a", strings.Repeat("x", 5000)}, [2]string{"b", "b"}, [2]string{windows.About, "x"})
	for _, n := range []int{0, 100, 3000, len(all) / 2, len(all) - 2600} {
		if _, _, err := saved(t, all[:n]); err == nil || !strings.Contains(err.Error(), "not complete") {
			t.Errorf("%d of %d bytes: %v", n, len(all), err)
		}
	}
	if _, _, err := saved(t, archive(t, [2]string{"l", "LINK"}, [2]string{"l/passwd", "x"}, [2]string{windows.About, "x"})); err == nil {
		t.Error("it takes a link")
	}
	to := filepath.Join(t.TempDir(), "copy")
	if err := save(func(string, string, io.Reader, int64, io.Writer) error {
		return errors.New("nobody there has said yes")
	}, to, io.Discard); err == nil || err.Error() != "nobody there has said yes" {
		t.Error(err)
	} else if _, err := os.Stat(to); err == nil {
		t.Error("an empty folder stays")
	}
	err := save(func(_, _ string, _ io.Reader, _ int64, w io.Writer) error {
		w.Write(all[:len(all)/2])
		return io.ErrUnexpectedEOF // the cable came off
	}, to, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "before the first file") {
		t.Error(err)
	}
}
