package main

import (
	"compress/gzip"
	"crypto/ed25519"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"bytesos/door"
)

func TestReach(t *testing.T) {
	dir := t.TempDir()
	load := func(n string) ed25519.PrivateKey {
		k, err := door.Load(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	home, phone := load("home"), load("phone-key")
	reached := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	defer other.Close()
	conf, _ := door.Config(phone, door.Known(door.Name(door.Public(home))))
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	s := &http.Server{TLSConfig: conf, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/hello":
			io.WriteString(w, "BytesOS\n")
		case "/log":
			http.Redirect(w, r, other.URL+"/admin", 302)
		case "/report":
			io.WriteString(w, `{"maker":"Dell Inc.","model":"Latitude\u001b E6430","disks":[{"id":"7-x","name":"sda","model":"HGST","gb":250,"kind":"hard disk","contents":"Windows"}]}`)
		case "/machine":
			z := gzip.NewWriter(w)
			io.WriteString(z, "all of it")
			if len(got) > 0 {
				z.Close()
			}
		case "/wish", "/disk":
			b, _ := io.ReadAll(r.Body)
			q := r.URL.Query()
			got = append(got, r.Method+r.URL.Path+" "+q.Get("disk")+" "+q.Get("id")+" "+string(b))
			io.WriteString(w, door.Name(door.Public(phone))+"\n")
		}
	})}
	go s.ServeTLS(l, "", "")
	defer s.Close()
	key := filepath.Join(dir, "home")
	do := func(phone string, what ...string) (string, error) {
		var b strings.Builder
		err := run(&b, l.Addr().String(), phone, "", key, what)
		return b.String(), err
	}
	name := door.Name(door.Public(phone))
	if _, err := do("", "hello"); err == nil || !strings.Contains(err.Error(), "-phone "+name+" once") {
		t.Error("the first time: ", err)
	}
	if _, err := do(door.Name(door.Public(home)), "hello"); err == nil {
		t.Error("took another phone")
	}
	if _, err := os.Stat(key + ".phone"); err == nil {
		t.Error("remembers one that was never there")
	}
	if o, err := do(name, "hello"); err != nil || o != "BytesOS\n" {
		t.Error(o, err)
	}
	if o, err := do("", "hello"); err != nil || o != "BytesOS\n" {
		t.Error("does not remember it: ", o, err)
	}
	if _, err := do("", "log"); err == nil || reached {
		t.Error("goes where it is sent: ", err)
	}
	file := filepath.Join(dir, "m.tgz")
	if _, err := do("", "machine", file); err == nil {
		t.Error("half a description")
	}
	if all, _ := filepath.Glob(file + "*"); len(all) > 0 {
		t.Error("and it is kept: ", all)
	}
	image := filepath.Join(dir, "plug.img")
	os.WriteFile(image, []byte("BYTES"), 0o600)
	if _, err := do("", "install", "sdb", image); err == nil || len(got) > 0 {
		t.Error("a disk that is not there: ", got, err)
	}
	if _, err := do("", "install", "sda", image); err != nil || len(got) != 2 || got[0] != "POST/wish sda 7-x " || got[1] != "PUT/disk sda 7-x BYTES" {
		t.Errorf("%q %v", got, err)
	}
	if _, err := do("", "machine", file); err != nil {
		t.Error(err)
	}
	// It is in the book now, and is spoken to by its label
	all := book(key + ".computers")
	if len(all) != 1 || all[0].name != name || all[0].label != "Dell Inc. Latitude? E6430" {
		t.Errorf("%+v", all)
	}
	var o strings.Builder
	if err := run(&o, l.Addr().String(), "", "e6430", key, []string{"hello"}); err != nil || o.String() != "BytesOS\n" {
		t.Error(o.String(), err)
	}
	two := append(all, one{name: strings.Repeat("x", 43), label: "Dell Inc. Latitude? E6430 kitchen"})
	for say, want := range map[string][]one{
		"latitude": two, "kitchen": two[1:], "Dell Inc. Latitude? E6430": two[:1], "l": two, "nobody": nil, two[1].name: two[1:],
	} {
		if got := which(two, say); !slices.Equal(got, want) {
			t.Error(say, " means ", got)
		}
	}
	var b strings.Builder
	letters{&b}.Write([]byte("a\x1b]0;x\ab\n\tä"))
	if b.String() != "a?]0;x?b\n\tä" {
		t.Errorf("%q", b.String())
	}
}

func TestForDisk(t *testing.T) {
	b := make([]byte, 4096)
	copy(b[1024:], "README  TXT\x20")
	copy(b[1056:], "CARRIED    \x20\x08")
	copy(b[2001:], "CARRIED    \x20")
	if err := forDisk(b); err != nil || b[1056] != 0xe5 || b[2001] != 'C' || b[1024] != 'R' {
		t.Error(err, b[1056], b[2001])
	}
	if err := forDisk(b); err != nil { // there is none any more
		t.Error(err)
	}
	copy(b[1056:], "CARRIED    \x20\x08")
	copy(b[1088:], "CARRIED    \x20\x08")
	if err := forDisk(b); err == nil {
		t.Error("two of them")
	}
}
