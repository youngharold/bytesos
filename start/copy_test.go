// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/door"
)

// blank is a computer on the cable that BytesOS can go on
type blank struct {
	mu    sync.Mutex
	key   ed25519.PrivateKey
	at    string
	own   string // of the code
	disks []aDisk
	asked url.Values // for the disk
	got   []byte
	say   func(http.ResponseWriter) // instead of the usual answer
	cards []map[string]string
	air   []string // what it says about the Wi-Fi, one after the other
	wifi  string   // what it got
	cpu   string
	early int               // so often it cannot take the AI yet
	parts map[string][]byte // that have come
	work  string
	is    string                                            // what it says about its AI
	free  int                                               // MB
	odd   func(w http.ResponseWriter, r *http.Request) bool // answers in place of it
}

const newName = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func newBlank(t *testing.T, phone ed25519.PublicKey) *blank {
	t.Helper()
	k, err := door.Load(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp6", "[::1]:0")
	if err != nil {
		t.Skip("no IPv6 here")
	}
	o := &blank{key: k, at: l.Addr().String(), disks: []aDisk{
		{ID: "7-x", Name: "sda", Model: "HGST HTS545050", GB: 500, Kind: "hard disk", Contents: "Windows 7", End: "K2LF", Fits: true},
		{ID: "8-x", Name: "sdb", Model: "Samsung 850", GB: 120, Kind: "SSD", Health: "failing", Why: "It has 40 bad places.", Fits: true},
		{ID: "9-x", Name: "sdc", Model: "Stick", GB: 8, Kind: "memory card"}}}
	conf, err := door.Config(k, door.Known(door.Name(phone)))
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{TLSConfig: conf, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		o.mu.Lock()
		defer o.mu.Unlock()
		if what := r.URL.Path; what != "/hello" && what != "/meet" && r.Header.Get(door.Hand) == "" {
			t.Error("the computer takes this for its home:", r.Method, what)
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /hello":
			io.WriteString(w, "BytesOS\n")
		case "GET /meet":
			if n := r.URL.Query().Get("number"); n != "" {
				io.WriteString(w, o.own)
				return
			}
			o.own = door.Random()
			io.WriteString(w, door.Commit(door.Public(k), phone, o.own))
		case "GET /report":
			w.Write(o.report())
		case "GET /file":
			if r.URL.Query().Get("path") == "/proc/meminfo" {
				fmt.Fprintf(w, "MemTotal: 2048000 kB\nMemFree: 1 kB\nMemAvailable: %d kB\n", o.free<<10)
				return
			}
			io.WriteString(w, o.cpu)
		case "GET /part", "PUT /part":
			sum := r.URL.Query().Get("sum")
			if o.odd != nil && o.odd(w, r) {
				return
			}
			if o.early > 0 {
				o.early--
				http.Error(w, "BytesOS has to be on its disk first", http.StatusTooEarly)
			} else if r.Method == "PUT" {
				o.parts[sum], _ = io.ReadAll(r.Body)
			} else if o.parts[sum] == nil {
				http.NotFound(w, r)
			}
		case "PUT /work":
			b, _ := io.ReadAll(r.Body)
			o.work = r.URL.Query().Get("name") + " " + string(b)
			if o.is == "" {
				io.WriteString(w, "it works, also after the computer starts again\n")
			} else {
				io.WriteString(w, "it works, but only until the computer starts again: the disk is full\n")
			}
		case "GET /work":
			if o.is == "" {
				io.WriteString(w, `{"name":"ai","runs":true,"ready":true,"starts":1,"kept":true}`)
			} else {
				io.WriteString(w, o.is)
			}
		case "GET /disks":
			json.NewEncoder(w).Encode(o.disks)
		case "PUT /disk":
			b, _ := io.ReadAll(r.Body)
			if o.asked, o.got = r.URL.Query(), b; o.say != nil {
				o.say(w)
				return
			}
			io.WriteString(w, newName+"\n")
		case "PUT /wifi":
			b, _ := io.ReadAll(r.Body)
			o.wifi = r.URL.Query().Get("home") + " " + string(b)
			if len(o.air) == 0 {
				http.Error(w, "BytesOS is not installed there", http.StatusConflict)
				return
			}
			if o.air[0] == "cut" { // it has the key, and nobody hears its answer
				panic(http.ErrAbortHandler)
			}
			io.WriteString(w, "written down\n")
		case "GET /wifi":
			if h := r.URL.Query().Get("home"); !strings.HasPrefix(o.wifi, h+" ") || h == "" {
				http.Error(w, "the BytesOS on its disk obeys another home", http.StatusConflict)
				return
			}
			if o.air[0] == "gone" {
				panic(http.ErrAbortHandler)
			}
			io.WriteString(w, o.air[0])
			if len(o.air) > 1 {
				o.air = o.air[1:]
			}
		default:
			http.NotFound(w, r)
		}
	})}
	go s.ServeTLS(l, "", "")
	t.Cleanup(func() { s.Close() })
	return o
}

func (o *blank) report() []byte {
	b, _ := json.Marshal(map[string]any{"maker": "Dell", "model": "Latitude E6400", "disks_locked": true, "cores": 2, "memory_mb": 2000, "network": o.cards, "disks": o.disks, "rows": [][2]string{{"Computer", "Dell Latitude E6400, 2009"}, {"Processor", "Intel Core 2 Duo P8400"}, {"Memory", "4 GB"}, {"Disk", "500 GB hard disk, Windows 7"}}})
	return b
}

// copyPhone has this computer on its cable. home may be nobody.
func copyPhone(t *testing.T, home string) (*Screen, *blank, []byte) {
	t.Helper()
	s := lockable(t)
	w, err := newWay(s.root, home)
	if err != nil {
		t.Fatal(err)
	}
	o := newBlank(t, door.Public(w.key))
	if err := w.knock(o.at); err != nil {
		t.Fatal(err)
	}
	image := make([]byte, 300_000)
	copy(image, "a drive")
	os.MkdirAll(s.root+"/data/plug", 0o755)
	if err := os.WriteFile(s.drive(), image, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := readComputer(strings.NewReader(string(o.report())))
	if err != nil {
		t.Fatal(err)
	}
	s.door, s.computer = w, c
	s.plug = Plug{Ready: true, Card: "plug0", Power: true}
	s.now = time.Now()
	old := command
	t.Cleanup(func() { command = old })
	command = func(string, ...string) {}
	s.open(visit{page: "plug"})
	return s, o, image
}

func (s *Screen) press(t *testing.T, c *canvas, say string) {
	t.Helper()
	s.draw(c)
	for _, p := range s.places {
		if p.say == say || say == "row" && p.rect.y > 235 {
			p.do(s)
			s.now = time.Now()
			s.draw(c)
			return
		}
	}
	t.Fatalf("there is no %q on the page %s", say, s.at().page)
}

func (s *Screen) comes(t *testing.T) {
	t.Helper()
	for begun := s.copy.busy; ; { // while it copies, until that is done
		select {
		case f := <-s.help.later:
			f(s)
		case <-time.After(20 * time.Second):
			t.Fatal("nothing comes")
		}
		if !begun || !s.copy.busy {
			return
		}
	}
}

// newWords are all that the page says
func newWords(s *Screen, c *canvas) string {
	var all []string
	at := map[string]int{}
	c.heard = func(t string, x, _ int) {
		all = append(all, t)
		at[t] = x
	}
	s.draw(c)
	c.heard = nil
	for _, p := range s.places { // what stands on a button must not touch its frame
		if x, ok := at[p.say]; ok && p.say != "" && x >= p.rect.x-200 && x < p.rect.x+10 {
			panic(fmt.Sprintf("%q is too wide for its button of %d", p.say, p.rect.w))
		}
	}
	return strings.Join(all, " ")
}

func homeKey(t *testing.T) string {
	k, _ := door.Load(filepath.Join(t.TempDir(), "home"))
	return door.Name(door.Public(k))
}

func TestCopyItself(t *testing.T) {
	home := homeKey(t)
	for _, obeys := range []string{home, ""} {
		s, o, image := copyPhone(t, obeys)
		c, _ := newCanvas(2560, 1440, topLeft)
		picture(t, s, c, "copy-plug")
		said := make(chan string, 9)
		command = func(n string, a ...string) { said <- n + " " + strings.Join(a, " ") }
		s.press(t, c, "Put BytesOS on it")
		if s.at().page != "copy" {
			t.Fatal(s.at().page)
		}
		s.comes(t)
		if len(s.copy.disks) != 2 {
			t.Fatalf("%+v", s.copy)
		}
		picture(t, s, c, "copy-disks")
		s.press(t, c, "row")
		s.press(t, c, "Yes, erase it")
		if s.copy.busy {
			t.Fatal("the yes counts in the first second")
		}
		picture(t, s, c, "copy-ask")
		s.copy.at = time.Now().Add(-2 * time.Second)
		s.press(t, c, "Yes, erase it")
		if !s.copy.busy {
			t.Fatal("nothing happens")
		}
		picture(t, s, c, "copy-busy")
		s.comes(t)
		if !s.copy.done || s.copy.say != "" {
			t.Fatalf("%+v", s.copy)
		}
		if string(o.got) != string(image) {
			t.Error("another drive arrives")
		}
		sum := sha256.Sum256(image)
		want := obeys
		if want == "" {
			want = door.Name(door.Public(s.door.key))
		}
		for k, v := range map[string]string{"disk": "sda", "id": "7-x", "home": want, "image": "300000", "image-sum": hex.EncodeToString(sum[:])} {
			if o.asked.Get(k) != v {
				t.Errorf("%s is %q, not %q", k, o.asked.Get(k), v)
			}
		}
		if got := <-said; got != "plug off" {
			t.Errorf("it must be no drive any more, so that the computer goes on alone: %s", got)
		}
		b, _ := os.ReadFile(s.door.record)
		for _, x := range []string{"a person said YES here to the disk 500 GB hard disk, HGST HTS545050 (sda), on it Windows 7", "BytesOS is on it now, as " + newName} {
			if !strings.Contains(string(b), x) {
				t.Errorf("the record does not say %q: %s", x, b)
			}
		}
		all, err := s.readMine()
		if err != nil || len(all) != 1 || all[0].Name != newName || all[0].Label != "Dell Latitude E6400" {
			t.Errorf("%+v %v", all, err)
		}
		// The new system answers in the house already while the old one still runs
		says := func(led bool) bool {
			s.fleet.seen = map[string]sight{newName: {"x", &Computer{led: led}, true}}
			before := newWords(s, c)
			s.fleet.seen = nil
			return strings.Contains(before, "needs me no more")
		}
		if says(true) || !says(false) {
			t.Error("the proof counts too early, or not at all")
		}
		// Another computer comes onto the cable
		who := s.copy.who
		s.computer, s.plug.Card, s.copy.who = &Computer{label: "Another one", fits: true}, "plug0", "somebody else"
		s.door.mu.Lock()
		s.door.computer = "the next one"
		s.door.mu.Unlock()
		s.way = []visit{{page: "home"}, {page: "plug"}}
		if s.draw(c); offered(s, "BytesOS is on it") || !offered(s, "Put BytesOS on it") {
			t.Error("it takes the next computer for this one")
		}
		s.copy.who = who
		s.open(visit{page: "copy"})
		// Its own USB comes back only when it hangs on nothing any more
		s.plug.Card, s.plug.Off, s.computer = "", true, nil
		s.tendCopy(true)
		s.draw(c)
		if offered(s, "You are off") {
			t.Error("the computer would get the cable of this device itself")
		}
		picture(t, s, c, "copy-done")
		s.plug.Power, s.loose = false, true
		picture(t, s, c, "copy-off")
		s.press(t, c, "You are off")
		if got := <-said; got != "plug home" || s.at().page != "plug" || s.copy.done {
			t.Error(got, s.at().page, s.copy)
		}
	}
}

func TestCopyGoesWrong(t *testing.T) {
	c, _ := newCanvas(2560, 1440, topLeft)
	begin := func(t *testing.T) (*Screen, *blank) {
		s, o, _ := copyPhone(t, "")
		s.beginCopy()
		s.comes(t)
		s.press(t, c, "row")
		s.copy.at = time.Now().Add(-2 * time.Second)
		return s, o
	}
	t.Run("another disk", func(t *testing.T) {
		s, o := begin(t)
		o.mu.Lock()
		o.disks[0].Contents = "Linux" // the ID is the same, and what is on it is not
		o.mu.Unlock()
		s.press(t, c, "Yes, erase it")
		s.comes(t)
		if o.got != nil || s.copy.done || !strings.Contains(s.copy.say, "Nothing was written") {
			t.Errorf("%+v", s.copy)
		}
		picture(t, s, c, "copy-wrong")
		s.press(t, c, "Go back")
		if s.at().page != "plug" || s.copy.say != "" {
			t.Error(s.at().page, s.copy)
		}
	})
	t.Run("another computer", func(t *testing.T) {
		s, o := begin(t)
		two := newBlank(t, door.Public(s.door.key))
		if err := s.door.knock(two.at); err != nil {
			t.Fatal(err)
		}
		s.press(t, c, "Yes, erase it")
		s.comes(t)
		if o.got != nil || two.got != nil || s.copy.done {
			t.Errorf("%+v", s.copy)
		}
	})
	t.Run("it cannot be written down", func(t *testing.T) {
		s, o := begin(t)
		s.door.record = "/nowhere/record.txt"
		s.press(t, c, "Yes, erase it")
		s.comes(t)
		if o.got != nil || s.copy.done {
			t.Errorf("%+v", s.copy)
		}
	})
	t.Run("the drive is damaged", func(t *testing.T) {
		s, o := begin(t)
		os.WriteFile(strings.TrimSuffix(s.drive(), ".img")+".sha256", []byte(strings.Repeat("a", 64)+"  plug.img\n"), 0o644)
		s.press(t, c, "Yes, erase it")
		s.comes(t)
		if o.got != nil || s.copy.done || !strings.Contains(s.copy.say, "damaged") {
			t.Errorf("%+v", s.copy)
		}
	})
	t.Run("a name that is taken", func(t *testing.T) {
		s, _ := begin(t)
		s.remember(mine{Name: newName, Label: "Kitchen", Since: 1, Cards: []string{"02:00:00:00:00:01"}})
		s.press(t, c, "Yes, erase it")
		s.comes(t)
		if m := s.our(newName); s.copy.done || m.Label != "Kitchen" || len(m.Cards) != 1 {
			t.Errorf("%+v %+v", s.copy, m)
		}
	})
	t.Run("the list is broken", func(t *testing.T) {
		s, _ := begin(t)
		os.WriteFile(s.mineFile(), []byte("{"), 0o600)
		s.press(t, c, "Yes, erase it")
		s.comes(t)
		if say := newWords(s, c); !s.copy.done || strings.Contains(say, "I say so here") || !strings.Contains(say, "could not write it into my list") {
			t.Errorf("%+v %s", s.copy, say)
		}
	})
	t.Run("two of a kind", func(t *testing.T) {
		s, o, _ := copyPhone(t, "")
		o.disks[1] = o.disks[0]
		o.disks[1].Name, o.disks[1].ID, o.disks[1].End = "sdb", "8-x", "M7QT"
		s.beginCopy()
		s.comes(t)
		picture(t, s, c, "copy-twins")
		var all []string
		for i := range 2 {
			s.copy.asked, s.copy.at = &s.copy.disks[i], time.Now()
			all = append(all, newWords(s, c))
		}
		if all[0] == all[1] || !strings.Contains(all[1], "M7QT") {
			t.Error(all)
		}
	})
	t.Run("it has it already", func(t *testing.T) {
		s, _, _ := copyPhone(t, "")
		s.beginCopy()
		s.comes(t)
		for on, want := range map[string]string{"BytesOS": "it forgets its home", "Windows": "save them first", "BytesOS, Windows": "save them first"} {
			s.copy.disks[0].Contents = on
			s.copy.asked, s.copy.at = &s.copy.disks[0], time.Now()
			if say := newWords(s, c); !strings.Contains(say, want) || !strings.Contains(say, "On it now: "+on+".") {
				t.Error(on, say)
			}
			if on == "BytesOS" {
				picture(t, s, c, "copy-again")
			}
		}
	})
	for name, say := range map[string]func(http.ResponseWriter){
		"it says no":         func(w http.ResponseWriter) { http.Error(w, "the disk gives back something else", 500) },
		"a strange name":     func(w http.ResponseWriter) { io.WriteString(w, "me\n") },
		"it dies":            func(w http.ResponseWriter) { panic(http.ErrAbortHandler) },
		"it sends us around": func(w http.ResponseWriter) { w.Header().Set("Location", "https://192.0.2.1/"); w.WriteHeader(302) },
	} {
		t.Run(name, func(t *testing.T) {
			s, o := begin(t)
			said := false
			command = func(string, ...string) { said = true }
			o.say = say
			s.press(t, c, "Yes, erase it")
			s.comes(t)
			all, _ := s.readMine()
			if s.copy.done || s.copy.busy || s.copy.say == "" || len(all) > 0 || said {
				t.Errorf("%+v %v", s.copy, all)
			}
			b, _ := os.ReadFile(s.door.record)
			if !strings.Contains(string(b), "BytesOS did not get onto it") {
				t.Errorf("%s", b)
			}
		})
	}
	t.Run("the plug ends", func(t *testing.T) {
		s, o := begin(t)
		wait := make(chan bool)
		o.say = func(w http.ResponseWriter) { <-wait }
		s.press(t, c, "Yes, erase it")
		time.Sleep(200 * time.Millisecond)
		s.tendCopy(true)
		s.comes(t)
		close(wait)
		if s.copy.done || s.copy.say == "" {
			t.Errorf("%+v", s.copy)
		}
	})
}

// Without a home there is no door for one, and everything else works
func TestNoHome(t *testing.T) {
	s, _, _ := copyPhone(t, "")
	c, _ := newCanvas(2560, 1440, topLeft)
	s.draw(c)
	for _, p := range s.places {
		if strings.Contains(p.say, "home") {
			t.Error("it offers", p.say)
		}
	}
	code, who, _ := s.door.state()
	if code != "" || who == "" {
		t.Error(code, who)
	}
	if err := s.door.open("127.0.0.1:0", who); err == nil {
		t.Error("the door opens for nobody")
	}
	if !offered(s, "Its screen") || !can(s, "copy") {
		t.Error("something is missing")
	}
	s.computer.fits = false
	if s.draw(c); offered(s, "Put BytesOS on it") || can(s, "copy") {
		t.Error("it is offered for a computer without a disk for it")
	}
}

// Nothing lies where the yes will be, or on something else
func TestCopyPlaces(t *testing.T) {
	for _, tall := range []bool{false, true} {
		s, o, _ := copyPhone(t, homeKey(t))
		for i := range 20 {
			o.disks = append(o.disks, aDisk{ID: fmt.Sprint(i), Name: fmt.Sprint("sd", i), Model: "One more with quite a long name of its own", GB: 1000, Kind: "SSD", Fits: true})
		}
		s.computer.Rows = append(s.computer.Rows, s.computer.Rows...)
		s.computer.Rows = append(s.computer.Rows, s.computer.Rows...)
		c, _ := newCanvas(2560, 1440, topLeft)
		if tall {
			c, _ = newCanvas(1440, 2560, upright)
		}
		apart := func(what string) {
			for i, a := range s.places {
				for _, b := range s.places[:i] {
					if a.rect.x < b.rect.x+b.rect.w && b.rect.x < a.rect.x+a.rect.w && a.rect.y < b.rect.y+b.rect.h && b.rect.y < a.rect.y+a.rect.h {
						t.Errorf("%s, tall %v: %q %v lies on %q %v", what, tall, a.say, a.rect, b.say, b.rect)
					}
				}
			}
		}
		s.draw(c)
		apart("plug")
		s.press(t, c, "Put BytesOS on it")
		s.comes(t)
		s.draw(c)
		apart("disks")
		rows := append([]place(nil), s.places...)
		if !tall {
			picture(t, s, c, "copy-many")
		}
		s.press(t, c, "row")
		apart("ask")
		for _, p := range s.places {
			if p.say != "Yes, erase it" {
				continue
			}
			for _, r := range rows {
				if r.rect.y+r.rect.h > p.rect.y && r.rect.y < p.rect.y+p.rect.h && r.rect.x < p.rect.x+p.rect.w {
					t.Errorf("a disk lies where the yes will be: %v %v", r.rect, p.rect)
				}
			}
		}
	}
}
