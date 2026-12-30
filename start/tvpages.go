// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"bytesos/tv"
)

// The pages of the TVs: the list, the keys of one of them, its apps, and how one is added or taken away.

var tvKinds = map[string]string{"roku": "Roku", "lg": "LG", "samsung": "Samsung", "google": "Google TV"}

// tvHints say what a person has to allow on the TV itself, because no app can do that
var tvHints = map[string]string{
	"roku":    "If it does not obey: Settings, System, Advanced system settings, Control by mobile apps, Network access, and there not Limited or Disabled. To switch it on from here it needs Fast TV start.",
	"lg":      "To switch it on from here, allow in its settings that it is turned on over Wi-Fi or by a mobile phone.",
	"samsung": "To switch it on from here, allow in its network settings that it is turned on by a mobile phone.",
	"google":  "Some of these leave the network when they are off. Then only their own remote control switches them on.",
}

func (s *Screen) tvsRow(c *canvas, r rect) {
	mid := r.y + r.h/2
	say := "Off, on, louder and apps"
	if len(s.tvs.all) > 0 {
		say = strings.Join(s.tvs.names(), "  ·  ")
	}
	c.text("title", r.x+40, mid-16, white, "TVs")
	c.text("small", r.x+40, mid+76, grey, c.cut("small", say, r.w-80))
}

// now is how it is, in few words
func (h *tvHome) now() (string, rgb) {
	switch {
	case h.goes != "":
		return "goes " + h.goes + "…", grey
	case h.why != "":
		return h.why, paint["slow"]
	case h.mute:
		return "it does not tell whether it is on", grey
	case !h.is.Known || time.Since(h.seen) > time.Minute:
		return "", grey
	case h.is.On:
		return "on", paint["ok"]
	}
	return "off", grey
}

func (s *Screen) action(c *canvas, say string, do func(*Screen)) { // at the upper right
	s.touchable(c, rect{c.w - margin - 700, 0, 700 + margin, 230}, do)
	s.places[len(s.places)-1].say = say
	c.right("body", c.w-margin, 166, accent, say)
}

func (s *Screen) tvList(c *canvas, v *visit) {
	l := &s.tvs
	if len(l.all) == 0 {
		y := s.head(c, "TVs", "", accent) + 24
		for _, t := range c.lines("body", "Switch the TVs of the house from here, make them louder, or start an app. I speak to them in your own network, and no company hears of it. I know Roku, LG, Samsung and Google TV.", c.w-2*margin-40, 6) {
			y += 80
			c.text("body", margin+20, y, grey, t)
		}
		s.choice(c, rect{margin, y + 70, 760, 180}, "Look for them", false, func(s *Screen) { s.openTVs() })
		return
	}
	y := s.head(c, "TVs", "Add a TV", accent) + 24
	s.action(c, "Add a TV", func(s *Screen) { s.openTVs() })
	if l.lost {
		for _, t := range c.lines("body", "I could not write this list down. The last change is gone after the next start.", c.w-2*margin-40, 3) {
			y += 80
			c.text("body", margin+20, y, paint["slow"], t)
		}
		y += 30
	}
	names := l.names()
	s.inRows(c, v, y, 170, len(l.all), func(i int, r rect) {
		h := l.all[i]
		s.touchable(c, r, func(s *Screen) { s.open(visit{page: "tv", check: h.ID}) })
		s.places[len(s.places)-1].say = names[i]
		say, k := h.now()
		say = c.cut("body", say, r.w/2)
		c.right("body", r.x+r.w-20, r.y+105, k, say)
		c.text("title", r.x+20, r.y+110, white, c.cut("title", names[i], r.w-80-c.width("body", say)))
	})
}

// inRows draws the lines that fit, and a way to the others
func (s *Screen) inRows(c *canvas, v *visit, y, high, all int, draw func(i int, r rect)) {
	most := max(2, (c.h-margin/2-y)/high)
	if all > most {
		most--
	}
	if v.shift >= all {
		v.shift = 0
	}
	to := min(all, v.shift+most)
	for i := v.shift; i < to; i++ {
		r := rect{margin, y + (i-v.shift)*high, c.w - 2*margin, high}
		draw(i, r)
		c.fill(rect{r.x, r.y + r.h - 2, r.w, 2}, faint)
	}
	if to < all || v.shift > 0 {
		r := rect{margin, y + most*high, c.w - 2*margin, high}
		s.touchable(c, r, func(s *Screen) { s.turnPage(to, all) })
		s.places[len(s.places)-1].say = "More"
		c.right("body", r.x+r.w-20, r.y+high*6/10, accent, "More ›")
	}
}

// tvKey is one large button. sign is an arrow, or nothing
func (s *Screen) tvKey(c *canvas, r rect, say, sign string, strong bool, do func(*Screen)) {
	word := say
	if sign != "" {
		word = ""
	}
	s.choice(c, r, word, strong, do)
	s.places[len(s.places)-1].say = say
	if sign != "" {
		c.arrow(sign, r.x+r.w/2, r.y+r.h/2, 52, white)
	}
}

// arrow is a triangle. The letters have none
func (c *canvas) arrow(to string, x, y, size int, k rgb) {
	for i := range size {
		half := i * 9 / 10
		switch to {
		case "up":
			c.fill(rect{x - half, y - size/2 + i, 2*half + 1, 1}, k)
		case "down":
			c.fill(rect{x - half, y + size/2 - i, 2*half + 1, 1}, k)
		case "left":
			c.fill(rect{x - size/2 + i, y - half, 1, 2*half + 1}, k)
		case "right":
			c.fill(rect{x + size/2 - i, y - half, 1, 2*half + 1}, k)
		}
	}
}

// tvPage has the keys of a remote control
func (s *Screen) tvPage(c *canvas, v *visit) {
	h := s.tvs.home(v.check)
	if h == nil {
		s.head(c, "TV", "It is gone", grey)
		return
	}
	y := s.head(c, h.Name, "Change", accent)
	s.action(c, "Change", func(s *Screen) {
		s.tvs.sure, s.tvs.say = "", ""
		s.open(visit{page: "tvset", check: h.ID})
	})
	say, k := h.now()
	switch {
	case h.goes != "":
		say = "It goes " + h.goes + "…"
	case say == "on" || say == "off":
		say = "It is " + say + "."
	case say == "" && (h.busy || len(h.line) > 0):
		say = "I ask it…"
	case say != "":
		say = upper(say) + "."
	}
	tall := c.h > c.w
	all := c.lines("body", say, c.w-2*margin-20, pick(tall, 3, 2))
	if len(all) == 1 {
		y += 28
	}
	for _, t := range all {
		y += 72
		c.text("body", margin+10, y, k, t)
	}
	y = 232 + pick(tall, 260, 180)
	const gap = 22
	press := func(key string) func(*Screen) { return func(s *Screen) { s.pressTV(h, key, 1) } }
	// row shares one line among these
	row := func(r rect, all ...func(rect)) {
		w := (r.w - gap*(len(all)-1)) / len(all)
		for i, f := range all {
			f(rect{r.x + i*(w+gap), r.y, w, r.h})
		}
	}
	key := func(say, sign, key string) func(rect) {
		return func(r rect) { s.tvKey(c, r, say, sign, false, press(key)) }
	}
	power := func(on bool) func(rect) {
		return func(r rect) {
			s.tvKey(c, r, pick(on, "On", "Off"), "", h.is.Known && h.is.On == on && h.goes == "", func(s *Screen) {
				if h.goes == "" {
					s.powerTV(h, on)
				}
			})
		}
	}
	switches := []func(rect){power(false), power(true)}
	if h.mute && tv.Toggles(h.Kind) { // whoever sees the TV knows what this does. Nobody else does
		switches = []func(rect){func(r rect) { s.tvKey(c, r, "Power", "", false, func(s *Screen) { s.toggleTV(h) }) }}
	}
	last := []func(rect){key("Play / pause", "", "play")}
	if slices.Contains(tv.Keys(h.Kind), "pause") { // those have two keys for it
		last = []func(rect){key("Play", "", "play"), key("Pause", "", "pause")}
	}
	if len(h.Choices) > 0 {
		last = append(last, func(r rect) {
			s.tvKey(c, r, "Apps", "", false, func(s *Screen) { s.open(visit{page: "tvapps", check: h.ID}) })
		})
	} else if slices.Contains(tv.Keys(h.Kind), "source") {
		last = append(last, key("Source", "", "source"))
	}
	pad := [][]func(rect){
		{key("Back", "", "back"), key("Up", "up", "up"), key("Home", "", "home")},
		{key("Left", "left", "left"), key("OK", "", "ok"), key("Right", "right", "right")},
		{key("Quieter", "", "quieter"), key("Down", "down", "down"), key("Louder", "", "louder")}}
	rest := c.h - y - 60
	if tall {
		// off lies far from what a thumb presses often
		high := (rest - 5*gap) / 6
		at := func(i int) rect { return rect{margin, y + i*(high+gap), c.w - 2*margin, high} }
		row(at(0), switches...)
		for i, p := range pad {
			row(at(i+1), p...)
		}
		row(at(4), key("Mute", "", "mute"))
		row(at(5), last...)
		return
	}
	high, half := (rest-2*gap)/3, (c.w-2*margin-3*gap)/2
	at := func(x, i int) rect { return rect{x, y + i*(high+gap), half, high} }
	for i, p := range pad {
		row(at(margin, i), p...)
	}
	right := c.w - margin - half
	row(at(right, 0), switches...)
	row(at(right, 1), key("Mute", "", "mute"))
	row(at(right, 2), last...)
}

// tvApps are the inputs and the apps, as the TV has listed them
func (s *Screen) tvApps(c *canvas, v *visit) {
	h := s.tvs.home(v.check)
	if h == nil {
		s.head(c, "Apps", "It is gone", grey)
		return
	}
	y := s.head(c, h.Name, "Apps and inputs", grey) + 40
	const high, gap = 170, 22
	wide := pick(c.h > c.w, 2, 3)
	lines := (c.h - 60 - y + gap) / (high + gap)
	most, all := wide*lines, len(h.Choices)
	more := all > most
	if more {
		most -= wide
	}
	if v.shift >= all {
		v.shift = 0
	}
	to := min(all, v.shift+most)
	w := (c.w - 2*margin - gap*(wide-1)) / wide
	for i := v.shift; i < to; i++ {
		x, n := h.Choices[i], i-v.shift
		r := rect{margin + n%wide*(w+gap), y + n/wide*(high+gap), w, high}
		s.choice(c, r, c.cut("body", x.Name, w-60), false, func(s *Screen) {
			s.back()
			s.startTV(h, x)
		})
		s.places[len(s.places)-1].say = x.Name
	}
	if more {
		r := rect{margin, y + (lines-1)*(high+gap), c.w - 2*margin, high}
		s.touchable(c, r, func(s *Screen) { s.turnPage(to, all) })
		s.places[len(s.places)-1].say = "More"
		c.right("body", r.x+r.w-20, r.y+105, accent, "More ›")
	}
}

func (s *Screen) tvAdd(c *canvas, v *visit) {
	l := &s.tvs
	y := s.head(c, "Add a TV", "Type an address", accent) + 24
	s.action(c, "Type an address", func(s *Screen) {
		s.tvs.say = ""
		s.writeTV("address")
	})
	y += 52
	c.text("small", margin+20, y, grey, "This is new, and not every TV has been tried.")
	y += 24
	say, k := l.say, paint["slow"]
	switch {
	case l.busy != "":
		say, k = l.busy, grey
	case say != "" && l.good:
		k = paint["ok"]
	case say != "":
	case len(l.found) == 0 && l.seeking:
		say, k = "I look in the network…", grey
	case len(l.found) == 0:
		say, k = "I see no other TV. It has to be on, and in the same network as I am. I know Roku, LG with webOS, Samsung with a smart remote, and Google TV.", grey
	}
	if say != "" {
		for _, t := range c.lines("body", say, c.w-2*margin-40, 4) {
			y += 76
			c.text("body", margin+20, y, k, t)
		}
		y += 40
	}
	if !l.seeking && l.busy == "" && len(l.found) == 0 {
		s.choice(c, rect{margin, y + 40, 760, 170}, "Look again", false, func(s *Screen) {
			s.tvs.say = ""
			s.seekTVs()
		})
		return
	}
	s.inRows(c, v, y, 170, len(l.found), func(i int, r rect) {
		p := l.found[i]
		s.touchable(c, r, func(s *Screen) { s.joinTV(p) })
		s.places[len(s.places)-1].say = "Add " + p.Name
		c.right("body", r.x+r.w-20, r.y+105, accent, "Add")
		w := c.width("body", "Add") + 80
		c.text("body", r.x+20, r.y+80, white, c.cut("body", p.Name, r.w-w))
		c.text("small", r.x+20, r.y+138, grey, c.cut("small", tvKinds[p.Kind]+"  ·  "+p.Address, r.w-w))
	})
}

// tvYes is the page while a person has to say yes at the TV
func (s *Screen) tvYes(c *canvas) {
	j := s.tvs.join
	if j == nil {
		s.head(c, "Add a TV", "", grey)
		return
	}
	y := s.head(c, j.set.Name, "", grey) + 40
	write := func(style string, k rgb, high int, t string) {
		for _, t := range c.lines(style, t, c.w-2*margin, 5) {
			y += high
			c.text(style, margin, y, k, t)
		}
		y += 30
	}
	again := func(say string) {
		s.choice(c, rect{margin, c.h - 270, 760, 170}, say, true, func(s *Screen) { s.joinTV(j.set) })
	}
	left := time.Until(j.until)
	switch code := tv.ShowsCode(j.set.Kind); {
	case j.why != "" && j.pair == nil:
		write("title", paint["down"], 110, j.why)
		again("Try again")
	case j.pair != nil:
		if j.busy {
			write("title", white, 110, "I tell it the code…")
			return
		}
		if j.why != "" {
			write("title", paint["slow"], 110, j.why)
		} else {
			write("title", white, 110, "The TV shows a code.")
		}
		s.choice(c, rect{margin, c.h - 270, 760, 170}, "Type the code", true, func(s *Screen) { s.writeTV("code") })
	case code:
		write("title", white, 110, "The TV will show a code.")
	case j.set.Kind == "roku":
		write("title", white, 110, "I ask the TV…")
	default:
		write("title", white, 110, "Now say yes on the TV.")
		write("body", grey, 80, "It asks on its own screen whether BytesOS may control it. Take its remote control and allow it.")
		write("body", grey, 80, fmt.Sprintf("I wait for it, %d seconds more.", max(0, int(left.Seconds())+1)))
	}
}

// tvSet has its name, and the way out
func (s *Screen) tvSet(c *canvas, v *visit) {
	l := &s.tvs
	h := l.home(v.check)
	if h == nil {
		s.head(c, "TV", "It is gone", grey)
		return
	}
	y := s.head(c, h.Name, "", grey) + 24
	write := func(style string, k rgb, high, most int, t string) {
		for _, t := range c.lines(style, t, c.w-2*margin-40, most) {
			y += high
			c.text(style, margin+20, y, k, t)
		}
	}
	write("body", grey, 80, 1, tvKinds[h.Kind]+"  ·  "+h.Address)
	y += 20
	write("body", grey, 72, 6, tvHints[h.Kind])
	y += 60
	line := func(say string, k rgb, do func(*Screen)) {
		r := rect{margin, y, c.w - 2*margin, 170}
		c.fill(rect{r.x, r.y, r.w, 2}, faint)
		s.touchable(c, r, do)
		s.places[len(s.places)-1].say = say
		c.text("body", r.x+20, r.y+105, k, say)
		y += r.h
	}
	line("Give it another name", accent, func(s *Screen) { s.writeTV("name") })
	if h.why == tv.ErrKey.Error() || h.why == tv.ErrAsks.Error() {
		line("Ask the TV for its yes again", accent, func(s *Screen) { s.joinTV(h.Set) })
	}
	if l.sure == h.ID {
		line("Yes, take it away", paint["down"], func(s *Screen) {
			s.removeTV(h.ID)
			s.way = append(s.way[:1], visit{page: "tvs"})
		})
		write("small", grey, 60, 3, "I forget its key. The TV can still have me on its own list of devices.")
		return
	}
	line("Take it away", accent, func(s *Screen) {
		s.tvs.sure = h.ID
		s.calm = time.Now().Add(700 * time.Millisecond) // "Yes" lies at the same place
	})
}

// theTVs is where the start page leads: with only one, to its keys
func (s *Screen) theTVs() visit {
	if len(s.tvs.all) == 1 {
		return visit{page: "tv", check: s.tvs.all[0].ID}
	}
	return visit{page: "tvs"}
}
