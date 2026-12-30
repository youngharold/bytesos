// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"
)

// Health is what a server says about itself. It comes through the watcher, which has
// already looked at every number, see ../../second-shift/watcher/server.go.
type Health struct {
	Name   string `json:"name"`
	System string `json:"system,omitempty"`
	Up     int64  `json:"up,omitempty"` // seconds
	Busy   int    `json:"busy"`
	Mem    int64  `json:"mem,omitempty"` // MB
	MemAll int64  `json:"mem_all,omitempty"`
	Heat   int    `json:"heat,omitempty"`
	Array  string `json:"array,omitempty"`
	Doing  string `json:"doing,omitempty"`
	Done   int    `json:"done,omitempty"`
	Disks  []Disk `json:"disks,omitempty"`
}

type Disk struct {
	Name   string `json:"name"`
	State  string `json:"state"`          // ok, bad, care, closed
	Size   int64  `json:"size,omitempty"` // MB
	Free   int64  `json:"free,omitempty"`
	Heat   int    `json:"heat,omitempty"`
	Errors int64  `json:"errors,omitempty"`
	Asleep bool   `json:"asleep,omitempty"`
	Mark   string `json:"mark,omitempty"` // what is worth a look: heat, space, errors
}

// size counts as people who sell disks do
func size(mb int64) string {
	gb := float64(mb) * (1 << 20) / 1e9
	switch {
	case gb >= 99950:
		return fmt.Sprintf("%.0f TB", gb/1000)
	case gb >= 999.5:
		return fmt.Sprintf("%.1f TB", gb/1000)
	case gb >= 1:
		return fmt.Sprintf("%.0f GB", gb)
	}
	return fmt.Sprintf("%.0f MB", gb*1000)
}

// memory counts as people who sell memory do
func memory(mb int64) string {
	switch gb := float64(mb) / 1024; {
	case gb >= 9.95:
		return fmt.Sprintf("%.0f GB", gb)
	case gb >= 1:
		return fmt.Sprintf("%.1f GB", gb)
	}
	return fmt.Sprintf("%d MB", mb)
}

// sleep rests the screen. Only a server that was asked to stay is still there afterwards.
func (s *Screen) sleep() {
	s.resting, s.typed, s.way = true, "", s.way[:1]
	s.lockNow()
	if s.isCareful() { // whoever comes later wants to know why so much is missing
		s.open(visit{page: "careful"})
	} else if s.kept() != nil || s.keptView() {
		s.open(s.keep)
	}
}

// kept is the server that stays on the screen
func (s *Screen) kept() *Row {
	if w := s.row(&s.keep); w != nil && w.Health != nil {
		return w
	}
	return nil
}

// stays is where it is written down which server that is, so that it is still there after a
// power cut. Without storage that lasts there is no such place.
const stays = kept + "/screen.json"

type staying struct {
	View  string `json:"view,omitempty"` // the screen of another computer
	Group string `json:"group,omitempty"`
	Check string `json:"check,omitempty"`
}

// leaveOn is what somebody chooses: this server, or none
func (s *Screen) leaveOn(v visit) {
	s.keep = v
	if err := s.writeKept(); err != nil { // it stays anyway, until the next start
		log.Print("what stays on the screen: ", err)
	}
}

func (s *Screen) writeKept() error {
	name := filepath.Join(s.root, stays)
	s.recalled = true // what somebody chooses now counts more
	if _, err := os.Stat(filepath.Dir(name)); err != nil {
		return nil
	}
	k := staying{Group: s.keep.group, Check: s.keep.check}
	if s.keep.page == "view" {
		k = staying{View: s.keep.check}
	}
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	return writeSafely(name, append(b, '\n'))
}

// recall reads that, once: the storage can be there a little later than the screen
func (s *Screen) recall() {
	s.readLock()
	s.readScreens()
	s.readLights()
	s.readTVs()
	s.readTimes()
	s.readButtons()
	if s.recalled {
		return
	}
	name := filepath.Join(s.root, stays)
	if _, err := os.Stat(filepath.Dir(name)); err != nil {
		return
	}
	s.recalled = true
	var k staying
	if b, err := os.ReadFile(name); err != nil || json.Unmarshal(b, &k) != nil {
		return
	}
	if k.Check != "" {
		s.keep = visit{page: "check", group: k.Group, check: k.Check}
	} else if k.View != "" {
		if s.keep = (visit{page: "view", check: k.View}); s.keptView() && len(s.way) == 1 { // a display shows it at once
			s.open(s.keep)
		}
	}
}

func writeSafely(name string, b []byte) error {
	f, err := os.OpenFile(name+".new", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := os.Rename(name+".new", name); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(name)); err == nil { // else a power cut brings the old one back
		d.Sync()
		d.Close()
	}
	return nil
}

// row is what the watcher says about one thing
func (s *Screen) row(v *visit) *Row {
	if s.house == nil || v.page != "check" {
		return nil
	}
	for _, g := range s.house.Groups {
		for i := range g.Rows {
			if g.Name == v.group && g.Rows[i].Name == v.check {
				return &g.Rows[i]
			}
		}
	}
	return nil
}

// server is a page about one server: how it is, and each of its disks.
func (s *Screen) server(c *canvas, v *visit, w Row) {
	h := w.Health
	say, k := w.Text, paint[w.State]
	if w.State == "ok" {
		say = "all is well"
	}
	if h.Doing != "" && w.State == "ok" {
		say, k = fmt.Sprintf("%s, %d %%", h.Doing, h.Done), paint["slow"]
	}
	if s.trouble != "" {
		say, k = s.trouble, paint["slow"]
	}
	right := say
	if c.width("body", say) > c.w-2*margin-140-c.width("title", v.check) {
		right = ""
	}
	y := s.head(c, v.check, right, k)
	if right == "" { // the news come first, all of them
		for _, l := range c.lines("body", say, c.w-2*margin, 2) {
			y += 80
			c.text("body", margin, y, k, l)
		}
		y += 20
	}

	kept := s.keep.page == v.page && s.keep.group == v.group && s.keep.check == v.check
	facts := [][2]string{{"Busy", fmt.Sprintf("%d %%", h.Busy)}}
	if h.MemAll > 0 {
		facts = append(facts, [2]string{"Memory, of " + memory(h.MemAll), memory(h.Mem)})
	}
	if h.Heat > 0 {
		facts = append(facts, [2]string{"Processor", fmt.Sprintf("%d °C", h.Heat)})
	}
	free, all := int64(0), int64(0)
	for _, d := range h.Disks {
		free, all = free+d.Free, all+d.Size
	}
	if all > 0 {
		facts = append(facts, [2]string{"Free, of " + size(all), size(free)})
	}
	if h.Up > 0 {
		facts = append(facts, [2]string{"Running for", span(time.Duration(h.Up) * time.Second)})
	}
	n := len(facts)
	if c.w < c.h {
		n = 2
	}
	wide := (c.w - 2*margin) / n
	for i, f := range facts {
		x, foot := margin+i%n*wide, y+80+i/n*190
		c.text("small", x, foot, grey, c.cut("small", f[0], wide-30))
		c.text("title", x-2, foot+90, white, c.cut("title", f[1], wide-30))
	}
	y += (len(facts) + n - 1) / n * 190
	y += 40

	foot := c.h - 110 // below it: how old this is, and whether it stays
	at := visitors{x: c.w/2 - 140, y: c.h - 60}
	if c.w < c.h && !s.resting { // no room beside each other
		foot -= 110
		at = visitors{x: margin, y: c.h - 170}
	}
	if s.resting {
		t := s.now.Format("Mon Jan 2  3:04 PM")
		c.text("small", margin, c.h-60, grey, t)
		if say, k := s.others(&w); say != "" { // what stays here does not hide what else is wrong
			x := margin + c.width("small", t) + 70
			c.dot(x, c.h-76, 10, k)
			c.text("small", x+30, c.h-60, k, c.cut("small", say, c.w-margin-x-30-pick(w.Old, 420, 0)))
		}
	} else {
		r := rect{c.w - margin - 760, c.h - 130, 760, 120}
		s.touchable(c, r, func(s *Screen) {
			if kept {
				s.leaveOn(visit{})
			} else {
				s.leaveOn(visit{page: "check", group: v.group, check: v.check})
			}
		})
		t := "Keep this on"
		if kept {
			t = "It stays on  ·  End that"
		}
		s.places[len(s.places)-1].say = t
		c.right("body", r.x+r.w-20, c.h-54, accent, t)
	}
	if t := time.Duration(w.Age) * time.Second; w.Old {
		if s.resting {
			c.right("small", c.w-margin, c.h-60, paint["slow"], "from "+span(t)+" ago")
		} else {
			c.text("small", margin, c.h-60, paint["slow"], "from "+span(t)+" ago")
		}
	} else if !s.resting {
		c.text("small", margin, c.h-60, grey, c.cut("small", h.System, min(c.w/2-margin-180, c.w-2*margin-800)))
	}
	s.disks(c, v, h.Disks, rect{margin, y, c.w - 2*margin, foot - y}, at)
}

// visitors is where a page says which of many disks it shows
type visitors struct{ x, y int }

// others says how the rest of the house is, when something there is not well
func (s *Screen) others(but *Row) (string, rgb) {
	if s.house == nil {
		return "", grey
	}
	for _, g := range s.house.Groups {
		for i := range g.Rows {
			if r := &g.Rows[i]; r.Name != but.Name && (r.State == "down" || r.State == "slow" || r.State == "cert") {
				return s.house.Summary, paint[s.house.State]
			}
		}
	}
	if s.house.State == "down" && but.State != "down" { // no internet, for example
		return s.house.Summary, paint["down"]
	}
	return "", grey
}

func (s *Screen) disks(c *canvas, v *visit, all []Disk, at rect, says visitors) {
	if len(all) == 0 {
		return
	}
	most, columns := max(1, at.h/104), 1 // rows of a finger's size
	if c.w > c.h {
		for columns = min(2, len(all)); columns < 3 && len(all) > most*columns; {
			columns++
		}
	}
	lines := min((len(all)+columns-1)/columns, most)
	each := min(150, at.h/lines)
	page := lines * columns
	if v.shift >= len(all) {
		v.shift = 0
	}
	if page < len(all) { // a touch anywhere on them goes on
		on := func(s *Screen) { v.shift += page }
		t := fmt.Sprintf("%d to %d of %d ›", v.shift+1, min(v.shift+page, len(all)), len(all))
		if !s.resting {
			s.touchable(c, at, on)
			s.touchable(c, rect{says.x - 40, says.y - 70, c.width("small", t) + 80, 110}, on)
		}
		c.text("small", says.x, says.y, accent, t)
	}
	const gap = 80
	w := (at.w - (columns-1)*gap) / columns
	for i, d := range all[v.shift:min(v.shift+page, len(all))] {
		x, y := at.x+i/lines*(w+gap), at.y+i%lines*each
		foot, k := y+each/2+6, paint["ok"]
		say, kk := "", grey
		switch {
		case d.State == "bad":
			k, say, kk = paint["down"], "does not work", paint["down"]
		case d.State == "closed":
			k, say, kk = paint["down"], "cannot be opened", paint["down"]
		case d.State == "care":
			k, say, kk = paint["slow"], "not safe", paint["slow"]
		case d.Mark == "errors":
			k, say, kk = paint["slow"], fmt.Sprintf("%d errors", d.Errors), paint["slow"]
		case d.Size > 0:
			if say = size(d.Free) + " free"; d.Mark == "space" {
				k, kk = paint["slow"], paint["slow"]
			}
		}
		heat, hk := "", grey
		if d.Asleep {
			heat = "asleep"
		} else if d.Heat > 0 {
			heat = fmt.Sprintf("%d °C", d.Heat)
		}
		if d.Mark == "heat" {
			k, hk = paint["slow"], paint["slow"]
		}
		c.dot(x+14, foot-18, 12, k)
		c.right("small", x+w, foot-2, hk, heat)
		c.right("small", x+w-190, foot-2, kk, say)
		c.text("body", x+50, foot, white, c.cut("body", d.Name, w-50-230-c.width("small", say)))
		if d.Size > 0 {
			c.fill(rect{x + 50, foot + 22, w - 50, 6}, faint)
			c.fill(rect{x + 50, foot + 22, int(int64(w-50) * (d.Size - d.Free) / d.Size), 6}, k)
		}
	}
}
