// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/door"
)

func aName(n byte) string {
	b := make([]byte, 32)
	b[0] = n
	return base64.RawURLEncoding.EncodeToString(b)
}

// ourPhone has these computers. Those with a door answer in the house.
func ourPhone(t *testing.T) (*Screen, map[string][]string) {
	t.Helper()
	s := lockable(t)
	w, err := newWay(s.root, "")
	if err != nil {
		t.Fatal(err)
	}
	s.door, s.now = w, time.Now()
	found := map[string][]string{}
	old, oldShout := seekOurs, shout
	t.Cleanup(func() { seekOurs, shout = old, oldShout })
	seekOurs = func(_, _, q string, _ []string, _ time.Duration) map[string][]string {
		if q != door.Question(door.Public(w.key)) {
			t.Error("it asks for somebody else:", q)
		}
		return found
	}
	shout = func(string, string, []string) int { t.Error("it calls"); return 0 }
	return s, found
}

// oneOfOurs is a computer that only lets this phone in
func oneOfOurs(t *testing.T, phone ed25519.PublicKey, off func(http.ResponseWriter)) (name, at string) {
	t.Helper()
	o := &blank{}
	return oneThat(t, phone, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /report":
			w.Write(o.report())
		case "PUT /off":
			if r.URL.RawQuery != "" {
				w.Header().Set("Asked", r.URL.RawQuery)
			}
			off(w)
		default:
			t.Error("it asks for", r.Method, r.URL)
		}
	})
}

// oneThat answers like this, and only to this phone
func oneThat(t *testing.T, phone ed25519.PublicKey, h http.HandlerFunc) (name, at string) {
	t.Helper()
	k, _ := door.Load(filepath.Join(t.TempDir(), "k"))
	conf, _ := door.Config(k, door.Known(door.Name(phone)))
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 here")
	}
	s := &http.Server{TLSConfig: conf, Handler: h}
	go s.ServeTLS(l, "", "")
	t.Cleanup(func() { s.Close() })
	return door.Name(door.Public(k)), l.Addr().String()
}

func (s *Screen) asksAll(t *testing.T) {
	t.Helper()
	s.fleet.asked = time.Time{}
	if s.tendOurs(); !s.fleet.asking {
		t.Fatal("it does not ask")
	}
	s.comes(t)
	s.now = time.Now()
}

func TestOurs(t *testing.T) {
	s, found := ourPhone(t)
	c, _ := newCanvas(2560, 1440, topLeft)
	if can(s, "ours") {
		t.Error("offered without any")
	}
	s.open(visit{page: "ours"})
	picture(t, s, c, "ours-none")
	if s.tendOurs(); s.fleet.asking {
		t.Error("it looks for nobody")
	}
	went := false
	name, at := oneOfOurs(t, door.Public(s.door.key), func(w http.ResponseWriter) {
		went = true
		io.WriteString(w, "02:00:00:00:00:01\nnonsense\n02:00:00:00:00:02")
	})
	day := time.Date(2026, 12, 29, 12, 0, 0, 0, time.Local).Unix()
	for _, m := range []mine{{Name: aName(1), Label: "HP Compaq 8200", Since: day - 90000}, {Name: aName(2), Label: "Lenovo ThinkPad T420", Since: day - 80000, Off: true, Cards: []string{"02:00:00:00:00:09"}}, {Name: name, Label: "Dell Latitude E6400", Since: day}} {
		if err := s.remember(m); err != nil {
			t.Fatal(err)
		}
	}
	if !can(s, "ours") {
		t.Error("not offered")
	}
	picture(t, s, c, "ours-first")
	found[name], found[aName(1)] = []string{"[::1]:1", at}, []string{at} // somebody else was faster with its name, and the second one has another key than it should have
	s.asksAll(t)
	if len(s.fleet.seen) != 1 || s.fleet.seen[name].is == nil {
		t.Fatalf("%+v", s.fleet.seen)
	}
	picture(t, s, c, "ours")
	s.press(t, c, "Dell Latitude E6400")
	picture(t, s, c, "our")
	s.press(t, c, "Switch it off")
	picture(t, s, c, "our-sure")
	s.press(t, c, "No, leave it")
	if went {
		t.Fatal("it went off")
	}
	s.press(t, c, "Switch it off")
	s.press(t, c, "Yes, switch it off")
	s.comes(t)
	if !went || !s.our(name).Off || !slices.Equal(s.our(name).Cards, []string{"02:00:00:00:00:01", "02:00:00:00:00:02"}) {
		t.Errorf("%+v", s.our(name))
	}
	if b, _ := os.ReadFile(s.door.record); !strings.Contains(string(b), "switches off Dell Latitude E6400") {
		t.Errorf("%s", b)
	}
	s.asksAll(t) // it still answers
	if say, _ := s.how(*s.our(name)); say != "goes off" || !s.our(name).Off {
		t.Error(say)
	}
	delete(found, name)
	s.asksAll(t)
	if say, _ := s.how(*s.our(name)); say != "off" {
		t.Error(say)
	}
	s.draw(c)
	picture(t, s, c, "our-off")
	calls := make(chan []string, 9)
	shout = func(_, _ string, cards []string) int { calls <- cards; return 1 }
	s.press(t, c, "Call it awake")
	if got := <-calls; len(got) != 2 {
		t.Error(got)
	}
	picture(t, s, c, "our-call")
	if offered(s, "Call it awake") {
		t.Error("it calls already")
	}
	s.asksAll(t)
	<-calls // once more, as long as it does not answer
	s.fleet.called[name] = time.Now().Add(-mostCalling)
	s.asksAll(t)
	if len(calls) > 0 {
		t.Error("it calls for ever")
	}
	if s.draw(c); !offered(s, "Call it awake") {
		t.Error("nobody can try again")
	}
	picture(t, s, c, "our-late")
	found[name] = []string{at}
	s.fleet.called[name] = time.Now()
	s.asksAll(t)
	if say, _ := s.how(*s.our(name)); say != "here" || s.our(name).Off || len(s.fleet.called) > 0 {
		t.Error(say, s.our(name))
	}
	// It is taken off the list only after a question
	s.back()
	s.press(t, c, "HP Compaq 8200")
	s.press(t, c, "Take it off the list")
	picture(t, s, c, "our-forget")
	s.press(t, c, "Yes, take it off")
	all, err := s.readMine()
	if err != nil || len(all) != 2 || s.at().page != "ours" {
		t.Error(all, err, s.at().page)
	}
}

func TestOursGoesWrong(t *testing.T) {
	s, found := ourPhone(t)
	c, _ := newCanvas(2560, 1440, topLeft)
	name, at := oneOfOurs(t, door.Public(s.door.key), func(w http.ResponseWriter) {
		http.Error(w, "it gives somebody a copy of the files just now", http.StatusConflict)
	})
	s.remember(mine{Name: name, Label: "Dell", Since: 1})
	found[name] = []string{at}
	s.open(visit{page: "our", check: name})
	s.asksAll(t)
	s.press(t, c, "Switch it off")
	s.press(t, c, "Yes, switch it off")
	s.comes(t)
	if s.draw(c); s.our(name).Off || s.fleet.says(name).say != "It says: it gives somebody a copy of the files just now." || len(s.fleet.goes) > 0 {
		t.Errorf("%q %+v", s.fleet.says(name).say, s.our(name))
	}
	picture(t, s, c, "our-no")
	s.door.record = "/nowhere/record.txt"
	s.switchOurs(name, "/off")
	s.comes(t)
	if s.fleet.says(name).say != "It did not go off." {
		t.Error(s.fleet.says(name).say)
	}
	// Only its button could start it again: that is one more question
	s.door.record = filepath.Join(t.TempDir(), "record.txt")
	asked := ""
	name, at = oneOfOurs(t, door.Public(s.door.key), func(w http.ResponseWriter) {
		if asked = w.Header().Get("Asked"); asked == "" {
			http.Error(w, "only its button", http.StatusPreconditionRequired)
		}
	})
	s.remember(mine{Name: name, Label: "Lenovo", Since: 2})
	found[name] = []string{at}
	s.way = []visit{{page: "ours"}, {page: "our", check: name}}
	s.asksAll(t)
	s.press(t, c, "Switch it off")
	s.press(t, c, "Yes, switch it off")
	s.comes(t)
	picture(t, s, c, "our-anyway")
	if s.our(name).Off {
		t.Error("it is not off")
	}
	s.press(t, c, "Switch it off anyway")
	s.comes(t)
	if asked != "anyway=yes" || !s.our(name).Off || len(s.our(name).Cards) > 0 {
		t.Errorf("%q %+v", asked, s.our(name))
	}
	// Nobody asks while nobody looks
	s.fleet.asked = time.Time{}
	for _, p := range []string{"home", "plug", "copy"} {
		s.way = []visit{{page: p}}
		if s.tendOurs(); s.fleet.asking {
			t.Error("it asks on the page", p)
		}
	}
	s.way = []visit{{page: "ours"}}
	s.resting = true
	if s.tendOurs(); s.fleet.asking {
		t.Error("it asks while the screen is dark")
	}
	s.resting = false
	// A list that cannot be read is not written over
	bad := []byte("{half")
	os.WriteFile(s.mineFile(), bad, 0o600)
	s.fleet = fleet{}
	if err := s.remember(mine{Name: aName(1), Label: "x"}); err == nil {
		t.Error("it writes over a list that it cannot read")
	}
	if b, _ := os.ReadFile(s.mineFile()); string(b) != string(bad) {
		t.Errorf("%s", b)
	}
	s.draw(c)
	// Names that are none, and what somebody may have written into a label
	os.WriteFile(s.mineFile(), []byte(`[{"name":"x","label":"a"},{"name":"`+aName(3)+`","label":"b\u001b[31m"}]`), 0o600)
	s.fleet = fleet{}
	if all := s.ours(); len(all) != 1 || strings.Contains(all[0].Label, "\x1b") {
		t.Errorf("%+v", all)
	}
}

// The same computer gets BytesOS once more, or an adapter moves: no line goes away by itself
func TestOursAgain(t *testing.T) {
	s, _ := ourPhone(t)
	s.remember(mine{Name: aName(1), Label: "Old", Since: 5, Cards: []string{"02:00:00:00:00:01"}})
	s.remember(mine{Name: aName(2), Label: "Other", Since: 6, Cards: []string{"02:00:00:00:00:02"}})
	s.remember(mine{Name: aName(3), Label: "New", Since: 7})
	s.sawOurs(map[string]sight{aName(3): {"[fe80::ff:fe00:1%3]:4244", &Computer{}, true}}, time.Now())
	all, err := s.readMine()
	if err != nil || len(all) != 3 || !all[0].Moved || len(all[0].Cards) > 0 || all[1].Moved || !slices.Equal(all[1].Cards, []string{"02:00:00:00:00:02"}) || !slices.Equal(all[2].Cards, []string{"02:00:00:00:00:01"}) {
		t.Errorf("%+v %v", all, err)
	}
	c, _ := newCanvas(2560, 1440, topLeft)
	s.fleet.asked = time.Now()
	s.open(visit{page: "our", check: aName(1)})
	picture(t, s, c, "our-moved")
	// An adapter goes back to the computer where it was before
	s.sawOurs(map[string]sight{aName(1): {"[fe80::ff:fe00:1%3]:4244", &Computer{}, true}}, time.Now())
	if a, b := s.our(aName(1)), s.our(aName(3)); a.Moved || len(a.Cards) != 1 || !b.Moved || len(b.Cards) != 0 {
		t.Errorf("%+v %+v", a, b)
	}
	for i := range 300 {
		s.remember(mine{Name: aName(byte(i)), Label: fmt.Sprint(i), Since: 9})
	}
	if all, _ = s.readMine(); len(all) != mostMine {
		t.Error(len(all))
	}
	for at, want := range map[string]string{"[fe80::5054:ff:fe12:3456%5]:4244": "52:54:00:12:34:56", "[fe80::1%5]:4244": "", "[2001:db8::5054:ff:fe12:3456]:4244": "", "192.0.2.1:4244": "", "x": ""} {
		if got := cardOf(at); got != want {
			t.Error(at, got)
		}
	}
}

func TestOurList(t *testing.T) {
	s, _ := ourPhone(t)
	for i := range 23 {
		s.remember(mine{Name: aName(byte(i + 1)), Label: fmt.Sprintf("Computer %d with a name that is much too long for a line of this screen, so it must be cut", i), Since: int64(i) * 86400})
	}
	s.open(visit{page: "ours"})
	for _, tall := range []bool{false, true} {
		c, _ := newCanvas(2560, 1440, topLeft)
		if tall {
			c, _ = newCanvas(1440, 2560, upright)
		}
		seen := map[string]bool{}
		for range 9 {
			s.draw(c)
			for _, p := range s.places {
				if strings.HasPrefix(p.say, "Computer") {
					seen[p.say] = true
				}
				if p.rect.y+p.rect.h > c.h {
					t.Error("below the edge:", p.say)
				}
			}
			s.press(t, c, "More")
		}
		if len(seen) != 23 {
			t.Error("only", len(seen))
		}
	}
}

// The house's own network gets IPv6 only when there is somebody to look for, and takes no advice
func TestHouseCards(t *testing.T) {
	root := t.TempDir()
	all, _ := net.Interfaces()
	for _, i := range all {
		d := filepath.Join(root, "proc/sys/net/ipv6/conf", i.Name)
		os.MkdirAll(d, 0o755)
		os.WriteFile(d+"/disable_ipv6", []byte("1\n"), 0o644)
	}
	got := houseCards(root, "")
	for _, i := range all {
		d := filepath.Join(root, "proc/sys/net/ipv6/conf", i.Name)
		off, _ := os.ReadFile(d + "/disable_ipv6")
		ra, _ := os.ReadFile(d + "/accept_ra")
		if in := slices.ContainsFunc(got, func(o net.Interface) bool { return o.Name == i.Name }); in && (string(off) != "0" || string(ra) != "0") {
			t.Errorf("%s: %q %q", i.Name, off, ra)
		}
		if i.Flags&net.FlagLoopback != 0 && string(off) != "1\n" {
			t.Error("it changes", i.Name)
		}
	}
	if len(got) > 0 {
		if two := houseCards(root, got[0].Name); slices.ContainsFunc(two, func(o net.Interface) bool { return o.Name == got[0].Name }) {
			t.Error("the cable of a computer is not the house")
		}
	}
}

// An address that somebody else has, or that never comes, is not waited for again and again
func TestCardWithoutAddress(t *testing.T) {
	root := t.TempDir()
	some, _ := net.Interfaces()
	list := ""
	for _, i := range some {
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() == nil {
				list += fmt.Sprintf("%x 02 40 20 88 %s\n", []byte(n.IP), i.Name)
			}
		}
	}
	if list == "" {
		t.Skip("no IPv6 here")
	}
	os.MkdirAll(filepath.Join(root, "proc/net"), 0o755)
	name := filepath.Join(root, "proc/net/if_inet6")
	os.WriteFile(name, []byte(list), 0o644)
	defer inVain.Clear()
	inVain.Clear()
	began := time.Now()
	if all := houseCards(root, ""); len(all) > 0 || time.Since(began) > time.Second {
		t.Error("refused: ", all, time.Since(began))
	}
	os.WriteFile(name, []byte(strings.ReplaceAll(list, " 88 ", " c0 ")), 0o644)
	if len(houseCards(root, "")) > 0 {
		t.Error("it is still being tried out")
	}
	began = time.Now()
	if all := houseCards(root, ""); len(all) > 0 || time.Since(began) > time.Second {
		t.Error("it waits each time: ", time.Since(began))
	}
	os.WriteFile(name, []byte(strings.ReplaceAll(list, " 88 ", " 80 ")), 0o644)
	if len(houseCards(root, "")) != len(houseCards(t.TempDir(), "")) {
		t.Error("a good one is not taken")
	}
}

// A computer that obeys this device goes over to the home of the house, and only once
func TestGiveHome(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	for name, x := range map[string]struct {
		home, obeys string
		code        int
		button      bool
		says        string
	}{
		"fine":        {"H", "yes", 200, true, "My home has it now"},
		"older":       {"H", "yes", 404, true, "My home has not got it"},
		"not ours":    {"H", "", 200, false, ""},
		"has no home": {"", "yes", 200, false, ""},
	} {
		s, found := ourPhone(t)
		if x.home != "" {
			s.door.home = aName(77)
		}
		got := ""
		n, at := oneThat(t, door.Public(s.door.key), func(w http.ResponseWriter, r *http.Request) {
			if x.obeys != "" {
				w.Header().Set(door.Obeys, x.obeys)
			}
			if r.URL.Path == "/report" {
				w.Write((&blank{}).report())
				return
			}
			got = r.Method + " " + r.URL.String()
			w.WriteHeader(x.code)
		})
		s.remember(mine{Name: n, Label: "Kitchen laptop"})
		found[n] = []string{at}
		s.way = []visit{{page: "home"}, {page: "ours"}, {page: "our", check: n}}
		s.tendOurs()
		s.asksAll(t)
		if p := newWords(s, c); strings.Contains(p, "Give it to my home") != x.button || !strings.Contains(p, "Switch it off") {
			t.Error(name, p)
		}
		if !x.button {
			continue
		}
		if dir := os.Getenv("PICTURES"); dir != "" && name == "fine" {
			save(t, c, filepath.Join(dir, "home-1.png"))
			u, _ := newCanvas(1440, 2560, upright)
			s.draw(u)
			save(t, u, filepath.Join(dir, "home-4.png"))
		}
		s.press(t, c, "Give it to my home")
		if p := newWords(s, c); !strings.Contains(p, "everything on it") || got != "" {
			t.Error(name, p, got)
		}
		if dir := os.Getenv("PICTURES"); dir != "" && name == "fine" {
			save(t, c, filepath.Join(dir, "home-2.png"))
		}
		s.press(t, c, "Yes, my home gets it")
		(<-s.later())(s)
		p := newWords(s, c)
		if dir := os.Getenv("PICTURES"); dir != "" && name == "fine" {
			save(t, c, filepath.Join(dir, "home-3.png"))
		}
		if !strings.Contains(p, x.says) || got != "PUT /owner?home="+aName(77)+"&phone="+door.Name(door.Public(s.door.key)) || strings.Contains(p, "Give it to my home") == (x.code == 200) {
			t.Error(name, got, p)
		}
		if b, _ := os.ReadFile(s.door.record); !strings.Contains(string(b), "over to home, "+aName(77)) {
			t.Error(name, ": the record: ", string(b))
		}
	}
}

// The answer can get lost while the computer goes over, and a look from before can come in after it
func TestGiveHomeLost(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	s, found := ourPhone(t)
	s.door.home = aName(77)
	const button, has, hasNot, open = "Give it to my home", "My home has it now", "My home has not got it", "I do not know yet"
	var mu sync.Mutex
	obeys, gone, takes := true, false, true
	n, at := oneThat(t, door.Public(s.door.key), func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == "PUT" && takes {
			obeys = false
		}
		if gone || r.Method == "PUT" {
			panic(http.ErrAbortHandler) // the line is cut
		}
		if obeys {
			w.Header().Set(door.Obeys, "yes")
		}
		w.Write((&blank{}).report())
	})
	other, there := oneThat(t, door.Public(s.door.key), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(door.Obeys, "yes")
		w.Write((&blank{}).report())
	})
	s.remember(mine{Name: n, Label: "Kitchen laptop"})
	s.remember(mine{Name: other, Label: "Office computer"})
	found[n], found[other] = []string{at}, []string{there}
	look := func() {
		t.Helper()
		s.fleet.asked = time.Time{}
		s.tendOurs()
		(<-s.later())(s)
	}
	page := func(name string) string {
		s.way = []visit{{page: "home"}, {page: "ours"}, {page: "our", check: name}}
		return newWords(s, c)
	}
	shows := func(what, name string, want ...string) {
		t.Helper()
		p := page(name)
		for _, w := range []string{button, has, hasNot, open, "I hand it over"} {
			if strings.Contains(p, w) != slices.Contains(want, w) {
				t.Errorf("%s: %q in %s", what, w, p)
			}
		}
	}
	page(n)
	look()
	shows("before", n, button)
	before := maps.Clone(s.fleet.seen)
	began := time.Now()

	// Its answer is lost, and then it says itself that it has gone over
	s.giveHome(n)
	shows("on its way", n, "I hand it over")
	s.giveHome(n) // pressed twice
	(<-s.later())(s)
	shows("the answer is lost", n, has)
	shows("another one", other, button)
	s.sawOurs(before, began)
	shows("a look from before", n, has)
	page(n)
	look()
	shows("a new look", n, has)
	if len(s.later()) > 0 {
		t.Error("the second press did something")
	}

	// It is home's, comes back to this device, and does not change hands
	mu.Lock()
	obeys, takes = true, false
	mu.Unlock()
	look()
	s.fleet.words = nil
	shows("it is mine again", n, button)
	s.giveHome(n)
	(<-s.later())(s)
	shows("it says no", n, hasNot, button)

	// No answer at all, until the next look, however it went
	for _, went := range []bool{true, false} {
		mu.Lock()
		obeys, gone, takes = true, false, went
		mu.Unlock()
		page(n)
		look()
		mu.Lock()
		gone = true
		mu.Unlock()
		began := time.Now()
		s.giveHome(n)
		(<-s.later())(s)
		shows("nobody knows", n, open)
		shows("nobody knows, on another page", other, button)
		s.sawOurs(maps.Clone(before), began)
		shows("a look from before says nothing", n, open)
		mu.Lock()
		gone = false
		mu.Unlock()
		page(n)
		look()
		if went {
			shows("it went over", n, has)
		} else {
			shows("it did not", n, hasNot, button)
		}
	}
	if s.door.home = "not a name"; strings.Contains(page(n), button) {
		t.Error("a home that is none")
	}
}

func TestApart(t *testing.T) {
	long := strings.Repeat("ä", 60)
	cut := string([]rune(long)[:36])
	s := &Screen{root: t.TempDir()}
	os.MkdirAll(s.root+"/data/settings", 0o755)
	list := func() (l []string) {
		for _, m := range s.ours() {
			l = append(l, m.Label)
		}
		return
	}
	id := byte(0)
	add := func(label, called, other string) {
		t.Helper()
		id++
		if c, o, err := s.adds(mine{Name: aName(id), Label: label}); err != nil || c != called || o != other {
			t.Errorf("%q is called %q and the other one %q, not %q and %q, %v", label, c, o, called, other, err)
		}
	}
	add("Dell", "Dell", "")
	add("Dell 755", "Dell 755", "") // another model, whatever it is called
	add(" dell", "dell 2", "dell 1")
	add("Dell", "Dell 3", "")
	add(long, long, "")
	add(long, cut+" 2", cut+" 1")
	s.forgetMine(aName(1))
	s.fleet = fleet{} // as after a new start
	add("dell", "dell 4", "")
	add("", "", "")
	add("dell 2", "dell 2 1", "") // a model that is really called so
	id = 2
	add("Dell", "dell 2", "") // the same one again
	if l := list(); !slices.Equal(l, []string{"Dell 755", "dell 2", "Dell 3", cut + " 1", cut + " 2", "dell 4", "", "dell 2 1"}) {
		t.Errorf("%q", l)
	}
	for i, l := range labelled(s.ours()) {
		if strings.Contains(l, "(") && s.ours()[i].Label != "" {
			t.Errorf("%q does not mean one of them", l)
		}
	}
	// Nothing changes when it cannot be written, or when the list cannot be read
	b, _ := os.ReadFile(s.mineFile())
	os.WriteFile(s.mineFile(), []byte("{"), 0o600)
	s.fleet = fleet{}
	if _, _, err := s.adds(mine{Name: aName(40), Label: "Dell 755"}); err == nil {
		t.Error("it is written over a list that cannot be read")
	}
	os.WriteFile(s.mineFile(), b, 0o600)
	s.ours()
	os.RemoveAll(s.root)
	if _, _, err := s.adds(mine{Name: aName(40), Label: "Dell 755"}); err == nil || slices.Contains(list(), "Dell 755 1") {
		t.Error("the names have changed, but not in the storage:", list(), err)
	}
}

// The screen can be there before the storage, and then nothing is known of the computers yet
func TestLateStorage(t *testing.T) {
	s, _ := ourPhone(t)
	s.writeMine([]mine{{Name: aName(1), Label: "Dell"}, {Name: aName(2), Label: "HP"}})
	os.WriteFile(filepath.Join(s.root, ownButtons), []byte(`[{"name":"Night","do":["stop HP","rest"]}]`), 0o600)
	s.fleet, s.buttons = fleet{}, buttons{}
	os.Rename(s.root+"/data", s.root+"/later")
	s.every()
	s.readButtons()
	if _, _, err := s.adds(mine{Name: aName(3), Label: "Acer"}); err == nil {
		t.Error("it is on a list that is not there")
	}
	os.RemoveAll(s.root + "/data")
	os.Rename(s.root+"/later", s.root+"/data")
	s.every()
	s.readButtons()
	if b := s.keptAs("Night"); b == nil || b.Do[0] != "stop "+aName(2)+" HP" {
		t.Error("the button", b)
	}
	if _, _, err := s.adds(mine{Name: aName(3), Label: "Acer"}); err != nil {
		t.Error(err)
	}
	s.fleet = fleet{}
	if n := len(s.ours()); n != 3 {
		t.Error(n, "computers are left")
	}
	s.offers = []string{"stop HP", "rest"}
	if s.forgetMine(aName(2)); s.offers != nil {
		t.Error("an offer for the one that has gone is still there")
	}
}

// A button of the owner means that one computer, whatever happens to the names
func TestButtonMeansOne(t *testing.T) {
	s, _ := ourPhone(t)
	s.writeMine(nil)
	add := func(id byte, label string) {
		s.adds(mine{Name: aName(id), Label: label, Cards: []string{"52:54:00:00:00:0" + string('0'+id)}})
	}
	means := func(name string) (all []string) { // the keys of those that a press on it would reach
		list, _ := s.lookUp(s.keptAs(name).Do)
		for _, a := range list {
			if a.does != nil && a.keep != "" {
				all = append(all, a.keep)
			}
		}
		return
	}
	keep := func(name string, offers ...string) {
		t.Helper()
		s.way, s.offers = []visit{{page: "home"}, {page: "ask"}}, offers
		list, _, _ := s.together()
		o := &atOnce{ended: time.Now()}
		for _, a := range list {
			o.steps = append(o.steps, step{act: a})
		}
		s.once = o
		s.open(visit{page: "words", group: "button"})
		s.buttonTyped(name)
		s.once = nil
		if s.keptAs(name) == nil {
			t.Fatal("no button", name, len(list))
		}
	}
	add(1, "Dell")
	keep("Night", "stop Dell", "rest")
	add(2, "Dell")
	keep("Second", "stop Dell 2", "wake Dell 2")
	check := func(when string, night, second []string) {
		t.Helper()
		for i := range 2 { // also as after a new start
			if a, b := means("Night"), means("Second"); !slices.Equal(a, night) || !slices.Equal(b, second) {
				t.Errorf("%s, %d: %q %q", when, i, a, b)
			}
			s.buttons, s.fleet = buttons{}, fleet{}
			s.readButtons()
		}
	}
	one, two := []string{"stop " + aName(1)}, []string{"stop " + aName(2), "wake " + aName(2)}
	check("two of them", one, two)
	s.forgetMine(aName(1))
	check("the first one has gone", nil, two)
	s.forgetMine(aName(2))
	add(3, "Dell")
	add(4, "Dell 2")
	add(5, "Dell")
	check("others have these names now", nil, nil)
	if w := titles(s.every(), s.keptAs("Night").Do); !strings.Contains(w, "Stop Dell") || strings.Contains(w, aName(1)[:8]) {
		t.Error("what has gone is called", w)
	}
	// Buttons from before have only names
	s.writeMine([]mine{{Name: aName(6), Label: "HP"}})
	os.WriteFile(filepath.Join(s.root, ownButtons), []byte(`[{"name":"Night","do":["stop HP","rest"]},{"name":"Second","do":["stop Acer","rest"]}]`), 0o600)
	s.buttons, s.fleet = buttons{}, fleet{}
	s.readButtons()
	add(7, "Acer")
	add(8, "HP")
	check("old buttons", []string{"stop " + aName(6)}, nil)
	s.forgetMine(aName(6))
	s.forgetMine(aName(8))
	add(9, "HP")
	check("old buttons, and another HP", nil, nil)
}

// With two of one model, a wish that does not say which means neither
func TestWhichDell(t *testing.T) {
	s, _ := ourPhone(t)
	s.writeMine(nil)
	s.adds(mine{Name: aName(1), Label: "Dell"})
	if _, ok := s.find("stop Dell"); !ok {
		t.Error("the only one cannot be switched off")
	}
	s.adds(mine{Name: aName(2), Label: "Dell"})
	for do, want := range map[string]bool{"stop Dell": false, "switch off Dell": false, "stop Dell 1": true, "stop Dell 2": true} {
		if a, ok := s.find(do); ok != want {
			t.Errorf("%q: %v %q", do, ok, a.title)
		}
	}
	freezer := &bulb{Name: "Freezer", Plug: true}
	for asked, want := range map[string]bool{"the freezer off": true, "the freezer off at 2": false, "the Dell and the freezer off": true} {
		if got := mentions(asked, freezer, true, false, []*bulb{freezer}, s.otherNames()...); got != want {
			t.Errorf("%q: %v", asked, got)
		}
	}
	c, _ := newCanvas(1440, 2560, topLeft)
	s.way = []visit{{page: "home"}, {page: "plug"}, {page: "copy"}}
	for name, k := range map[string]copying{
		"two":  {who: "x", name: aName(2), done: true, label: "Dell", called: "Dell 2", other: "Dell 1", joined: "joined", minded: "yes"},
		"many": {who: "x", name: aName(2), done: true, label: "Dell", called: "Dell 3"},
		"one":  {who: "x", name: aName(2), done: true, label: "Dell", called: "Dell"},
	} {
		s.copy = k
		if w := newWords(s, c); strings.Contains(w, `"Dell 1" from now on`) != (name == "two") || strings.Contains(w, "I know more of this kind") != (name == "many") {
			t.Error(name, w)
		}
		picture(t, s, c, "done-"+name)
	}
}
