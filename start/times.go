// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Lamps at set times: "10:30 PM, all lamps off, every day". This device is always on, so it is the right
// place for that. It works while the screen rests and while it is locked.

const (
	lampTimes = kept + "/lamp-times.json"
	stillDue  = 10 * time.Minute // it was off for a moment, or the clock was wrong. Later than that nobody wants it
	triesFor  = 3 * time.Minute  // for a lamp that does not answer just then
	triesEach = 20 * time.Second
	mostSet   = 40
)

// lampTime is one of them. Without a lamp it means all, and all can only go off
type lampTime struct {
	At    int    `json:"at"`   // minutes after midnight
	Days  int    `json:"days"` // one bit for each weekday, Sunday first. None: only once
	Place string `json:"place,omitempty"`
	Lamp  string `json:"lamp,omitempty"`
	Name  string `json:"name,omitempty"` // as it was called when somebody chose it
	On    bool   `json:"on,omitempty"`
	Last  string `json:"last,omitempty"` // the day on which it was done
}

// timedWish is what a lamp should do by itself. A finger on that lamp is newer, and takes it back
type timedWish struct {
	on    bool
	until time.Time
}

const (
	everyDay  = 1<<7 - 1
	weekend   = 1<<time.Sunday | 1<<time.Saturday
	noWeekend = everyDay &^ weekend
	aDay      = "2006-01-02"

	rightClock = "2026" // before that it is not set yet
)

var someDays = []struct {
	days int
	say  string
}{{everyDay, "Every day"}, {noWeekend, "Mon to Fri"}, {weekend, "Sat, Sun"}, {0, "Once"}}

func (t *lampTime) clock() string {
	return time.Date(2000, 1, 1, 0, t.At, 0, 0, time.UTC).Format("3:04 PM")
}

func (t *lampTime) what() string {
	switch {
	case t.Place == "":
		return "All lamps off"
	case t.On:
		return t.Name + " on"
	}
	return t.Name + " off"
}

func (t *lampTime) days() string {
	for _, d := range someDays {
		if d.days == t.Days {
			return d.say
		}
	}
	say := ""
	for d := time.Sunday; d <= time.Saturday; d++ {
		if t.Days&(1<<d) != 0 {
			say += ", " + d.String()[:3]
		}
	}
	return say[2:]
}

// last is the day on which it was done. One that the clock cannot have shown says nothing: a clock that was
// years ahead for a moment, or not set yet, must not keep the house from getting dark
func (t *lampTime) last(now time.Time) string {
	if t.Last < rightClock || t.Last > now.AddDate(0, 0, 1).Format(aDay) {
		return ""
	}
	return t.Last
}

// only is the day that somebody has meant with "once"
func (t *lampTime) only(now time.Time) (time.Time, bool) {
	last, err := time.Parse(aDay, t.last(now)) // only the date: in some places a day begins at one o'clock
	if t.Days != 0 || err != nil {
		return time.Time{}, false
	}
	y, m, d := last.AddDate(0, 0, 1).Date()
	return time.Date(y, m, d, t.At/60, t.At%60, 0, 0, now.Location()), true
}

// missed: this device was off, and another day would not be what somebody wanted
func (t *lampTime) missed(now time.Time) bool {
	at, ok := t.only(now)
	return ok && now.Sub(at) >= stillDue
}

// due says whether it is to be done now, and for which moment that counts
func (t *lampTime) due(now time.Time) (time.Time, bool) {
	only, once := t.only(now)
	for _, back := range []int{0, 1} { // a little after midnight, the last evening still counts
		y, m, d := now.AddDate(0, 0, -back).Date()
		at := time.Date(y, m, d, t.At/60, t.At%60, 0, 0, now.Location())
		if late := now.Sub(at); late < 0 || late >= stillDue {
			continue
		}
		return at, t.last(now) < at.Format(aDay) && (t.Days&(1<<at.Weekday()) != 0 || t.Days == 0 && (!once || at.Equal(only)))
	}
	return time.Time{}, false
}

// begins is called when somebody has set it: a time that is already over today counts from tomorrow on
func (t *lampTime) begins(now time.Time) {
	t.Last = now.AddDate(0, 0, -1).Format(aDay)
	if now.Hour()*60+now.Minute() >= t.At {
		t.Last = now.Format(aDay)
	}
}

func (t *lampTime) good() bool {
	return t.At >= 0 && t.At < 24*60 && t.Days >= 0 && t.Days <= everyDay && (t.Place == "") == (t.Lamp == "") && !(t.Place == "" && t.On)
}

// readTimes gets them once. What cannot be read just now is not written over, and what somebody has
// set in the meantime is kept
func (s *Screen) readTimes() {
	l := &s.lamps
	if l.timesRead || s.pc != nil {
		return
	}
	name := filepath.Join(s.root, lampTimes)
	if _, err := os.Stat(filepath.Dir(name)); err != nil {
		return
	}
	b, err := os.ReadFile(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Print("the times of the lamps: ", err)
		return
	}
	var all []*lampTime
	if err == nil && json.Unmarshal(b, &all) != nil {
		log.Print("the times of the lamps are damaged")
		os.Rename(name, name+".damaged")
		all = nil
	}
	l.timesRead = true
	mine := l.times
	l.times = append(slices.DeleteFunc(all, func(t *lampTime) bool { return t == nil || !t.good() }), mine...)
	l.times = l.times[:min(len(l.times), mostSet)]
	if len(mine) > 0 {
		s.writeTimes()
	}
}

func (s *Screen) writeTimes() {
	l := &s.lamps
	was := l.timesLost
	defer func() {
		if l.timesLost != was { // the page says so above the lines, so another one lies under the finger
			s.calm = time.Now().Add(700 * time.Millisecond)
		}
	}()
	l.timesLost, l.timesTried = true, time.Now()
	if s.readTimes(); !l.timesRead {
		return
	}
	slices.SortStableFunc(l.times, func(a, b *lampTime) int { return a.At - b.At })
	b, err := json.MarshalIndent(l.times, "", " ")
	if err == nil {
		err = writeSafely(filepath.Join(s.root, lampTimes), append(b, '\n'))
	}
	if l.timesLost = err != nil; err != nil {
		log.Print("the times of the lamps: ", err)
	}
}

// tendTimes does what is due. It is called at least once a minute, whether somebody is here or not
func (s *Screen) tendTimes(now time.Time) {
	l := &s.lamps
	if s.readTimes(); l.timesLost && time.Since(l.timesTried) >= time.Minute {
		s.writeTimes()
	}
	if now.Format(aDay) < rightClock {
		return
	}
	at := map[*lampTime]time.Time{}
	var due []*lampTime
	for _, t := range l.times {
		if a, is := t.due(now); is {
			at[t], due = a, append(due, t)
		}
	}
	// In the order of the day, also when it catches up. At the same minute a single lamp is the exception
	// from all of them: "all off, and the one in the hall on"
	slices.SortStableFunc(due, func(a, b *lampTime) int {
		if c := at[a].Compare(at[b]); c != 0 {
			return c
		}
		return cmp.Compare(min(len(a.Place), 1), min(len(b.Place), 1))
	})
	wish := map[*bulb]bool{} // the last one counts, and only that is sent: a lamp that stays on does not blink
	for _, t := range due {
		t.Last = at[t].Format(aDay)
		log.Printf("at %s: %s", t.clock(), t.what())
		for _, b := range l.bulbs() {
			if t.Place == "" && !b.Plug || t.Place != "" && b.at.Place.ID == t.Place && b.ID == t.Lamp {
				wish[b] = t.On
			}
		}
	}
	for _, b := range l.bulbs() {
		if on, is := wish[b]; is {
			s.setBulb(b, on, 0)
			b.timed = &timedWish{on, now.Add(triesFor)}
		}
	}
	if len(due) > 0 {
		l.times = slices.DeleteFunc(l.times, func(t *lampTime) bool { return t.Days == 0 && slices.Contains(due, t) })
		s.writeTimes()
	}
	for _, b := range l.bulbs() {
		if w := b.timed; w != nil && !b.sends && now.After(w.until) {
			b.timed = nil
		} else if w != nil && !b.sends && now.Sub(b.settled) >= triesEach {
			touched := b.touched // nobody has wanted anything new
			s.setBulb(b, w.on, 0)
			b.timed, b.touched = w, touched
		}
	}
}

// tries says that a lamp is asked again soon, so nobody should wait a whole minute with that
func (l *lamps) tries() bool {
	return slices.ContainsFunc(l.bulbs(), func(b *bulb) bool { return b.timed != nil })
}

var saidTime = regexp.MustCompile(`(?i)^(\d{1,2}):(\d\d) *(am|pm)?[ ,]+(every day|daily|weekdays|weekends?|once)[ ,]+(on|off)[ ,]+(.+)$`)

// timeSaid is what a model has made of somebody's words. It fills in the page, and a person keeps it there.
// When it does not fit, the list of the times is there instead
func timeSaid(said string, all []*bulb, names []string, list act) (act, bool) {
	w := saidTime.FindStringSubmatch(strings.TrimSpace(said))
	if w == nil {
		return list, true
	}
	hour, _ := strconv.Atoi(w[1])
	minute, _ := strconv.Atoi(w[2])
	if w[3] != "" {
		if hour < 1 || hour > 12 {
			return list, true
		}
		hour %= 12
		if strings.EqualFold(w[3], "pm") {
			hour += 12
		}
	}
	d := lampTime{At: hour*60 + minute, On: strings.EqualFold(w[5], "on")}
	days := strings.ToLower(w[4])
	switch days {
	case "every day", "daily":
		d.Days, days = everyDay, "every day"
	case "weekdays":
		d.Days = noWeekend
	case "weekend", "weekends":
		d.Days, days = weekend, "weekend"
	}
	name := "all lamps"
	if !slices.Contains(names, w[6]) { // a name can end with a dot, and a sentence does
		w[6] = strings.TrimRight(w[6], ". ")
	}
	if !strings.EqualFold(w[6], name) {
		i := slices.Index(names, w[6])
		if i < 0 {
			i = slices.IndexFunc(names, func(n string) bool { return strings.EqualFold(n, w[6]) })
		}
		if i < 0 {
			return list, true
		}
		name = names[i]
		d.Place, d.Lamp, d.Name = all[i].at.Place.ID, all[i].ID, name
	}
	if hour > 23 || minute > 59 || !d.good() {
		return list, true
	}
	do := fmt.Sprintf("lamp time %02d:%02d %s %s %s", hour, minute, days, strings.ToLower(w[5]), name)
	brief, plug := d.days(), (*bulb)(nil)
	if d.Place == "" {
		brief += ". Plugs are left as they are"
	} else if i := slices.IndexFunc(all, func(b *bulb) bool { return b.Plug && b.ID == d.Lamp && b.at.Place.ID == d.Place }); i >= 0 {
		plug = all[i]
		brief += ". It is a plug: what hangs on it goes " + pick(d.On, "on", "off")
	}
	return act{deed: deed{do, d.clock() + "  " + d.what(), d.days() + ". Look at it and keep it"}, brief: brief, plug: plug, past: "set", does: func(s *Screen) ends { return s.sets(d) }, run: func(s *Screen) {
		s.open(visit{page: "lights"})
		s.openList("times")
		if len(s.lamps.times) < mostSet {
			s.lamps.draft, s.lamps.draws = d, nil
			s.open(visit{page: "time"})
		}
	}}, true
}

// nameTimes: a lamp can have got another name since somebody chose it, and its old one can belong to another lamp now
func (l *lamps) nameTimes() {
	mine := l.bulbs()
	for i, n := range labels(mine) {
		for _, t := range append(slices.Clone(l.times), &l.draft) {
			if t.Place != "" && t.Place == mine[i].at.Place.ID && t.Lamp == mine[i].ID {
				t.Name = n
			}
		}
	}
}

// openList shows a list from its beginning
func (s *Screen) openList(page string) {
	s.little.leaf = 0
	s.open(visit{page: page})
}

// timeRow is their line on the page of the lamps
func (s *Screen) timeRow(c *canvas, r rect) {
	l := &s.lamps
	s.touchable(c, r, func(s *Screen) { s.openList("times") })
	s.places[len(s.places)-1].say = "At set times"
	end := c.text("body", r.x+20, r.y+95, accent, "At set times")
	l.nameTimes()
	say := ""
	for _, t := range l.times {
		if say != "" {
			say += "  ·  "
		}
		say += t.clock() + " " + t.what()
	}
	c.right("body", r.x+r.w-20, r.y+95, grey, c.cut("body", say, r.x+r.w-80-end))
}

func (s *Screen) timeList(c *canvas) {
	l := &s.lamps
	y := s.head(c, "At set times", "", grey) + 24
	if l.timesLost {
		for _, t := range c.lines("body", "I could not write this list down. The last change is gone after the next start.", c.w-2*margin-40, 3) {
			y += 80
			c.text("body", margin+20, y, paint["slow"], t)
		}
		y += 30
	}
	var rows []listed
	l.nameTimes()
	for _, t := range l.times {
		small, k := t.days(), white
		if t.missed(time.Now()) {
			small, k = "Once. I was off at that time, so it was not done", grey
		}
		if t.Place != "" && l.bulb(t.Place, t.Lamp) == nil {
			small, k = small+"  ·  this lamp is not here any more", grey
		}
		rows = append(rows, listed{t.clock() + "  " + t.what(), small, k, func(s *Screen) {
			s.lamps.draft, s.lamps.draws = *t, t
			s.open(visit{page: "time"})
		}})
	}
	if len(l.times) < mostSet {
		rows = append(rows, listed{"New time", "For one lamp, or for all of them", accent, func(s *Screen) {
			s.lamps.draft, s.lamps.draws = lampTime{At: 22*60 + 30, Days: everyDay}, nil
			s.open(visit{page: "time"})
		}})
	} else {
		rows = append(rows, listed{"There is no room for more", "Take one away first", grey, func(*Screen) {}})
	}
	s.list(c, y, rows)
}

func (l *lamps) bulb(place, id string) *bulb {
	for _, b := range l.bulbs() {
		if b.at.Place.ID == place && b.ID == id {
			return b
		}
	}
	return nil
}

// timePage is where one is set
func (s *Screen) timePage(c *canvas) {
	l := &s.lamps
	l.nameTimes()
	d := &l.draft
	y := s.head(c, "At a set time", "", grey) + 60
	wide := c.w - 2*margin
	four := func(n int) rect {
		w := (wide - 3*24) / 4
		return rect{margin + n*(w+24), y, w, 150}
	}
	c.text("title", margin, y+100, white, d.clock())
	y += 150
	for i, x := range []struct {
		say string
		by  int
	}{{"- 1 h", -60}, {"+ 1 h", 60}, {"- 5 min", -5}, {"+ 5 min", 5}} {
		s.choice(c, four(i), x.say, false, func(s *Screen) {
			d := &s.lamps.draft
			d.At = (d.At + x.by + 24*60) % (24 * 60)
		})
	}
	y += 150 + 60
	for i, x := range someDays {
		s.choice(c, four(i), x.say, d.Days == x.days, func(s *Screen) { s.lamps.draft.Days = x.days })
	}
	y += 150 + 60
	name := "All lamps"
	if d.Place != "" {
		name = d.Name
	}
	all := four(0)
	all.w = four(2).x - 24 - margin
	s.choice(c, all, c.cut("body", name, all.w-80)+"  ›", false, func(s *Screen) { s.openList("timelamp") })
	s.places[len(s.places)-1].say = "Which lamp"
	if d.Place != "" {
		s.choice(c, four(2), "On", d.On, func(s *Screen) { s.lamps.draft.On = true })
	}
	s.choice(c, four(3), "Off", !d.On, func(s *Screen) { s.lamps.draft.On = false })
	y += 150 + 30
	say := "Plugs are left as they are: something else than a lamp can hang on them."
	if b := l.bulb(d.Place, d.Lamp); d.Place != "" && b != nil && b.Plug {
		say = "This is a plug. Whatever hangs on it goes " + map[bool]string{true: "on", false: "off"}[d.On] + "."
	} else if d.Place != "" {
		say = ""
	}
	if say != "" {
		for _, t := range c.lines("small", say, wide, 2) {
			y += 56
			c.text("small", margin, y, grey, t)
		}
	}
	s.choice(c, slot(c, 0), "Keep it", true, func(s *Screen) { s.keepTime() })
	if l.draws != nil {
		s.choice(c, slot(c, 1), "Take it away", false, func(s *Screen) {
			l := &s.lamps
			l.times = slices.DeleteFunc(l.times, func(t *lampTime) bool { return t == l.draws })
			s.writeTimes()
			s.timeDone()
		})
	}
}

func (s *Screen) keepTime() {
	l := &s.lamps
	d := l.draft
	d.begins(time.Now())
	if i := slices.Index(l.times, l.draws); i >= 0 && l.draws != nil {
		*l.times[i] = d
	} else if len(l.times) < mostSet {
		l.times = append(l.times, &d)
	}
	s.writeTimes()
	s.timeDone()
}

func (s *Screen) timeDone() {
	s.lamps.draws, s.little.leaf = nil, 0
	s.back()
	s.calm = time.Now().Add(700 * time.Millisecond) // another line lies under the finger now
}

// timeLamp is where the lamp for it is chosen
func (s *Screen) timeLamp(c *canvas) {
	y := s.head(c, "Which lamp?", "", grey) + 24
	pick := func(place, id, name string) func(*Screen) {
		return func(s *Screen) {
			d := &s.lamps.draft
			if d.Place, d.Lamp, d.Name = place, id, name; place == "" {
				d.On = false
			}
			s.little.leaf = 0
			s.back()
		}
	}
	rows := []listed{{"All lamps", "They go off. Plugs are left as they are", white, pick("", "", "")}}
	mine := s.lamps.bulbs()
	names := labels(mine)
	for i, b := range mine {
		small := b.Room
		if b.Plug {
			small = "A plug"
		}
		rows = append(rows, listed{names[i], small, white, pick(b.at.Place.ID, b.ID, names[i])})
	}
	s.list(c, y, rows)
}
