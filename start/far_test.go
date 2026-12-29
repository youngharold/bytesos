// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func tapOn(t *testing.T, s *Screen, c *canvas, say string) {
	t.Helper()
	s.draw(c)
	for _, p := range s.places {
		if p.say == say {
			p.do(s)
			s.draw(c)
			return
		}
	}
	t.Fatalf("nothing says %q on the page %q", say, s.at().page)
}

// picture is for somebody to look at, lying and upright
func picture(t *testing.T, s *Screen, c *canvas, name string) {
	dir := os.Getenv("PICTURES")
	if dir == "" {
		return
	}
	for _, turn := range []string{"", "-tall"} {
		cv := c
		if turn != "" {
			cv, _ = newCanvas(1440, 2560, upright)
		}
		s.draw(cv)
		f, err := os.Create(filepath.Join(dir, name+turn+".png"))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, cv.picture())
		f.Close()
	}
	s.draw(c)
}

func write(s *Screen, c *canvas, keys ...string) {
	for _, k := range keys {
		s.typeKey(k)
		s.draw(c)
	}
}

// From nothing to the screen of another computer, with a finger
func TestFar(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	s := withOffers(t)
	s.root = t.TempDir()
	os.MkdirAll(s.root+"/data/settings", 0o755)
	s.recall()
	s.way = []visit{{page: "home"}, {page: "views"}}
	picture(t, s, c, "far-none")
	tapOn(t, s, c, "Add a computer")
	picture(t, s, c, "far-new")
	tapOn(t, s, c, "Show it")
	if s.at().page != "far" || s.draft.say == "" {
		t.Error("it takes a computer without an address")
	}
	tapOn(t, s, c, "Address")
	write(s, c, "1", "0", ".", "0", ".", "0", ".", "9", "Signs", ":", "Letters", "5", "9", "0", "1", "Done")
	tapOn(t, s, c, "Password")
	write(s, c, "ABC", "G", "e", "Signs", "%", "Letters", "h", "Space")
	picture(t, s, c, "far-word")
	if s.canHear() {
		t.Error("nobody shall say a password aloud")
	}
	write(s, c, "Done")
	if d := s.draft; d.Address != "10.0.0.9:5901" || d.Password != "Ge%h " || s.at().page != "far" {
		t.Fatalf("%+v", d)
	}
	picture(t, s, c, "far-full")
	tapOn(t, s, c, "Show it")
	name := "10.0.0.9:5901"
	if v := s.at(); v.page != "view" || v.check != name || s.draft != nil {
		t.Fatalf("%+v", s.way)
	}
	if i, err := os.Stat(filepath.Join(s.root, ownScreens)); err != nil || i.Mode().Perm() != 0o600 {
		t.Error("others can read the file with the password:", err)
	}
	s.leaveOn(visit{page: "view", check: name})

	// after a restart it is there again, and what is in the settings comes first
	s2 := withOffers(t)
	s2.root, s2.conf.Screens = s.root, []Far{{Name: "Desk", Address: "d"}}
	s2.way = []visit{{page: "home"}}
	s2.recall()
	if len(s2.conf.Screens) != 2 || !s2.keptView() || s2.at().page != "view" {
		t.Fatalf("%+v %+v", s2.conf.Screens, s2.way)
	}
	s2.way = []visit{{page: "home"}, {page: "views"}}
	picture(t, s2, c, "far-list")
	s2.draw(c)
	if slices.ContainsFunc(s2.places, func(p place) bool { return p.say == "Change Desk" }) {
		t.Error("what is in the settings cannot be changed here")
	}
	tapOn(t, s2, c, "Change "+name)
	tapOn(t, s2, c, "What I call it")
	write(s2, c, "d", "e", "s", "k", "Done")
	tapOn(t, s2, c, "Show it")
	if f := s2.conf.far("desk 2"); f == nil || f.Password != "Ge%h " || s2.keep.check != "desk 2" || s2.conf.far(name) != nil {
		t.Fatalf("%+v %+v", s2.conf.Screens, s2.keep)
	}

	// a password that nobody has finished must not become a question
	s2.way = []visit{{page: "home"}, {page: "views"}}
	tapOn(t, s2, c, "Change desk 2")
	tapOn(t, s2, c, "Password")
	write(s2, c, "x")
	s2.back()
	s2.way = []visit{{page: "home"}, {page: "ask"}}
	s2.draw(c)
	if s2.typed != "" || s2.draft != nil {
		t.Errorf("left over: %q, %+v", s2.typed, s2.draft)
	}
	if s2.conf.far("desk 2").Password != "Ge%h " {
		t.Error("the password has changed")
	}

	s2.sealed(name, "aa")
	s2.way = []visit{{page: "home"}, {page: "views"}}
	tapOn(t, s2, c, "Change desk 2")
	tapOn(t, s2, c, "Take it away")
	if s2.conf.far("desk 2") == nil {
		t.Fatal("it is gone without a question")
	}
	tapOn(t, s2, c, "Yes, take it away")
	var left []Far
	b, _ := os.ReadFile(filepath.Join(s2.root, ownScreens))
	seals, _ := s2.readSeals()
	if json.Unmarshal(b, &left); len(left) != 0 || len(s2.conf.Screens) != 1 || s2.keptView() || s2.at().page != "views" || len(seals) != 0 || strings.Contains(string(b), "Ge%h") {
		t.Errorf("%s %+v %+v", b, s2.conf.Screens, s2.keep)
	}
}

// A file that somebody has broken takes nothing else with it
func TestFarBroken(t *testing.T) {
	for _, b := range []string{"", "x", "{}", `[{"name":"","address":"a"},{"name":"Good","address":"g"},{"name":"good","address":"h"}]`} {
		s := withOffers(t)
		s.root = t.TempDir()
		os.MkdirAll(s.root+"/data/settings", 0o755)
		os.WriteFile(filepath.Join(s.root, ownScreens), []byte(b), 0o600)
		s.recall()
		if want := min(2, len(b)/10); len(s.conf.Screens) != want {
			t.Errorf("%q: %+v", b, s.conf.Screens)
		}
	}
}

func inFile(t *testing.T, s *Screen) (all string) {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(s.root, ownScreens))
	if err != nil {
		return "nothing"
	}
	var f []Far
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	for _, f := range f {
		all += f.Name + "=" + f.Address + " "
	}
	return strings.TrimSpace(all)
}

// Whatever comes first, no computer that was in the file is lost
func TestFarLate(t *testing.T) {
	const attic = `[{"name":"Attic","address":"10.0.0.5","password":"x"}]`
	begin := func(file string, there bool) *Screen {
		s := withOffers(t)
		s.root = t.TempDir()
		s.way = []visit{{page: "home"}, {page: "views"}}
		if there {
			os.MkdirAll(filepath.Join(s.root, kept), 0o755)
			os.WriteFile(filepath.Join(s.root, ownScreens), []byte(file), 0o600)
		}
		return s
	}
	add := func(s *Screen, name, address string) {
		s.addFar(Far{Name: name, Address: address, Password: "p"})
		s.saveFar()
	}
	want := func(what string, s *Screen, all string) {
		t.Helper()
		if got := inFile(t, s); got != all {
			t.Errorf("%s: %s", what, got)
		}
	}

	s := begin(attic, true) // somebody is faster than the first look at the storage
	add(s, "New", "10.0.0.6")
	want("added at once", s, "New=10.0.0.6 Attic=10.0.0.5")
	if s.conf.far("Attic") == nil {
		t.Error("the attic is not in the list")
	}

	s = begin("", false) // the storage comes later
	add(s, "New", "10.0.0.6")
	if !s.farFile.lost {
		t.Error("nobody is told that it is not written down")
	}
	c, _ := newCanvas(1440, 2560, topLeft)
	s.way = []visit{{page: "home"}, {page: "views"}}
	picture(t, s, c, "far-lost")
	os.MkdirAll(filepath.Join(s.root, kept), 0o755)
	os.WriteFile(filepath.Join(s.root, ownScreens), []byte(attic), 0o600)
	s.recall()
	want("the storage came later", s, "New=10.0.0.6 Attic=10.0.0.5")
	if s.farFile.lost {
		t.Error("it is written down now")
	}

	s = begin(attic, true) // something was kept on before
	s.leaveOn(visit{page: "view", check: "Desk"})
	if s.recall(); s.conf.far("Attic") == nil {
		t.Error("something was kept on, and the list is not read any more")
	}

	s = begin(`[{"name":"Desk","address":"10.0.0.5"},{"name":"Odd","address":""},{"name":"Attic","address":"10.0.0.7"}]`, true)
	s.conf.Screens = []Far{{Name: "Desk", Address: "10.0.0.1"}} // the settings have one of that name now
	s.recall()
	if f := s.conf.far("Desk 2"); f == nil || f.Address != "10.0.0.5" || len(s.conf.Screens) != 3 {
		t.Errorf("%+v", s.conf.Screens)
	}
	add(s, "New", "10.0.0.6")
	want("one name twice, and one without an address", s, "Odd= Desk 2=10.0.0.5 Attic=10.0.0.7 New=10.0.0.6")

	s = begin(`[{"name":"Attic","addr`, true) // damaged: somebody may still read the password out of it
	s.recall()
	add(s, "New", "10.0.0.6")
	want("damaged", s, "New=10.0.0.6")
	if b, _ := os.ReadFile(filepath.Join(s.root, ownScreens+".damaged")); !strings.Contains(string(b), "Attic") {
		t.Error("the damaged one is gone")
	}
}

// Two entries can lead to the same computer
func TestFarSeals(t *testing.T) {
	s := withOffers(t)
	s.root = t.TempDir()
	os.MkdirAll(filepath.Join(s.root, kept), 0o755)
	s.conf.Screens = []Far{{Name: "Desk", Address: "10.0.0.5"}}
	s.recall()
	s.sealed("10.0.0.5", "aa")
	remove := func(name string) string {
		s.way = []visit{{page: "home"}, {page: "views"}}
		s.changeFar(name)
		s.removeFar()
		all, _ := s.readSeals()
		return all["10.0.0.5"]
	}
	s.addFar(Far{Name: "Two", Address: "10.0.0.5"})
	s.saveFar()
	if remove("Two") != "aa" {
		t.Error("the certificate of the other one is forgotten")
	}
	s.conf.Screens = nil
	s.addFar(Far{Name: "Two", Address: "10.0.0.5"})
	s.saveFar()
	if remove("Two") != "" {
		t.Error("the certificate of nobody is still there")
	}
}

// A stored password can be changed, but nobody can read a letter of it
func TestFarSecret(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	see := func(word string, keys ...string) []uint32 {
		s := withOffers(t)
		s.root, s.now = t.TempDir(), time.Unix(1e9, 0)
		s.conf.Screens = []Far{{Name: "A", Address: "a", Password: word, own: true}}
		s.signs, s.big = true, true
		s.changeFar("A")
		tapOn(t, s, c, "Password")
		if s.signs || s.big {
			t.Error("the keys are still those of the line before")
		}
		write(s, c, keys...)
		s.draw(c)
		picture(t, s, c, "far-secret")
		return slices.Clone(c.pix)
	}
	if !slices.Equal(see("abc"), see("abx")) || !slices.Equal(see("abc", "Del"), see("axc", "Del")) {
		t.Error("a letter of the stored one can be read")
	}
	if slices.Equal(see("abc", "f"), see("abc", "g")) {
		t.Error("the letter that was typed just now cannot be read")
	}
	if !slices.Equal(see("abc", "f", "g", "Del"), see("abc", "h", "g", "Del")) {
		t.Error("after Del the letter before can be read")
	}
}
