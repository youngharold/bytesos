// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func post(path string, body io.Reader) *http.Request {
	r := httptest.NewRequest("POST", "http://192.168.1.2:8091"+path, body)
	r.Header.Set("Content-Type", "application/json")
	return r
}

type visitor struct {
	t   *testing.T
	p   *pairing
	id  string
	key []byte
	n   uint64
}

func (v *visitor) send(path, way string, key, text []byte, n uint64) (int, string) {
	v.t.Helper()
	b, _ := json.Marshal(letter{From: v.id, Number: n, Box: b64.EncodeToString(seal(key, way, n, text))})
	w := httptest.NewRecorder()
	v.p.ServeHTTP(w, post(path, bytes.NewReader(b)))
	if w.Code != http.StatusOK {
		return w.Code, w.Body.String()
	}
	box, err := b64.DecodeString(w.Body.String())
	if err != nil {
		v.t.Fatal(err)
	}
	got, ok := unseal(mac(v.key, []byte("once"), box[:16]), "down", n, box[16:])
	if !ok {
		v.t.Fatal("the reply is not sealed with the key of the device")
	}
	return w.Code, string(got)
}

func (v *visitor) pair(code string) int {
	key, _ := b64.DecodeString(code)
	hello, _ := json.Marshal(map[string]string{"name": "iPhone\n<b>", "key": b64.EncodeToString(v.key)})
	v.n++
	c, _ := v.send("/pair", "pair", key, hello, v.n)
	return c
}

func (v *visitor) say(text string) int {
	v.n++
	c, _ := v.send("/say", "up", v.key, []byte(text), v.n)
	return c
}

func setup(t *testing.T) (*pairing, *visitor, *[]string) {
	p, err := open(filepath.Join(t.TempDir(), "friends"))
	if err != nil {
		t.Fatal(err)
	}
	heard := &[]string{}
	p.heard = func(from, text string) { *heard = append(*heard, from+": "+text) }
	return p, &visitor{t: t, p: p, id: "abcdefghijk", key: bytes.Repeat([]byte{7}, 32), n: 100}, heard
}

func TestOnlyPairedDevicesSpeak(t *testing.T) {
	p, v, heard := setup(t)
	if c := v.say("let me in"); c != http.StatusForbidden {
		t.Errorf("a stranger got %d", c)
	}
	if c := v.pair(b64.EncodeToString(make([]byte, 16))); c != http.StatusForbidden {
		t.Errorf("without an invitation: %d", c)
	}
	code := p.invite(time.Minute)
	if c := v.pair(code); c != http.StatusOK {
		t.Fatalf("pairing: %d", c)
	}
	if c := v.say(" My computer\ndoes not start\x1b[2J "); c != http.StatusOK {
		t.Errorf("a paired device got %d", c)
	}
	if want := []string{"iPhone <b>: My computer does not start [2J"}; strings.Join(*heard, "|") != want[0] {
		t.Errorf("heard %q", *heard)
	}
	other := &visitor{t: t, p: p, id: "kkkkkkkkkkk", key: bytes.Repeat([]byte{9}, 32)}
	if c := other.pair(code); c != http.StatusForbidden {
		t.Errorf("the same code worked twice: %d", c)
	}
	other.id = v.id
	other.n = 1000
	if c := other.say("wrong key"); c != http.StatusForbidden {
		t.Errorf("a wrong key got %d", c)
	}
	if len(*heard) != 1 {
		t.Errorf("heard %q", *heard)
	}
}

func TestNothingCountsTwice(t *testing.T) {
	p, v, heard := setup(t)
	v.pair(p.invite(time.Minute))
	v.say("stop")
	if c, _ := v.send("/say", "up", v.key, []byte("stop"), v.n); c != http.StatusConflict {
		t.Errorf("a repeated message got %d", c)
	}
	// also not after a restart
	q, err := open(p.file)
	if err != nil {
		t.Fatal(err)
	}
	v.p = q
	if c, _ := v.send("/say", "up", v.key, []byte("stop"), v.n); c != http.StatusConflict {
		t.Errorf("after a restart: %d", c)
	}
	if c := v.say("go on"); c != http.StatusOK || len(*heard) != 1 {
		t.Errorf("still paired after a restart? %d %q", c, *heard)
	}
	if i, _ := os.Stat(p.file); i.Mode().Perm() != 0o600 {
		t.Errorf("others can read the keys: %v", i.Mode())
	}
}

func TestInvitationEnds(t *testing.T) {
	p, v, _ := setup(t)
	if c := v.pair(p.invite(-time.Second)); c != http.StatusForbidden {
		t.Errorf("too late, but %d", c)
	}
	code := p.invite(time.Minute)
	for range 50 { // a neighbour in the network must not be able to spoil it
		v.pair(b64.EncodeToString(make([]byte, 16)))
	}
	if c := v.pair(code); c != http.StatusOK {
		t.Errorf("after wrong tries of others: %d", c)
	}
}

func TestAnswerArrives(t *testing.T) {
	p, v, _ := setup(t)
	v.pair(p.invite(time.Minute))
	p.answer("nobody has asked")
	if c := v.say("before the page waits"); c != http.StatusOK {
		t.Fatal(c)
	}
	p.answer("one")
	n := uint64(500)
	ask := func(seen string) (string, string) {
		n++
		_, s := v.send("/wait", "wait", v.key, []byte(seen), n)
		id, text, _ := strings.Cut(s, " ")
		return id, text
	}
	id, text := ask("")
	if again, same := ask(""); text != "one" || same != "one" || again != id {
		t.Errorf("an answer that was not confirmed: %q %q", text, same)
	}
	got := make(chan string)
	go func() { _, s := ask(id); got <- s }()
	time.Sleep(20 * time.Millisecond)
	if c := v.say("overtakes the waiting"); c != http.StatusOK {
		t.Errorf("say while waiting: %d", c)
	}
	p.answer("Press F12")
	if s := <-got; s != "Press F12" {
		t.Errorf("answer %q", s)
	}
	for i := range 30 {
		p.answer(fmt.Sprint(i))
	}
	if _, s := ask(""); s != "10" {
		t.Errorf("the oldest that is kept: %q", s)
	}
	// Somebody repeats an old question after a restart: nothing is lost, and the reply looks different
	b, _ := json.Marshal(letter{From: v.id, Number: 501, Box: b64.EncodeToString(seal(v.key, "wait", 501, nil))})
	q, _ := open(p.file)
	q.friends[v.id].box = []answer{{"x", "secret"}}
	a := httptest.NewRecorder()
	q.ServeHTTP(a, post("/wait", bytes.NewReader(b)))
	q.friends[v.id].wait = 0
	c := httptest.NewRecorder()
	q.ServeHTTP(c, post("/wait", bytes.NewReader(b)))
	if a.Code != 200 || c.Code != 200 || a.Body.String() == c.Body.String() || len(q.friends[v.id].box) != 1 {
		t.Errorf("replay: %d %d", a.Code, c.Code)
	}
}

func TestForeignPages(t *testing.T) {
	p, v, heard := setup(t)
	v.pair(p.invite(time.Minute))
	b, _ := json.Marshal(letter{From: v.id, Number: 900, Box: b64.EncodeToString(seal(v.key, "up", 900, []byte("hello")))})
	send := func(kind, host string) int {
		r := post("/say", bytes.NewReader(b))
		r.Header.Set("Content-Type", kind)
		r.Host = host
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		return w.Code
	}
	p.host = "bytes.home"
	if a, b := send("text/plain", "192.168.1.2:8091"), send("application/json", "evil.example:8091"); a != 404 || b != 404 || len(*heard) > 0 {
		t.Error(a, b, *heard)
	}
	if c := send("application/json", "bytes.home:8091"); c != 200 {
		t.Errorf("its own name: %d", c)
	}
}

func TestForgottenWhileItRuns(t *testing.T) {
	p, v, _ := setup(t)
	v.pair(p.invite(time.Minute))
	os.Remove(p.file)
	if c := v.say("still there?"); c != http.StatusForbidden {
		t.Errorf("a forgotten device got %d", c)
	}
	if _, err := os.Stat(p.file); err == nil {
		t.Error("the forgotten devices are back in the file")
	}
	if c := v.pair(p.invite(time.Minute)); c != http.StatusOK || v.say("back again") != http.StatusOK {
		t.Errorf("a new pairing got %d", c)
	}
}

func TestSealed(t *testing.T) {
	key, text := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte("secret "), 20)
	b := seal(key, "up", 5, text)
	if bytes.Contains(b, []byte("secret")) {
		t.Error("readable")
	}
	for i := range b {
		c := bytes.Clone(b)
		c[i] ^= 1
		if _, ok := unseal(key, "up", 5, c); ok {
			t.Fatalf("a change at %d was not noticed", i)
		}
	}
	for _, x := range []struct {
		way string
		n   uint64
	}{{"down", 5}, {"up", 6}} {
		if _, ok := unseal(key, x.way, x.n, b); ok {
			t.Errorf("%v fits too", x)
		}
	}
	if got, ok := unseal(key, "up", 5, b); !ok || !bytes.Equal(got, text) {
		t.Error("cannot be opened again")
	}
	// The page does the same in JavaScript, see page-test.js, which prints this line
	if got := hex.EncodeToString(seal(key, "up", 1798490000123, []byte("Is BIOS open? ü"))); os.Getenv("SHOW") != "" {
		t.Log(got)
	}
}

func TestStrangeRequests(t *testing.T) {
	p, _, heard := setup(t)
	for _, b := range []string{"", "{}", "[]", `{"from":"x","number":-1,"box":""}`, `{"from":"x","number":1,"box":"!"}`, strings.Repeat("a", 1<<20)} {
		for _, path := range []string{"/say", "/pair", "/wait", "/other"} {
			w := httptest.NewRecorder()
			p.ServeHTTP(w, post(path, strings.NewReader(b)))
			if w.Code < 400 {
				t.Errorf("%s %.20q: %d", path, b, w.Code)
			}
		}
	}
	if len(*heard) > 0 {
		t.Error(*heard)
	}
}

func TestHomeOnly(t *testing.T) {
	for a, want := range map[string]bool{"192.168.1.5": true, "10.1.2.3": true, "172.16.0.1": true, "127.0.0.1": true, "::1": true, "fe80::1": true, "fd00::1": true, "8.8.8.8": false, "2001:4860:4860::8888": false} {
		if got := home(&net.TCPAddr{IP: net.ParseIP(a)}); got != want {
			t.Errorf("%s: %v", a, got)
		}
	}
}

func TestSquare(t *testing.T) {
	for _, n := range []int{1, 14, 15, 26, 42, 62, 84, 106} {
		s, err := qr(strings.Repeat("x", n))
		if err != nil || len(strings.Split(s.String(), "\n")) != (s.n+4+1)/2+1 {
			t.Errorf("%d bytes: %v", n, err)
		}
	}
	if _, err := qr(strings.Repeat("x", 107)); err == nil {
		t.Error("too long, but no error")
	}
}
