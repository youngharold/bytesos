// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"bytesos/view"
)

// Another computer whose screen can be seen, typed on this device. The ones in the settings are
// not touched by that: these have a file of their own.

const ownScreens = kept + "/screens.json"

// draft is one while somebody writes it down
type draft struct {
	Far
	old  string // what it was called before, or nothing for a new one
	sure bool   // the question whether to take it away is there
	say  string // what is wrong with it
}

// farFile is what this program knows about that file
type farFile struct {
	read bool  // the storage can be there later than the screen
	odd  []Far // what stands there and cannot be used, for whoever wrote it there
	lost bool  // the last change is not in it
}

// readScreens reads them once. What somebody has added before that is kept as well.
func (s *Screen) readScreens() {
	if s.farFile.read {
		return
	}
	name := filepath.Join(s.root, ownScreens)
	if _, err := os.Stat(filepath.Dir(name)); err != nil {
		return
	}
	var all []Far
	b, err := os.ReadFile(name)
	if err == nil {
		if err = json.Unmarshal(b, &all); err != nil { // the next change must not wipe out what may still be saved
			os.Rename(name, name+".damaged")
		}
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Print("the screens of other computers: ", err)
	}
	s.farFile.read = true
	mine := slices.ContainsFunc(s.conf.Screens, func(f Far) bool { return f.own })
	for _, f := range all {
		f.own = true
		if f.Name != "" { // the settings may have one of that name since then
			f.Name = s.conf.freeName(f.Name)
		}
		if more := append(slices.Clone(s.conf.Screens), f); farReady(more) == nil {
			s.conf.Screens = more
		} else {
			s.farFile.odd = append(s.farFile.odd, f)
		}
	}
	if mine {
		s.writeScreens()
	}
}

func (s *Screen) writeScreens() {
	s.farFile.lost = true
	if s.readScreens(); !s.farFile.read { // then it is written when the storage is there
		return
	}
	all := slices.Clone(s.farFile.odd)
	for _, f := range s.conf.Screens {
		if f.own {
			all = append(all, f)
		}
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err == nil {
		err = writeSafely(filepath.Join(s.root, ownScreens), append(b, '\n'))
	}
	if s.farFile.lost = err != nil; err != nil {
		log.Print("the screens of other computers: ", err)
	}
}

// freeName is this name, or with a number when another one is called so
func (c *Config) freeName(name string) string {
	free := name
	for n := 2; strings.EqualFold(free, theCable) || slices.ContainsFunc(c.Screens, func(f Far) bool { return strings.EqualFold(f.Name, free) }); n++ {
		free = fmt.Sprint(name, " ", n)
	}
	return free
}

func (s *Screen) addFar(f Far) {
	s.draft = &draft{Far: f}
	s.open(visit{page: "far"})
}

const seekAgain = 20 * time.Second

// tendNear asks the network who is there, as long as somebody looks at the list
func (s *Screen) tendNear() {
	if s.nears == nil || s.seeking || s.resting || s.at().page != "views" || time.Since(s.sought) < seekAgain {
		return
	}
	s.seeking = true
	go func(to chan<- []view.Near) { to <- view.Find(context.Background(), 2*time.Second) }(s.nears)
}

// nearby says whether that has changed something
func (s *Screen) nearby(all []view.Near) bool {
	s.seeking, s.sought = false, time.Now()
	for i := range all {
		all[i].Name = plain.Replace(all[i].Name)
	}
	same := slices.Equal(all, s.around)
	s.around = all
	return !same
}

// unknown are those that are not in the list yet
func (s *Screen) unknown() (all []view.Near) {
	place := func(a string) string { return strings.ToLower(strings.TrimSuffix(a, ":"+view.Port)) }
	for _, n := range s.around {
		if !slices.ContainsFunc(s.conf.Screens, func(f Far) bool {
			return place(f.Address) == place(n.Address) || strings.EqualFold(f.Name, n.Name)
		}) {
			all = append(all, n)
		}
	}
	return
}

func (s *Screen) changeFar(name string) {
	if f := s.conf.far(name); f != nil && f.own {
		s.draft = &draft{Far: *f, old: name}
		if f.Name == f.Address { // it has none
			s.draft.Name = ""
		}
		s.open(visit{page: "far"})
	}
}

// letGo ends the connection to it, so that the next one is made with what is right now
func (s *Screen) letGo(name string) {
	if s.window != nil && s.window.far.Name == name {
		s.window.end()
		s.window = nil
	}
}

func (s *Screen) saveFar() {
	d := s.draft
	d.Address = strings.TrimSpace(d.Address)
	if d.Address == "" || strings.ContainsAny(d.Address, " /") {
		d.say = "It needs an address, like 192.168.1.30."
		return
	}
	if d.Name == "" {
		d.Name = d.Address
	}
	all := slices.DeleteFunc(slices.Clone(s.conf.Screens), func(f Far) bool { return f.Name == d.old })
	d.Name = (&Config{Screens: all}).freeName(d.Name)
	d.own = true
	if all = append(all, d.Far); farReady(all) != nil {
		return
	}
	s.letGo(d.old)
	s.conf.Screens = all
	s.writeScreens()
	if s.keep.page == "view" && s.keep.check == d.old && d.old != "" {
		s.leaveOn(visit{page: "view", check: d.Name})
	}
	s.draft = nil
	s.way = []visit{{page: "home"}, {page: "views"}, {page: "view", check: d.Name}}
}

func (s *Screen) removeFar() {
	d := s.draft
	s.letGo(d.old)
	was := s.conf.far(d.old)
	s.conf.Screens = slices.DeleteFunc(slices.Clone(s.conf.Screens), func(f Far) bool { return f.Name == d.old })
	if was != nil && !slices.ContainsFunc(s.conf.Screens, func(f Far) bool { return f.Address == was.Address }) { // another entry may lead there, too
		s.sealed(was.Address, "")
	}
	s.writeScreens()
	if s.keep.page == "view" && s.keep.check == d.old {
		s.leaveOn(visit{})
	}
	s.draft = nil
	s.back()
}

// The lines of it: how each is called, where it goes, and what stands there when it is empty
var farLines = []struct{ id, name, hint string }{
	{"address", "Address", "like 192.168.1.30"},
	{"password", "Password", "none"},
	{"user", "User", "only for a Mac or others that ask"},
	{"name", "What I call it", "its address"},
}

func (d *draft) line(id string) *string {
	switch id {
	case "address":
		return &d.Address
	case "password":
		return &d.Password
	case "user":
		return &d.User
	}
	return &d.Name
}

func dots(s string) string { return strings.Repeat("*", utf8.RuneCountInString(s)) }

func (s *Screen) farPage(c *canvas) {
	d := s.draft
	if d == nil {
		s.head(c, "Another computer", "", grey)
		return
	}
	title := "Another computer"
	if d.old != "" {
		title = d.old
	}
	y := s.head(c, title, "", grey) + 20
	high := min(170, (c.h-y-margin-200)/(len(farLines)+1))
	for _, l := range farLines {
		r := rect{margin, y, c.w - 2*margin, high}
		s.touchable(c, r, func(s *Screen) {
			s.typed, s.typing, s.signs, s.big, s.readable = *d.line(l.id), true, false, false, false
			if l.id == "password" { // what is stored can be changed here, and not read
				s.typed = ""
			}
			d.sure, d.say = false, ""
			s.open(visit{page: "words", group: "far", check: l.id})
		})
		s.places[len(s.places)-1].say = l.name
		say, k := *d.line(l.id), white
		if l.id == "password" {
			say = dots(say)
		}
		if say == "" {
			say, k = l.hint, grey
		}
		x := c.text("body", r.x+20, y+high/2+20, grey, l.name)
		c.right("body", r.x+r.w-20, y+high/2+20, k, c.cut("body", say, r.x+r.w-x-100))
		c.fill(rect{r.x, y + high - 2, r.w, 2}, faint)
		y += high
	}
	say, k := "The other computer has to let people see its screen, with VNC.", grey
	if d.say != "" {
		say, k = d.say, paint["slow"]
	} else if d.sure {
		say = "Then I forget its address and its password."
	}
	for _, l := range c.lines("small", say, c.w-2*margin-40, 2) {
		y += 60
		c.text("small", margin+20, y, k, l)
	}
	y += 40
	w := min(760, (c.w-2*margin-40)/2)
	one, two := rect{margin, y, w, 170}, rect{margin + w + 40, y, w, 170}
	if d.sure { // two quick taps on "Take it away" must not be the yes as well
		s.choice(c, one, "Yes, take it away", false, func(s *Screen) { s.removeFar() })
		s.choice(c, two, "Keep it", false, func(s *Screen) { d.sure = false })
		return
	}
	s.choice(c, one, "Show it", false, func(s *Screen) { s.saveFar() })
	if d.old != "" {
		s.choice(c, two, "Take it away", false, func(s *Screen) { d.sure = true })
	}
}

// farTyped is one of those lines when it is ready. It may be empty.
func (s *Screen) farTyped() {
	id, said := s.at().check, s.typed
	if s.back(); s.draft != nil {
		if id != "password" { // there a space may belong to it
			said = strings.TrimSpace(said)
		}
		*s.draft.line(id) = said
	}
}

// writesFar says whether one of these lines is being written
func (s *Screen) writesFar() bool { return s.at().page == "words" && s.at().group == "far" }

// writesPlain says the same for every line that is no question: an address, a name or a password
func (s *Screen) writesPlain() bool {
	return s.writesFar() || s.at().page == "words" && (s.at().group == "lamp" || s.at().group == "tv")
}

// notMixed keeps a password out of the line for questions
func (s *Screen) notMixed() {
	if s.typing && !s.writesPlain() && !s.names() {
		s.typing, s.typed = false, ""
	}
	if s.draft != nil && !slices.ContainsFunc(s.way, func(v visit) bool { return v.page == "far" }) {
		s.draft = nil
	}
}
