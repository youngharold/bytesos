package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// Somebody has read the whole drive just now. On ext4 the kernel keeps pages together in larger pieces,
// and one of these can lie across the end of what matters: with plug.img and "cmp -n" as in the script
// plug, 17 pages stayed for ever before openDrive went on to the next 2 MB. Other file systems pass anyway
func TestDriveLetsGo(t *testing.T) {
	name, size := filepath.Join(t.TempDir(), "drive.img"), 12032*os.Getpagesize()+70_000
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.Write(make([]byte, size)); err != nil {
		t.Fatal(err)
	}
	f.Truncate(256 << 20)
	f.Sync()
	for range 3 {
		f.Seek(0, 0)
		io.CopyBuffer(struct{ io.Writer }{io.Discard}, struct{ io.Reader }{f}, make([]byte, 64<<10))
		d, err := openDrive(name, 0, size)
		if err != nil {
			t.Fatal(err)
		}
		for range 3 {
			in, err := d.look()
			if err != nil || len(in) != d.n {
				t.Fatal(len(in), err)
			}
			for i, b := range in {
				if b&1 != 0 {
					t.Fatalf("page %d of %d is still there", i, len(in))
				}
			}
		}
		b := make([]byte, 5000)
		f.ReadAt(b, 1<<20)
		if in, _ := d.look(); in[1<<20/d.page]&1 == 0 {
			t.Error("nobody sees what was read")
		}
		d.close()
	}
}
