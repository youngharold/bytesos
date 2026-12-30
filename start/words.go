// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"cmp"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Your own words for the model, with keys on the screen. A phone has no others, and
// some old computers have only a finger, or a mouse.

type key struct {
	name string
	wide int
}

const mostTyped = 300 // more does not help a small model

func keyRows(big, signs bool, enter string) [][]key {
	row := func(signs string) (all []key) {
		if big {
			signs = strings.ToUpper(signs)
		}
		for _, r := range signs {
			all = append(all, key{string(r), 1})
		}
		return
	}
	shift := "ABC"
	if big {
		shift = "abc"
	}
	if signs { // for addresses and passwords
		big = false
		return [][]key{row("!@#$%^&*()"), row(`-_=+[]{}\|`), row(`;:'",.<>/?`), append(row("`~"), key{"Del", 2}),
			{{"Letters", 2}, {":", 1}, {".", 1}, {"Space", 3}, {enter, 3}}}
	}
	if enter == "Done" {
		return [][]key{row("1234567890"), row("qwertyuiop"), row("asdfghjkl:"),
			append(append([]key{{shift, 1}}, row("zxcvbnm-")...), key{"Del", 1}),
			{{"Signs", 2}, {"_", 1}, {".", 1}, {"Space", 3}, {enter, 3}}}
	}
	return [][]key{row("1234567890"), row("qwertyuiop"), row("asdfghjkl'"),
		append(append([]key{{shift, 1}}, row("zxcvbnm,")...), key{"Del", 1}),
		{{"-", 1}, {".", 1}, {"?", 1}, {"Space", 4}, {enter, 3}}}
}

// typeKey does what one of them says
func (s *Screen) typeKey(name string) {
	s.quiet()
	s.deaf, s.readable = "", false
	switch name {
	case "ABC", "abc":
		s.big = !s.big
		return
	case "Del":
		if r := []rune(s.typed); len(r) > 0 {
			s.typed = string(r[:len(r)-1])
		}
		return
	case "Signs", "Letters":
		s.signs = !s.signs
		return
	case "Done":
		switch {
		case s.writesFar():
			s.farTyped()
		case s.at().group == "tv":
			s.tvTyped()
		default:
			s.lampTyped()
		}
		return
	case "Ask", "Enter":
		s.askTyped()
		return
	case "Space":
		name = " "
	}
	if len(s.typed) < mostTyped && (!s.names() || utf8.RuneCountInString(s.typed) < mostName) {
		s.typed += name
		s.readable = true
	}
	s.big = false // for one letter
}

// askTyped asks what was typed, and does nothing when that is nothing
func (s *Screen) askTyped() {
	q := strings.TrimSpace(s.typed)
	if q == "" {
		return
	}
	if s.writesFar() {
		s.farTyped()
		return
	}
	if s.at().page == "words" && s.at().group == "tv" {
		s.tvTyped()
		return
	}
	if s.writesPlain() {
		s.lampTyped()
		return
	}
	if s.typedWords(q) {
		return
	}
	if s.at().page == "words" {
		s.back()
	}
	s.put(q)
}

func (s *Screen) words(c *canvas) {
	title, hint, enter := "Your own words", "What do you want to know?", "Ask"
	if s.pc != nil {
		hint = "What do you want?"
	}
	switch v := s.at(); v.group {
	case "make":
		title, hint, enter = "A new program", "What do you need? For example: a timer for eggs", "Enter"
		if v.check != "" {
			title, hint = "Change "+v.check, "What should be different?"
		}
	case "field":
		title, hint, enter = s.fieldName(v.check), "Type it here", "Enter"
	case "button":
		title, hint, enter = "Its name", cmp.Or(s.buttons.say, "For example: Good night"), "Enter"
	case "lamp":
		if title, hint, enter = "Its address", "Like 192.168.1.30", "Done"; v.check == "password" {
			title, hint = "Its password", s.lamps.say
		} else if v.check == "code" {
			title, hint = "Its Matter code", "11 digits. Share the lamp once more in the app it is in now."
		}
	case "tv":
		if title, hint, enter = "Its address", "Like 192.168.1.30", "Done"; v.check == "code" {
			title, hint = "The code on the TV", "Six signs: 0 to 9, A to F"
		} else if v.check == "name" {
			title, hint = "Its name", "For example: Living room TV"
		}
	case "far":
		for _, l := range farLines {
			if l.id == v.check {
				title, hint, enter = l.name, upper(l.hint), "Done"
				if l.id == "password" && s.draft != nil && s.draft.Password != "" {
					hint = "Type a new one. Going back keeps the old one."
				}
			}
		}
	}
	if s.canHear() {
		sign, _ := s.earSign()
		title = c.cut("title", title, c.w-2*margin-140-160-c.width("body", sign))
	}
	y := s.head(c, title, "", grey)
	if s.canHear() {
		s.earButton(c)
	}
	const line, below, gap = 112, 60, 14
	high := min(200, (c.h-below-y-2*line-70)/5)
	top := c.h - below - 5*high
	typed := s.typed
	if s.writesPlain() && s.at().check == "password" && typed != "" { // only the last one can be read
		r := []rune(typed)
		if typed = dots(typed); s.readable {
			typed = typed[1:] + string(r[len(r)-1:])
		}
	}
	all := c.wrap("title", typed+"_", c.w-2*margin)
	if n := max(1, (top-y-70)/line); len(all) > n { // the end is what somebody is writing
		all = all[len(all)-n:]
	}
	k := white
	if say, ink := s.earsSay(); say != "" && s.typed == "" {
		all, k = c.lines("title", say, c.w-2*margin, 2), ink
	} else if s.typed == "" {
		all, k = c.lines("title", hint, c.w-2*margin, 2), grey
	}
	for i, l := range all {
		c.text("title", margin, y+(i+1)*line, k, l)
	}
	one := (c.w - 2*below) / 10
	for i, row := range keyRows(s.big, s.signs && s.writesPlain(), enter) {
		x := (c.w - 10*one) / 2
		for _, k := range row {
			r := rect{x, top + i*high, k.wide * one, high}
			x += r.w
			s.touchable(c, r, func(s *Screen) { s.typeKey(k.name) })
			in, ink := keyGrey, white
			switch {
			case s.pressed != nil && *s.pressed == r:
				in = accent
			case k.name == enter && enter == "Done", k.name == enter && strings.TrimSpace(s.typed) != "":
				in = keyLoud
			case k.name == enter:
				ink = grey
			}
			c.fill(rect{r.x + gap/2, r.y + gap/2, r.w - gap, r.h - gap}, in)
			style, down := "title", 32
			if len(k.name) > 1 {
				style, down = "body", 22
			}
			if c.width(style, k.name) > r.w-gap-16 {
				style, down = "small", 16
			}
			c.text(style, r.x+(r.w-c.width(style, k.name))/2, r.y+high/2+down, ink, k.name)
		}
	}
}

// drawnNow notes which page is on the screen. The second of two quick taps must not
// press what lies there now, least of all a button that sends something.
func (s *Screen) drawnNow() {
	if at := fmt.Sprint(len(s.way), s.at().page, s.shut()); at != s.drawn {
		wait := 500 * time.Millisecond
		if s.shut() { // whoever types the number fast must not lose the first digit
			wait = 0
		}
		if v := s.at(); v.page == "send" || v.page == "may" || v.page == "off" && v.group != "" { // its button lies where the one before it was
			wait = 2 * time.Second
		}
		s.drawn, s.calm = at, time.Now().Add(wait)
	}
}

// mayTwo says whether two fingers at once mean something here. They write on the keys,
// and they press nothing else.
func (s *Screen) mayTwo() bool {
	if s.shut() {
		return true
	}
	v := s.at()
	return (v.page == "words" || v.page == "view" || v.page == "lock" && v.group == "keys") && (len(s.places) == 0 || s.held.rect != s.places[0].rect)
}
