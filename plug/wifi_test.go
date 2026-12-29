package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/wifi"
)

func TestStickBringsWifi(t *testing.T) {
	dir := t.TempDir()
	n := network{"our home", strings.Repeat("ab", 32)}
	file := filepath.Join(dir, "wifi.next")
	for _, bad := range []string{"", "{", `{"name":"x","key":"short"}`} {
		a := newAir()
		os.WriteFile(file, []byte(bad), 0o600)
		if _, yes := a.brought(); a.bring(file) == nil || yes || a.wanted() != (network{}) {
			t.Errorf("%q was taken", bad)
		}
	}
	os.WriteFile(file, []byte(`{"name":"our home","key":"`+n.Key+`"}`), 0o600)
	a := newAir()
	if err := a.bring(file); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Fatal("the key lies around")
	}
	a.load(Own{Key: "k"}, network{"of the disk", n.Key})
	if got, yes := a.brought(); !yes || got != n || a.bring(file) != nil {
		t.Fatal(got, yes)
	}
	a.try(network{"another", n.Key}, time.Now().Add(time.Minute))
	if got, yes := a.brought(); !yes || got != n {
		t.Error("a network on trial is no proved one:", got)
	}
	if _, yes := newAir().brought(); yes {
		t.Fatal("nobody has brought anything")
	}
}

func TestAir(t *testing.T) {
	key := strings.Repeat("ab", 32)
	for _, bad := range []network{{}, {"x", "ab"}, {"", key}, {strings.Repeat("x", 33), key}, {"a\nb", key}, {"\xff", key}, {"x", strings.Repeat("zz", 32)}} {
		if bad.check() == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	a := newAir()
	var wrote network
	var refuse error
	mux := http.NewServeMux()
	now := time.Now()
	a.handle(mux, func(n network, proved bool, _ string) (bool, error) { // as hardware.join does it
		if refuse != nil {
			return false, refuse
		}
		if !proved && a.risky(n) {
			a.try(n, now.Add(longestTrial))
			return true, nil
		}
		wrote = n
		a.put("me", n)
		return false, nil
	})
	card := "wlan0" // through which home comes
	ask := func(method, body string) (int, string) {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(method, "/wifi", strings.NewReader(body))
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{Zone: card})))
		b, _ := io.ReadAll(w.Body)
		return w.Code, string(b)
	}
	if _, s := ask("GET", ""); s != "off\n" {
		t.Fatal(s)
	}
	if c, _ := ask("PUT", `{"name":"x","key":"`+key+`","more":1}`); c != 400 {
		t.Fatal("more than a name and a key", c)
	}
	home := network{"our home", key}
	if c, s := ask("PUT", `{"name":"our home","key":"`+key+`"}`); c != 200 || wrote != home {
		t.Fatal(c, s)
	}
	a.hears(home, "not joined: the password may be wrong")
	if _, s := ask("GET", ""); s != "looking\nnot joined: the password may be wrong\n" {
		t.Fatal(s)
	}
	if !a.set("wlan0", home, true) || a.set("wlan0", home, true) || !a.isUp("wlan0") {
		t.Fatal("joined")
	}
	// A look at the disk that is older than the wish does not undo it
	a.load(Own{Key: "me"}, network{})
	if a.wanted() != home {
		t.Fatal("an old look at the disk has changed the network")
	}
	// Another network: the old one does not count any more, whatever its station still
	// says. But it is written down only when home has reached this computer in it
	other := network{"another", key}
	put := `{"name":"another","key":"` + key + `"}`
	if c, s := ask("PUT", put); c != 200 || s != "on trial\n" || wrote != home {
		t.Fatal(c, s)
	}
	if a.isUp("wlan0") || a.set("wlan0", home, true) || a.hears(home, "x") {
		t.Fatal("the old network still counts")
	}
	if _, s := ask("GET", ""); s != "looking\n" || wrote != home {
		t.Fatal(s)
	}
	a.late(now.Add(time.Minute))
	if a.wanted() != other {
		t.Fatal("the trial was too short")
	}
	a.late(now.Add(time.Hour))
	if _, s := ask("GET", ""); a.wanted() != home || !strings.Contains(s, "went back") {
		t.Fatal("it did not go back", s)
	}
	a.set("wlan0", home, true)
	ask("PUT", put)
	a.hears(other, "not joined: "+wifi.WrongPassword)
	if a.late(now); a.wanted() != other {
		t.Fatal("one bad moment was enough")
	}
	a.hears(other, "not joined: "+wifi.WrongPassword)
	if a.late(now); a.wanted() != home {
		t.Fatal("it stays with a wrong password")
	}
	if _, s := ask("GET", ""); !strings.Contains(s, "did not take the key") {
		t.Fatal(s)
	}
	a.set("wlan0", home, true)
	ask("PUT", `{"name":"a wrong one","key":"`+key+`"}`) // two in a row: the good one stays the one before
	ask("PUT", put)
	if a.before != home {
		t.Fatal("the way back is lost")
	}
	if c, s := ask("PUT", put); c != 200 || s != "on trial\n" || wrote == other || a.before != home {
		t.Fatal("the same wish once more has ended the trial", s)
	}
	a.set("wlan0", other, true)
	card = "eth0" // a cable that may be gone tomorrow
	if _, s := ask("GET", ""); !strings.HasPrefix(s, onTrial+"\n") || wrote == other || !a.trial {
		t.Fatal("a question over the cable has ended the trial", s)
	}
	a.near = func(c string) bool { return c == "usb0" }
	card = "usb0" // somebody stands there with the phone
	if n, yes := a.proved("usb0"); !yes || n != other {
		t.Fatal("the phone counts")
	}
	card = "wlan0"
	if _, s := ask("GET", ""); !strings.HasPrefix(s, "joined\n") || wrote != other || a.trial {
		t.Fatal(s, "it has passed and is not written down")
	}
	a.late(now.Add(time.Hour))
	if a.wanted() != other {
		t.Fatal("it went back after it had passed")
	}
	refuse = errors.New("not now")
	if c, _ := ask("DELETE", ""); c != 409 || a.wanted() != other {
		t.Fatal("refused, but changed")
	}
	refuse = nil
	if c, _ := ask("DELETE", ""); c != 200 || a.wanted() != (network{}) {
		t.Fatal("not off")
	}
	// Another installation brings its own settings
	a.load(Own{Key: "new"}, network{"n", key})
	if a.wanted() != (network{"n", key}) {
		t.Fatal("the new installation")
	}
}

// The network lies beside what a computer keeps about itself. A first system that is
// older knows nothing of it, and writes the other one at every start.
func TestWifiOnTheDisk(t *testing.T) {
	p := &platter{b: make([]byte, 2<<20), safe: make([]byte, 2<<20), left: 1 << 30, r: rand.New(rand.NewSource(1))}
	n, other := network{"n", strings.Repeat("ab", 32)}, network{"other", strings.Repeat("cd", 32)}
	me := Own{Key: "me", Home: "h"}
	read := func(own Own) network {
		got, err := getAir(p, 0, own)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if read(me) != (network{}) {
		t.Fatal("there is none yet")
	}
	for _, x := range []network{n, other, n} {
		if err := putAir(p, 0, me, x); err != nil || read(me) != x {
			t.Fatal(err, read(me))
		}
	}
	if bytes.Contains(p.b, []byte(other.Key)) {
		t.Fatal("the key of the one before is still there")
	}
	for range 5 { // starts of an older system
		if err := putOwn(p, 0, me); err != nil {
			t.Fatal(err)
		}
	}
	if own, err := getOwn(p, 0); err != nil || own != me || read(me) != n {
		t.Fatal(own, err, "the two are in each other's way")
	}
	if read(Own{Key: "you"}) != (network{}) {
		t.Fatal("another installation takes it over")
	}
	if err := putAir(p, 0, me, network{}); err != nil || read(me) != (network{}) || bytes.Contains(p.b, []byte(n.Key)) {
		t.Fatal("switched off, but the key is still there", err)
	}
}

func TestInstallForgetsTheOneBefore(t *testing.T) {
	image := func(mb int) []byte {
		b := bytes.Repeat([]byte{7}, mb<<20)
		clear(b[:sector])
		copy(b[markAt:], mark)
		b[510], b[511] = 0x55, 0xaa
		e := b[tableAt:]
		e[0], e[4] = 0x80, 0x0c
		binary.LittleEndian.PutUint32(e[8:], firstPart)
		binary.LittleEndian.PutUint32(e[12:], uint32(len(b)/sector-firstPart))
		return b
	}
	size := int64(smallest)
	f, err := os.Create(filepath.Join(t.TempDir(), "disk"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Truncate(size)
	secret := strings.Repeat("5a", 32)
	big, small := image(9), image(4)
	me := Own{Key: "me", Home: "h"}
	if err := install(paper{f}, size, bytes.NewReader(big), int64(len(big)), me, func(d disk, keep int64) error {
		return putAir(d, keep, me, network{"n", secret})
	}); err != nil {
		t.Fatal(err)
	}
	at, err := keepsAt(f)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := getAir(f, at, me); err != nil || n.Key != secret {
		t.Fatal("the stick's Wi-Fi did not come along", n, err)
	}
	if err := install(paper{f}, size, bytes.NewReader(small), int64(len(small)), Own{Key: "you", Home: "h2"}); err != nil {
		t.Fatal(err)
	}
	all := make([]byte, 64<<20)
	f.ReadAt(all, 0)
	if bytes.Contains(all, []byte(secret)) || bytes.Contains(all, []byte(`"me"`)) {
		t.Fatal("the next owner finds the key of the one before")
	}
}

func TestTried(t *testing.T) {
	a, one, two := newAir(), network{"one", strings.Repeat("1", 64)}, network{"two", strings.Repeat("2", 64)}
	a.forNow(one)
	a.try(two, time.Now().Add(time.Hour))
	if joined, over, _ := a.tried(two); joined || over {
		t.Error("before it has joined", joined, over)
	}
	a.set("wlan0", two, true)
	if joined, over, _ := a.tried(two); !joined || over {
		t.Error("when it has joined", joined, over)
	}
	a.put("x", two) // home has asked here
	if joined, over, _ := a.tried(two); !joined || over {
		t.Error("when home was here", joined, over)
	}
	a.forNow(one)
	a.try(two, time.Now().Add(time.Hour))
	for range 2 {
		a.hears(two, wifi.WrongPassword)
	}
	a.late(time.Now())
	if joined, over, why := a.tried(two); joined || !over || !strings.Contains(why, wifi.WrongPassword) || a.wanted() != one {
		t.Error("a wrong password", joined, over, why)
	}
	a.try(two, time.Now().Add(time.Hour))
	if a.stop(); a.wanted() != one {
		t.Error("it does not go back")
	}
	if n, ok := a.brought(); !ok || n != one {
		t.Error("an installation would not take it along")
	}
}
