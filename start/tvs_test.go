// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/tv"
	"bytesos/tv/pretend"
)

// Whatever goes wrong in a test, nobody calls a real network card
var realShout = shout // for the rehearsals with virtual computers

func init() { shout = func(string, string, []string) int { return 0 } }

// pretends has these pretended TVs in its network, and counts how often somebody has looked
func (s *Screen) pretends(all ...*pretend.TV) *int {
	n := 0
	s.tvs.near = func(ctx context.Context) []tv.Set {
		n++
		var seen []tv.Seen
		for _, v := range all {
			seen = append(seen, tv.Seen{Kind: v.Kind, Name: v.Name, Address: v.Address})
		}
		return tv.Which(ctx, seen)
	}
	return &n
}

// until lets the main loop work until this is so. It must never wait for a TV itself
func (s *Screen) until(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for began := time.Now(); !ok(); {
		if time.Since(began) > 15*time.Second {
			t.Fatal("it never comes: ", what)
		}
		from := time.Now()
		s.now = from
		s.tendTVs()
		select {
		case f := <-s.help.later:
			f(s)
		case <-time.After(10 * time.Millisecond):
		}
		if d := time.Since(from); d > 200*time.Millisecond {
			t.Fatal("the main loop waits: ", d)
		}
	}
}

func (s *Screen) idle() bool { return !s.tvs.works() }

func (s *Screen) types(text string) {
	for _, r := range text {
		s.typeKey(string(r))
	}
	s.typeKey("Done")
}

// withTVs is a device on which these have been added by touch
func withTVs(t *testing.T, all ...*pretend.TV) (*Screen, *canvas) {
	t.Helper()
	was := shout
	shout = func(_, _ string, cards []string) int {
		for _, v := range all {
			v.Wake(cards)
		}
		return 1
	}
	s := lockable(t)
	t.Cleanup(func() {
		for _, h := range s.tvs.all {
			h.restTV()
		}
		shout = was
	})
	s.now = time.Now()
	s.recall()
	s.pretends(all...)
	c, err := newCanvas(1440, 2560, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range all {
		s.way = []visit{{page: "home"}, {page: "tvs"}}
		s.openTVs()
		s.until(t, "the search", func() bool { return !s.tvs.seeking })
		s.press(t, c, "Add "+v.Name)
		if v.Kind == "google" {
			s.until(t, "the code", func() bool { return s.at().page == "words" })
			s.types(v.Code)
		}
		s.until(t, v.Name, func() bool { return s.at().page == "tv" && s.idle() })
		v.Went()
	}
	return s, c
}

func TestTVs(t *testing.T) {
	for _, kind := range []string{"roku", "lg", "samsung", "google"} {
		t.Run(kind, func(t *testing.T) {
			v := pretend.New(t, kind)
			v.Do(func() { v.Person = "" })
			s := lockable(t)
			s.now = time.Now()
			s.recall()
			n := s.pretends(v)
			c, _ := newCanvas(1440, 2560, topLeft)
			s.way = []visit{{page: "home"}}
			s.press(t, c, "row")
			s.way = []visit{{page: "home"}, {page: "tvs"}}
			reads(t, s, c, "TVs", "no company hears of it")
			for range 3 {
				s.tendTVs()
			}
			if s.tvs.seeking || *n > 0 || v.Went() != "" {
				t.Fatal("it looks in the network before anybody wants that")
			}
			s.press(t, c, "Look for them")
			reads(t, s, c, "I look in the network…")
			s.until(t, "the search", func() bool { return !s.tvs.seeking })
			if *n != 1 || v.Went() != "" {
				t.Error("it has done something there already", *n)
			}
			reads(t, s, c, v.Name, tvKinds[kind], "Add")
			s.press(t, c, "Add "+v.Name)
			if kind == "google" {
				s.until(t, "the code", func() bool { return s.at().page == "words" })
				reads(t, s, c, "The code on the TV")
				s.types(strings.Map(func(r rune) rune { return map[bool]rune{true: '1', false: '0'}[r == '0'] }, v.Code)) // every sign is wrong
				s.until(t, "the wrong code", func() bool { return !s.tvs.join.busy })
				reads(t, s, c, "Look once more")
				s.press(t, c, "Type the code")
				s.types(v.Code)
			} else if kind != "roku" {
				reads(t, s, c, "Now say yes on the TV.", "seconds more")
				time.Sleep(100 * time.Millisecond)
				if len(s.tvs.all) > 0 {
					t.Fatal("nobody has said yes")
				}
				v.Do(func() { v.Person = "yes" })
			}
			s.until(t, "its page", func() bool { return s.at().page == "tv" && s.idle() })
			v.Went()
			reads(t, s, c, v.Name, "It is on.", "Off", "OK", "Louder")

			// What is stored, and for whom
			name := s.root + "/" + ownTVs
			if i, err := os.Stat(name); err != nil || i.Mode().Perm() != 0o600 {
				t.Fatal(i, err)
			}
			for i, key := range []string{"Up", "Louder", "OK"} {
				s.press(t, c, key)
				s.until(t, key, s.idle)
				want := map[string]string{"roku": "Up VolumeUp Select", "lg": "UP audio/volumeUp ENTER", "samsung": "KEY_UP KEY_VOLUP KEY_ENTER", "google": "19 24 23"}[kind]
				got := ""
				s.until(t, "the key", func() bool { got += v.Went(); return got != "" })
				if got != strings.Fields(want)[i] {
					t.Error(key, got)
				}
			}
			s.press(t, c, "Off")
			reads(t, s, c, "It goes off…")
			s.press(t, c, "Off") // a second time, with a key that turns it around
			if w := s.powerTV(s.tvs.all[0], false); !w.done || w.why == "" || len(s.tvs.all[0].line) > 0 {
				t.Error("it is told twice")
			}
			s.until(t, "off", s.idle)
			reads(t, s, c, "It is off.")
			if v.IsOn() || v.Went() != "OFF" {
				t.Error("it is on")
			}

			// The same device after a restart
			again := lockable(t)
			again.root, again.now = s.root, time.Now()
			again.recall()
			if len(again.tvs.all) != 1 || again.tvs.all[0].Key != s.tvs.all[0].Key || again.tvs.all[0].Print != s.tvs.all[0].Print || again.tvs.names()[0] != v.Name {
				t.Fatal(again.tvs.names())
			}
			for _, h := range s.tvs.all {
				h.restTV()
			}
			s = again
			s.pretends(v)
			s.way = []visit{{page: "home"}, s.theTVs()}
			if s.at().check != s.tvs.all[0].ID {
				t.Error("with one TV there is nothing to choose")
			}
			v.Do(func() { v.On = true })
			s.until(t, "a look at it", func() bool { return s.tvs.all[0].is.On && s.idle() })

			// Its name, and away with it
			s.press(t, c, "Change")
			s.press(t, c, "Give it another name")
			s.types("Den")
			reads(t, s, c, "Den", "192.168.1.30"[:0]+v.Address)
			s.press(t, c, "Take it away")
			if len(s.tvs.all) != 1 || !s.calm.After(time.Now()) {
				t.Fatal("one touch is enough")
			}
			s.press(t, c, "Yes, take it away")
			b, _ := os.ReadFile(name)
			if len(s.tvs.all) != 0 || strings.Contains(string(b), v.ID) || s.at().page != "tvs" {
				t.Error("it is still there", string(b))
			}
		})
	}
}

// One that says no, one that nobody answers, and one that is not a TV at all
func TestTVRefused(t *testing.T) {
	v := pretend.New(t, "samsung")
	v.Do(func() { v.Person = "no" })
	s := lockable(t)
	s.recall()
	s.pretends(v)
	c, _ := newCanvas(1440, 2560, topLeft)
	s.way = []visit{{page: "home"}, {page: "tvs"}}
	s.openTVs()
	s.until(t, "the search", func() bool { return !s.tvs.seeking })
	s.press(t, c, "Add "+v.Name)
	s.until(t, "its no", func() bool { return !s.tvs.join.busy })
	reads(t, s, c, "Try again", "!Now say yes")
	if len(s.tvs.all) != 0 {
		t.Fatal("it is here all the same")
	}
	// Whoever leaves the page does not want it any more, although somebody says yes a moment later
	v.Do(func() { v.Person = "" })
	s.press(t, c, "Try again")
	time.Sleep(50 * time.Millisecond)
	s.back()
	s.until(t, "the end of it", func() bool { return s.tvs.join == nil })
	v.Do(func() { v.Person = "yes" })
	time.Sleep(100 * time.Millisecond)
	s.until(t, "nothing", s.idle)
	if s.at().page != "tvadd" {
		t.Error("another page comes by itself: ", s.at().page)
	}
	for address, want := range map[string]string{"8.8.8.8": "an address of this house", "example.org": "an address of this house", "127.0.0.1:1": "127.0.0.1:1", "192.168.1.300": "an address of this house"} {
		s.press(t, c, "Type an address")
		s.typed = address
		s.typeKey("Done")
		s.until(t, address, func() bool { return s.tvs.busy == "" })
		reads(t, s, c, want)
	}
	s.press(t, c, "Type an address")
	s.typed = v.Address
	s.typeKey("Done")
	s.until(t, "the TV at this address", func() bool { return s.at().page == "tv" })
}

func TestTVNotHere(t *testing.T) {
	pretend.Strict(t)
	s := lockable(t)
	s.recall()
	c, _ := newCanvas(1440, 2560, topLeft)
	s.pretends()
	s.way = []visit{{page: "home"}, {page: "tvs"}}
	s.openTVs()
	s.until(t, "the search", func() bool { return !s.tvs.seeking })
	reads(t, s, c, "not every TV has been tried")
	s.press(t, c, "Type an address")
	s.typed = "127.0.0.1"
	s.typeKey("Done")
	if s.tvs.busy != "" {
		t.Error("this device asks itself")
	}
	reads(t, s, c, "an address of this house")
	s.until(t, "nothing", s.idle)
}

func TestTVOffers(t *testing.T) {
	s := lockable(t)
	s.recall()
	find := func(do string) *act {
		if a, ok := match(s.can(), do); ok {
			return &a
		}
		return nil
	}
	if find("tvs") == nil || find("tv off") != nil {
		t.Error("without a TV")
	}
	v, w := pretend.New(t, "lg"), pretend.New(t, "roku")
	s, c := withTVs(t, v, w)
	s.tvs.all[1].Name = "TV"
	s.until(t, "the apps", s.idle)
	for do, ends := range map[string]bool{"tv open TV": false, "tv off TV": true, "tv on TV": true, "switch off TV": true, "TV off LG OLED55C1": true, "tv louder TV": true, "tv quieter TV": true, "tv mute TV": true,
		"tv start Netflix on TV": true, "tv start you tube on TV": true, "tv start game console on LG OLED55C1": true, "tv start Disney+ on TV": false} {
		if a := find(do); a == nil || (a.does != nil) != ends {
			t.Errorf("%q: %+v", do, a)
		}
	}
	for _, do := range []string{"tv", "tv off", "tv off NAME", "tv off Nothing", "tv start Netflix", "tv start Netflix on Nothing", "tv start on TV", "tv erase TV"} {
		if find(do) != nil {
			t.Error(do)
		}
	}

	if n := bareNames([]string{"Bedroom TV", "TV", "Kitchen", "Kitchen TV", "Den tv", "Den TV 2"}); !slices.Equal(n, []string{"Bedroom", "TV", "Kitchen", "Kitchen TV", "Den", "Den TV 2"}) {
		t.Error(n)
	}

	// What the model hears of them
	b, _ := json.Marshal(inWords(s.can()))
	heard := string(b)
	for _, secret := range []string{v.Key, v.Address, w.Address, "127.0.0.1", v.Card, v.ID, w.ID, "Netflix\"", "YouTube", s.tvs.all[0].Print} {
		if strings.Contains(heard, secret) {
			t.Error("the model hears: ", secret)
		}
	}
	if !strings.Contains(heard, "TV is on now") || !strings.Contains(heard, "NAME is one of: LG OLED55C1, TV") {
		t.Error(heard)
	}
	s.tvs.all[1].seen = time.Now().Add(-time.Hour)
	if b, _ = json.Marshal(inWords(s.can())); strings.Contains(string(b), "; TV is on now") {
		t.Error("nobody has looked for an hour")
	}

	// A sentence is a button, and a button does nothing by itself
	s.asks("turn off the tv", "DO tv off TV\nThe button switches it off.")
	reads(t, s, c, "Switch off TV", "The TV")
	time.Sleep(50 * time.Millisecond)
	if w.Went() != "" {
		t.Fatal("nobody has pressed it")
	}
	s.press(t, c, "Switch off TV")
	if s.at().page != "tv" {
		t.Error(s.at().page)
	}
	s.until(t, "off", s.idle)
	if w.IsOn() || !v.IsOn() {
		t.Error("another one goes off")
	}
	// An app of one that is off: it goes on first
	w.Went()
	s.asks("netflix", "DO tv start netflix on TV\nIt starts there.")
	s.press(t, c, "Netflix on TV")
	s.until(t, "Netflix", s.idle)
	if got := w.Went(); got != "ON launch/12" {
		t.Error(got)
	}
	// One that is not on its list leads to the page, and says so
	s.asks("disney", "DO tv start Disney+ on TV\nIt starts there.")
	reads(t, s, c, "Control TV", "I do not find that app")
	// What was offered is gone when there is another list
	s.removeTV(s.tvs.all[1].ID)
	if len(s.offers) != 0 {
		t.Error(s.offers)
	}
}

// Several things with one press, and what each of them says
func TestTVAtOnce(t *testing.T) {
	v, w := pretend.New(t, "samsung"), pretend.New(t, "lg")
	s, c := withTVs(t, v, w)
	names := s.tvs.names()
	s.asks("Switch off the living room telly and the LG OLED55C1, then your screen", fmt.Sprintf("DO tv off %s\nDO tv off %s\nDO rest\nOne press does it.", names[0], names[1]))
	reads(t, s, c, "Switch off "+names[0], "Switch off "+names[1])
	if v.Went()+w.Went() != "" {
		t.Fatal("nobody has pressed it")
	}
	w.Do(func() { w.On = false })
	s.press(t, c, "Do all 3")
	s.goes(t)
	s.resting = false
	if v.IsOn() || w.IsOn() || w.Went() != "" {
		t.Errorf("%+v", s.once)
	}
	s.way = []visit{{page: "home"}, {page: "ask"}}
	reads(t, s, c, "was off", "All 3 are done.")

	// One that does not answer is not off, for all that we know
	s.asks("The TV in the living room off, please", fmt.Sprintf("DO tv off %s\nDO tv louder %s\nOne press does it.", names[0], names[1]))
	w.Do(func() { w.On = true })
	v.Down()
	s.press(t, c, "Do both")
	s.goes(t)
	reads(t, s, c, "it may be off already", "!All 2 are done")
	if w.Went() != "audio/volumeUp audio/volumeUp audio/volumeUp" {
		t.Error("the other one has to hear of it all the same")
	}
}

// Off and on are in a list only when the TV was named, in a sentence of which every word is known
func TestTVNamed(t *testing.T) {
	_, s, _ := lit(t) // lamps in some rooms, and a coffee machine
	set := func(names ...string) {
		s.tvs = tvs{read: true}
		for i, n := range names {
			s.tvs.all = append(s.tvs.all, &tvHome{Set: tv.Set{Kind: "lg", ID: fmt.Sprint(i), Name: n, Address: "192.168.1.30"}})
		}
	}
	listed := func(asked, do string) bool {
		s.asked, s.offers = asked, []string{"lights off", "rest", do}
		list, _, alone := s.together()
		in := slices.ContainsFunc(list, func(a act) bool { return strings.EqualFold(a.do, do) })
		if in == slices.ContainsFunc(alone, func(d deed) bool { return strings.EqualFold(d.do, do) }) {
			t.Errorf("%q: %q has to be in the list or a button of its own", asked, do)
		}
		return in
	}
	check := func(do string, want bool, all ...string) {
		t.Helper()
		for _, asked := range all {
			if listed(asked, do) != want {
				t.Errorf("%q: %q in the list: %v", asked, do, !want)
			}
		}
	}
	set("Kitchen TV")
	check("tv off Kitchen TV", true, "Turn off the TV and the lights", "TV off, lights off", "lights off and the telly too", "switch the television off, charge up and good night", "all lights off, and the kitchen TV",
		"turn off the TV in the kitchen and all the lights", "kitchen telly off, lights off", "Lights off, turn off the TVs", "I want the TV off and the lights off", "lights on, the TV off", "Good night! Kill the TV and the lights")
	check("tv off Kitchen TV", false, "Everything off but the TV", "lights off, but don't turn off the TV", "lights off, leave the TV on", "everything off", "all off", "good night", "everything off except the telly", "all off, the TV on",
		"all off, the TV stays on", "everything off apart from the television", "lights off, not the TV", "lights off, no TV", "everything off, TV excepted", "lights off, I want the TV on", "lights off for the TV", "TV time, lights off", "lights down, TV up",
		"it is TV night, lights off", "dark for TV night, lights off", "lights off with the TV on", "turn the TV light off and all others", "the TV plug off, lights off", "everything in the kitchen off", "kitchen off", "kitchen lights off", "the bedroom TV off",
		"all off while the TV runs", "everything off, the TV remains", "everything off besides the TV", "lights off, TV please leave", "TV off in ten minutes, lights off", "TV off at 10, lights off", "turn off all but not the TV", "all off, only the TV not", "alles aus, nur nicht den TV", "everything off, I want the TV", "lights off, the TV please", "lights off and turn down the TV", "lights off, switch the TV", "the TV in the bedroom off, lights off", "lights off, TV off, no, TV on", "")
	check("tv on Kitchen TV", true, "lights off, turn on the TV", "lights off and the TV on", "everything off but the TV on", "TV on, lights off", "lights off, I want the TV on")
	check("tv on Kitchen TV", false, "lights off and the TV", "turn off the TV and the lights", "everything off but the TV", "lights on, TV off", "lights off, don't turn on the TV")
	set("Living room TV", "Bedroom TV", "TV 3", "LG OLED55C1", "Den")
	check("tv off Bedroom TV", true, "bedroom TV off and the lights", "turn off the telly in the bedroom and the lights", "switch off the Bedroom TV and the living room TV")
	check("tv off Living room TV", true, "switch off the Bedroom TV and the living room TV", "the TV in my living room off, lights off")
	check("tv off TV 3", true, "TV 3 off, lights off")
	check("tv off LG OLED55C1", true, "the LG OLED55C1 off and the lights")
	check("tv off Den", true, "the den TV off and the lights", "switch off the TV in the den and all lights")
	for _, n := range s.tvs.names() {
		check("tv off "+n, false, "turn off the TV and the lights", "both TVs off", "everything off", "TV off, bedroom lights off", "everything in the den off", "all off, the TV in the hall as well")
	}
	check("tv off Living room TV", false, "bedroom TV off, lights off", "living room lights off, bedroom TV off", "living room TV on, bedroom TV off")
	// Louder needs no such care
	check("tv louder Bedroom TV", true, "make it louder", "")
	// A plug with the name of a TV is not meant for sure
	set("TV")
	s.lamps.bulbs()[len(s.lamps.bulbs())-1].Name = "TV"
	check("tv off TV", false, "turn off the TV and the lights")
}

// A newer press wins, also against an app that a list wants to start
func TestTVSince(t *testing.T) {
	v := pretend.New(t, "roku")
	s, c := withTVs(t, v)
	n := s.tvs.names()[0]
	s.asks("Netflix, and louder", fmt.Sprintf("DO tv start Netflix on %s\nDO tv louder %s\nOne press does it.", n, n))
	s.press(t, c, "Do both")
	s.once.steps[0].how = isNext // nothing of it has begun when somebody touches the TV
	s.once.steps[0].ends = nil
	s.until(t, "the first one", s.idle)
	v.Went()
	s.powerTV(s.tvs.all[0], false)
	s.goes(t)
	s.until(t, "the end", s.idle)
	if got := v.Went(); got != "OFF" || v.IsOn() {
		t.Error("the list goes over a newer press: ", got)
	}
	// The same the other way round: somebody starts an app, and the list wants it off
	v.Do(func() { v.On = true })
	s.way = []visit{{page: "home"}, {page: "ask"}}
	s.asks("TV off and lights off", fmt.Sprintf("DO tv off %s\nDO tv louder %s\nOne press does it.", n, n))
	s.press(t, c, "Do both")
	s.until(t, "the first one", s.idle)
	s.once.steps[0].how, s.once.steps[0].ends = isNext, nil
	v.Do(func() { v.On = true })
	v.Went()
	s.startTV(s.tvs.all[0], s.tvs.all[0].Choices[0])
	s.goes(t)
	s.until(t, "the end", s.idle)
	if got := v.Went(); !strings.HasPrefix(got, "launch/") || strings.Contains(got, "OFF") || !v.IsOn() {
		t.Error("the list switches off what somebody has just begun: ", got)
	}
}

// Whatever is still at work ends when the TV is taken away
func TestTVTaken(t *testing.T) {
	v := pretend.New(t, "samsung")
	s, _ := withTVs(t, v)
	calls := make(chan bool, 100)
	shout = func(_, _ string, _ []string) int { calls <- true; return 1 }
	h := s.tvs.all[0]
	v.Down()
	w := s.powerTV(h, true)
	<-calls
	s.removeTV(h.ID)
	from := time.Now()
	s.until(t, "the end", func() bool { return !h.busy })
	if w.why != notHere {
		t.Error("a list says ", w.why)
	}
	if d := time.Since(from); d > time.Second {
		t.Error("it goes on for ", d)
	}
	for len(calls) > 0 {
		<-calls
	}
	if time.Sleep(1200 * time.Millisecond); len(calls) > 0 {
		t.Error("it still calls it")
	}
}

// One that is off, and one that does not tell
func TestTVMute(t *testing.T) {
	v := pretend.New(t, "samsung")
	s, c := withTVs(t, v)
	h := s.tvs.all[0]
	v.Do(func() { v.On, v.Starts = false, true })
	h.restTV()
	s.press(t, c, "Up")
	s.until(t, "its answer", s.idle)
	if reads(t, s, c, "It is off."); v.IsOn() || v.Went() != "" {
		t.Error("a key wakes it")
	}
	v.Do(func() { v.On, v.Mute = true, true })
	h.restTV()
	s.powerTV(h, false)
	s.until(t, "its answer", s.idle)
	if reads(t, s, c, "does not tell whether it is on", "Power"); !v.IsOn() || v.Went() != "" {
		t.Error("it was switched blindly")
	}
	for _, p := range s.places {
		if p.say == "Off" || p.say == "On" {
			t.Error("nobody can know what this does: ", p.say)
		}
	}
	picture(t, s, c, "tv-mute")
	s.press(t, c, "Power")
	s.until(t, "the key", func() bool { return !v.IsOn() })
}

// "Lights off" is nothing for a TV
func TestTVNoLamp(t *testing.T) {
	_, s, c := lit(t)
	v := pretend.New(t, "roku")
	s.pretends(v)
	at := s.way
	s.openTVs()
	s.until(t, "the search", func() bool { return !s.tvs.seeking })
	s.press(t, c, "Add "+v.Name)
	s.until(t, "the TV", func() bool { return len(s.tvs.all) == 1 && s.idle() })
	s.way = at
	v.Went()
	for _, do := range []string{"lights off", "lamp time 22:30 once off all lamps"} {
		a, ok := match(s.can(), do)
		if !ok {
			t.Fatal(do)
		}
		a.run(s)
	}
	s.lightsOff()
	time.Sleep(200 * time.Millisecond)
	if v.Went() != "" || !v.IsOn() {
		t.Error("a TV is no lamp")
	}
	b := s.lamps.bulbs()[0]
	s.asked = "turn off the tv"
	if s.named(b, true, false) {
		t.Error("the lamp is not meant")
	}
	for _, b := range s.lamps.bulbs() { // but whoever names a plug and a TV means both
		if s.asked = "switch off the coffee machine and the tv"; b.Name == "Coffee machine" && !s.named(b, true, false) {
			t.Error("the plug is meant")
		}
	}
}

// Nothing of what is secret gets into the log, whatever goes wrong
func TestTVLog(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	v := pretend.New(t, "samsung")
	s, c := withTVs(t, v)
	h := s.tvs.all[0]
	v.NewCertificate()
	h.restTV()
	s.press(t, c, "Up")
	s.until(t, "its answer", s.idle)
	reads(t, s, c, "Something else answers there now")
	// Also not when somebody adds it once more, and says yes there
	s.joinTV(h.Set)
	s.until(t, "its yes", func() bool { return s.tvs.join != nil && !s.tvs.join.busy })
	if reads(t, s, c, "Something else answers there now"); s.tvs.all[0].Print != h.Print || h.Key != s.tvs.all[0].Key {
		t.Error("another certificate counts")
	}
	s.leaveJoin()
	s.way = []visit{{page: "home"}, {page: "tv", check: h.ID}}
	v.Down()
	s.press(t, c, "Up")
	s.until(t, "its answer", s.idle)
	os.Chmod(s.root+"/data/settings", 0o500)
	s.writeTVs()
	os.Chmod(s.root+"/data/settings", 0o700)
	if !s.tvs.lost {
		t.Error("it has written it")
	}
	for _, secret := range []string{h.Key, h.Print, v.ID, v.Address, v.Name} {
		if strings.Contains(out.String(), secret) {
			t.Error(out.String())
		}
	}
	os.WriteFile(s.root+"/"+ownTVs, []byte(`[{"id":"x"`), 0o600)
	again := lockable(t)
	again.root = s.root
	if again.recall(); len(again.tvs.all) != 0 || !again.tvs.read {
		t.Error("a broken file")
	}
	if _, err := os.Stat(s.root + "/" + ownTVs + ".damaged"); err != nil {
		t.Error(err)
	}
	os.WriteFile(s.root+"/"+ownTVs, []byte(`[null, {"id":"x","name":"A","address":"8.8.8.8"}, {"id":"y","name":"TV","kind":"lg","address":"10.0.0.7"}, {"id":"z","name":"tv","kind":"what","address":"10.0.0.8"}]`), 0o600)
	again = lockable(t)
	again.root = s.root
	if again.recall(); !slices.Equal(again.tvs.names(), []string{"TV", "tv 2"}) {
		t.Error(again.tvs.names())
	}
	again.pressTV(again.tvs.all[0], "up", 1) // it has no key, and nobody is asked
	if again.tvs.all[0].why == "" || again.tvs.all[0].busy {
		t.Error("it wants to speak to a TV without a key")
	}
	again.pressTV(again.tvs.all[1], "up", 1)
}

// Keys that nobody waits for any more, and too many of them
func TestTVLate(t *testing.T) {
	v := pretend.New(t, "lg")
	s, c := withTVs(t, v)
	h := s.tvs.all[0]
	hold := make(chan bool)
	s.tellTV(h, tvJob{most: time.Minute, do: func(context.Context, *tv.Talk) error { <-hold; return nil }, then: func(*Screen, error) {}})
	for range 20 {
		s.press(t, c, "Up")
	}
	if len(h.line) != mostKeys {
		t.Error(len(h.line))
	}
	for i := range h.line[1:] {
		h.line[i+1].key = time.Now().Add(-time.Minute)
	}
	close(hold)
	s.until(t, "the keys", s.idle)
	got := ""
	s.until(t, "the key", func() bool { got += v.Went(); return got != "" })
	if time.Sleep(50 * time.Millisecond); got+v.Went() != "UP" {
		t.Error(got)
	}
	// It is taken away while something is at work there
	hold = make(chan bool)
	s.tellTV(h, tvJob{most: time.Minute, do: func(context.Context, *tv.Talk) error { <-hold; return nil }, then: func(*Screen, error) {}})
	s.press(t, c, "Up")
	s.removeTV(h.ID)
	close(hold)
	s.until(t, "the end", func() bool { return !h.busy && len(h.line) == 0 })
	if time.Sleep(50 * time.Millisecond); v.Went() != "" {
		t.Error("it is not ours any more")
	}
	reads(t, s, c, "It is gone")
}

// A connection is not kept when nobody looks, and nobody is asked then
func TestTVRests(t *testing.T) {
	v := pretend.New(t, "google")
	s, _ := withTVs(t, v)
	h := s.tvs.all[0]
	if h.talk == nil {
		t.Fatal("no connection")
	}
	s.way, h.used, h.asked = s.way[:1], time.Now().Add(-time.Hour), time.Time{}
	if s.tendTVs(); h.talk != nil || h.busy || !h.asked.IsZero() {
		t.Error("it still speaks to it")
	}
	s.open(visit{page: "tv", check: h.ID})
	s.resting = true
	if s.tendTVs(); h.busy {
		t.Error("the screen is dark")
	}
	s.resting = false
	if s.tendTVs(); !h.busy {
		t.Error("somebody looks at it")
	}
	s.until(t, "its answer", s.idle)
	// The router has given it another address. A search finds it, when the old one is silent
	w := pretend.New(t, "google")
	s.tvs.near = func(context.Context) []tv.Set { p := h.Set; p.Address = w.Address; return []tv.Set{p} }
	s.seekTVs()
	s.until(t, "the search", func() bool { return !s.tvs.seeking })
	if h.Address != v.Address {
		t.Error("it answers at the old one")
	}
	h.why = "it does not answer"
	s.way = s.way[:1]
	s.seekTVs()
	s.until(t, "the search", func() bool { return !s.tvs.seeking })
	if h.Address != w.Address || len(s.tvs.found) > 0 {
		t.Error("it has moved")
	}
	s.pressTV(h, "up", 1)
	s.until(t, "a stranger", s.idle)
	if w.Went() != "" || !strings.Contains(h.why, "something else answers") {
		t.Error("a stranger at the new address gets the keys: ", h.why)
	}
}

// atEdge says whether something was drawn at the very edge: the rest of it is not on the screen
func atEdge(c *canvas) bool {
	for y := range c.nh {
		for x := range c.nw {
			if (x < 12 || y < 12 || x >= c.nw-12 || y >= c.nh-12) && c.pix[y*c.nw+x]&0xffffff != 0 {
				return true
			}
		}
	}
	return false
}

// Every page in both directions, with long names, and all of it on the screen
func TestTVPages(t *testing.T) {
	s := lockable(t)
	s.recall()
	s.tvs.near = func(context.Context) []tv.Set { return nil }
	var apps []tv.Choice
	for i, n := range []string{"Game console", "HDMI 2", "Netflix", "YouTube", "A film service with a very long name indeed", "Disney+", "Prime Video", "Radio", "Internet", "Gallery"} {
		apps = append(apps, tv.Choice{ID: fmt.Sprint(i), Name: n, Input: i < 2})
	}
	for i := range 40 {
		apps = append(apps, tv.Choice{ID: fmt.Sprint("x", i), Name: fmt.Sprint("App ", i)})
	}
	now := time.Now()
	one := func(kind, name string, is tv.State, why string, apps []tv.Choice) *tvHome {
		return &tvHome{Set: tv.Set{Kind: kind, ID: kind, Name: name, Address: "192.168.1.30"}, Choices: apps, is: is, why: why, seen: now, asked: now.Add(time.Hour)}
	}
	on, off := tv.State{Known: true, On: true}, tv.State{Known: true}
	some := []*tvHome{one("lg", "Living room TV", on, "", apps), one("roku", "Kitchen", off, "", apps[:9]), one("google", "Bedroom TV of the guests", tv.State{}, "it does not answer", nil), one("samsung", "Wide wide wide wide W", tv.State{}, tv.ErrSetting.Error(), nil)}
	many := slices.Clone(some)
	for i := range 8 {
		many = append(many, &tvHome{Set: tv.Set{Kind: "lg", ID: fmt.Sprint(i), Name: fmt.Sprint("TV ", i+2), Address: "192.168.1.40"}, asked: now.Add(time.Hour)})
	}
	found := []tv.Set{{Kind: "samsung", ID: "q", Name: "Samsung 7 Series (55)", Address: "192.168.1.31"}, {Kind: "google", ID: "r", Name: "Projector with an extraordinarily long name", Address: "192.168.1.32"}}
	pair := &tv.Pairing{}
	for name, p := range map[string]struct {
		at visit
		l  tvs
	}{
		"tvs-none":    {visit{page: "tvs"}, tvs{}},
		"tvs":         {visit{page: "tvs"}, tvs{all: some}},
		"tvs-many":    {visit{page: "tvs"}, tvs{all: many, lost: true}},
		"tv-lg":       {visit{page: "tv", check: "lg"}, tvs{all: some}},
		"tv-roku":     {visit{page: "tv", check: "roku"}, tvs{all: some}},
		"tv-google":   {visit{page: "tv", check: "google"}, tvs{all: some}},
		"tv-why":      {visit{page: "tv", check: "samsung"}, tvs{all: some}},
		"tv-gone":     {visit{page: "tv", check: "x"}, tvs{all: some}},
		"tvapps":      {visit{page: "tvapps", check: "roku"}, tvs{all: some}},
		"tvapps-many": {visit{page: "tvapps", check: "lg"}, tvs{all: some}},
		"tvadd-none":  {visit{page: "tvadd"}, tvs{sought: true}},
		"tvadd":       {visit{page: "tvadd"}, tvs{sought: true, found: found}},
		"tvadd-say":   {visit{page: "tvadd"}, tvs{sought: true, say: "192.168.1.77: " + tv.ErrSetting.Error() + ".", found: found}},
		"tvyes":       {visit{page: "tvyes"}, tvs{join: &tvJoin{set: found[0], until: now.Add(80 * time.Second), busy: true}}},
		"tvyes-no":    {visit{page: "tvyes"}, tvs{join: &tvJoin{set: found[0], why: upper(tv.ErrNo.Error()) + "."}}},
		"tvyes-set":   {visit{page: "tvyes"}, tvs{join: &tvJoin{set: found[0], why: upper(tv.ErrSetting.Error()) + "."}}},
		"tvyes-code":  {visit{page: "tvyes"}, tvs{join: &tvJoin{set: found[1], pair: pair, why: upper(tv.ErrCode.Error()) + ". Look once more."}}},
		"tvcode":      {visit{page: "words", group: "tv", check: "code"}, tvs{join: &tvJoin{set: found[1], pair: pair}}},
		"tvset":       {visit{page: "tvset", check: "roku"}, tvs{all: some}},
		"tvset-sure":  {visit{page: "tvset", check: "samsung"}, tvs{all: some, sure: "samsung"}},
	} {
		s.tvs = p.l
		s.tvs.read = true
		for _, way := range []int{topLeft, upright} {
			c, _ := newCanvas(1440, 2560, way)
			s.way, s.typed, s.now = []visit{{page: "home"}, p.at}, "", time.Now()
			for range 3 { // and what is behind "More"
				if s.draw(c); atEdge(c) {
					t.Errorf("%s %d: something goes over the edge", name, way)
				}
				var more func(*Screen)
				for i, q := range s.places {
					if q.x < 0 || q.y < 0 || q.x+q.w > c.w || q.y+q.h > c.h || q.w < 130 || q.h < 100 {
						t.Errorf("%s %d: a place is outside or too small: %v", name, way, q.rect)
					}
					for _, o := range s.places[:i] {
						if q.x < o.x+o.w && o.x < q.x+q.w && q.y < o.y+o.h && o.y < q.y+q.h && q.y > 230 {
							t.Errorf("%s %d: %q lies on %q", name, way, q.say, o.say)
						}
					}
					if q.say == "More" {
						more = q.do
					}
				}
				if more == nil {
					break
				}
				more(s)
			}
			s.way = []visit{{page: "home"}, p.at}
		}
		c, _ := newCanvas(1440, 2560, topLeft)
		picture(t, s, c, name)
	}
	s.tvs = tvs{read: true, all: some}
	s.way = s.way[:1]
	c, _ := newCanvas(1440, 2560, topLeft)
	reads(t, s, c, "TVs")
	picture(t, s, c, "tv-home")
	if s.press(t, c, "row"); s.tvs.hidden {
		t.Error("there is room for them")
	}
}
