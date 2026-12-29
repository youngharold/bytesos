// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"fmt"
	"strings"
	"time"
)

// Your own words for the model, with keys on the screen. A phone has no others, and
// some old computers have only a finger, or a mouse.

type key struct {
	name string
	wide int
}

const mostTyped = 300 // more does not help a small model

func keyRows(big bool) [][]key {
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
	return [][]key{row("1234567890"), row("qwertyuiop"), row("asdfghjkl'"),
		append(append([]key{{shift, 1}}, row("zxcvbnm,")...), key{"Del", 1}),
		{{"-", 1}, {".", 1}, {"?", 1}, {"Space", 4}, {"Ask", 3}}}
}

// typeKey does what one of them says
func (s *Screen) typeKey(name string) {
	switch name {
	case "ABC", "abc":
		s.big = !s.big
		return
	case "Del":
		if r := []rune(s.typed); len(r) > 0 {
			s.typed = string(r[:len(r)-1])
		}
		return
	case "Ask":
		s.askTyped()
		return
	case "Space":
		name = " "
	}
	if len(s.typed) < mostTyped {
		s.typed += name
	}
	s.big = false // for one letter
}

// askTyped asks what was typed, and does nothing when that is nothing
func (s *Screen) askTyped() {
	q := strings.TrimSpace(s.typed)
	if q == "" {
		return
	}
	if s.at().page == "words" {
		s.back()
	}
	s.put(q)
}

func (s *Screen) words(c *canvas) {
	y := s.head(c, "Your own words", "", grey)
	const line, below, gap = 112, 60, 14
	high := min(200, (c.h-below-y-2*line-70)/5)
	top := c.h - below - 5*high
	all := c.wrap("title", s.typed+"_", c.w-2*margin)
	if n := max(1, (top-y-70)/line); len(all) > n { // the end is what somebody is writing
		all = all[len(all)-n:]
	}
	k := white
	if s.typed == "" {
		all, k = []string{"What do you want to know?"}, grey
		if s.pc != nil {
			all[0] = "What do you want?"
		}
	}
	for i, l := range all {
		c.text("title", margin, y+(i+1)*line, k, l)
	}
	one := (c.w - 2*below) / 10
	for i, row := range keyRows(s.big) {
		x := (c.w - 10*one) / 2
		for _, k := range row {
			r := rect{x, top + i*high, k.wide * one, high}
			x += r.w
			s.touchable(c, r, func(s *Screen) { s.typeKey(k.name) })
			in, ink := keyGrey, white
			switch {
			case s.pressed != nil && *s.pressed == r:
				in = accent
			case k.name == "Ask" && strings.TrimSpace(s.typed) != "":
				in = keyLoud
			case k.name == "Ask":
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
	if at := fmt.Sprint(len(s.way), s.at().page); at != s.drawn {
		wait := 500 * time.Millisecond
		if s.at().page == "send" { // its button lies where the one before it was
			wait = 2 * time.Second
		}
		s.drawn, s.calm = at, time.Now().Add(wait)
	}
}

// mayTwo says whether two fingers at once mean something here. They write on the keys,
// and they press nothing else.
func (s *Screen) mayTwo() bool {
	return s.at().page == "words" && (len(s.places) == 0 || s.held.rect != s.places[0].rect)
}
