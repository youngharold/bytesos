package main

import (
	"errors"
	"io"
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
	a.load(Own{Key: "k", Wifi: "of the disk", WifiKey: n.Key})
	if got, yes := a.brought(); !yes || got != n || a.bring(file) != nil {
		t.Fatal(got, yes)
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
	a.handle(mux, func(n network, proved bool) (bool, error) { // as hardware.join does it
		if refuse != nil {
			return false, refuse
		}
		if !proved && n.Name != "" && a.works() {
			a.try(n, now.Add(longestTrial))
			return true, nil
		}
		wrote = n
		a.put("me", n)
		return false, nil
	})
	ask := func(method, body string) (int, string) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, "/wifi", strings.NewReader(body)))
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
	a.load(Own{Key: "me"})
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
	a.set("wlan0", other, true)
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
	a.load(Own{Key: "new", Wifi: "n", WifiKey: key})
	if a.wanted() != (network{"n", key}) {
		t.Fatal("the new installation")
	}
}
