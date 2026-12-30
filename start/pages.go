// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"bytesos/view"
)

var (
	white   = rgb{236, 239, 243}
	grey    = rgb{140, 149, 162}
	faint   = rgb{38, 42, 49}
	press   = rgb{30, 26, 46}
	keyGrey = rgb{38, 38, 47}
	keyLoud = rgb{111, 69, 200}
	accent  = rgb{167, 139, 250} // the dark purple of the name, light enough to read on black
	deep    = rgb{76, 29, 149}
	paint   = map[string]rgb{
		"ok": {62, 207, 142}, "slow": {245, 183, 73}, "cert": {245, 183, 73},
		"down": {255, 105, 105}, "new": {140, 149, 162},
	}
)

const margin = 100

// place is a part of the screen that does something when it is touched.
type place struct {
	rect
	say string // what stands on it, when it is a button
	id  string // which thing of a program it is, see little.go
	do  func(*Screen)
}

type visit struct {
	page  string // home, group, check, device, battery, plug, log, ask, words, button, and the pages of help
	group string
	check string
	shift int    // the first line to show
	laid  [3]int // how wide, how high and how many lines, see paper
}

// Screen is everything the start screen knows. One goroutine owns it.
type Screen struct {
	howFar   howFar    // how far a computer has come that starts from here
	follower *follower // that finds it out
	conf     Config
	root     string // where the files of the system are
	unsaved  bool   // the last change of a setting did not work
	now      time.Time
	house    *House
	trouble  string // why there is no news from the watcher
	own      Own
	way      []visit // the last one is on the screen
	places   []place
	pressed  *rect
	resting  bool
	leaving  leaving     // the device is being switched off
	keep     visit       // the server that stays on the screen when it rests, or the computer that this is a display of
	dark     bool        // somebody has put the screen to rest, so only somebody here wakes it
	window   *window     // through which the screen of another computer is seen, see view.go
	recalled bool        // that was read from the storage
	draft    *draft      // another computer that somebody is adding, see far.go
	around   []view.Near // those that say that they are here
	nears    chan []view.Near
	lamps    lamps
	tvs      tvs
	seeking  bool
	sought   time.Time
	typing   bool // one line of it
	signs    bool // the keys show signs instead of letters
	readable bool // the last letter of a password, because it was typed just now
	farFile  farFile

	lock     *lock     // nil when there is none, see lock.go
	locked   bool      // somebody has to type the number first
	lockRead bool      // from the storage
	pad      pad       // what they have typed of it
	touched  time.Time // the locked screen, so the keys for it are there

	plug      Plug
	computer  *Computer    // the one that was started from here
	door      *Way         // from home to it, nil without a key of home
	knocked   time.Time    // at its door, for the code
	copy      copying      // BytesOS goes from here onto that computer
	fleet     fleet        // the computers that got it from here
	gone      time.Time    // since when it does not answer, while the door may be open
	reading   *Wish        // the question of home that is on the screen
	readAt    time.Time    // since when
	held      place        // what the finger went down on
	heldOn    visit        // and on which page
	told      *Wish        // the one the screen was switched on for
	keys      keying       // our keyboard at a computer that starts
	learned   bool         // a capsule about the computer on the cable is kept
	last      string       // about which one
	described atomic.Value // the name of the computer whose description is kept
	changing  time.Time    // since when it turns into only a drive or back
	loose     bool         // the cable was out since it stopped being the plug
	switching time.Time    // since when it is becoming a plug, or itself again
	helper    Helper       // the other thing it can be on the cable
	help      help         // what it knows about the computer that it helps

	typed string    // own words for the page "ask"
	ears  *hearing  // while the microphone listens
	deaf  string    // why it heard nothing
	big   bool      // the next letter
	drawn string    // the page that is on the screen
	calm  time.Time // until then a press was meant for the page before it

	asked    string
	whom     string    // the own computer that this went to, or nothing, see theirs.go
	thinks   *thinks   // what it thinks about
	asking   time.Time // since when, zero when it is not
	soon     soon      // what has come of the answer
	answer   string
	offers   []string // what the model has named of all that this device can do, see can.go
	badly    bool     // the answer is an error
	by       string   // who answered
	question chan string
	cared    time.Time // the last time that somebody has set the battery
	once     *atOnce   // several things with one press, see atonce.go
	buttons  buttons   // such lists that somebody has kept

	letter   letter      // to the model outside, see outside.go
	outgoing chan string // the text of it, after the yes
	far      bool        // the answer comes from there

	little  little  // the program on the screen
	refused string  // why a ready one was not taken
	shelf   *shelf  // where they are, on a device that is no computer
	making  *making // the one that an AI writes right now
	giving  giving  // the one that goes to the computer on the cable

	spent string // what the last answer of the own model has taken, in words

	pc *pc // on an ordinary computer, see pc.go

	air *overAir // new programs from home, see overair.go
}

func (s *Screen) under(x, y int) (p place) {
	for i := len(s.places) - 1; i >= 0; i-- {
		if s.places[i].has(x, y) {
			return s.places[i]
		}
	}
	return
}

// hold remembers what the finger went down on. The picture may change before it
// comes up again, and then a touch must not do something else.
func (s *Screen) hold(x, y int) {
	s.held, s.heldOn, s.pressed = s.under(x, y), *s.at(), nil
	if s.held.do != nil {
		r := s.held.rect
		s.pressed = &r
	}
}

func (s *Screen) release(x, y int) {
	s.pressed = nil
	if p := s.under(x, y); p.do != nil && p.rect == s.held.rect && p.say == s.held.say && p.id == s.held.id && *s.at() == s.heldOn {
		p.do(s)
	}
	s.held = place{}
}

func (s *Screen) at() *visit { return &s.way[len(s.way)-1] }

func (s *Screen) open(v visit) {
	s.way = append(s.way, v)
	s.leaveTheirs()
	if v.page == "ask" && s.whom != v.check && s.asking.IsZero() { // what another one has said does not belong here
		s.again()
		s.whom = v.check
	}
}

func (s *Screen) back() {
	if len(s.way) > 1 {
		if s.at().page == "ask" {
			s.drop()
		}
		s.way = s.way[:len(s.way)-1]
		s.leaveTheirs()
	}
}

// draw makes the whole picture and notes what can be touched.
func (s *Screen) draw(c *canvas) {
	c.clear()
	s.places = nil
	s.notMixed()
	if s.window != nil {
		s.window.whole = false
	}
	if s.pc != nil {
		s.pcDraw(c)
		return
	}
	m := s.now.Hour()*60 + s.now.Minute()
	c.dx, c.dy, c.dim = m%7*6-18, m/7%7*6-18, 1
	if h := s.now.Hour(); h >= 22 || h < 7 {
		c.dim = .65
	}
	if s.resting {
		s.rest(c, m)
		return
	}
	if s.shut() {
		s.shutPage(c)
		return
	}
	switch v := s.at(); v.page {
	case "lock":
		s.lockPage(c)
	case "group":
		s.group(c, v)
	case "check":
		s.check(c, v)
	case "device":
		s.device(c)
	case "off":
		s.offPage(c)
	case "careful":
		s.carefulPage(c)
	case "battery":
		s.battery(c)
	case "plug":
		s.plugPage(c)
	case "copy":
		s.copyPage(c)
	case "ours":
		s.ourList(c, v)
	case "our":
		s.ourPage(c, v)
	case "log":
		s.log(c, v)
	case "view":
		s.viewPage(c, v)
	case "views":
		s.viewList(c, v)
	case "far":
		s.farPage(c)
	case "lights":
		s.lightList(c, v)
	case "lamps":
		s.lampHomes(c, v)
	case "pair":
		s.pairPage(c)
	case "tvs":
		s.tvList(c, v)
	case "tv":
		s.tvPage(c, v)
	case "tvapps":
		s.tvApps(c, v)
	case "tvadd":
		s.tvAdd(c, v)
	case "tvyes":
		s.tvYes(c)
	case "tvset":
		s.tvSet(c, v)
	case "times":
		s.timeList(c)
	case "time":
		s.timePage(c)
	case "timelamp":
		s.timeLamp(c)
	case "buttons":
		s.buttonList(c)
	case "button":
		s.buttonPage(c, v)
	case "ask":
		s.ask(c)
	case "words":
		s.words(c)
	case "send":
		s.sendPage(c)
	case "programs":
		s.programList(c)
	case "ready":
		s.readyList(c)
	case "program":
		s.program(c)
	case "about":
		s.aboutProgram(c)
	case "to":
		s.toPage(c, v)
	case "away":
		s.awayProgram(c)
	case "making":
		s.makingPage(c)
	case "may":
		s.mayPage(c)
	case "help", "help-look", "help-plan", "help-work", "help-done", "help-did", "help-report":
		s.helpPage(c, v)
	default:
		s.home(c)
	}
}

// touchable must be called before its content is drawn, because the mark for a
// pressed place lies under it.
func (s *Screen) touchable(c *canvas, r rect, do func(*Screen)) {
	s.places = append(s.places, place{rect: r, do: do})
	if s.pressed != nil && *s.pressed == r {
		c.fill(r, press)
	}
}

// rest shows as little as possible: on this kind of screen, black costs nothing.
func (s *Screen) rest(c *canvas, m int) {
	c.dim *= .5
	if w := s.kept(); w != nil {
		s.server(c, &s.keep, *w)
		return
	}
	c.dx, c.dy = 0, 0
	t := s.now.Format("3:04")
	w := c.width("clock", t)
	x := margin + m*131%max(1, c.w-2*margin-w)
	y := 420 + m*97%max(1, c.h-420-3*margin)
	if knows(s.now) {
		c.text("clock", x, y, white, t)
	}
	k, say := paint["new"], ""
	if s.house != nil {
		k = paint[s.house.State]
		if s.house.State != "ok" {
			say = s.house.Summary
		}
	} else if s.trouble != "" {
		say = s.trouble
	}
	c.dot(x+30, y+100, 12, k)
	if say != "" {
		say = c.cut("body", say, c.w-2*margin)
		x = min(x+66, c.w-margin-c.width("body", say))
		c.text("body", x, y+120, k, say)
	}
}

func (s *Screen) summary() (string, rgb) {
	switch {
	case s.house == nil && s.trouble != "":
		return s.trouble, paint["down"]
	case s.house == nil:
		return "Just a moment", grey
	case s.trouble != "":
		return s.trouble, paint["slow"]
	}
	return s.house.Summary, paint[s.house.State]
}

func (s *Screen) home(c *canvas) {
	split := c.w * 47 / 100
	if c.w < c.h {
		s.tall(c)
		return
	}
	s.clock(c, margin, 170, split-2*margin)
	c.text("small", margin, c.h-margin-10, grey, s.conf.Name)
	s.rows(c, split, margin-20, c.w-margin-split, c.h-2*margin+40)
}

// tall is the start page of a device that stands upright.
func (s *Screen) tall(c *canvas) {
	s.clock(c, margin, 170, c.w-2*margin)
	top := c.h * 42 / 100 // below two lines of news
	s.rows(c, margin, top, c.w-2*margin, c.h-top-margin)
}

// time is the big clock with the day above it. AM or PM stands at the end of that line, so a
// long day gets shorter names
func (c *canvas) time(x, y int, now time.Time) {
	end, half := c.text("clock", x-18, y+360, white, now.Format("3:04"))-18, now.Format("PM")
	c.right("body", end, y, grey, half)
	for _, f := range []string{"Monday, January 2", "Monday, Jan 2", "Mon, Jan 2", "Jan 2"} {
		if day := now.Format(f); x+c.width("body", day)+40 <= end-c.width("body", half) {
			c.text("body", x, y, grey, day)
			return
		}
	}
}

func (s *Screen) clock(c *canvas, x, y, w int) {
	s.touchable(c, rect{0, y + 440, x + w + 40, 420}, func(s *Screen) { s.open(visit{page: "log"}) })
	if knows(s.now) {
		c.time(x, y, s.now)
	}
	say, k := s.summary()
	y += 560
	for _, l := range c.lines("title", say, w, 2) {
		c.text("title", x, y, k, l)
		y += 106
	}
	note := ""
	switch {
	case s.house == nil:
	case s.house.Notice != "":
		note = s.house.Notice
	case len(s.house.Events) > 0:
		note = s.when(s.house.Events[0].At) + "  " + s.house.Events[0].Text
	default:
		note = "Watching for " + s.house.Up
	}
	y -= 14
	for _, l := range c.lines("small", note, w, 2) {
		c.text("small", x, y, grey, l)
		y += 64
	}
}

// knows: without a network a phone starts in the year 1970. No clock is better than a wrong one.
func knows(t time.Time) bool { return t.Year() >= 2026 }

func (s *Screen) when(t time.Time) string {
	if !knows(t) {
		return ""
	}
	if s.now.Sub(t) > 20*time.Hour {
		return t.Format("Jan 2")
	}
	return t.Format("3:04 PM")
}

// rows are the widgets of the start page.
func (s *Screen) rows(c *canvas, x, y, w, h int) {
	type row struct {
		do   visit
		draw func(r rect)
	}
	var all []row
	if s.house != nil {
		for _, g := range s.house.Groups {
			all = append(all, row{visit{page: "group", group: g.Name}, func(r rect) { s.groupRow(c, r, g) }})
		}
	}
	all = append(all, row{visit{page: "device"}, func(r rect) { s.ownRow(c, r) }})
	plug := row{visit{page: "plug"}, func(r rect) { s.plugRow(c, r) }}
	helper := row{visit{page: "help"}, func(r rect) { s.helpRow(c, r) }}
	switch { // the way back must never be missing
	case s.helper.Card != "" || s.helper.Off:
		all = append([]row{helper}, all...)
	case s.plug.Card != "" || s.plug.Off:
		all = append([]row{plug}, all...)
	default:
		if s.plug.Ready {
			all = append(all, plug)
		}
		if s.helper.Ready {
			all = append(all, helper)
		}
	}
	if s.pc == nil {
		all = append(all, row{visit{page: "lights"}, func(r rect) { s.lightsRow(c, r) }}, row{visit{page: "views"}, func(r rect) { s.viewsRow(c, r) }})
	}
	if s.shelf != nil {
		all = append(all, row{visit{page: "programs"}, func(r rect) { s.programsRow(c, r) }})
	}
	if s.conf.asks() != nil || s.conf.Outside != nil {
		all = append(all, row{visit{page: "ask"}, func(r rect) { s.askRow(c, r) }})
	}
	if len(s.buttons.all) > 0 && len(all) < 12 { // "Ask" must not go because of it
		all = slices.Insert(all, len(all)-1, row{s.theButtons(), func(r rect) { s.buttonsRow(c, r) }})
	}
	if s.tvs.hidden = s.pc == nil && len(all) >= 12; s.pc == nil && !s.tvs.hidden { // else the page "Lights" leads to them
		at := slices.IndexFunc(all, func(r row) bool { return r.do.page == "lights" }) + 1
		all = slices.Insert(all, at, row{s.theTVs(), func(r rect) { s.tvsRow(c, r) }})
	}
	all = all[:min(len(all), 12)] // more pages come when somebody needs them
	lines := min(len(all), 6)     // the last ones stand beside each other when there are more
	each := min(h/lines, 340)
	y += (h - each*lines) / 2
	alone := 2*lines - len(all)
	for i, a := range all {
		r := rect{x, y + i*each, w, each}
		if i >= alone && len(all) > lines {
			n := i - alone
			r = rect{x + n%2*w/2, y + (alone+n/2)*each, w / 2, each}
		}
		s.touchable(c, r, func(s *Screen) { s.open(a.do) })
		if i > 0 {
			c.fill(rect{r.x + 40, r.y - 1, r.w - 80, 2}, faint)
		}
		a.draw(r)
	}
}

func tally(g Group) (string, string) {
	down, slow, fresh := 0, 0, 0
	for _, r := range g.Rows {
		switch r.State {
		case "down":
			down++
		case "slow", "cert":
			slow++
		case "new":
			fresh++
		}
	}
	switch {
	case down > 0:
		return fmt.Sprintf("%d down", down), "down"
	case slow > 0:
		return fmt.Sprintf("%d to watch", slow), "slow"
	case fresh > 0:
		return "looking", "new"
	}
	return fmt.Sprintf("all %d work", len(g.Rows)), "ok"
}

func (s *Screen) groupRow(c *canvas, r rect, g Group) {
	mid := r.y + r.h/2
	say, state := tally(g)
	c.right("body", r.x+r.w-40, mid-20, paint[state], say)
	c.text("title", r.x+40, mid-16, white, c.cut("title", g.Name, r.w-140-c.width("body", say)))
	step := min(42, (r.w-80-24)/max(1, len(g.Rows)-1))
	for i, w := range g.Rows {
		c.dot(r.x+40+12+i*step, mid+72, min(11, float64(step)/2-2), paint[w.State])
	}
}

func (s *Screen) ownRow(c *canvas, r rect) {
	mid := r.y + r.h/2 - max(0, 250-r.h)/2 // there is more below the middle than above it
	c.text("title", r.x+40, mid-16, white, "This device")
	if s.own.Battery < 0 {
		c.text("small", r.x+40, mid+86, grey, strings.Join(s.ownFacts(), "  ·  "))
		return
	}
	c.right("body", r.x+r.w-40, mid-20, white, fmt.Sprintf("%d %%", s.own.shown()))
	k := paint["ok"]
	if s.own.shown() < 20 {
		k = paint["down"]
	}
	c.fill(rect{r.x + 40, mid + 26, r.w - 80, 8}, faint)
	c.fill(rect{r.x + 40, mid + 26, (r.w - 80) * s.own.shown() / 100, 8}, k)
	c.text("small", r.x+40, mid+104, grey, c.cut("small", strings.Join(s.ownFacts(), "  ·  "), r.w-80))
}

func (s *Screen) ownFacts() (f []string) {
	if s.own.MilliW > 0 {
		f = append(f, fmt.Sprintf("%.2f W", float64(s.own.MilliW)/1000))
	}
	if s.own.Heat >= 0 {
		f = append(f, fmt.Sprintf("%d °C", s.own.Heat))
	}
	if s.own.Charging != "" {
		f = append(f, "battery "+s.own.Charging)
	}
	return f
}

func (s *Screen) askRow(c *canvas, r rect) {
	mid := r.y + r.h/2
	c.text("title", r.x+40, mid-16, accent, "Ask")
	say := s.conf.who()
	if r.w < 800 {
		say = ""
	}
	switch {
	case s.whom != "": // that was about a computer, and its own AI
	case !s.asking.IsZero():
		say = "thinking…"
	case s.once.here() && s.once.busy():
		say = "at work"
	case s.once.here():
		say = "done"
	case s.answer != "" && !s.badly:
		if say = "has answered"; r.w < 800 {
			say = "answered"
		}
	}
	c.right("body", r.x+r.w-40, mid-20, grey, c.cut("body", say, r.w-320))
	all := questions
	if a := s.conf.asks(); a != nil {
		all = a.Questions
	}
	c.text("small", r.x+40, mid+76, grey, c.cut("small", all[0], r.w-80))
}

// head is the upper edge of every page but the first. All of its left half
// leads back, because a finger is not a mouse.
func (s *Screen) head(c *canvas, title, right string, k rgb) (y int) {
	s.touchable(c, rect{0, 0, c.w / 2, 230}, func(s *Screen) { s.back() })
	x := c.text("title", margin-10, 170, accent, "‹")
	w := c.width("body", right)
	c.text("title", x+40, 170, white, c.cut("title", title, c.w-2*margin-w-140))
	c.text("body", c.w-margin-w, 166, k, right)
	c.fill(rect{margin, 230, c.w - 2*margin, 2}, faint)
	return 232
}

func (s *Screen) group(c *canvas, v *visit) {
	var g Group
	if s.house != nil {
		for _, o := range s.house.Groups {
			if o.Name == v.group {
				g = o
			}
		}
	}
	say, state := tally(g)
	if len(g.Rows) == 0 {
		say = ""
	}
	y := s.head(c, v.group, say, paint[state]) + 24
	columns := 1
	for columns < 3 && len(g.Rows) > 6*columns {
		columns++
	}
	if c.w < c.h {
		columns = min(columns, 2)
	}
	room := c.h - margin/2 - y
	lines := (len(g.Rows) + columns - 1) / columns
	each := min(150, room/max(1, lines))
	shown := lines
	if each < 92 { // smaller than a fingertip: show a part and a way to the rest
		each, shown = 92, room/92-1
	}
	colW := (c.w - 2*margin - (columns-1)*50) / columns
	perPage := shown * columns
	rows := g.Rows[min(v.shift, len(g.Rows)):]
	for i, w := range rows[:min(perPage, len(rows))] {
		r := rect{margin + i/shown*(colW+50), y + i%shown*each, colW, each}
		s.touchable(c, r, func(s *Screen) { s.open(visit{page: "check", group: v.group, check: w.Name}) })
		foot, k := r.y+each/2+20, paint[w.State]
		c.dot(r.x+34, foot-20, 13, k)
		t, tk := "", grey
		switch {
		case w.Health != nil && (w.State == "down" || w.State == "slow"): // it may answer, and one of its disks is hot
			if t, tk = w.Text, k; c.width("small", t) > colW-76-60-c.width("body", w.Name) {
				t = map[string]string{"down": "problem", "slow": "watch"}[w.State]
			}
		case w.State == "down":
			t, tk = "down", k
		case w.State != "new" && w.MS > 0:
			t = fmt.Sprintf("%d ms", w.MS)
		}
		if t != "" {
			c.right("small", r.x+colW-20, foot-2, tk, t)
		}
		c.text("body", r.x+76, foot, white, c.cut("body", w.Name, colW-76-40-c.width("small", t)))
	}
	if shown < lines {
		r := rect{margin, y + shown*each, c.w - 2*margin, each}
		s.touchable(c, r, func(s *Screen) {
			if v.shift += perPage; v.shift >= len(g.Rows) {
				v.shift = 0
			}
		})
		c.right("body", r.x+r.w-20, r.y+each/2+20, accent, fmt.Sprintf("%d more ›", max(0, len(rows)-perPage)))
	}
}

func (s *Screen) check(c *canvas, v *visit) {
	if w := s.row(v); w != nil && w.Health != nil {
		s.server(c, v, *w)
		return
	}
	y := s.head(c, v.check, v.group, grey) + 220
	if s.house == nil {
		return
	}
	for _, g := range s.house.Groups {
		for _, w := range g.Rows {
			if g.Name != v.group || w.Name != v.check {
				continue
			}
			for _, l := range c.lines("big", strings.ToUpper(w.Text[:min(1, len(w.Text))])+w.Text[min(1, len(w.Text)):], c.w-2*margin, 2) {
				c.text("big", margin-6, y, paint[w.State], l)
				y += 180
			}
			y += 40
			s.facts(c, y, [][2]string{
				{"Answers after", fmt.Sprintf("%d ms", w.MS)},
				{"Like this for", w.Since},
				{"Good looks", fmt.Sprintf("%.1f %%", w.Good)},
			})
			return
		}
	}
	c.text("body", margin, y, grey, "This is not on the list any more.")
}

// facts are a few numbers side by side.
func (s *Screen) facts(c *canvas, y int, f [][2]string) {
	n := 3
	if c.w < c.h {
		n = 2
	}
	colW := (c.w - 2*margin) / n
	for i, a := range f {
		x, foot := margin+i%n*colW, y+i/n*330
		c.text("small", x, foot, grey, a[0])
		style := "big"
		if c.width(style, a[1]) > colW-60 {
			style = "title"
		}
		c.text(style, x-4, foot+160, white, c.cut(style, a[1], colW-60))
	}
}

func (s *Screen) device(c *canvas) {
	o := s.own
	y := s.head(c, "This device", "Linux "+o.Linux, grey) + 130
	f := [][2]string{}
	add := func(ok bool, name, format string, a ...any) {
		if ok {
			f = append(f, [2]string{name, fmt.Sprintf(format, a...)})
		}
	}
	add(o.Battery >= 0, "Battery", "%d %%", o.shown())
	add(o.MilliW > 0, "It draws", "%.2f W", float64(o.MilliW)/1000)
	add(o.Heat >= 0, "Hottest part", "%d °C", o.Heat)
	add(o.MemUsed >= 0, fmt.Sprintf("Memory, of %d MB", o.MemAll), "%d MB", o.MemUsed)
	add(o.MHz > 0, "Speed", "%d MHz", o.MHz)
	add(o.Up > 0, "Running for", "%s", span(o.Up))
	s.facts(c, y, f)
	r := rect{margin - 40, c.h - 300, 800, 170}
	s.touchable(c, r, func(s *Screen) { s.dark = true; s.sleep() })
	c.text("title", r.x+40, r.y+116, accent, "Rest the screen")
	if o.Battery >= 0 && o.Limit > 0 {
		r = rect{r.x + r.w + 40, r.y, 460, r.h}
		s.touchable(c, r, func(s *Screen) { s.unsaved = false; s.open(visit{page: "battery"}) })
		c.text("title", r.x+40, r.y+116, accent, "Battery")
	}
	if r = (rect{r.x + r.w + 40, r.y, 340, r.h}); r.x+r.w > c.w-margin+40 {
		r.x, r.y = margin-40, r.y-r.h
	}
	s.touchable(c, r, func(s *Screen) { s.pad = pad{}; s.open(visit{page: "lock"}) })
	c.text("title", r.x+40, r.y+116, accent, "Lock")
	if s.isCareful() {
		s.touchable(c, rect{margin - 20, r.y - 100, 1200, 100}, func(s *Screen) { s.open(visit{page: "careful"}) })
		c.text("small", margin, r.y-30, accent, "A careful start: most things are left out")
		return
	}
	c.text("small", margin, r.y-30, grey, c.cut("small", s.air.says(), c.w-2*margin))
}

// choice is one of several answers, of which one is always chosen.
func (s *Screen) choice(c *canvas, r rect, say string, chosen bool, do func(*Screen)) {
	s.touchable(c, r, do)
	if n := len(s.places); n > 0 && s.places[n-1].rect == r {
		s.places[n-1].say = say
	}
	if chosen {
		c.fill(r, deep)
	} else { // only a frame: every lit point costs power
		for _, l := range []rect{{r.x, r.y, r.w, 3}, {r.x, r.y + r.h - 3, r.w, 3}, {r.x, r.y, 3, r.h}, {r.x + r.w - 3, r.y, 3, r.h}} {
			c.fill(l, grey)
		}
	}
	c.text("body", r.x+(r.w-c.width("body", say))/2, r.y+r.h/2+18, white, say)
}

// battery is where the owner says how full is full.
func (s *Screen) battery(c *canvas) {
	o, wide := s.own, c.w-2*margin
	y := s.head(c, "Battery", fmt.Sprintf("%d %%", o.shown()), white) + 120
	c.text("body", margin, y, white, "Stop charging at")
	y += 50
	w := (wide - 24*(len(limits)-1)) / len(limits)
	for i, n := range limits {
		s.choice(c, rect{margin + i*(w+24), y, w, 150}, fmt.Sprintf("%d %%", n), n == o.Limit, func(s *Screen) { s.setCare(n, o.Ready) })
	}
	y += 150 + 130
	c.text("body", margin, y, white, "On the cable")
	y += 50
	w = (wide - 24) / 2
	s.choice(c, rect{margin, y, w, 150}, "Rest at half", !o.Ready, func(s *Screen) { s.setCare(o.Limit, false) })
	s.choice(c, rect{margin + w + 24, y, w, 150}, "Stay charged", o.Ready, func(s *Screen) { s.setCare(o.Limit, true) })
	y += 150 + 110
	say := fmt.Sprintf("Your limit is shown as 100 %%. Right now the battery holds %d %% of all it could.", o.Battery)
	if o.Limit == 100 {
		say = "A battery that is always full ages fastest."
	}
	for _, t := range c.lines("body", say, wide, 3) {
		c.text("body", margin, y, grey, t)
		y += 72
	}
	y += 20
	for _, t := range c.lines("body", "Half is best while it stays on the cable. Charged is for carrying it around.", wide, 3) {
		c.text("body", margin, y, grey, t)
		y += 72
	}
	if s.unsaved {
		c.text("body", margin, y+20, paint["down"], "That could not be saved.")
	}
}

func (s *Screen) setCare(limit int, ready bool) {
	s.cared = time.Now()
	err := writeCare(s.root, limit, ready)
	if err != nil {
		log.Print("battery setting: ", err)
	}
	s.unsaved = err != nil
	s.own = readOwn(s.root)
}

func span(d time.Duration) string {
	switch h := int(d.Hours()); {
	case h >= 48:
		return fmt.Sprintf("%d days", h/24)
	case h >= 1:
		return fmt.Sprintf("%d h %d min", h, int(d.Minutes())%60)
	}
	return fmt.Sprintf("%d min", int(d.Minutes()))
}

func (s *Screen) log(c *canvas, v *visit) {
	say, k := s.summary()
	y := s.head(c, "What happened", c.cut("body", say, c.w/2-margin), k) + 30
	if s.house == nil || len(s.house.Events) == 0 {
		c.text("body", margin, y+90, grey, "Nothing yet.")
		return
	}
	for _, e := range s.house.Events {
		l := c.lines("body", e.Text, c.w-2*margin-420, 2)
		if y+80*len(l)+30 > c.h-margin/2 {
			break
		}
		k := paint["ok"]
		if e.Bad {
			k = paint["down"]
		}
		c.dot(margin+13, y+48, 13, k)
		c.text("small", margin+60, y+66, grey, s.when(e.At))
		for _, t := range l {
			c.text("body", margin+420, y+68, white, t)
			y += 80
		}
		y += 30
	}
}

func (s *Screen) ask(c *canvas) {
	all := questions
	if a := s.conf.asks(); a != nil {
		all = a.Questions
	}
	title, say := "Ask", ""
	its := s.theirs()
	if its != nil {
		all, title, say = theirQuestions, "Ask "+its.Label, "its own small AI"
	} else {
		say = s.conf.who()
	}
	if s.asked != "" && s.asking.IsZero() && !s.badly && s.by != "" {
		say = "answered by " + s.by
	} else if s.asked != "" && s.far {
		say = "asked " + s.conf.Outside.Name
	}
	y := s.head(c, title, say, grey) + 40
	field := rect{margin - 40, y, c.w - 2*margin + 80, 210}
	if s.asked == "" {
		if s.pressed != nil && *s.pressed == field {
			c.fill(field, press)
		}
		k, t := white, s.typed+"_"
		if s.typed == "" && s.pc != nil {
			k, t = grey, "Type what you want, or choose one"
		} else if s.typed == "" {
			k, t = grey, "Type your own question, or choose one"
		}
		if s.typed == "" && c.width("title", t) > c.w-2*margin {
			t, _, _ = strings.Cut(t, ",")
		}
		for c.width("title", t) > c.w-2*margin { // the end is what somebody is writing
			_, n := utf8.DecodeRuneInString(t)
			t = t[n:]
		}
		c.text("title", margin, y+136, k, t)
		c.fill(rect{margin, y + 190, c.w - 2*margin, 4}, accent)
		y += 240
	}
	if s.asked == "" {
		high := min(210, (c.h-240-y)/max(1, len(all)))
		for _, q := range all {
			r := rect{margin - 40, y, c.w - 2*margin + 80, high}
			s.touchable(c, r, func(s *Screen) { s.put(q) })
			c.text("title", margin, y+high/2+31, white, c.cut("title", q, c.w-2*margin-100))
			c.right("title", c.w-margin, y+high/2+31, accent, "›")
			y += high
		}
		// Last, because Enter means the first question
		s.places = append(s.places, place{rect: field, do: func(s *Screen) { s.open(visit{page: "words"}) }})
		note := "It sees this board and answers at home. When this device can do what you want, it offers that, and you decide."
		if s.conf.Agent == nil {
			note = "It sees this board and answers on this device. It cannot change anything."
		}
		if s.pc != nil {
			note = "The small model on this computer reads it. When this computer can do what you want, it offers that, and you decide. Otherwise it answers, and it can be wrong."
		}
		if its != nil {
			note = "Your question goes there with what stands on that computer's own page, and nothing about your home. A small AI can be wrong."
		} else if s.conf.Agent == nil && s.conf.Own == nil {
			note = "There is no model at home. Before anything leaves your home, you see it here first."
		}
		say := c.lines("small", note, c.w-2*margin, 2)
		for i, l := range say {
			c.text("small", margin, c.h-margin-(len(say)-1-i)*64, grey, l)
		}
		return
	}
	c.text("body", margin, y+80, grey, c.cut("body", s.asked, c.w-2*margin))
	y += 230
	if s.pc == nil && its == nil && s.asking.IsZero() && !s.badly && !s.far {
		if list, over, alone := s.together(); len(list) > 0 || s.once.here() {
			s.askList(c, y, list, over, alone)
			s.askFoot(c)
			return
		}
	}
	var can []deed
	if s.pc != nil {
		can = s.pc.still()
	} else if s.asking.IsZero() && !s.badly {
		can = s.still()
	}
	if len(can) > 0 {
		say := "This computer can do that:"
		if s.pc == nil {
			say = "I can do that:"
		}
		c.text("small", margin, y-60, grey, say)
		wide := c.w - 2*margin
		if half := wide/2 - 60; len(can) > 1 && c.w > c.h && !slices.ContainsFunc(can, func(d deed) bool { return c.width("title", d.title) > half-100 }) {
			wide = half // beside each other, so there is more room for the answer
		}
		for i, d := range can {
			x := margin
			if wide < c.w/2 {
				x += i * (wide + 120)
			}
			r := rect{x - 40, y - 30, wide + 80, 200}
			s.touchable(c, r, func(s *Screen) {
				if s.pc == nil {
					s.do(d.do)
					return
				}
				switch d.do {
				case "off", "restart": // these ask nobody again, so that page does
					s.open(visit{page: "off"})
				case "strong":
					s.pc.order(Order{Do: d.do, Body: []byte(s.asked)})
				default:
					s.pc.want(d.do)
				}
			})
			s.places[len(s.places)-1].say = d.title // the other one can come to the same place
			style := "title"
			if c.width(style, d.title) > wide-100 { // a long name may be smaller, but not cut
				style = "body"
			}
			c.text(style, x, y+74, accent, c.cut(style, d.title, wide-100))
			c.right("title", x+wide, y+74, accent, "›")
			c.text("small", x, y+140, grey, c.cut("small", d.small, wide))
			if wide > c.w/2 || i == len(can)-1 {
				y += 210
			}
		}
		y += 110
	}
	switch {
	case !s.asking.IsZero():
		said, read := s.soFar()
		if said != "" {
			s.says(c, y, said, len(can) > 0)
			return
		}
		say := "Thinking"
		if s.far {
			say = "Waiting for " + s.conf.Outside.Name
		} else if read > 0 && read < 100 {
			say = fmt.Sprintf("Reading, %d %%", read)
		}
		c.text("title", margin, y, accent, fmt.Sprintf("%s… %d s", say, int(s.now.Sub(s.asking).Seconds())))
		if s.whom != "" && s.now.Sub(s.asking) > 30*time.Second {
			c.text("body", margin, y+100, grey, c.cut("body", "An old computer needs a while. Going back ends it.", c.w-2*margin))
		}
		return
	case s.badly:
		for _, l := range c.lines("title", s.answer, c.w-2*margin, 3) {
			c.text("title", margin, y, paint["down"], l)
			y += 110
		}
	case s.far:
		var all []part
		for l := range strings.SplitSeq(s.answer, "\n") {
			if strings.TrimSpace(l) != "" {
				all = append(all, part{say: l})
			}
		}
		s.paper(c, y-20, all)
	default:
		y = s.says(c, y, s.answer, len(can) > 0)
		took := s.took(its)
		say := c.lines("small", took, c.w-2*margin, 2)
		if y-10+(len(say)-1)*58 > c.h-240 { // the words of the answer come first
			short, _, more := strings.Cut(took, ",")
			say = c.lines("small", short+pick(more, ".", ""), c.w-2*margin, 1)
		}
		for i, l := range say {
			c.text("small", margin, y-10+i*58, grey, l)
		}
	}
	if s.answer == "" && s.asking.IsZero() && len(can) == 0 {
		say := "Not asked yet" // the letter was not sent
		if s.pc != nil && s.pc.sure {
			say = "Not now, this computer is busy"
		} else if len(s.offers) > 0 {
			say = "That does not work just now"
		}
		c.text("title", margin, y, grey, say)
	}
	s.askFoot(c)
}

// askFoot is what can come after an answer
func (s *Screen) askFoot(c *canvas) {
	if s.theirs() == nil {
		s.stronger(c)
	}
	r := rect{margin - 40, c.h - 220, 900, 170}
	s.touchable(c, r, func(s *Screen) {
		s.again()
	})
	c.text("title", margin, r.y+116, accent, "Ask something else")
}

// says is an answer, or its beginning
func (s *Screen) says(c *canvas, y int, text string, small bool) int {
	style, step, end := "title", 112, c.h-220
	if c.w < c.h && s.conf.Outside != nil {
		end = c.h - 390 // the button for the stronger one stands above the other, see stronger
	}
	room := max(1, (end-y)/step)
	if small || len(c.lines(style, text, c.w-2*margin, room+1)) > room {
		style, step = "body", 86
		room = max(1, (end-y)/step)
	}
	for _, l := range c.lines(style, text, c.w-2*margin, room) {
		c.text(style, margin, y, white, l)
		y += step
	}
	return y
}

// took is what the model on this device has used up for the answer that stands there
func (s *Screen) took(its *mine) string {
	switch {
	case s.answer == "" || s.badly || its != nil:
		return ""
	case s.pc != nil:
		return s.pc.look.Spent
	}
	return s.spent
}

func (s *Screen) put(q string) {
	if !s.asking.IsZero() {
		return
	}
	if v := s.at(); v.page == "ask" && v.check != "" {
		if m := s.our(v.check); m != nil {
			s.askTheirs(m, q)
		}
		return
	}
	s.whom = ""
	if s.conf.Agent == nil && s.conf.Own == nil {
		s.asked, s.answer, s.badly, s.far, s.typed, s.offers = q, "", false, false, "", nil
		s.write()
		return
	}
	select {
	case s.question <- q:
		s.once.leave()
		s.asked, s.answer, s.badly, s.far, s.asking, s.typed, s.offers = q, "", false, false, s.now, "", nil
	default:
	}
}
