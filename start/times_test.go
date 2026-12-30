// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/lights"
)

func TestTimeDue(t *testing.T) {
	zone, err := time.LoadLocation("America/Chicago")
	if err != nil {
		t.Skip(err)
	}
	at := func(s string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04:05", s, zone)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	for _, x := range []struct {
		what lampTime
		now  string
		day  string
	}{
		{lampTime{At: 1350, Days: everyDay}, "2026-12-29 22:29:59", ""},
		{lampTime{At: 1350, Days: everyDay}, "2026-12-29 22:30:00", "2026-12-29"},
		{lampTime{At: 1350, Days: everyDay}, "2026-12-29 22:39:59", "2026-12-29"},
		{lampTime{At: 1350, Days: everyDay}, "2026-12-29 22:40:00", ""}, // it was off, and nobody wants it so late
		{lampTime{At: 1350, Days: everyDay, Last: "2026-12-29"}, "2026-12-29 22:31:00", ""},
		{lampTime{At: 1350, Days: everyDay, Last: "2026-12-28"}, "2026-12-29 22:31:00", "2026-12-29"},
		{lampTime{At: 1439, Days: everyDay}, "2026-12-30 00:04:00", "2026-12-29"}, // it was the evening before
		{lampTime{At: 1439, Days: 1 << time.Tuesday}, "2026-12-30 00:04:00", "2026-12-29"},
		{lampTime{At: 1439, Days: 1 << time.Wednesday}, "2026-12-30 00:04:00", ""},
		{lampTime{At: 0, Days: weekend}, "2027-01-02 00:00:30", "2027-01-02"},
		{lampTime{At: 0, Days: noWeekend}, "2027-01-02 00:00:30", ""},
		{lampTime{At: 420}, "2027-01-02 07:00:30", "2027-01-02"},
		{lampTime{At: 420, Last: "2027-01-01"}, "2027-01-02 07:00:30", "2027-01-02"},
		{lampTime{At: 420, Last: "2027-01-01"}, "2027-01-03 07:00:30", ""}, // once, and it was off on that day
		{lampTime{At: 1439, Last: "2026-12-28"}, "2026-12-30 00:04:00", "2026-12-29"},
		{lampTime{At: 1439, Last: "2026-12-28"}, "2026-12-30 23:59:30", ""},
		{lampTime{At: 420, Last: "1969-12-31"}, "2027-01-02 07:00:30", "2027-01-02"},                 // set before the clock was right
		{lampTime{At: 420, Days: everyDay, Last: "2034-05-01"}, "2027-01-02 07:00:30", "2027-01-02"}, // the clock was years ahead for a moment
		{lampTime{At: 420, Last: "2034-05-01"}, "2027-01-02 07:00:30", "2027-01-02"},
		{lampTime{At: 90, Days: everyDay, Last: "2026-10-31"}, "2026-11-01 01:31:00", "2026-11-01"}, // this hour comes twice
		{lampTime{At: 90, Days: everyDay, Last: "2026-11-01"}, "2026-11-01 01:35:00", ""},
	} {
		when, due := x.what.due(at(x.now))
		day := when.Format(aDay)
		if due != (x.day != "") || due && day != x.day {
			t.Errorf("%+v at %s: %q %v", x.what, x.now, day, due)
		}
	}
	// Whatever happens to the hours of a night, everything is done once in it
	for _, night := range []string{"2026-11-01 00:00:00", "2027-03-14 00:00:00", "2026-12-29 00:00:00"} {
		for minutes := 0; minutes < 24*60; minutes += 15 {
			x, did := lampTime{At: minutes, Days: everyDay, Last: at(night).AddDate(0, 0, -1).Format(aDay)}, 0
			for now := at(night); now.Before(at(night).AddDate(0, 0, 1)); now = now.Add(time.Minute) {
				if when, due := x.due(now); due {
					x.Last = when.Format(aDay)
					did++
				}
			}
			if did != 1 {
				t.Errorf("%s: %s is done %d times", night[:10], x.clock(), did)
			}
		}
	}
	now := at("2026-12-29 22:35:00")
	for minutes, last := range map[int]string{22 * 60: "2026-12-29", 22*60 + 35: "2026-12-29", 22*60 + 36: "2026-12-28", 5: "2026-12-29"} {
		x := lampTime{At: minutes, Days: everyDay}
		if x.begins(now); x.Last != last {
			t.Errorf("%d: %s", minutes, x.Last)
		}
		if _, due := x.due(now); due {
			t.Error("it is done at once: ", minutes)
		}
	}
	if d := (&lampTime{Days: 1<<time.Monday | 1<<time.Friday}).days(); d != "Mon, Fri" {
		t.Error(d)
	}
}

func TestLightsTimes(t *testing.T) {
	h := pretendHouse(t)
	s, c := allAdded(t, h)
	up, _ := newCanvas(1440, 2560, upright)
	picture := func(name string) {
		if dir := os.Getenv("PICTURES"); dir != "" {
			s.draw(c)
			save(t, c, filepath.Join(dir, "times-"+name+".png"))
			s.draw(up)
			save(t, up, filepath.Join(dir, "times-"+name+"-up.png"))
			s.draw(c)
		}
	}
	page := func(what string, words ...string) {
		t.Helper()
		p := newWords(s, c)
		for _, w := range words {
			no, not := strings.CutPrefix(w, "!")
			if strings.Contains(p, no) == not {
				t.Errorf("%s: %q in %s", what, w, p)
			}
		}
	}
	orders := func() (all []string) {
		h.set(func() { all, h.asked = h.asked, nil })
		return
	}
	set := func(words ...string) {
		t.Helper()
		s.press(t, c, "New time")
		for _, w := range words {
			s.press(t, c, w)
		}
		s.press(t, c, "Keep it")
	}
	orders()
	s.press(t, c, "More")
	s.press(t, c, "At set times")
	picture("none")
	s.press(t, c, "New time")
	page("new", "10:30 PM", "All lamps", "Plugs are left as they are", "!Take it away", "!  › On")
	picture("all")
	s.back()
	set("- 1 h", "+ 5 min")
	page("the first", "9:35 PM  All lamps off", "Every day")
	s.press(t, c, "New time")
	s.press(t, c, "Which lamp")
	picture("which")
	page("which", "All lamps", "Reading lamp", "Ceiling")
	s.press(t, c, "Night light")
	page("chosen", "Night light", "On", "Off", "!Plugs are left")
	s.press(t, c, "On")
	s.press(t, c, "Once")
	for range 3 {
		s.press(t, c, "- 5 min")
	}
	picture("one")
	s.press(t, c, "Keep it")
	page("two", "9:35 PM  All lamps off", "10:15 PM  Night light on", "Once")
	set("Which lamp", "More", "Freezer", "Sat, Sun")
	picture("list")
	s.press(t, c, "10:30 PM  Freezer off")
	page("a plug", "This is a plug. Whatever hangs on it goes off", "Take it away")
	s.back()
	if len(orders()) > 0 {
		t.Error("something was switched already")
	}

	// In the evening, a Tuesday. The screen rests, and nobody has looked at the lamps for hours
	day := time.Now().AddDate(1, 0, 0)
	for day.Weekday() != time.Tuesday {
		day = day.AddDate(0, 0, 1)
	}
	evening := func(hour, minute int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 1, 0, time.Local)
	}
	s.resting = true
	for _, b := range s.lamps.bulbs() {
		b.known = false
	}
	s.tendTimes(evening(21, 34))
	if s.quits(t); len(orders()) > 0 {
		t.Error("too early")
	}
	s.tendTimes(evening(21, 35))
	s.quits(t)
	all := strings.Join(orders(), "\n")
	if strings.Count(all, "false") != 5 || strings.Contains(all, `"on":true`) || !strings.Contains(all, "/light/") || strings.Contains(all, "Switch") {
		t.Error("all lamps off, and no plug: ", all)
	}
	if s.lamps.tries() {
		t.Error("it goes on trying")
	}
	s.tendTimes(evening(21, 36))
	if s.quits(t); len(orders()) > 0 {
		t.Error("twice")
	}
	s.lamps.times[1].Last = evening(-3, 0).Format(aDay) // somebody has set it today
	s.tendTimes(evening(22, 15))
	s.quits(t)
	if all := orders(); len(all) != 1 || !strings.Contains(all[0], hueID+"3") || !strings.Contains(all[0], "true") {
		t.Error("the night light: ", all)
	}
	if len(s.lamps.times) != 2 {
		t.Error("once is once")
	}
	s.tendTimes(evening(22, 30))
	if s.quits(t); len(orders()) > 0 {
		t.Error("the weekend is not on a Tuesday")
	}

	// It is known after the next start, what was done as well
	again := &Screen{root: s.root, conf: s.conf}
	again.recall()
	again.tendTimes(evening(21, 37))
	if x := again.lamps.times; len(x) != 2 || x[0].Last != evening(1, 0).Format(aDay) || again.lamps.tries() {
		t.Errorf("%+v", x)
	}
	if f, err := os.Stat(filepath.Join(s.root, lampTimes)); err != nil || f.Mode().Perm() != 0o600 {
		t.Error(f, err)
	}

	// Nobody answers: it tries for some minutes, and not longer
	h.set(func() { h.dead = true })
	day = day.AddDate(0, 0, 1)
	s.tendTimes(evening(21, 35))
	s.quits(t)
	if !s.lamps.tries() {
		t.Error("it gives up at once")
	}
	h.set(func() { h.dead = false })
	for _, b := range s.lamps.bulbs() {
		b.settled = evening(21, 35)
		b.at.line.silent = time.Time{}
	}
	s.tendTimes(evening(21, 35).Add(5 * time.Second))
	if s.quits(t); len(orders()) > 0 {
		t.Error("it does not wait")
	}
	s.tendTimes(evening(21, 36))
	s.quits(t)
	if all := strings.Join(orders(), "\n"); strings.Count(all, "false") != 5 || s.lamps.tries() {
		t.Error("the second try: ", all, s.lamps.tries())
	}
	h.set(func() { h.dead = true })
	day = day.AddDate(0, 0, 1)
	s.tendTimes(evening(21, 35))
	s.quits(t)
	for _, b := range s.lamps.bulbs() {
		b.settled = time.Time{}
	}
	s.tendTimes(evening(21, 39))
	if s.quits(t); s.lamps.tries() {
		t.Error("it never gives up")
	}

	// A finger is newer than the clock
	day = day.AddDate(0, 0, 1)
	s.tendTimes(evening(21, 35))
	s.quits(t)
	h.set(func() { h.dead = false })
	night := s.lamps.home("hue 001788fffe100491").Bulbs
	i := slices.IndexFunc(night, func(b *bulb) bool { return b.Name == "Night light" })
	night[i].at.line.silent = time.Time{}
	s.setBulb(night[i], true, 0)
	s.quits(t)
	if night[i].timed != nil {
		t.Error("it is switched off again under the finger")
	}

	// The clock is not right yet
	s.tendTimes(time.Date(1970, 1, 1, 21, 35, 0, 0, time.Local))
	if len(s.lamps.times) != 2 {
		t.Error(s.lamps.times)
	}

	// Changed, taken away, and one whose lamp is gone
	s.resting = false
	s.press(t, c, "9:35 PM  All lamps off")
	s.press(t, c, "+ 1 h")
	s.press(t, c, "Mon to Fri")
	s.press(t, c, "Keep it")
	page("changed", "10:35 PM  All lamps off", "Mon to Fri", "!9:35")
	s.removeLamps("shelly 0a1b2c3d4e5f")
	page("its lamp is gone", "this lamp is not here any more")
	s.press(t, c, "10:30 PM  Freezer off")
	s.press(t, c, "Take it away")
	page("taken away", "!Freezer", "10:35 PM  All lamps off")

	// A file that is damaged is kept beside, and one that cannot be read is left alone
	name := filepath.Join(s.root, lampTimes)
	os.WriteFile(name, []byte("{"), 0o600)
	again = &Screen{root: s.root}
	if again.readTimes(); !again.lamps.timesRead || len(again.lamps.times) != 0 {
		t.Error("damaged")
	}
	if b, _ := os.ReadFile(name + ".damaged"); string(b) != "{" {
		t.Error("it is gone")
	}
	os.WriteFile(name, []byte(`[{"at":9999,"days":127},{"at":5,"days":127,"on":true},null,{"at":5,"days":127}]`), 0o600)
	again = &Screen{root: s.root}
	if again.readTimes(); len(again.lamps.times) != 1 {
		t.Error("nonsense: ", len(again.lamps.times))
	}
}

// What somebody sets in the first moments after a start, or while the storage cannot be read, loses nothing
func TestTimesSetEarly(t *testing.T) {
	s := lockable(t)
	name := filepath.Join(s.root, lampTimes)
	const three = `[{"at":5,"days":127},{"at":6,"days":127},{"at":7,"days":127}]`
	os.WriteFile(name, []byte(three), 0o600)
	s.lamps.times = []*lampTime{{At: 8, Days: everyDay}}
	s.writeTimes()
	again := &Screen{root: s.root}
	if again.readTimes(); len(again.lamps.times) != 4 || s.lamps.timesLost {
		t.Error("some are lost: ", len(again.lamps.times))
	}
	if os.Getuid() == 0 {
		return // it can read everything
	}
	os.WriteFile(name, []byte(three), 0o600)
	os.Chmod(name, 0)
	s = &Screen{root: s.root}
	s.lamps.times = []*lampTime{{At: 8, Days: everyDay}}
	s.writeTimes()
	os.Chmod(name, 0o600)
	if b, _ := os.ReadFile(name); string(b) != three || !s.lamps.timesLost {
		t.Error("written over, or not said: ", string(b))
	}
	s.lamps.timesTried = time.Now().Add(-2 * time.Minute)
	s.tendTimes(time.Date(2027, 1, 2, 12, 0, 0, 0, time.Local)) // it tries that again by itself
	again = &Screen{root: s.root}
	if again.readTimes(); len(again.lamps.times) != 4 || s.lamps.timesLost {
		t.Error("it does not try again: ", len(again.lamps.times))
	}
}

// Two at the same minute, and two that are caught up together: the result is what somebody meant
func TestTimesInOrder(t *testing.T) {
	h := pretendHouse(t)
	s, c := allAdded(t, h)
	hue := s.lamps.home("hue 001788fffe100491")
	i := slices.IndexFunc(hue.Bulbs, func(b *bulb) bool { return b.Name == "Night light" })
	night := lampTime{Days: everyDay, Place: hue.Place.ID, Lamp: hue.Bulbs[i].ID, Name: "Night light", On: true}
	for what, at := range map[string][2]int{"the same minute": {22 * 60, 22 * 60}, "after midnight": {1, 23*60 + 58}} {
		one, all := night, lampTime{At: at[1], Days: everyDay}
		one.At = at[0]
		s.lamps.times = []*lampTime{&one, &all}
		now := time.Date(2027, 1, 2, 22, 0, 30, 0, time.Local)
		if at[0] == 1 {
			now = time.Date(2027, 1, 3, 0, 4, 0, 0, time.Local)
		}
		s.tendTimes(now)
		if s.quits(t); !hue.Bulbs[i].is.On {
			t.Error(what, ": the night light is off")
		}
		if n := slices.IndexFunc(s.lamps.bulbs(), func(b *bulb) bool { return b.is.On && !b.Plug && b != hue.Bulbs[i] }); n >= 0 {
			t.Error(what, ": another one is still on")
		}
	}

	late, all := night, lampTime{At: 1, Days: everyDay} // the light first, and three minutes later everything goes off
	late.At = 23*60 + 58
	s.lamps.times = []*lampTime{&all, &late}
	s.tendTimes(time.Date(2027, 1, 3, 0, 4, 0, 0, time.Local))
	if s.quits(t); hue.Bulbs[i].is.On {
		t.Error("the night light is still on")
	}
	one, off := night, lampTime{At: 22 * 60, Days: everyDay}
	one.At = off.At
	s.lamps.times = []*lampTime{&one, &off}
	h.set(func() { h.asked = nil })
	s.tendTimes(time.Date(2027, 1, 2, 22, 0, 30, 0, time.Local))
	s.quits(t)
	h.set(func() {
		if n := strings.Count(strings.Join(h.asked, "\n"), hueID+"3"); n != 1 {
			t.Error("it blinks: ", n)
		}
	})

	// A lamp has got another name, and what was set only once was missed
	hue.Bulbs[i].Name = "Hall"
	once := lampTime{At: 60, Last: time.Now().AddDate(0, 0, -3).Format(aDay)}
	s.lamps.times = []*lampTime{&night, &once}
	s.way = []visit{{page: "home"}, {page: "times"}}
	if p := newWords(s, c); !strings.Contains(p, "Hall on") || strings.Contains(p, "Night light") || !strings.Contains(p, "I was off at that time") {
		t.Error(p)
	}
	s.draw(c)
	if dir := os.Getenv("PICTURES"); dir != "" {
		save(t, c, filepath.Join(dir, "times-missed.png"))
	}
}

// The router has given a lamp another address, and nobody has looked at the page since
func TestTimesSeek(t *testing.T) {
	h := pretendHouse(t)
	s, _ := allAdded(t, h)
	hue := s.lamps.home("hue 001788fffe100491")
	right, sought := hue.Place, 0
	s.lamps.near = func(context.Context) []lights.Place { sought++; return []lights.Place{right} }
	s.lamps.sought = time.Time{}
	hue.Address = "127.0.0.1:1"
	s.resting, s.way = true, s.way[:1]
	now := time.Date(2027, 1, 2, 22, 0, 30, 0, time.Local)
	s.lamps.times = []*lampTime{{At: 22 * 60, Days: everyDay, Place: hue.Place.ID, Lamp: hue.Bulbs[0].ID}}
	s.tendTimes(now)
	s.quits(t)
	s.tendLights()
	for s.lamps.seeking {
		(<-s.later())(s)
	}
	if sought != 1 || hue.Address != right.Address {
		t.Fatal("nobody looks for it: ", sought, hue.Address)
	}
	hue.line.silent = time.Time{}
	hue.Bulbs[0].settled = now
	s.tendTimes(now.Add(time.Minute))
	if s.quits(t); hue.Bulbs[0].is.On || hue.Bulbs[0].bad != "" || s.lamps.tries() {
		t.Error("it is not switched: ", hue.Bulbs[0].bad)
	}
	s.tendLights() // and then it is quiet again
	if s.lamps.seeking {
		t.Error("it goes on looking")
	}
	s.lamps.sought = time.Time{}
	s.tendTimes(now.AddDate(0, 0, 1)) // on the next evening as well
	if s.tendLights(); s.lamps.seeking || sought != 1 {
		t.Error("it looks for one that it has found already")
	}
	s.quits(t)
}

// Only so many are kept, and nobody loses one without a word
func TestTimesFull(t *testing.T) {
	s := lockable(t)
	c, _ := newCanvas(1440, 2560, topLeft)
	for i := range mostSet {
		s.lamps.times = append(s.lamps.times, &lampTime{At: i, Days: everyDay})
	}
	a, _ := timeSaid("23:00 every day off all lamps.", nil, nil, act{})
	a.run(s)
	if s.at().page != "times" {
		t.Error("it fills in one that cannot be kept: ", s.at().page)
	}
	s.little.leaf = 99
	if p := newWords(s, c); strings.Contains(p, "New time") {
		t.Error(p)
	}
	s.lamps.draws = nil
	if s.keepTime(); len(s.lamps.times) != mostSet {
		t.Error(len(s.lamps.times))
	}
	s.lamps.times = nil
	if a.run(s); s.at().page != "time" || s.lamps.draft.At != 23*60 || s.lamps.draft.Days != everyDay {
		t.Error(s.at().page, s.lamps.draft)
	}
	// Midnight does not exist everywhere on every day
	if zone, err := time.LoadLocation("America/Santiago"); err == nil {
		once := lampTime{At: 420, Last: "2027-09-04"}
		if _, due := once.due(time.Date(2027, 9, 5, 7, 0, 30, 0, zone)); !due {
			t.Error("this day is left out")
		}
	}
}

// What a model has made of somebody's words fills in the page, and sets nothing
func TestLightsTimeSaid(t *testing.T) {
	h := pretendHouse(t)
	s, c := allAdded(t, h)
	_, do := named("I can prepare that.\nDO lamp time 23:00 every day off all lamps\nDO: lamp time 6:05 AM, weekdays, on, reading lamp", s.can())
	if len(do) != 2 || do[0] != "lamp time 23:00 every day off all lamps" || do[1] != "lamp time 06:05 weekdays on Reading lamp" {
		t.Fatal(do)
	}
	for _, x := range [][2]string{
		{"lamp time 12:30 am once on Freezer", "12:30 AM  Freezer on"}, {"lamp time 12:00 pm weekend off Night light", "12:00 PM  Night light off"}, {"Lamp Time 0:00 daily off All Lamps", "12:00 AM  All lamps off"},
		{"lamp time 23:00 every day on all lamps", "Lamps at set times"}, {"lamp time 24:00 every day off all lamps", "Lamps at set times"}, {"lamp time 13:00 pm once off Shelf", "Lamps at set times"},
		{"lamp time 22:60 once off Shelf", "Lamps at set times"}, {"lamp time 22:30 every day off Garage", "Lamps at set times"}, {"lamp time tonight", "Lamps at set times"}, {"lamp times", "Lamps at set times"},
	} {
		a, ok := s.find(x[0])
		if !ok || a.title != x[1] {
			t.Errorf("%s: %q", x[0], a.title)
		}
		if b, ok := s.find(a.do); !ok || b.deed != a.deed {
			t.Errorf("%s means something else the second time: %+v", a.do, b.deed)
		}
	}
	if a, ok := s.find("lamp time"); ok && a.run == nil {
		t.Error("nothing would happen after the press")
	}
	a, _ := s.find(do[1])
	a.run(s)
	if p := newWords(s, c); !strings.Contains(p, "6:05 AM") || !strings.Contains(p, "Reading lamp") || len(s.lamps.times) != 0 {
		t.Error(p, s.lamps.times)
	}
	s.press(t, c, "Keep it")
	if x := s.lamps.times; len(x) != 1 || !x[0].On || x[0].Days != noWeekend || x[0].Name != "Reading lamp" {
		t.Errorf("%+v", x)
	}
	if w := inWords(s.can()); w["lamp time HH:MM DAYS on|off NAME"] == "" || w["lamp time"] != "" {
		t.Error("the model does not hear of it")
	}
	s.offers = do
	if s.removeLamps("wled 60019423b441"); len(s.offers) != 0 {
		t.Error(s.offers)
	}
}
