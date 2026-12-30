// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"bytesos/programs"
	"bytesos/programs/keep"
	"bytesos/programs/ready"
)

// Programs that an AI has written for somebody, see ../programs. This part only draws their
// pages and passes on what was pressed. What a program does and remembers is with the first
// program of a computer, or in shelf.go. Each step of one runs in a locked room.

// Running is the program on the screen, and what it says
type Running = keep.Running

type little struct {
	now   *Running
	name  string        // the one that somebody has opened
	sent  time.Time     // when its step was sent, zero when it has answered
	next  time.Time     // when it wants to know the time
	every time.Duration // from then to the next time
	moved time.Time     // when something on its page has changed
	leaf  int           // which part of a long page
	on    string        // the thing on which the frame is. It stays there when the page changes
}

// tell passes a deed or a wish on to whoever has the programs: the first program of a
// computer, or this one itself, see shelf.go
func (s *Screen) tell(do string, what any) {
	if s.pc == nil {
		s.shelf.take(s, what)
		return
	}
	if b, err := json.Marshal(what); err == nil {
		s.pc.order(Order{do, b})
	}
}

func (s *Screen) programNames() []string {
	if s.pc != nil {
		return s.pc.look.Programs
	}
	return s.shelf.names()
}

// step passes something on to the program on the screen. What somebody presses while it still
// works at the step before is not lost, the first program does one after the other.
func (s *Screen) step(d keep.Deed) {
	l := &s.little
	d.Name = l.name
	if d.Do == "time" && !l.sent.IsZero() && s.now.Sub(l.sent) < time.Minute {
		return
	}
	l.sent = s.now
	s.tell("program", d)
}

func (s *Screen) openProgram(name string) {
	s.little = little{name: name}
	s.open(visit{page: "program"})
	s.step(keep.Deed{Do: "open"})
}

// arrived is what the first program says about a step, or that a new program is ready
// opened says that it has just come to the screen by itself, and ended that a clock on the
// screen has stopped: whoever waited for that wants to see it.
func (s *Screen) arrived(r *Running) (opened, ended bool) {
	if s.refused = ""; r.Refused {
		s.refused = r.Error
		return false, false
	}
	l := &s.little
	_, ticks := s.due()
	page := s.at().page
	switch opened = r.New && (page == "home" || page == "programs" || page == "making" || s.resting); { // a server can stay on the resting screen
	case opened: // also when it is a new text for the one that was there last
		s.way = append(s.way[:1], visit{page: "programs"}, visit{page: "program"})
		*l = little{name: r.Name}
		if s.pc != nil {
			s.pc.focus = s.chosen()
		}
	case l.name != r.Name: // a late answer is nobody's business any more
		return false, false
	}
	first := l.now == nil
	if first || !reflect.DeepEqual(l.now.Page, r.Page) {
		l.moved = s.now
	}
	l.now, l.sent, l.next = r, time.Time{}, time.Time{}
	if first && s.pc != nil && s.at().page == "program" {
		s.pc.focus = s.chosen()
	}
	if r.Every > 0 && r.Error == "" {
		l.every = time.Duration(min(max(r.Every, 0.2), 3600) * float64(time.Second))
		l.next = s.now.Add(l.every)
	}
	return opened, ticks && l.next.IsZero()
}

// due is when the program on the screen wants to know the time. It costs nothing while
// nobody looks at it.
func (s *Screen) due() (t time.Time, ok bool) {
	l := &s.little
	return l.next, s.at().page == "program" && !s.resting && !l.next.IsZero()
}

// moves says that a program on the screen changes by itself, so the screen stays on for it. Many
// a timer goes on asking for the time when it is over, and then there is nothing more to see.
func (s *Screen) moves(now time.Time, rest time.Duration) bool {
	l := &s.little
	_, ticks := s.due()
	return ticks && now.Sub(l.moved) < max(rest, 2*l.every)
}

func (s *Screen) programList(c *canvas) {
	all := s.programNames()
	right := ""
	if s.shelf != nil && s.shelf.all.Unsaved() {
		right = "cannot be saved now"
	}
	y := s.head(c, "Programs", right, paint["slow"]) + 30
	if s.refused != "" {
		for _, l := range c.lines("body", upper(s.refused)+".", c.w-2*margin, 3) {
			c.text("body", margin, y+50, paint["slow"], l)
			y += 70
		}
		y += 20
	}
	rows := []listed{{"Make a new one", "Say what you need, and an AI writes it", accent, func(s *Screen) {
		s.typed = ""
		s.open(visit{page: "words", group: "make"})
	}}}
	if m := s.making; m != nil {
		title, small := m.title(), m.who+" is at it"
		if m.why != "" {
			small = "It did not work"
		}
		rows[0] = listed{title, small, accent, func(s *Screen) { s.open(visit{page: "making"}) }}
	} else if s.pc == nil && !s.conf.writes() {
		rows = nil
	}
	if len(all) < keep.Most {
		rows = append(rows, listed{"Take a ready one", "A timer, a list, a calculator, a game", accent, func(s *Screen) {
			s.little.leaf = 0
			s.open(visit{page: "ready"})
		}})
	}
	for _, n := range all {
		rows = append(rows, listed{n, "", white, func(s *Screen) { s.openProgram(n) }})
	}
	s.list(c, y, rows)
}

// readyList has the small programs that nobody has to wait for
func (s *Screen) readyList(c *canvas) {
	y := s.head(c, "Ready ones", "", grey) + 30
	var rows []listed
	for _, o := range ready.All() {
		rows = append(rows, listed{o.Name, strings.ToUpper(o.Wish[:1]) + o.Wish[1:], white, func(s *Screen) { s.takeReady(o.Name) }})
	}
	s.list(c, y, rows)
}

func (s *Screen) takeReady(name string) {
	s.little, s.refused = little{}, ""
	s.way = append(s.way[:1], visit{page: "programs"}) // from there it opens by itself
	s.tell("program", keep.Deed{Do: "ready", Name: name})
}

type listed struct {
	title, small string
	k            rgb
	do           func(*Screen)
}

func (s *Screen) list(c *canvas, y int, rows []listed) {
	l := &s.little
	room := max(1, (c.h-y-40)/170)
	if len(rows) > room {
		n := room - 1
		from := min(l.leaf, (len(rows)-1)/n) * n
		last := from+n >= len(rows)
		rows = append([]listed(nil), rows[from:min(from+n, len(rows))]...)
		rows = append(rows, listed{"More", "", grey, func(s *Screen) {
			if s.little.leaf++; last {
				s.little.leaf = 0
			}
		}})
	}
	high := min(230, (c.h-y-40)/len(rows))
	for i, r := range rows {
		b := rect{margin - 40, y + i*high, c.w - 2*margin + 80, high}
		s.touchable(c, b, r.do)
		s.places[len(s.places)-1].say = r.title
		foot := b.y + high/2 + 24
		if r.small != "" && high >= 190 {
			foot -= 36
			c.text("small", margin, foot+66, grey, c.cut("small", r.small, c.w-2*margin))
		} else if at := margin + max(620, c.width("title", r.title)+60); r.small != "" && c.w-margin-at > 700 { // no room below, but beside it
			c.text("small", at, foot, grey, c.cut("small", r.small, c.w-margin-at-100))
		}
		c.text("title", margin, foot, r.k, c.cut("title", r.title, c.w-2*margin-100))
		c.right("title", c.w-margin, foot, accent, "›")
	}
}

// aboutProgram is what somebody can do with a program besides using it
func (s *Screen) aboutProgram(c *canvas) {
	l, send := &s.little, s.mayGive() // home was let in there, so somebody has compared the codes
	y := s.head(c, l.name, "", grey) + 40
	if r := l.now; r != nil {
		// It can have come from another device. Then the other words are not ours, so they stand in quotes,
		// and however long they are, the first sentence stays
		quoted := func(s string) string { return `"` + strings.ReplaceAll(plain.Replace(s), `"`, "'") + `"` }
		say := "It sees nothing of this device and cannot reach the network."
		if r.By != "" {
			say += "\nWritten by " + quoted(r.By)
		}
		say += "\nMade from these words: " + quoted(r.Wish)
		k, text := grey, c.lines("body", plain.Replace(say), c.w-2*margin, 5)
		end := y + 76*len(text)
		if g := s.giving; send && s.given(l.name) {
			if g.bad {
				k = paint["down"]
			}
			text = c.lines("body", g.say, c.w-2*margin, 5)
			s.giving.seen = !g.busy
		}
		for _, t := range text {
			c.text("body", margin, y+60, k, t)
			y += 76
		}
		y = max(y, end) + 50 // what is below stays where it is
	}
	type choice = struct {
		say string
		do  func(*Screen)
	}
	all := []choice{
		{"Change it", func(s *Screen) {
			s.typed = ""
			s.open(visit{page: "words", group: "make", check: l.name})
		}},
		{"Let it begin anew", func(s *Screen) { s.open(visit{page: "away", group: "anew"}) }},
		{"Take it away", func(s *Screen) { s.open(visit{page: "away"}) }},
	}
	if send {
		one := choice{"Send it to the computer", func(s *Screen) { s.giveProgram(l.name) }}
		if len(s.ours()) > 0 { // so there can be several
			one = choice{"Send it to a computer", func(s *Screen) { s.open(visit{page: "to", check: l.name}) }}
		}
		all = append(all[:1:1], append([]choice{one}, all[1:]...)...)
	}
	for i, a := range all {
		r := rect{margin - 40, y, c.w - 2*margin + 80, 190}
		if i == 0 && s.making.busy() { // one after the other
			c.text("title", margin, y+122, grey, a.say)
			c.right("body", c.w-margin, y+118, grey, "after the one being written")
			y += 190
			continue
		}
		if i == 1 && send && s.giving.busy {
			c.text("title", margin, y+122, grey, a.say)
			y += 190
			continue
		}
		s.touchable(c, r, a.do)
		s.places[len(s.places)-1].say = a.say
		c.text("title", margin, y+122, white, a.say)
		c.right("title", c.w-margin, y+122, accent, "›")
		y += 190
	}
}

func (s *Screen) awayProgram(c *canvas) {
	l := &s.little
	title, say, yes, no := "Take it away?", "\""+l.name+"\" and everything that it remembers will be gone.", "Take it away", "Keep it"
	do := func(s *Screen) {
		s.step(keep.Deed{Do: "away"})
		s.little = little{}
		s.way = append(s.way[:1], visit{page: "programs"})
	}
	if s.at().group == "anew" {
		title, say, yes, no = "Begin anew?", "\""+l.name+"\" will forget everything.", "Begin anew", "Leave it"
		do = func(s *Screen) {
			s.way = append(s.way[:1], visit{page: "programs"}, visit{page: "program"})
			s.step(keep.Deed{Do: "anew"})
		}
	}
	y := s.head(c, title, "", grey) + 130
	for _, t := range c.lines("title", say, c.w-2*margin, 4) {
		c.text("title", margin, y, white, t)
		y += 110
	}
	wide := min(760, (c.w-2*margin-60)/2)
	s.choice(c, rect{margin, y + 20, wide, 180}, yes, false, do)
	s.choice(c, rect{margin + wide + 60, y + 20, wide, 180}, no, false, func(s *Screen) { s.back() })
}

// block is a part of a page that stays together
type block struct {
	kind  string
	lines []programs.Line
}

func blocks(page []programs.Line) (all []block) {
	for _, l := range page {
		if n := len(all); l.Kind == "button" && n > 0 && all[n-1].kind == "button" {
			all[n-1].lines = append(all[n-1].lines, l)
			continue
		}
		all = append(all, block{l.Kind, []programs.Line{l}})
	}
	return
}

const (
	rowHigh    = 124
	buttonHigh = 150
	gapHigh    = 24
	cellLow    = 90 // the smallest one that a finger can press

	fieldID = "field:"
)

// beside is how many of these buttons fit next to each other
func beside(c *canvas, b block, w int) int {
	most := 0
	for _, l := range b.lines {
		most = max(most, c.width("body", plain.Replace(l.Text))+110)
	}
	return max(1, min(len(b.lines), 4, (w+gapHigh)/(most+gapHigh)))
}

// large is the style for the large thing of a page
func large(c *canvas, say string, w, h int) (style string, high int) {
	if strings.Trim(say, "0123456789:") == "" && c.width("clock", say) <= w && h > 1200 {
		return "clock", 340
	}
	if c.width("big", say) <= w {
		return "big", 190
	}
	return "title", 110
}

func (b block) high(c *canvas, w, room int) int {
	l := b.lines[0]
	switch b.kind {
	case "big":
		style, h := large(c, plain.Replace(l.Text), w, c.h)
		if style == "title" {
			h *= len(c.lines(style, plain.Replace(l.Text), w, 3))
		}
		return h + gapHigh
	case "title":
		return 120
	case "text":
		return 68*len(c.lines("body", plain.Replace(l.Text), w, 6)) + 34
	case "row":
		return rowHigh
	case "field":
		return buttonHigh + gapHigh
	case "bar":
		return 90
	case "button":
		n := beside(c, b, w)
		return (len(b.lines)+n-1)/n*(buttonHigh+gapHigh) + 6
	case "grid":
		return b.cell(w, room)*b.rows() + gapHigh
	}
	return 0
}

func (b block) rows() int {
	return (len(b.lines[0].Cells) + b.lines[0].Wide - 1) / max(1, b.lines[0].Wide)
}

// cell is how high one of a grid is: as wide as high, but the grid has to fit
func (b block) cell(w, room int) int {
	return max(cellLow, min(w/max(1, b.lines[0].Wide), (room-gapHigh)/max(1, b.rows()), 240))
}

func (b block) draw(s *Screen, c *canvas, x, y, w, room int) {
	l := b.lines[0]
	say := plain.Replace(l.Text)
	press := func(r rect, say, id string) {
		s.touchable(c, r, func(s *Screen) { s.step(keep.Deed{Do: "tap", ID: id}) })
		p := &s.places[len(s.places)-1]
		p.say, p.id = say, "tap:"+id
	}
	key := func(r rect, say, style string, down int, k rgb, id string) {
		in := faint
		if id != "" {
			press(r, say, id)
			if in = k; s.pressed != nil && *s.pressed == r {
				in = accent
			}
		}
		c.fill(r, in)
		if c.width(style, say) > r.w-24 {
			style, down = "body", 18
		}
		if c.width(style, say) > r.w-24 {
			style, down = "small", 14
		}
		say = c.cut(style, say, r.w-16)
		c.text(style, r.x+(r.w-c.width(style, say))/2, r.y+r.h/2+down, white, say)
	}
	switch b.kind {
	case "big":
		style, h := large(c, say, w, c.h)
		if style == "title" {
			for i, t := range c.lines(style, say, w, 3) {
				c.text(style, x, y+(i+1)*h-24, white, t)
			}
			return
		}
		c.text(style, x-8, y+h-40, white, say)
	case "title":
		c.text("title", x, y+86, white, c.cut("title", say, w))
	case "text":
		for i, t := range c.lines("body", say, w, 6) {
			c.text("body", x, y+56+i*68, grey, t)
		}
	case "row":
		r := rect{x - 30, y, w + 60, rowHigh}
		if l.ID != "" {
			press(r, say, l.ID)
		}
		side := c.cut("body", plain.Replace(l.Side), w*2/3)
		k := grey
		if l.Side == "" && l.ID != "" {
			side, k = "›", accent
		}
		c.right("body", x+w, y+80, k, side)
		c.text("body", x, y+80, white, c.cut("body", say, w-c.width("body", side)-40))
		c.fill(rect{x, y + rowHigh - 2, w, 2}, faint)
	case "field":
		r := rect{x, y + 6, w, buttonHigh}
		s.touchable(c, r, func(s *Screen) {
			s.typed = ""
			s.open(visit{page: "words", group: "field", check: l.ID})
			s.little.on = fieldID + l.ID
		})
		s.places[len(s.places)-1].id = fieldID + l.ID
		c.text("body", x+30, r.y+r.h/2+18, grey, c.cut("body", say, w-60))
		c.fill(rect{x, r.y + r.h - 4, w, 4}, accent)
	case "bar":
		c.fill(rect{x, y + 34, w, 22}, keyGrey)
		c.fill(rect{x, y + 34, int(float64(w) * min(max(l.Part, 0), 1)), 22}, accent)
	case "button":
		n := beside(c, b, w)
		wide := (w - (n-1)*gapHigh) / n
		for i, l := range b.lines {
			k := keyGrey
			if i == 0 {
				k = deep
			}
			key(rect{x + i%n*(wide+gapHigh), y + 6 + i/n*(buttonHigh+gapHigh), wide, buttonHigh}, plain.Replace(l.Text), "body", 18, k, l.ID)
		}
	case "grid":
		high, wide := b.cell(w, room), w/max(1, l.Wide)
		for i, k := range l.Cells {
			r := rect{x + i%max(1, l.Wide)*wide + 6, y + i/max(1, l.Wide)*high + 6, wide - 12, high - 12}
			key(r, plain.Replace(k.Text), "title", 26, keyGrey, k.ID)
		}
	}
}

// parts cuts one that is higher than room between its rows. What stays together with a
// sentence above it, as most boards do, is not so high.
func (b block) parts(c *canvas, w, room int) (all []block) {
	l := b.lines[0]
	switch {
	case b.high(c, w, room) <= room:
	case b.kind == "button":
		for n := max(1, (room-6)/(buttonHigh+gapHigh)) * beside(c, b, w); len(b.lines) > n; b.lines = b.lines[n:] {
			all = append(all, block{b.kind, b.lines[:n]})
		}
	case b.kind == "grid":
		for n := max(1, (room-gapHigh)/cellLow) * l.Wide; len(l.Cells) > n; l.Cells = l.Cells[n:] {
			some := l
			some.Cells = l.Cells[:n]
			all = append(all, block{b.kind, []programs.Line{some}})
		}
		b.lines = []programs.Line{l}
	}
	return append(all, b)
}

// columns cuts a page into parts that are not higher than room
func columns(c *canvas, all []block, w, room int) (parts [][]block) {
	var now []block
	h := 0
	for _, b := range all {
		for _, b := range b.parts(c, w, room) {
			x := b.high(c, w, room)
			if len(now) > 0 && h+x > room {
				parts, now, h = append(parts, now), nil, 0
			}
			now, h = append(now, b), h+x
		}
	}
	return append(parts, now)
}

// program is the page of one. The program says what is on it, and this says where.
func (s *Screen) program(c *canvas) {
	l := &s.little
	title := l.name
	var page []programs.Line
	if l.now != nil {
		if page = l.now.Page; len(page) > 0 && page[0].Kind == "title" {
			title, page = plain.Replace(page[0].Text), page[1:]
		}
	}
	y := s.head(c, c.cut("title", title, c.w-2*margin-420), "", grey)
	about := rect{c.w - margin - 240, 0, margin + 240, 230}
	defer func() { // last, so that nobody comes to it by accident with the keyboard
		s.touchable(c, about, func(s *Screen) {
			if !s.giving.busy && s.giving.seen { // what came of the last time is old
				s.giving = giving{}
			}
			s.open(visit{page: "about"})
		})
		for i := range 3 {
			c.dot(c.w-margin-20-i*36, 146, 8, accent)
		}
	}()
	y += 40
	switch {
	case l.now != nil && l.now.Error == "" && len(page) == 0:
		c.text("title", margin, y+100, grey, "Its page is empty")
		return
	case l.now == nil:
		c.text("title", margin, y+100, grey, "It comes…")
		return
	case l.now.Error != "":
		say := "It has made a mistake"
		if l.now.Ours {
			say = "It cannot run just now"
		}
		for _, t := range c.lines("title", say, c.w-2*margin, 2) {
			c.text("title", margin, y+100, paint["slow"], t)
			y += 110
		}
		for _, t := range c.lines("body", plain.Replace(l.now.Error), c.w-2*margin, 6) {
			c.text("body", margin, y+90, grey, t)
			y += 70
		}
		wide := min(1100, c.w-2*margin)
		if l.now.Ours { // no AI can repair that
			s.choice(c, rect{margin, y + 90, wide, 180}, "Try again", false, func(s *Screen) {
				s.little.now = nil
				s.step(keep.Deed{Do: "open"})
			})
			return
		}
		if s.making.busy() {
			c.text("body", margin, y+190, grey, c.cut("body", "The AI can repair it when it has written the other one", c.w-2*margin))
			return
		}
		s.choice(c, rect{margin, y + 90, wide, 180}, "Let the AI repair it", false, func(s *Screen) {
			s.way = append(s.way[:1], visit{page: "programs"})
			s.tell("make", keep.Wish{Change: s.little.name, Repair: true})
		})
		return
	}
	all := blocks(page)
	const more, between = 130, 140
	room, whole, half := c.h-y-30, c.w-2*margin, (c.w-2*margin-between)/2
	// Every leaf has one column or two. What does not fit comes after a touch on "More"
	var leaves [][2][]block
	var grids, rest []block
	for _, b := range all {
		if b.kind == "grid" {
			grids = append(grids, b)
		} else {
			rest = append(rest, b)
		}
	}
	one := columns(c, all, whole, room)
	switch {
	case c.w > c.h && len(grids) > 0 && len(rest) > 0: // the board stands beside the words
		l, r := columns(c, rest, half, room), columns(c, grids, half, room)
		if len(l) > 1 || len(r) > 1 {
			room -= more
			l, r = columns(c, rest, half, room), columns(c, grids, half, room)
		}
		for i := range max(len(l), len(r)) {
			leaves = append(leaves, [2][]block{l[i%len(l)], r[i%len(r)]})
		}
	case len(one) <= 1:
		leaves = [][2][]block{{all, nil}}
	case c.w > c.h: // it goes on at the top of the other half
		l := columns(c, all, half, room)
		if len(l) > 2 {
			room -= more
			l = columns(c, all, half, room)
		}
		for i := 0; i < len(l); i += 2 {
			two := [2][]block{l[i], nil}
			if i+1 < len(l) {
				two[1] = l[i+1]
			}
			leaves = append(leaves, two)
		}
	default:
		room -= more
		for _, l := range columns(c, all, whole, room) {
			leaves = append(leaves, [2][]block{l, nil})
		}
	}
	of := len(leaves)
	leaf := leaves[l.leaf%of]
	if leaf[1] != nil || of > 1 && c.w > c.h {
		whole = half
	}
	for i, x := range []int{margin, margin + half + between} {
		h := y
		for _, b := range leaf[i] {
			b.draw(s, c, x, h, whole, room)
			h += b.high(c, whole, room)
		}
	}
	if of > 1 {
		r := rect{margin - 40, c.h - more, c.w - 2*margin + 80, more - 10}
		s.touchable(c, r, func(s *Screen) { s.little.leaf = (s.little.leaf + 1) % of })
		c.text("body", margin, r.y+80, accent, "More")
		c.right("body", c.w-margin, r.y+80, grey, fmt.Sprintf("%d of %d", l.leaf%of+1, of))
	}
}

// typedWords is what was typed for a program. ok is false when it was meant for the model
func (s *Screen) typedWords(q string) (ok bool) {
	v := *s.at()
	switch {
	case v.page != "words" || v.group == "":
		return false
	case v.group == "make":
		s.way = append(s.way[:1], visit{page: "programs"})
		s.tell("make", keep.Wish{Wish: q, Change: v.check})
	case v.group == "field":
		s.back()
		s.step(keep.Deed{Do: "tap", ID: v.check, Said: q})
	case v.group == "button":
		s.buttonTyped(q)
	}
	s.typed = ""
	return true
}

// pressSaid presses the button that has this sign, for somebody with a keyboard
func (s *Screen) pressSaid(k string) bool {
	if utf8.RuneCountInString(k) != 1 {
		return false
	}
	for _, p := range s.places {
		if strings.EqualFold(p.say, k) {
			p.do(s)
			return true
		}
	}
	return false
}

// stay keeps the frame on the same thing when a page changes. It is for after the drawing.
func (s *Screen) stay() {
	p := s.pc
	switch v := s.at(); {
	case v.page == "words" && v.group == "field": // back there soon
		return
	case v.page != "program":
		s.little.on = ""
		return
	}
	is := func(o place) bool { return o.id == s.little.on }
	if s.little.on != "" && (p.focus < 0 || p.focus >= len(s.places) || !is(s.places[p.focus])) { // two of them can be the same
		if i := slices.IndexFunc(s.places, is); i >= 0 {
			p.focus = i
		} else if strings.HasPrefix(s.little.on, fieldID) { // whoever has just typed must not press what is there now
			p.focus = noPlace
		}
	}
	if s.little.on = ""; p.focus >= 0 && p.focus < len(s.places) {
		s.little.on = s.places[p.focus].id
	}
}

// writeOn begins to type into the field that has the frame
func (s *Screen) writeOn(k string) bool {
	p := s.pc
	if !p.keys || p.focus < 0 || p.focus >= len(s.places) || !strings.HasPrefix(s.places[p.focus].id, fieldID) || strings.TrimSpace(k) == "" {
		return false
	}
	s.places[p.focus].do(s)
	s.typed, p.focus = k, s.chosen()
	return true
}

// near is the next place in this direction. On such a page things lie beside each other.
func (s *Screen) near(way string) int {
	p := s.pc
	if p.focus < 0 || p.focus >= len(s.places) {
		return min(1, len(s.places)-1)
	}
	s.little.on = ""
	mid := func(r rect) (x, y int) { return r.x + r.w/2, r.y + r.h/2 }
	x, y := mid(s.places[p.focus].rect)
	best, far := p.focus, 0
	for i, o := range s.places {
		ox, oy := mid(o.rect)
		along, aside := ox-x, abs(oy-y)
		if way == "up" || way == "down" {
			along, aside = oy-y, abs(ox-x)
		}
		if way == "up" || way == "left" {
			along = -along
		}
		if along <= 0 || i == p.focus {
			continue
		}
		if d := along + 3*aside; best == p.focus || d < far {
			best, far = i, d
		}
	}
	return best
}

// fieldName is what stands on the field with this id
func (s *Screen) fieldName(id string) string {
	if r := s.little.now; r != nil {
		for _, l := range r.Page {
			if l.Kind == "field" && l.ID == id {
				return plain.Replace(l.Text)
			}
		}
	}
	return "Your own words"
}
