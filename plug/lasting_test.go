package main

import (
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"net/http/httptest"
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

// The phone that put BytesOS there may see it and switch it off, and nothing else
func TestFriend(t *testing.T) {
	seed := func(n byte) ed25519.PrivateKey { return ed25519.NewKeyFromSeed(append(make([]byte, 31), n)) }
	home, me, phone, thief := door.Public(seed(1)), seed(2), door.Public(seed(3)), door.Public(seed(4))
	own := Own{Key: base64.RawURLEncoding.EncodeToString(me.Seed()), Home: door.Name(home), Phone: door.Name(phone)}
	d, err := own.lasting(&doorway{root: "/"})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []ed25519.PublicKey{home, phone} {
		if !d.lets(k) || d.answer(door.Question(k)) != door.Name(door.Public(me)) {
			t.Error("does not find it: ", door.Name(k))
		}
	}
	if d.lets(thief) || d.answer(door.Question(thief)) != "" || d.first(phone) {
		t.Error("somebody has more than he should")
	}
	seen, off := 0, 0
	heard := 0
	d.shown, d.hears = "482 113", func(string, bool) { heard++ }
	d.seen = func() { seen++ }
	d.rest = func(anyway bool) ([]string, error) {
		if off++; !anyway {
			return nil, errOnlyButton
		}
		return []string{"52:54:00:12:34:57"}, nil
	}
	h := d.handler(func() []byte { return []byte("{}") }, func() []byte { return []byte("log") }, func(io.Writer) error { return nil })
	ask := func(k ed25519.PublicKey, method, path string) int {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set(door.Clock, "2026-12-29T12:00:00Z")
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{PublicKey: k}}}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for what, want := range map[string]int{
		"GET /hello": 200, "GET /report": 200, "PUT /off": 428, "POST /ask": 404, "GET /ask": 403, "PUT /ask": 403, "POST /talk/ai/v1/chat/completions": 403, "GET /log": 403, "GET /disks": 403, "GET /file?name=/sys": 403, "GET /machine": 403, "GET /windows": 403, "PUT /system": 403,
		"PUT /disk": 403, "PUT /name?name=x": 403, "PUT /wifi": 403, "PUT /work?name=x": 403, "DELETE /work?name=x": 403, "GET /meet": 403, "GET /screen": 403, "PUT /program": 404, "GET /program": 403, "DELETE /program": 403,
		"POST /off": 403, "GET /report/": 403, "GET //report": 403, "GET /hello/../log": 403, "GET /": 403,
	} {
		method, path, _ := strings.Cut(what, " ")
		if got := ask(phone, method, path); got != want {
			t.Errorf("the phone: %s gets %d", what, got)
		}
		if got := ask(thief, method, path); got != 403 {
			t.Errorf("a stranger: %s gets %d", what, got)
		}
	}
	if d.isIn() || d.code() == "" || heard > 0 {
		t.Error("the phone lets home in, or says what time it is: ", d.isIn(), d.code(), heard)
	}
	if seen > 0 || off != 1 {
		t.Errorf("the phone counts as home: %d %d", seen, off)
	}
	if got := ask(home, "GET", "/log"); got != 200 || seen != 1 || heard != 1 || d.code() != "" {
		t.Error("home: ", got, seen, heard, d.code())
	}
	// One that is the home itself, or no key at all, is no friend
	for _, p := range []string{"", own.Home, "x", door.Name(phone)[1:]} {
		o := own
		o.Phone = p
		d, err := o.lasting(&doorway{root: "/"})
		if err != nil || d.friend != nil || d.lets(phone) || d.isFriend(nil) {
			t.Errorf("%q: %v", p, err)
		}
	}
}

func TestPhoneGoes(t *testing.T) {
	r := look(t.TempDir())
	r.Made, r.Own, r.ByPhone = true, "sda", true
	if p := page(r, true, true, "", ""); !strings.Contains(p, "Take the phone off, and I start") || !strings.Contains(p, "The phone on the cable") {
		t.Error(p)
	}
	r.Goes = true
	if p := page(r, true, true, "", ""); !strings.Contains(p, "Any key stops that") || strings.Contains(p, "The phone on the cable") {
		t.Error(p)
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
