// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"bytesos/door"
	"bytesos/programs/keep"
)

// aStart looks like a start screen for a phone that was built then
func aStart(built int64, more string) []byte {
	b := make([]byte, 64)
	copy(b, "\x7fELF\x02\x01\x01")
	b[16], b[18] = 2, 183
	return append(b, fmt.Sprintf("...bytesos-start-built-%d....%s", built, more)...)
}

func sumOf(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// a phone that is pretended, with home and somebody else in its network
type airPhone struct {
	*testing.T
	root        string
	s           *Screen
	at          string // where it listens
	home, thief ed25519.PrivateKey
	drives      int // so often a drive was made
	touched     time.Time
}

const (
	oldBuilt = 1766000000
	newBuilt = 1767000000
)

func (p *airPhone) put(name, say string) {
	p.Helper()
	name = filepath.Join(p.root, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, []byte(say), 0o644)); err != nil {
		p.Fatal(err)
	}
}

func (p *airPhone) has(name, want string) {
	p.Helper()
	if b, err := os.ReadFile(filepath.Join(p.root, name)); string(b) != want {
		p.Errorf("%s: %.200q, %v, want %.200q", name, b, err, want)
	}
}

// clean: nothing that was on its way is left
func (p *airPhone) clean() {
	p.Helper()
	filepath.WalkDir(filepath.Join(p.root, "data"), func(n string, _ os.DirEntry, _ error) error {
		if strings.HasSuffix(n, coming) || strings.HasSuffix(n, ".new") {
			p.Error("left over: ", n)
		}
		return nil
	})
}

func airPhoneOf(t *testing.T, updates bool, running string) *airPhone {
	p := &airPhone{T: t, root: t.TempDir(), touched: time.Now()}
	if s := os.Getenv("SMALL"); s != "" && strings.HasPrefix(t.Name(), "TestAirFull") { // a storage that is really full
		p.root = s
	}
	key := func(n string) ed25519.PrivateKey {
		k, err := door.Load(filepath.Join(t.TempDir(), n))
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	p.home, p.thief = key("home"), key("thief")
	p.put("bin/start", string(aStart(oldBuilt, "built in")))
	p.put("tmp/x", "")
	p.put("proc/77/stat", "")
	p.put("data/settings/wifi.key", "Our House\n"+strings.Repeat("0123456789abcdef", 4)+"\n")
	w, err := newWay(p.root, door.Name(door.Public(p.home)))
	if err != nil {
		t.Fatal(err)
	}
	a, b, c, d, e, f := lasting, airListen, freeAt, makeDrive, seekHouse, built
	t.Cleanup(func() { lasting, airListen, freeAt, makeDrive, seekHouse, built, today = a, b, c, d, e, f, time.Now })
	seekHouse, built = 0, fmt.Sprintf("bytesos-start-built-%d.", oldBuilt)
	lasting = func(string) error { return nil }
	if p.root != os.Getenv("SMALL") {
		freeAt = func(string) (int64, error) { return 1 << 30, nil }
	}
	makeDrive = func() error { p.drives++; return nil }
	l := newLoopback(t, p)
	p.s = sample(false)
	p.s.root, p.s.door = p.root, w
	p.s.conf.Updates, p.s.conf.Door = updates, w.home
	p.s.air = newOverAir(p.root, p.s.conf, w, running)
	t.Cleanup(func() {
		if h := p.s.air.server; h != nil {
			h.Close()
			<-p.s.air.over
		}
		l.Close()
	})
	p.turn()
	return p
}

// newLoopback is the house's network for this test
func newLoopback(t *testing.T, p *airPhone) net.Listener {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	p.at = l.Addr().String()
	airListen = func() (string, func() (net.Listener, error), error) {
		return p.at, func() (net.Listener, error) { return l, nil }, nil
	}
	return l
}

// turn is one round of the main loop
func (p *airPhone) turn() bool { return p.s.tendAir(time.Now(), p.touched) }

func (p *airPhone) dial(key ed25519.PrivateKey) (*tls.Conn, error) {
	conf, err := door.Config(key, door.Known(door.Name(door.Public(p.s.door.key))))
	if err != nil {
		p.Fatal(err)
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: conf}
	c, err := d.Dial("tcp4", p.at)
	if err != nil {
		return nil, err
	}
	return c.(*tls.Conn), nil
}

func (p *airPhone) ask(key ed25519.PrivateKey, method, what string, head map[string]string, body []byte) (int, string) {
	p.Helper()
	way := door.Transport(func(context.Context) (net.Conn, error) { return p.dial(key) })
	way.ExpectContinueTimeout = 10 * time.Second // as home does it
	c := &http.Client{Timeout: 20 * time.Second, Transport: way}
	defer c.CloseIdleConnections()
	r, err := http.NewRequest(method, "https://phone"+what, bytes.NewReader(body))
	if err != nil {
		p.Fatal(err)
	}
	if method == "PUT" && len(body) > 0 {
		r.Header.Set("Expect", "100-continue")
	}
	for k, v := range head {
		r.Header.Set(k, v)
	}
	res, err := c.Do(r)
	if err != nil {
		return 0, err.Error()
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil {
		p.Error(err)
	}
	return res.StatusCode, strings.TrimSpace(string(b))
}

func (p *airPhone) give(name string, b []byte, built int64) (int, string) {
	p.Helper()
	head := map[string]string{"Sum": sumOf(b)}
	if built != 0 {
		head["Version"] = fmt.Sprint(built)
	}
	return p.ask(p.home, "PUT", "/part?name="+name, head, b)
}

func (p *airPhone) want(code int, words string) func(int, string) {
	return func(c int, say string) {
		p.Helper()
		if c != code || !strings.Contains(say, words) {
			p.Errorf("%d %q, want %d %q", c, say, code, words)
		}
	}
}

func (p *airPhone) state() (s airState) {
	p.Helper()
	code, say := p.ask(p.home, "GET", "/state", nil, nil)
	if err := json.Unmarshal([]byte(say), &s); err != nil || code != 200 {
		p.Fatal(code, say, err)
	}
	return
}

func (p *airPhone) record() string {
	b, _ := os.ReadFile(filepath.Join(p.root, "data/learned/record.txt"))
	return string(b)
}

func TestAirWhoComesIn(t *testing.T) {
	p := airPhoneOf(t, true, "")
	p.want(0, "")(p.ask(p.thief, "GET", "/state", nil, nil))
	p.want(200, `"built": 1766000000`)(p.ask(p.home, "GET", "/state", nil, nil))
	if n := strings.Count(p.record(), "home asks how I am"); n != 1 {
		t.Error("in the record: ", n)
	}
	p.state()
	if n := strings.Count(p.record(), "home asks how I am"); n != 1 {
		t.Error("each question fills the record: ", n)
	}
	for _, what := range [][2]string{{"GET", "/"}, {"GET", "/part"}, {"POST", "/part?name=start"}, {"GET", "/use"}, {"DELETE", "/part?name=start"}, {"GET", "/file?path=/data/settings/door.key"}, {"PUT", "/state"}} {
		p.want(403, "not through this door")(p.ask(p.home, what[0], what[1], nil, nil))
	}
	p.want(403, "not through this door")(p.ask(p.home, "POST", "/use", nil, []byte("something")))
	// Without its key
	c, err := net.Dial("tcp4", p.at)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(c, "GET /state HTTP/1.1\r\nHost: phone\r\n\r\n")
	b, _ := io.ReadAll(c)
	if c.Close(); strings.Contains(string(b), "built") {
		t.Errorf("%q", b)
	}
	// Off, or without a home, nobody listens
	for _, how := range []func(*Config){func(c *Config) { c.Updates = false }, func(c *Config) { c.Door = "" }} {
		conf := p.s.conf
		how(&conf)
		w := &Way{root: p.root, key: p.s.door.key, home: conf.Door, record: p.s.door.record}
		s := sample(false)
		s.root, s.conf, s.door, s.air = p.root, conf, w, newOverAir(p.root, conf, w, "")
		if s.tendAir(time.Now(), time.Now()); s.air.server != nil {
			t.Error("it listens")
		}
	}
	if conf, err := readConfig("example.json"); err != nil || conf.Updates {
		t.Error("it is on by default: ", err)
	}
}

func TestAirState(t *testing.T) {
	p := airPhoneOf(t, true, "")
	key := strings.Repeat("0123456789abcdef", 4)
	p.put("tmp/start.log", strings.Repeat("an old line\n", 9000)+"screen 1440x2560\njoined our HOUSE\nssid 4f757220486f757365\nlast\x1b[2J words\n")
	p.put("sys/class/power_supply/battery/capacity", "57\n")
	p.put("proc/uptime", "4711.5 1.0\n")
	p.put("data/plug/plug.img", "drive")
	s := p.state()
	if s.Built != oldBuilt || s.BuiltIn != oldBuilt || s.FromHome || s.Confirmed || s.New != 0 || s.Battery != 57 || s.Up != 4711 || s.FreeMB != 1024 || s.Rests || s.Needed != "somebody is using me" {
		t.Errorf("%+v", s)
	}
	if len(s.Sums) != 1 || s.Sums["plug.img"] != sumOf([]byte("drive")) {
		t.Error(s.Sums)
	}
	if n := len(s.Log); n != mostTold || s.Log[n-1] != "last [2J words" || s.Log[n-4] != "screen 1440x2560" {
		t.Errorf("%d %q", n, s.Log[max(0, n-5):])
	}
	if all := strings.ToLower(strings.Join(s.Log, "\n")); strings.Contains(all, "our house") || strings.Contains(all, "4f7572") {
		t.Error("the name of the Wi-Fi: ", all)
	}
	p.put("tmp/start.log", "one\nPSK is "+key[:20]+"\nthree\n")
	if s := p.state(); strings.Contains(strings.Join(s.Log, "\n"), key[:12]) {
		t.Error("the key of the Wi-Fi: ", s.Log)
	}
	p.s.resting = true
	if p.turn(); !p.state().Rests || p.state().Needed != "" {
		t.Errorf("%+v", p.state())
	}
}

func TestAirStart(t *testing.T) {
	p := airPhoneOf(t, true, "")
	b := aStart(newBuilt, "new")
	p.want(409, "there is no new one")(p.ask(p.home, "POST", "/use", nil, nil))
	p.want(200, "it is there")(p.give("start", b, newBuilt))
	p.has("data/new/start", string(b))
	p.has("data/new/start.sum", fmt.Sprintf("%s %d\n", sumOf(b), newBuilt))
	if r := p.record(); !strings.Contains(r, "home gives me a new start screen, built Dec 29, 2025") || !strings.Contains(r, "it is there") {
		t.Error(r)
	}
	if s := p.state(); s.New != newBuilt || s.NewFailed || s.Sums["start"] != sumOf(b) || s.FromHome {
		t.Errorf("%+v", s)
	}
	// All that is not in order changes nothing
	for _, bad := range []struct {
		b     []byte
		sum   string
		built int64
		code  int
		words string
	}{
		{b, strings.Repeat("a", 64), newBuilt, 400, "another sum"},
		{b, "", newBuilt, 400, "I need its sum"},
		{b, strings.ToUpper(sumOf(b)), newBuilt, 400, "I need its sum"},
		{nil, sumOf(nil), newBuilt, 413, "no size"},
		{aStart(oldBuilt, ""), "", oldBuilt, 409, "not older"},
		{aStart(oldBuilt-1, ""), "", oldBuilt - 1, 409, "not older"},
		{aStart(newBuilt, ""), "", 0, 409, "not older"},
		{aStart(newBuilt, ""), "", newBuilt + 1, 400, "at another time"},
		{aStart(4000000000, ""), "", 4000000000, 409, "in the future"},
		{[]byte("#!/bin/sh\nreboot\n"), "", newBuilt, 400, "no Linux program for a 64-bit ARM"},
		{append(aStart(newBuilt, ""), aStart(newBuilt+1, "")...), "", newBuilt, 400, "two times"},
	} {
		if bad.sum == "" && !strings.Contains(bad.words, "sum") {
			bad.sum = sumOf(bad.b)
		}
		p.want(bad.code, bad.words)(p.ask(p.home, "PUT", "/part?name=start", map[string]string{"Sum": bad.sum, "Version": fmt.Sprint(bad.built)}, bad.b))
		p.has("data/new/start", string(b))
		p.has("data/new/start.sum", fmt.Sprintf("%s %d\n", sumOf(b), newBuilt))
		p.clean()
	}
	// The phone has gone back from this one, and says so
	other := strings.Repeat("a", 64) + "\n"
	for _, all := range []string{sumOf(b) + "\n", other + sumOf(b) + "\n" + other} {
		p.put("data/new/start.bad", all)
		p.want(409, "it did not work")(p.give("start", b, newBuilt))
		p.want(409, "it did not work")(p.ask(p.home, "POST", "/use", nil, nil))
		if !p.state().NewFailed || !strings.Contains(newOverAir(p.root, p.s.conf, p.s.door, "").says(), "built in, Dec 17, 2025. The new ones from home did not work.") {
			t.Error(all)
		}
	}
	p.put("data/new/start.bad", other)
	// It was good once, so home may give it again, and it begins as if it were new
	p.put("data/new/start.aside", sumOf(b)+"\n")
	p.put("data/new/start.tries", sumOf(b)+" 2\n")
	if s := p.state(); !s.NewAside || s.NewFailed || !strings.Contains(newOverAir(p.root, p.s.conf, p.s.door, "").says(), "The ones from home are put aside.") {
		t.Errorf("%+v", s)
	}
	p.want(409, "Give it to me again")(p.ask(p.home, "POST", "/use", nil, nil))
	p.want(200, "it is there")(p.give("start", b, newBuilt))
	for _, f := range []string{"aside", "tries"} {
		if _, err := os.Stat(filepath.Join(p.root, "data/new/start."+f)); err == nil {
			t.Error("still there: ", f)
		}
	}
	if s := p.state(); s.NewAside || s.NewFailed {
		t.Errorf("%+v", s)
	}
	// Without a network it is 1970, and then everything is from the future
	today = func() time.Time { return time.Date(1970, 1, 2, 0, 0, 0, 0, time.UTC) }
	p.want(409, "what day it is")(p.give("start", aStart(4000000000, ""), 4000000000))
	p.want(409, "what day it is")(p.give("start", aStart(newBuilt+9, ""), newBuilt+9))
	p.want(409, "what day it is")(p.ask(p.home, "POST", "/use", nil, nil))
	today = time.Now
	p.has("data/new/start", string(b))
	p.put("data/new/start", "damaged")
	p.want(409, "is damaged")(p.ask(p.home, "POST", "/use", nil, nil))
	p.put("bin/start", "of an old kind")
	p.want(409, "does not say when it was built")(p.give("start", b, newBuilt))
}

func TestAirOthers(t *testing.T) {
	p := airPhoneOf(t, true, "")
	for _, n := range []string{"", "door.key", "../settings/door.key", "%2fdata%2fsettings%2fdoor.key", "start.sum", "new/start", "boot", "boot.img", "Start", "model.gguf", "llama-server", "sums"} {
		p.want(403, "no such file")(p.give(n, []byte("x"), newBuilt))
	}
	if r := p.record(); strings.Count(r, "not on my list") != 12 {
		t.Error(r)
	}
	for _, d := range []string{"data/new", "data/plug", "data/model"} {
		if _, err := os.Stat(filepath.Join(p.root, d)); err == nil {
			t.Error("made for nothing: ", d)
		}
	}
	// The drive, in the form that plug needs
	drive := []byte("a drive")
	p.want(200, "it is there")(p.give("plug.img", drive, 0))
	p.has("data/plug/plug.img", "a drive")
	p.has("data/plug/plug.sha256", sumOf(drive)+"  plug.img\n")
	if p.drives != 1 {
		t.Error(p.drives)
	}
	makeDrive = func() error { return errors.New("I cannot make the drive.") }
	p.want(500, "no computer can start from it: I cannot make the drive.")(p.give("plug.img", []byte("another"), 0))
	makeDrive = func() error { p.drives++; return nil }
	p.want(200, "it is there")(p.give("plug.img", drive, 0))
	// A computer on the cable has it
	for f, say := range map[string]string{"tmp/plug-on": "plug0\n", "tmp/plug-off": "", "tmp/plug.lock/pid": "77\n"} {
		p.put(f, say)
		p.want(409, "the drive of a computer")(p.give("plug.img", []byte("new"), 0))
		p.want(409, "the drive of a computer")(p.give("llama-pc-v2", []byte("new"), 0))
		p.has("data/plug/plug.img", "a drive")
		os.Remove(filepath.Join(p.root, f))
	}
	p.put("tmp/plug.lock/pid", "78\n") // that one has ended
	// The AI programs belong to the model
	p.want(409, "no language model")(p.give("llama-pc-v2", []byte("two"), 0))
	mine := strings.Repeat("b", 64) + "  llama-server\n" + strings.Repeat("c", 64) + "  small.gguf\n"
	p.put("data/model/sums", mine)
	p.want(200, "it is there")(p.give("llama-pc-v2", []byte("two"), 0))
	p.want(200, "it is there")(p.give("llama-pc-v3", []byte("three"), 0))
	p.want(200, "it is there")(p.give("llama-pc-v2", []byte("two, newer"), 0))
	p.has("data/model/sums", mine+sumOf([]byte("three"))+"  llama-pc-v3\n"+sumOf([]byte("two, newer"))+"  llama-pc-v2\n")
	p.put("data/model/small.gguf", "model")
	if m, ok := p.s.ownMind(); !ok || len(m.programs) != 2 {
		t.Errorf("%+v", m)
	}
	p.clean()
	p.has("data/settings/wifi.key", "Our House\n"+strings.Repeat("0123456789abcdef", 4)+"\n")
}

// The sender goes away in the middle, and while it sends nobody else gets in
func TestAirBreaksOff(t *testing.T) {
	was := silent
	silent = 300 * time.Millisecond
	t.Cleanup(func() { silent = was })
	p := airPhoneOf(t, true, "")
	b := aStart(newBuilt, "new")
	begin := func() *tls.Conn {
		c, err := p.dial(p.home)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(c, "PUT /part?name=start HTTP/1.1\r\nHost: phone\r\nSum: %s\r\nVersion: %d\r\nContent-Length: %d\r\n\r\n%s", sumOf(b), newBuilt, len(b), b[:50])
		for range 200 {
			if _, err := os.Stat(filepath.Join(p.root, "data/new/start"+coming)); err == nil {
				return c
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("it does not begin")
		return nil
	}
	free := func() {
		t.Helper()
		for range 300 {
			if p.s.air.one.TryLock() {
				p.s.air.one.Unlock()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("it waits for ever")
	}
	for _, how := range []string{"closed", "silent"} {
		c := begin()
		p.want(409, "another visitor")(p.ask(p.home, "GET", "/state", nil, nil))
		if how == "closed" {
			c.Close()
		}
		free()
		if c.Close(); strings.Count(p.record(), "it broke off in the middle") == 0 {
			t.Error(how, p.record())
		}
		if _, err := os.Stat(filepath.Join(p.root, "data/new/start")); err == nil {
			t.Error("half a program")
		}
		p.clean()
	}
	// And one that never says who it is keeps nobody out
	for range 5 {
		c, err := net.Dial("tcp4", p.at)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	p.state()
	// The power went while a file was on its way
	p.put("data/new/start"+coming, "half")
	newOverAir(p.root, p.s.conf, p.s.door, "")
	p.clean()
}

// A full storage is said, and what was there stays. With SMALL, a folder of a few megabytes, it is really full
func TestAirFull(t *testing.T) {
	p := airPhoneOf(t, true, "")
	b := aStart(newBuilt, "old one")
	was := freeAt
	freeAt = func(string) (int64, error) { return 1 << 30, nil }
	p.want(200, "it is there")(p.give("start", b, newBuilt))
	next := aStart(newBuilt+5, strings.Repeat("x", 6<<20))
	freeAt = func(string) (int64, error) { return 70 << 20, nil }
	p.want(507, "my storage is full: 70 MB are free, and I need 70")(p.give("start", append(next, strings.Repeat("x", 100<<10)...), newBuilt+5))
	freeAt = func(string) (int64, error) { return 0, errors.New("nobody knows") }
	p.want(500, "nobody knows")(p.give("start", next, newBuilt+5))
	lasting = func(string) error { return errors.New("the storage is not there") }
	p.want(507, "the storage is not there")(p.give("start", next, newBuilt+5))
	lasting = func(string) error { return nil }
	if os.Getenv("SMALL") != "" {
		freeAt = was
		p.want(507, "my storage is full")(p.give("start", next, newBuilt+5))
		freeAt = func(string) (int64, error) { return 1 << 30, nil } // it fills up while the file comes
		p.want(507, "my storage is full")(p.give("start", next, newBuilt+5))
		if !strings.Contains(p.record(), "that did not work: my storage is full") {
			t.Error(p.record())
		}
		var full error
		f, _ := os.Create(filepath.Join(p.root, "data/fill"))
		for one := make([]byte, 512); full == nil; {
			_, full = f.Write(one)
		}
		if f.Close(); !errors.Is(full, syscall.ENOSPC) {
			t.Fatal(full)
		}
		for range 100 { // the record has a little room at its end
			if code, say := p.give("start", next, newBuilt+5); code != 507 {
				t.Fatal(code, say)
			}
		}
		p.want(507, "I cannot write down what I do")(p.ask(p.home, "POST", "/use", nil, nil))
	}
	p.has("data/new/start", string(b))
	p.has("data/new/start.sum", fmt.Sprintf("%s %d\n", sumOf(b), newBuilt))
	p.clean()
	if os.Getenv("SMALL") == "" { // the record takes nothing: then nothing is done
		freeAt = func(string) (int64, error) { return 1 << 30, nil }
		p.s.door.record = filepath.Join(p.root, "nowhere/record.txt")
		p.want(507, "I cannot write down what I do")(p.give("start", next, newBuilt+5))
		p.want(507, "I cannot write down what I do")(p.ask(p.home, "POST", "/use", nil, nil))
		p.has("data/new/start", string(b))
	}
}

// When it may end, and when somebody still needs it
func TestAirUse(t *testing.T) {
	p := airPhoneOf(t, true, "")
	ended := 0
	was := endSelf
	endSelf = func() { ended++ }
	t.Cleanup(func() { endSelf = was })
	b := aStart(newBuilt, "new")
	p.give("start", b, newBuilt)
	if p.touched = time.Now().Add(-time.Hour); p.turn() || ended > 0 {
		t.Error("it ends, and home has not asked")
	}
	p.touched = time.Now()
	p.turn()
	p.want(200, "not yet: somebody is using me")(p.ask(p.home, "POST", "/use", nil, nil))
	s := p.s
	for name, how := range map[string][2]func(){
		"somebody is using me":             {func() { p.touched = time.Now().Add(5*time.Second - unused) }, func() { p.touched = time.Now().Add(-unused) }},
		"I am on the cable":                {func() { p.put("tmp/plug-on", "plug0\n"); s.readCable(p.root) }, func() { os.Remove(p.root + "/tmp/plug-on"); s.readCable(p.root) }},
		"I am on the cable of":             {func() { p.put("tmp/plug-off", ""); s.readCable(p.root) }, func() { os.Remove(p.root + "/tmp/plug-off"); s.readCable(p.root) }},
		"I am on the cable of a":           {func() { s.switching = time.Now() }, func() { s.switching = time.Time{} }},
		"I am on the cable of a computer":  {func() { p.put("tmp/plug.lock/pid", "77\n") }, func() { os.RemoveAll(p.root + "/tmp/plug.lock") }}, // it looks at its drive first
		"a program is being written":       {func() { s.making = &making{stop: func() {}} }, func() { s.making = nil }},
		"I am working on another":          {func() { s.copy.busy = true }, func() { s.copy.busy = false }},
		"I am working on another computer": {func() { s.fleet.hands = map[string]bool{"x": true} }, func() { s.fleet.hands = nil }},
		"I am looking for a lamp":          {func() { s.lamps.busy = "x" }, func() { s.lamps.busy = "" }},
		"I am speaking to a TV":            {func() { s.tvs.busy = "x" }, func() { s.tvs.busy = "" }},
		"somebody has asked something":     {func() { s.asking = time.Now() }, func() { s.asking = time.Time{} }},
	} {
		p.touched = time.Now().Add(-time.Hour)
		how[0]()
		if p.turn() || ended > 0 {
			t.Fatal("it ends all the same: ", name)
		}
		if n := p.state(); !strings.Contains(n.Needed, name) || !n.Wanted {
			t.Errorf("%s: %+v", name, n)
		}
		how[1]()
	}
	// The cable came in a moment ago, and the screen has not seen it
	p.touched = time.Now()
	p.turn()
	p.put("tmp/plug-on", "plug0\n")
	s.plug, s.resting = Plug{}, true
	if p.turn() || ended > 0 {
		t.Error("it leaves a computer alone")
	}
	os.Remove(p.root + "/tmp/plug-on")
	s.readCable(p.root)
	// A file is on its way
	p.s.air.one.Lock()
	if p.turn() || ended > 0 {
		t.Error("it ends, and a file is on its way")
	}
	p.s.air.one.Unlock()
	if !p.turn() || ended != 1 {
		t.Error("it does not end, though the screen rests")
	}
	if _, err := os.Stat(p.root + "/tmp/start-over"); err != nil {
		t.Error("nobody learns that it was on purpose: ", err)
	}
	if !strings.Contains(p.record(), "I end, so that the start screen from home can begin") {
		t.Error(p.record())
	}
	if _, err := p.dial(p.home); err == nil {
		t.Error("it still listens")
	}
}

// clock is a pretended time for the main loop
type clock struct {
	p   *airPhone
	now time.Time
}

func (c *clock) turns(n int, each time.Duration) (ended bool) {
	for range n {
		c.now = c.now.Add(each)
		ended = c.p.s.tendAir(c.now, c.now.Add(-time.Hour)) || ended
	}
	c.p.s.air.writes.Wait() // it writes beside the loop
	return
}

func (p *airPhone) missing(name string) {
	p.Helper()
	if _, err := os.Stat(filepath.Join(p.root, name)); err == nil {
		p.Error("there is ", name)
	}
}

// A new one proves itself by going round for some time, and the first time home must have seen it
func TestAirProven(t *testing.T) {
	b := aStart(newBuilt, "new")
	sum := sumOf(b)
	was, before := endSelf, unseen
	endSelf, unseen = func() { t.Error("it ends") }, time.Hour // see TestAirAlone for that
	t.Cleanup(func() { endSelf, unseen = was, before })
	p := airPhoneOf(t, true, sum)
	begin := func(sum string) *clock {
		if h := p.s.air.server; h != nil {
			h.Close()
		}
		p.s.air = newOverAir(p.root, p.s.conf, p.s.door, sum)
		p.s.air.built = newBuilt
		newLoopback(t, p)
		p.put("data/new/start.tries", sum+" 1\n") // as job-start does it
		os.Remove(filepath.Join(p.root, "tmp/start-lives"))
		return &clock{p, time.Now().Add(time.Hour)}
	}
	c := begin(sum)
	if say := p.s.air.says(); say != "Its programs: from home, Dec 29, 2025, on trial" {
		t.Error(say)
	}
	c.turns(5, time.Minute)   // four minutes after the first round
	c.turns(1, 4*time.Minute) // it hangs
	c.turns(4, time.Minute)
	p.missing("tmp/start-lives")
	c.turns(1, time.Minute)
	p.has("tmp/start-lives", sum+"\n")
	c.turns(3, time.Minute)
	p.missing("data/new/start.good") // home has not come
	p.has("data/new/start.tries", sum+" 1\n")
	if s := p.state(); s.Confirmed {
		t.Error("it is good before home has seen it")
	}
	dir := filepath.Join(p.root, "data/new")
	os.Chmod(dir, 0o500) // it cannot be written down
	c.turns(1, time.Second)
	os.Chmod(dir, 0o755)
	if os.Geteuid() != 0 {
		if c.turns(4, time.Minute); p.state().Confirmed {
			t.Error("it tries again at once")
		}
		c.turns(1, time.Minute)
	}
	p.has("data/new/start.good", sum+"\n")
	p.has("data/new/start.tries", sum+" 0\n")
	if s := p.state(); !s.Confirmed || p.s.air.says() != "Its programs: from home, Dec 29, 2025" {
		t.Errorf("%+v %s", s, p.s.air.says())
	}
	if n := strings.Count(p.record(), "has run for five minutes, and home has seen it"); n != 1 {
		t.Error(n, p.record())
	}
	// The next beginning, far away from home. It has to prove itself again, but not to home
	c = begin(sum)
	if say := p.s.air.says(); p.s.air.sure || say != "Its programs: from home, Dec 29, 2025" {
		t.Error("it need not prove itself any more: ", say)
	}
	c.turns(5, time.Minute)
	p.has("data/new/start.tries", sum+" 1\n")
	c.turns(1, time.Minute)
	p.has("data/new/start.tries", sum+" 0\n")
	p.has("tmp/start-lives", sum+"\n")
	if c.turns(30, time.Minute) {
		t.Error("it ends, far away from home")
	}
	if n := strings.Count(p.record(), "has run for five minutes"); n != 1 {
		t.Error("each beginning fills the record: ", n)
	}
	// Somebody uses it for a moment, and switches off. Then the screen has worked
	begin(sum)
	p.s.leave("off", "Switching off...")
	for range 100 {
		if p.s.air.mu.Lock(); p.s.air.sure {
			p.s.air.mu.Unlock()
			break
		}
		p.s.air.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	p.has("data/new/start.tries", sum+" 0\n")
	// Another one is not good because this one was
	other := strings.Repeat("a", 64)
	begin(other)
	p.s.leave("off", "Switching off...")
	p.s.air.writes.Wait()
	p.has("data/new/start.tries", other+" 1\n")
	if p.s.air.once {
		t.Error("good, like the one before")
	}
}

// Home does not look at a new one: perhaps it never could, and then nobody could replace it. It
// goes back by itself, when nobody needs it
func TestAirAlone(t *testing.T) {
	for _, updates := range []bool{true, false} {
		sum := sumOf(aStart(newBuilt, "new"))
		p := airPhoneOf(t, updates, sum)
		ended := 0
		was := endSelf
		endSelf = func() { ended++ }
		t.Cleanup(func() { endSelf = was })
		c := &clock{p, time.Now().Add(time.Hour)}
		c.turns(15, time.Minute)
		p.s.asking = c.now
		c.turns(10, time.Minute)
		if p.missing("data/new/start.aside"); ended > 0 {
			t.Fatal("too early, or somebody needs it")
		}
		p.s.asking = time.Time{}
		os.MkdirAll(filepath.Join(p.root, "data"), 0o755)
		p.put("data/new", "") // it cannot be written down, so it goes on
		if c.turns(5, time.Minute); ended > 0 {
			t.Error("it ends, and begins again")
		}
		os.Remove(filepath.Join(p.root, "data/new"))
		p.put("data/new/start.tries", sum+" 1\n")
		if !c.turns(11, time.Minute) || ended != 1 {
			t.Error("it stays: ", ended)
		}
		p.has("data/new/start.aside", sum+"\n")
		if _, err := os.Stat(p.root + "/tmp/start-over"); err != nil {
			t.Error("nobody learns that it was on purpose: ", err)
		}
		p.missing("data/new/start.good")
		p.missing("data/new/start.bad")
		if !strings.Contains(p.record(), "home has not asked for me since I began") {
			t.Error(p.record())
		}
	}
}

// It ends like when the device is switched off: what has just been pressed is written down
func TestAirEnds(t *testing.T) {
	if dir := os.Getenv("AIR_ENDS"); dir != "" {
		h, err := newShelf(dir, noRoom{})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.all.Add(context.Background(), keep.Program{Name: "Water", Text: water}, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		time.Sleep(200 * time.Millisecond) // it must be listening for the signal
		endSelf()
		t.Fatal("still there")
	}
	dir := t.TempDir()
	c := exec.Command(os.Args[0], "-test.run=^TestAirEnds$")
	c.Env = append(os.Environ(), "AIR_ENDS="+dir)
	from := time.Now()
	out, err := c.CombinedOutput()
	if s, ok := c.ProcessState.Sys().(syscall.WaitStatus); !ok || !s.Signaled() || s.Signal() != syscall.SIGTERM || time.Since(from) > 8*time.Second {
		t.Errorf("%v, after %v: %s", err, time.Since(from), out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, programFile)); !strings.Contains(string(b), "Water") {
		t.Errorf("lost: %q", b)
	}
}

func TestInHouse(t *testing.T) {
	seen := map[string]bool{}
	inHouse(func(card string) bool { seen[card] = true; return true })
	if _, _, err := inHouse(func(string) bool { return true }); err == nil {
		t.Error("on a card that it must not use")
	}
	for card := range seen {
		if i, _ := net.InterfaceByName(card); i != nil && i.Flags&net.FlagLoopback != 0 {
			t.Error("on itself")
		}
	}
}
