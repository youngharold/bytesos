// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"fmt"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"
)

func withServer(disks int) (*Screen, *Row) {
	s := sample(false)
	h := &Health{Name: "Tower", System: "Unraid 6.12.10", Up: 86 * 24 * 3600, Busy: 7, Mem: 41200, MemAll: 64000, Heat: 47, Array: "started"}
	h.Disks = append(h.Disks, Disk{Name: "parity", State: "ok", Heat: 32})
	for i := 1; i <= disks; i++ {
		h.Disks = append(h.Disks, Disk{Name: fmt.Sprintf("disk%d", i), State: "ok", Size: 15257609, Free: int64(400000 + i*700000), Heat: 30 + i%8})
	}
	h.Disks = append(h.Disks, Disk{Name: "cache", State: "ok", Size: 953868, Free: 329012, Heat: 41}, Disk{Name: "flash", State: "ok", Size: 29000, Free: 28000})
	r := &s.house.Groups[0].Rows[1]
	*r = Row{Name: "Media server", State: "ok", Text: "works", MS: 12, Since: "3 days", Good: 99.8, Health: h}
	s.open(visit{page: "group", group: "At home"})
	s.open(visit{page: "check", group: "At home", check: "Media server"})
	return s, r
}

func bad(r *Row) {
	d := r.Health.Disks
	r.State, r.Text = "down", "disk3 does not work any more"
	d[3].State = "bad"
	d[4].State = "care"
	d[5].Errors, d[5].Mark = 12, "errors"
	d[6].Heat, d[6].Mark = 53, "heat"
	d[7].Free, d[7].Mark = 13000, "space"
	d[8].Asleep, d[8].Heat = true, 0
	r.Health.Doing, r.Health.Done = "checks its parity", 43
	d[9].State = "closed"
	r.Age, r.Old = 15*60, true
}

func TestServerPages(t *testing.T) {
	for name, make := range map[string]func() *Screen{
		"server":      func() *Screen { s, _ := withServer(10); return s },
		"server-bad":  func() *Screen { s, r := withServer(10); bad(r); return s },
		"server-many": func() *Screen { s, _ := withServer(30); return s },
		"server-few": func() *Screen {
			s, r := withServer(10)
			r.Health = &Health{Name: "pi", System: "Debian GNU/Linux 13 (trixie)", Busy: 3, Up: 4000, Disks: []Disk{{Name: "/", State: "ok", Size: 60000, Free: 20000}}}
			return s
		},
		"server-busy": func() *Screen {
			s, r := withServer(4)
			r.Health.Doing, r.Health.Done = "rebuilds a disk", 7
			s.keep = *s.at()
			return s
		},
		"server-row": func() *Screen {
			s, r := withServer(10)
			bad(r)
			s.house.Groups[0].Rows = append(s.house.Groups[0].Rows, Row{Name: "Little one", State: "slow", Text: "films is nearly full, 11 GB free", Health: &Health{Name: "pi"}})
			s.way = s.way[:2]
			return s
		},
		"server-rest": func() *Screen {
			s, _ := withServer(10)
			s.keep = *s.at()
			s.sleep()
			return s
		},
	} {
		for way, size := range map[string][3]int{"": {1440, 2560, 1}, "-tall": {1440, 2560, 0}} {
			c, err := newCanvas(size[0], size[1], size[2])
			if err != nil {
				t.Fatal(err)
			}
			s := make()
			s.draw(c)
			for _, p := range s.places {
				if p.x < 0 || p.y < 0 || p.x+p.w > c.w || p.y+p.h > c.h {
					t.Errorf("%s%s: a place is outside: %v", name, way, p.rect)
				}
			}
			if dir := os.Getenv("PICTURES"); dir != "" {
				f, _ := os.Create(dir + "/" + name + way + ".png")
				png.Encode(f, c.picture())
				f.Close()
			}
		}
	}
}

// It is still there after a power cut
func TestKeptOverRestart(t *testing.T) {
	root := t.TempDir()
	again := func() *Screen {
		s, _ := withServer(3)
		s.root = root
		s.recall()
		return s
	}
	press := func(s *Screen, say string) {
		t.Helper()
		c, _ := newCanvas(1440, 2560, 1)
		s.draw(c)
		for _, p := range s.places {
			if strings.Contains(p.say, say) {
				p.do(s)
				return
			}
		}
		t.Error("nowhere:", say)
	}
	s := again()
	press(s, "Keep this on") // no storage: it stays until the next start
	if s.kept() == nil || again().kept() != nil {
		t.Error("without storage")
	}
	if err := os.MkdirAll(root+"/data/settings", 0o755); err != nil {
		t.Fatal(err)
	}
	if s.recall(); s.kept() == nil {
		t.Error("it forgets what somebody chose before the storage came")
	}
	s = again()
	press(s, "Keep this on")
	s = again()
	if s.kept() == nil || s.kept().Name != "Media server" {
		t.Error("it does not stay")
	}
	press(s, "End that")
	if s = again(); s.kept() != nil || s.keep != (visit{}) {
		t.Error("it comes back")
	}
	for _, b := range []string{"", "null", "{", "[]", `{"group":"At home","check":"gone"}`} {
		os.WriteFile(root+"/data/settings/screen.json", []byte(b), 0o644)
		if s = again(); s.kept() != nil {
			t.Error(b)
		}
	}
}

// What stays on the screen may not hide the rest of the house, nor a new program
func TestKeptAndTheRest(t *testing.T) {
	s, r := withServer(10)
	if say, _ := s.others(r); say != "" {
		t.Error("all is well, but it says", say)
	}
	bad(r)
	s.house.State, s.house.Summary = "down", "1 of 5 has a problem"
	if say, _ := s.others(r); say != "" {
		t.Error("its own problem is told twice:", say)
	}
	*r = Row{Name: r.Name, State: "ok", Text: "works", Health: r.Health}
	if say, _ := s.others(r); say != "1 of 5 has a problem" {
		t.Error("no internet, and it says", say)
	}
	s.house.Groups[1].Rows[0].State = "slow"
	s.house.State, s.house.Summary = "slow", "Everything answers, 1 to keep an eye on"
	if say, k := s.others(r); say != s.house.Summary || k != paint["slow"] {
		t.Error("it hides another one:", say)
	}
	s.keep = *s.at()
	s.sleep()
	if dir := os.Getenv("PICTURES"); dir != "" {
		for way, name := range []string{"/server-others-tall.png", "/server-others.png"} {
			c, _ := newCanvas(1440, 2560, way)
			r.Old, r.Age = way == 1, 600
			s.draw(c)
			f, _ := os.Create(dir + name)
			png.Encode(f, c.picture())
			f.Close()
		}
	}
	if opened, _ := s.arrived(&Running{Name: "Tea", New: true}); !opened || s.at().page != "program" {
		t.Error("a new program does not open while the screen rests")
	}
	if s.sleep(); s.at().check != r.Name {
		t.Error("it does not come back")
	}
}

func TestKeepServer(t *testing.T) {
	s, r := withServer(30)
	c, _ := newCanvas(1440, 2560, 1)
	press := func(say string) {
		t.Helper()
		s.draw(c)
		for _, p := range s.places {
			if strings.Contains(p.say, say) {
				p.do(s)
				return
			}
		}
		t.Error("nowhere:", say)
	}
	s.sleep()
	if len(s.way) != 1 || s.kept() != nil {
		t.Error("it stays without being asked to")
	}
	s, r = withServer(30)
	press("Keep this on")
	s.sleep()
	if s.at().check != "Media server" || s.kept() == nil || len(s.way) != 2 {
		t.Error(s.way)
	}
	s.draw(c)
	if len(s.places) > 2 { // the first touch only wakes it, whatever it hits
		t.Log(s.places)
	}
	r.Health = nil // the watcher has started again and has not looked yet
	if s.draw(c); s.kept() != nil {
		t.Error("an empty page")
	}
	s, _ = withServer(30)
	s.keep, s.now = *s.at(), s.now.Add(time.Minute)
	press("End that")
	if s.keep != (visit{}) {
		t.Error(s.keep)
	}
}
