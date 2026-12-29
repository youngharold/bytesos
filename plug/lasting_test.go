package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bytesos/door"
)

func TestLasting(t *testing.T) {
	home, me, thief := make([]byte, 32), make([]byte, 32), make([]byte, 32)
	home[0], me[0], thief[0] = 1, 2, 3
	key := func(b []byte) ed25519.PublicKey { return door.Public(ed25519.NewKeyFromSeed(b)) }
	own := Own{Key: base64.RawURLEncoding.EncodeToString(me), Home: door.Name(key(home))}
	d, err := own.lasting(&doorway{root: "/"})
	if err != nil {
		t.Fatal(err)
	}
	if d.answer(door.Question(key(home))) != door.Name(key(me)) {
		t.Error("its home does not find it")
	}
	for _, q := range []string{"", "BytesOS?", "BytesOS? ", door.Question(key(thief)), door.Question(key(home)) + "x"} {
		if a := d.answer(q); a != "" {
			t.Errorf("%q gets %q", q, a)
		}
	}
	if !d.lets(key(home)) || d.lets(key(thief)) || d.first(key(thief)) || !d.first(key(home)) {
		t.Error("it must obey its home, and nobody else")
	}
	for _, bad := range []Own{{}, {Key: own.Key}, {Home: own.Home}, {Key: "x", Home: own.Home}} {
		if _, err := bad.lasting(&doorway{}); err == nil {
			t.Errorf("%+v", bad)
		}
	}
}

func TestOwnHome(t *testing.T) {
	root := t.TempDir()
	sys, dev := filepath.Join(root, "sys"), filepath.Join(root, "dev")
	os.MkdirAll(dev, 0o755)
	image := drive(600)
	add := func(name, bus, removable string, own *Own) {
		p := filepath.Join(sys, "devices", bus, name)
		os.MkdirAll(p, 0o755)
		os.MkdirAll(filepath.Join(sys, "block"), 0o755)
		os.MkdirAll(filepath.Join(sys, "bus", bus), 0o755)
		os.Symlink(filepath.Join(sys, "bus", bus), filepath.Join(sys, "devices", bus, "subsystem"))
		os.WriteFile(filepath.Join(p, "removable"), []byte(removable), 0o644)
		os.WriteFile(filepath.Join(p, "size"), []byte("6291456"), 0o644)
		os.Symlink(p, filepath.Join(sys, "block", name))
		f, err := os.Create(filepath.Join(dev, name))
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		f.Truncate(smallest)
		if own != nil {
			if err := install(paper{f}, smallest, readerAt(image), int64(len(image)), *own); err != nil {
				t.Fatal(err)
			}
		}
	}
	one, brought := Own{Key: "one", Home: "h"}, Own{Key: "brought", Home: "thief"}
	add("sda", "ata", "0", nil)
	add("sdb", "usb", "0", &brought)
	add("sdc", "scsi", "1", &brought)
	if n, o, err := ownHome(sys, dev); n != "" || err != nil {
		t.Errorf("takes one that somebody has brought: %s %+v %v", n, o, err)
	}
	add("nvme0n1", "nvme", "0", &one)
	if n, o, err := ownHome(sys, dev); n != "nvme0n1" || o != one || err != nil {
		t.Errorf("%s %+v %v", n, o, err)
	}
	add("sdd", "ata2", "0", &brought)
	if n, _, err := ownHome(sys, dev); n != "" || err == nil {
		t.Error("two of them, and it takes ", n)
	}
}

func TestWhoseStick(t *testing.T) {
	k := door.Public(ed25519.NewKeyFromSeed(make([]byte, 32)))
	for line, want := range map[string]bool{
		"quiet plug.home=" + door.Name(k):         true,
		"plug.home=" + door.Name(k) + " panic=30": true,
		"quiet plug.home=":                        false,
		"quiet plug.home=" + door.Name(k)[1:]:     false,
		"xplug.home=" + door.Name(k):              false,
		"quiet":                                   false,
	} {
		if got := guestOf(line); (got != nil) != want || want && !got.Equal(k) {
			t.Error(line, got)
		}
	}
	r := look(t.TempDir())
	r.Stick = true
	if p := page(r, true, false, "", ""); !strings.Contains(p, "reach new") {
		t.Error(p)
	}
	if p := page(r, true, false, "482 113", ""); !strings.Contains(p, "482 113") || strings.Contains(p, "phone") {
		t.Error(p)
	}
}
