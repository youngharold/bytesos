// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bytesos/door"
)

func TestToPhone(t *testing.T) {
	dir := t.TempDir()
	load := func(n string) ed25519.PrivateKey {
		k, err := door.Load(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	home, phone := load("home"), load("phone-key")
	conf, _ := door.Config(phone, door.Known(door.Name(door.Public(home))))
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	s := &http.Server{TLSConfig: conf, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") == "plug.img" {
			http.Error(w, "I am the drive of a computer just now", 409)
			return
		}
		h := sha256.New()
		n, _ := io.Copy(h, r.Body)
		if r.Method == "PUT" && hex.EncodeToString(h.Sum(nil)) != r.Header.Get("Sum") {
			t.Error("a wrong sum")
		}
		got = append(got, fmt.Sprintf("%s %s %d %s", r.Method, r.URL, n, r.Header.Get("Version")))
		io.WriteString(w, "it is\x1b[2J there\n")
	})}
	go s.ServeTLS(l, "", "")
	defer s.Close()
	put := func(name, b string) string {
		name = filepath.Join(dir, name)
		if err := os.WriteFile(name, []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
		return name
	}
	program := "\x7fELF\x02\x01\x01" + strings.Repeat("\x00", 9) + "\x02\x00\xb7\x00" + strings.Repeat("\x00", 60) + "bytesos-start-built-1767000000."
	start := put("start", program)
	do := func(phone string, what ...string) (string, error) {
		var b strings.Builder
		err := run(&b, l.Addr().String(), phone, "", filepath.Join(dir, "home"), append([]string{"phone"}, what...))
		return b.String(), err
	}
	wrong := func(words string) func(string, error) {
		return func(o string, err error) {
			t.Helper()
			if err == nil || !strings.Contains(err.Error(), words) {
				t.Errorf("%q %v, want %q", o, err, words)
			}
		}
	}
	name := door.Name(door.Public(phone))
	wrong("-phone " + name + " once")(do("", "state"))
	wrong("reach phone give FILE")(do(name))
	wrong("reach phone give FILE")(do(name, "give"))
	wrong("reach phone give FILE")(do(name, "state", "now"))
	wrong("does not take boot.img")(do(name, "give", start, put("boot.img", "x")))
	wrong("nothing in it")(do(name, "give", put("llama-pc-v2", "")))
	if err := os.Mkdir(filepath.Join(dir, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	wrong("no Linux program for a 64-bit ARM")(do(name, "give", put("x/start", strings.Replace(program, "\xb7", "\x3e", 1))))
	wrong("does not say when it was built")(do(name, "give", put("x/start", strings.Replace(program, "built", "build", 1))))
	if len(got) > 0 {
		t.Error("sent all the same: ", got)
	}
	wrong("I am the drive of a computer")(do(name, "give", put("plug.img", strings.Repeat("x", 1<<20))))
	if o, err := do(name, "give", start, put("llama-pc-v3", "three")); err != nil || o != "start: it is?[2J there\nllama-pc-v3: it is?[2J there\n" {
		t.Errorf("%q %v", o, err)
	}
	if _, err := do("", "use"); err != nil { // it is remembered now
		t.Error(err)
	}
	if want := []string{fmt.Sprintf("PUT /part?name=start %d 1767000000", len(program)), "PUT /part?name=llama-pc-v3 5 ", "POST /use 0 "}; strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%q", got)
	}
	var b strings.Builder
	if err := run(&b, "", "", "", filepath.Join(dir, "no-key"), []string{"phone", "built", start}); err != nil || b.String() != "1767000000\n" {
		t.Error(b.String(), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "no-key")); err == nil {
		t.Error("that needs no key")
	}
}
