// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"slices"
	"strings"
	"unicode/utf8"

	"bytesos/programs/keep"
	"bytesos/programs/ready"
)

// What this device can do for somebody who says it in their own words: "I need a timer for
// tea", "show me the server". The model at home hears what can be done just now, and names one
// or two of it. That is all it can do. What it names becomes a line to press, in our words and
// not in the model's, and nothing happens before somebody presses it. So it does not matter
// much when a model is wrong, or when a name on the board tries to talk to it.

// act is one of these things
type act struct {
	deed                          // do is what the model says to name it
	why  string                   // and when it should
	of   string                   // many that differ only in a name: what stands for all of them
	or   string                   // another way to name it, that a model takes now and then
	keep string                   // what a button remembers instead, because the name can go over to another one
	also bool                     // the house has two of this name, so this one has another here
	run  func(*Screen)            // after the press
	fill func(string) (act, bool) // the rest of the line says more than a name: what the owner wants there

	// Only for what comes to its end by itself, so that it can be one of several, see atonce.go
	does  func(*Screen) ends
	brief string  // what stands below it in a list, when that is something else than on a button of its own
	past  string  // what stands there afterwards, when it is not just done
	lamp  *bulb   // the one that it switches now
	plug  *bulb   // the same for a plug, also when that is only at a set time
	tv    *tvHome // the one that this switches off or on
	seeks bool    // it has to find a computer first
	quiet bool    // the model does not hear of it: it is so already, or there are too many of them
}

const (
	mostOffers = 2
	mostWishes = 400 // letters of a question that becomes a program
)

// can is what the model hears of, and can name
func (s *Screen) can() []act {
	return slices.DeleteFunc(s.every(), func(a act) bool { return a.quiet })
}

func (s *Screen) every() (all []act) {
	add := func(do, title, small, why string, run func(*Screen)) {
		all = append(all, act{deed: deed{do, title, small}, why: why, run: run})
	}
	each := func(what, name, title, small, why string, run func(*Screen)) {
		all = append(all, act{deed: deed{what + " " + name, title, small}, why: why, of: what + " NAME", run: run})
	}
	if s.making != nil {
		add("making", "See the program being written", "One at a time: finish it or drop it there", "show the program that an AI is writing or could not finish; a new one can only come after it", func(s *Screen) { s.open(visit{page: "making"}) })
	} else if wish := s.asked; s.shelf != nil && s.conf.Agent != nil && utf8.RuneCountInString(wish) <= mostWishes {
		add("make", "Write this program", "The AI at home does it. It opens when it is ready",
			"write a new small program for the owner: a timer, a list, a counter, a calculator, a quiz, a game", func(s *Screen) { s.wish(keep.Wish{Wish: wish}) })
	}
	if names := s.shelf.names(); s.shelf != nil && len(names) < keep.Most {
		why := "take one of the small programs that are ready at once, when it does what the owner needs; nobody has to write that one. These are ready: "
		for _, o := range ready.All() {
			why += o.Name + " (" + o.Wish + "), "
		}
		for _, o := range ready.All() {
			if _, ok := s.shelf.all.Same(o.Text); !ok {
				each("take", o.Name, "Take \""+o.Name+"\"", "It is ready, nobody has to write it", strings.TrimSuffix(why, ", "), func(s *Screen) { s.takeReady(o.Name) })
			}
		}
	}
	for _, n := range s.shelf.names() {
		each("open", n, "Open "+n, "", "open one of the owner's small programs, also when the owner says something that belongs into it, because only the owner can enter it there", func(s *Screen) { s.openProgram(n) })
	}
	if s.house != nil {
		many := map[string]int{}
		for _, g := range s.house.Groups {
			for _, r := range g.Rows {
				many[strings.ToLower(r.Name)]++
			}
		}
		for _, g := range s.house.Groups {
			for _, r := range g.Rows {
				v, name, also := visit{page: "check", group: g.Name, check: r.Name}, r.Name, many[strings.ToLower(r.Name)] > 1
				if also {
					name += " (" + g.Name + ")"
				}
				// How it is stands there in our words. What a server says about itself is on its page
				each("show", name, "Show "+name, map[string]string{"ok": "All is well there", "down": "It has a problem", "slow": "It wants a look"}[r.State], "show the page of one check of the house, a server or a website, whenever the owner wants to see it; NAME is any name from the checks of the house", func(s *Screen) { s.open(v) })
				all[len(all)-1].also = also
				if r.Health != nil && (s.keep.group != v.group || s.keep.check != v.check) {
					each("keep", name, "Keep "+name+" on the screen", "Also while the screen rests", "let the page of this server stay on the screen all the time, only when the owner wants it to stay and not just to see it", func(s *Screen) {
						s.open(v)
						s.leaveOn(v)
					})
				}
			}
		}
		add("news", "Show what happened", "", "show the list of all that happened lately", func(s *Screen) { s.open(visit{page: "log"}) })
	}
	if s.pc == nil {
		s.canLight(&all, add, each)
		s.canTV(&all, add, each)
	}
	add("screen", "Add another computer", "Its address and its password are needed", "show the screen of a computer that is not known here yet, so that the owner can see it and work there: this adds it to the list first; it must run already; never to start, repair or install one", func(s *Screen) { s.addFar(Far{}) })
	for _, f := range s.conf.Screens {
		v := visit{page: "view", check: f.Name}
		each("see", f.Name, "See the screen of "+f.Name, "You can also work there", "show the screen of another computer on this device, to look at it or to work there with a finger", func(s *Screen) { s.open(v) })
		if s.keep != v {
			each("display", f.Name, "Be a display of "+f.Name, "It stays on while something happens there", "let this device be one more display of that computer all the time", func(s *Screen) {
				s.open(v)
				s.leaveOn(v)
			})
		}
	}
	if s.kept() != nil || s.keptView() {
		add("clock", "Let the clock come back", "Nothing else stays when the screen rests", "end that a server's page or the screen of another computer stays here all the time", func(s *Screen) {
			s.leaveOn(visit{})
			s.way = s.way[:1]
		})
	}
	number := func(s *Screen) { s.pad = pad{}; s.open(visit{page: "lock"}) }
	if s.lock == nil {
		add("lock", "Lock this device", "Set a number first", "lock this device with a number (a PIN), or set that number, so that children or guests cannot use it", number)
	} else {
		add("lock", "Lock this device", "Your number opens it again", "lock this device now, so that children or guests cannot use it", func(s *Screen) {
			s.dark = true
			s.sleep()
		})
		add("number", "Another number", "Or none any more", "change the number (the PIN) that opens this device, or take the lock away", number)
	}
	if s.plug.Ready {
		add("computer", "Start a computer", "Plug me into an old one", "start a computer from this device over a cable, any one, also when it does not start by itself any more: to find out what is wrong, to repair its Windows, to save its files or to put BytesOS on it (copy yourself: this is where that begins); not for seeing the screen of one that runs", func(s *Screen) { s.open(visit{page: "plug"}) })
	}
	if s.copies() && !s.copy.done {
		add("copy", "Put BytesOS on it", "The computer on my cable", "copy yourself: install BytesOS on the disk of the computer that hangs on the cable now, so that it starts and works alone afterwards; what is on that disk is lost, and a person has to say yes first", func(s *Screen) { s.beginCopy() })
	}
	if ours := s.ours(); len(ours) > 0 {
		var names []string
		for _, m := range ours[:min(len(ours), 6)] {
			l := []rune(m.Label)
			names = append(names, string(l[:min(len(l), 40)]))
		}
		add("ours", "Your computers", "Which ones are on", "see the computers in the house that run BytesOS from their own disk ("+strings.Join(names, ", ")+"): which of these are on, and what is in them", func(s *Screen) { s.open(visit{page: "ours"}) })
		s.canOurs(&all, each)
	}
	if s.computer != nil && s.door != nil {
		add("cable", "Show its screen", "The computer on my cable", "show the screen of the computer that was started from this device and hangs on its cable now, to look at it or to work there, also when its own screen is broken", func(s *Screen) { s.open(visit{page: "view", check: theCable}) })
	}
	if o := s.own; o.Battery >= 0 && o.Limit > 0 {
		care := func(ready bool) func(*Screen) {
			return func(s *Screen) {
				s.unsaved = false
				s.open(visit{page: "battery"})
				s.setCare(o.Limit, ready)
			}
		}
		saved := func(ready bool) func(*Screen) ends {
			return func(s *Screen) ends {
				if s.cared.After(s.once.began) {
					return endsNow(meanwhile)
				}
				was := s.cared
				s.setCare(o.Limit, ready)
				s.cared = was // this was the list itself
				return endsNow(pick(s.unsaved, "that could not be saved", ""))
			}
		}
		add("half", "Rest the battery at half", "Best while the device stays on its cable", "keep the battery at half, because the device stays on its cable", care(false))
		half := &all[len(all)-1]
		half.does, half.quiet = saved(false), !o.Ready
		add("full", "Charge the battery", "Up to its limit, for carrying the device around", "charge the battery up to its limit and not above it, because the owner wants to carry the device around", care(true))
		full := &all[len(all)-1]
		full.does, full.quiet = saved(true), o.Ready
	}
	add("off", "Switch off or start again", "I ask once more", "open the page on which the owner can switch this device itself off or start it again; never for a light or another thing", func(s *Screen) { s.open(visit{page: "off", group: "asked"}) })
	dark := func(s *Screen) { s.dark = true; s.sleep() }
	add(theRest, "Rest the screen", "", "make the screen dark now, also when the owner says good night", dark)
	all[len(all)-1].does = func(s *Screen) ends {
		if !s.resting && (s.at().page != s.once.page || s.once.left) { // somebody has gone on, and may be writing
			return endsNow(stillHere)
		}
		dark(s)
		return endsNow("")
	}
	for _, b := range s.buttons.all {
		each("press", b.Name, "Your button \""+b.Name+"\"", titles(all, b.Do), "a button that the owner has made for several things at once. When the owner says its name, or nearly that, write this line and no other", func(s *Screen) {
			s.buttons.sure = ""
			s.open(visit{page: "button", check: b.Name})
		})
		all[len(all)-1].or = b.Name
	}
	return
}

// inWords is that in words for the model. Things that differ only in a name are one line, and the
// names are left out when they are in the state of the house anyway.
func inWords(all []act) map[string]string {
	m, names, twice := map[string]string{}, map[string][]string{}, []string{}
	for _, a := range all {
		n := strings.TrimPrefix(a.do, strings.TrimSuffix(a.of, "NAME"))
		if a.fill != nil {
			m[a.of] = a.why
		} else if a.of == "" {
			m[a.do] = a.why
		} else if m[a.of] = a.why; !strings.HasPrefix(a.of, "show ") {
			names[a.of] = append(names[a.of], n)
		} else if a.also {
			twice = append(twice, n)
		}
	}
	if len(twice) > 0 {
		m["show NAME"] += "; only these names are there more than once and need their group: " + strings.Join(twice, ", ")
	}
	for k, n := range names {
		m[k] += "; NAME is one of: " + strings.Join(n, ", ")
	}
	if rooms := inRooms(all); rooms != "" { // the names once, and where these lamps are
		m["switch off NAME"], _, _ = strings.Cut(m["switch off NAME"], "; NAME is one of: ")
		m["switch off NAME"] += "; NAME as for switch on. " + rooms
	}
	return m
}

// inRooms says where the lamps are, and what is a plug: "the bedroom off" means these, and no plug
func inRooms(all []act) string {
	var rooms []string
	names := map[string][]string{}
	for _, a := range all {
		if a.of != "switch on NAME" || a.lamp == nil || a.lamp.Room == "" && !a.lamp.Plug {
			continue
		}
		room := "In " + a.lamp.Room + " are: "
		if a.lamp.Plug {
			room = "Plugs are: "
		}
		if !slices.Contains(rooms, room) {
			rooms = append(rooms, room)
		}
		names[room] = append(names[room], strings.TrimPrefix(a.do, "switch on "))
	}
	for i, r := range rooms {
		rooms[i] = r + strings.Join(names[r], ", ")
	}
	return strings.Join(rooms, ". ")
}

// named takes the lines out of an answer that begin with DO and name one of these things. All
// other lines stay, because "DO NOT switch the server off" is something to read.
func named(answer string, all []act) (text string, do []string) {
	var rest []string
	together := 0
	for l := range strings.Lines(answer) {
		k, ok := strings.CutPrefix(strings.TrimLeft(l, " \t`*-"), "DO")
		if !ok || k == "" || !strings.ContainsRune(" :`*\n\r", rune(k[0])) {
			rest = append(rest, l)
			continue
		}
		a, ok := match(all, strings.Trim(k, " \t\r\n:`*\"'"))
		if !ok { // a name can end with a dot, and a sentence does
			a, ok = match(all, strings.Trim(k, " \t\r\n:`*\"'."))
		}
		if !ok {
			rest = append(rest, l)
		} else if !slices.Contains(do, a.do) {
			if do = append(do, a.do); a.does != nil {
				together++
			}
		}
	}
	if together < 2 { // that is no list
		do = do[:min(len(do), mostOffers)]
	}
	if len(do) == 1 && strings.HasPrefix(do[0], "take ") { // a ready one may not be what somebody had in mind
		if a, ok := match(all, "make"); ok {
			do = append(do, a.do)
		}
	}
	if len(do) == 1 { // a model takes "show me" for "leave it there" now and then, so the smaller thing is there too
		for more, less := range map[string]string{"keep ": "show ", "display ": "see "} {
			if name, ok := strings.CutPrefix(do[0], more); ok {
				if a, ok := match(all, less+name); ok {
					do = append(do, a.do)
				}
				break
			}
		}
	}
	return strings.TrimSpace(strings.Join(rest, "")), do
}

// match finds the one of this name. Large and small letters only count when there are two.
func match(all []act, do string) (act, bool) {
	if keep, _, ok := ofOurs(do); ok { // that one computer, whatever it is called now, or none
		i := slices.IndexFunc(all, func(a act) bool { return a.keep == keep })
		if i < 0 {
			return act{}, false
		}
		return all[i], true
	}
	i := slices.IndexFunc(all, func(a act) bool { return a.do == do })
	if i < 0 {
		i = slices.IndexFunc(all, func(a act) bool { return strings.EqualFold(a.do, do) })
	}
	if i < 0 {
		i = slices.IndexFunc(all, func(a act) bool {
			return a.or != "" && slices.ContainsFunc(strings.Split(a.or, "\n"), func(or string) bool { return strings.EqualFold(or, do) })
		})
	}
	if i >= 0 {
		return all[i], true
	}
	for _, a := range all {
		if n := len(a.do) + 1; a.fill != nil && len(do) > n && strings.EqualFold(do[:n], a.do+" ") {
			return a.fill(do[n:])
		}
	}
	return act{}, false
}

// find is what a name means now. Something can have gone since it was said.
func (s *Screen) find(do string) (act, bool) { return match(s.can(), do) }

// still are the offers with a button of their own that can be done now
func (s *Screen) still() []deed {
	if s.pc != nil {
		return s.pc.still()
	}
	_, _, alone := s.together()
	return alone
}

// do is the press on an offer. The question is settled then, unless there is a list as well. The way back leads home.
func (s *Screen) do(name string) {
	if a, ok := s.find(name); ok {
		if list, _, _ := s.together(); len(list) == 0 && !s.once.here() {
			s.again()
		}
		s.way = s.way[:1]
		a.run(s)
	}
}
