// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bytesos/door"
)

func TestOwner(t *testing.T) {
	seed := func(n byte) ed25519.PrivateKey { return ed25519.NewKeyFromSeed(append(make([]byte, 31), n)) }
	me, phone, home, thief := seed(1), door.Public(seed(2)), door.Public(seed(3)), door.Public(seed(4))
	own := Own{Key: base64.RawURLEncoding.EncodeToString(me.Seed()), Home: door.Name(phone), Use: 1, Fine: 1}
	broken := error(nil)
	open := func(o Own) *doorway {
		d, err := o.lasting(&doorway{root: "/"})
		if err != nil {
			t.Fatal(err)
		}
		whose := o.owners()
		d.over = func() bool { return own.owners() != whose }
		d.obey = func(ctx context.Context, asker, home, phone string) (err error) {
			if asker != own.Home || ctx.Err() != nil {
				t.Error("asks for it: ", asker, ctx.Err())
			}
			if broken == nil {
				own, err = own.under(home, phone)
			}
			return errors.Join(broken, err)
		}
		return d
	}
	ask := func(d *doorway, k ed25519.PublicKey, method, path string) (int, string) {
		r := httptest.NewRequest(method, path, nil)
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{PublicKey: k}}}
		w := httptest.NewRecorder()
		d.handler(func() []byte { return []byte("{}") }, func() []byte { return nil }, func(io.Writer) error { return nil }).ServeHTTP(w, r)
		return w.Code, w.Header().Get(door.Obeys)
	}
	to := func(home, phone string) string {
		return "/owner?" + url.Values{"home": {home}, "phone": {phone}}.Encode()
	}
	d := open(own)
	if c, o := ask(d, phone, "GET", "/report"); c != 200 || o != "yes" {
		t.Error("its owner: ", c, o)
	}
	if c, _ := ask(d, thief, "PUT", to(door.Name(thief), "")); c != 403 {
		t.Error("a stranger takes it: ", c)
	}
	for _, bad := range []string{to("", ""), to("x", ""), to(door.Name(home), "x"), to(door.Name(home), door.Name(home)), to(door.Name(home)+"=", ""), "/owner"} {
		if c, _ := ask(d, phone, "PUT", bad); c != 400 {
			t.Error(bad, c)
		}
	}
	d.busy.Lock()
	if c, _ := ask(d, phone, "PUT", to(door.Name(home), "")); c != 409 {
		t.Error("in the middle of something else: ", c)
	}
	d.busy.Unlock()
	broken = errors.New("the disk is broken")
	if c, _ := ask(d, phone, "PUT", to(door.Name(home), "")); c != 409 || own.Home != door.Name(phone) {
		t.Error("the disk is broken: ", c)
	}
	broken = nil
	if c, _ := ask(d, phone, "PUT", to(door.Name(home), door.Name(phone))); c != 200 || own.Home != door.Name(home) || own.Phone != door.Name(phone) || own.Use != 1 || own.Fine != 1 || own.Key == "" {
		t.Fatal(c, own)
	}
	// The old door obeys nobody any more, also over a connection that is still open
	for _, k := range []ed25519.PublicKey{phone, home, thief} {
		if c, o := ask(d, k, "GET", "/report"); c != 403 || o != "" {
			t.Error("through the old door: ", c, o)
		}
	}
	d = open(own)
	if c, o := ask(d, home, "GET", "/log"); c != 200 || o != "yes" {
		t.Error("the new home: ", c, o)
	}
	if c, o := ask(d, phone, "GET", "/report"); c != 200 || o != "" {
		t.Error("the phone may still see it: ", c, o)
	}
	if c, _ := ask(d, phone, "PUT", to(door.Name(phone), "")); c != 403 {
		t.Error("the phone takes it back: ", c)
	}
	if c, _ := ask(d, home, "PUT", to(door.Name(home), "")); c != 200 || own.Phone != "" {
		t.Error("the right of the phone stays: ", c, own)
	}
	d = open(own)
	if c, _ := ask(d, phone, "GET", "/report"); c != 403 || d.lets(phone) || d.answer(door.Question(phone)) != "" {
		t.Error("the phone finds it still: ", c)
	}
	if n, err := own.under(strings.Repeat("A", 43), ""); err != nil || n.Key != own.Key {
		t.Error(err)
	}
	if n := (&doorway{root: "/", key: me, phone: phone, obey: d.obey}); func() int { c, _ := ask(n, phone, "PUT", to(door.Name(home), "")); return c }() == 200 {
		t.Error("one without an installation is handed over")
	}
}

// One bad spot on the disk must not bring an owner back who has given the computer away
func TestOwnerOnDisk(t *testing.T) {
	name := func(n byte) string {
		return door.Name(door.Public(ed25519.NewKeyFromSeed(append(make([]byte, 31), n))))
	}
	phone, home := name(2), name(3)
	f, err := os.Create(filepath.Join(t.TempDir(), "disk"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p := paper{f}
	if err := p.Truncate(4 * place); err != nil {
		t.Fatal(err)
	}
	was := Own{Key: "k", Home: phone, Fine: 1}
	fresh := func() Own {
		for range 2 {
			if err := putOwn(p, 0, was); err != nil {
				t.Fatal(err)
			}
		}
		return was
	}
	// whichever of the two copies is spoiled
	says := func(what string, want Own) {
		t.Helper()
		for i := range int64(2) {
			b := make([]byte, 1)
			at := i*place + 40
			p.ReadAt(b, at)
			p.WriteAt([]byte{b[0] ^ 1}, at)
			if got, err := getOwn(p, 0); err != nil || got != want {
				t.Errorf("%s, copy %d is bad: %+v %v", what, i, got, err)
			}
			p.WriteAt(b, at)
		}
	}
	now, err := fresh().handOver(t.Context(), p, 0, phone, home, phone)
	if err != nil || now.Home != home || now.Phone != phone || now.Fine != 1 {
		t.Fatal(now, err)
	}
	says("handed over", now)
	off, err := now.handOver(t.Context(), p, 0, home, home, "")
	if err != nil || off.Phone != "" {
		t.Fatal(off, err)
	}
	says("the phone may nothing more", off)
	// An older BytesOS wrote it only once. Saying it again makes both the same
	fresh()
	if err := putOwn(p, 0, off); err != nil {
		t.Fatal(err)
	}
	if _, err := off.handOver(t.Context(), p, 0, home, home, ""); err != nil {
		t.Fatal(err)
	}
	says("said again", off)
	// The first home of one that had none
	alone := was
	alone.Home = ""
	for range 2 {
		if err := putOwn(p, 0, alone); err != nil {
			t.Fatal(err)
		}
	}
	if err := alone.change(p, 0, was); err != nil {
		t.Fatal(err)
	}
	says("its first home", was)
	// Nobody else, and not for somebody who has gone
	gone, end := context.WithCancel(t.Context())
	end()
	for _, err := range []error{
		func() error { _, err := was.handOver(t.Context(), p, 0, home, home, ""); return err }(),
		func() error { _, err := was.handOver(gone, p, 0, phone, home, ""); return err }(),
		func() error { _, err := was.handOver(t.Context(), p, 0, phone, "x", ""); return err }(),
	} {
		if err == nil {
			t.Error("it changes hands")
		}
	}
	says("as before", was)
}

// The computer looks at its disk all the time. What it read before somebody handed it over comes too late
func TestWhose(t *testing.T) {
	var w whose
	a, b := Own{Home: "a"}, Own{Home: "b", Phone: "a"}
	if w.is("") || w.is(a.owners()) {
		t.Error("nobody has said it yet")
	}
	w.read(a, w.at())
	if !w.is(a.owners()) {
		t.Error("not a")
	}
	turn := w.at()
	w.set(b)
	if w.read(a, turn); !w.is(b.owners()) {
		t.Error("the old one is back")
	}
	if w.read(a, w.at()); !w.is(a.owners()) {
		t.Error("the disk says something new")
	}
}
