// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"bytesos/door"
	"bytesos/lights"
	"bytesos/outside"
)

// goes does what the main loop does, until the list is at its end
func (s *Screen) goes(t *testing.T) {
	t.Helper()
	for began := time.Now(); ; {
		from := time.Now()
		s.tendOnce()
		s.tendOurs()
		if d := time.Since(from); d > 200*time.Millisecond {
			t.Fatal("the main loop waits: ", d)
		}
		if !s.once.busy() {
			return
		}
		select {
		case f := <-s.help.later:
			f(s)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Since(began) > 15*time.Second {
			t.Fatalf("it never ends: %+v", s.once)
		}
	}
}

// asks is a question and what the model has made of it
func (s *Screen) asks(asked, answer string) {
	s.again()
	s.once = nil
	s.way = []visit{{page: "home"}, {page: "ask"}}
	s.asked = asked
	s.answer, s.offers = named(answer, s.can())
}

func (h *aHouse) all() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.asked)
}

func (h *aHouse) forget() { h.set(func() { h.asked = nil }) }

// lit are lamps that all have power
func lit(t *testing.T) (*aHouse, *Screen, *canvas) {
	h := pretendHouse(t)
	s, c := allAdded(t, h)
	for _, b := range s.lamps.bulbs() {
		b.is.Gone = false
	}
	os.MkdirAll(s.root+"/tmp", 0o755)
	os.WriteFile(filepath.Join(s.root, care), []byte("70 half\n"), 0o600)
	h.forget()
	return h, s, c
}

func reads(t *testing.T, s *Screen, c *canvas, words ...string) string {
	t.Helper()
	p := newWords(s, c)
	for _, w := range words {
		no, not := strings.CutPrefix(w, "!")
		if strings.Contains(p, no) == not {
			t.Errorf("%q in: %s", w, p)
		}
	}
	return p
}

// ways are how they went
func (o *atOnce) ways() (all []string) {
	for _, t := range o.steps {
		all = append(all, fmt.Sprint(t.do, " ", t.how, " ", t.why))
	}
	return
}

func TestAtOnce(t *testing.T) {
	h, s, c := lit(t)
	s.asks("lights off, but the reading lamp to 30, the coffee machine on, charge up, and your screen off", "DO rest\nDO lights off\nDO switch on coffee machine\nDO dim Reading lamp to 30\nDO full\nDO lights off\nOne press does it.")
	want := []string{"lights off", "switch on Coffee machine", "dim Reading lamp to 30", "full", "rest"}
	list, over, alone := s.together()
	var do []string
	for _, a := range list {
		do = append(do, a.do)
	}
	if !slices.Equal(do, want) || len(over)+len(alone) > 0 {
		t.Fatal(do, over, alone)
	}
	reads(t, s, c, "Switch all lights off", "Not those named here, and no plugs", "Switch on Coffee machine", "A plug: what hangs on it goes on", "Reading lamp to 30 %", "Charge the battery", "Rest the screen", "This comes last", "One press does it.", "!done")
	picture(t, s, c, "list")
	if len(h.all()) > 0 || s.own.Ready {
		t.Fatal("it does something before anybody has pressed", h.all())
	}
	if w := inWords(s.can())["switch on NAME"]; !strings.Contains(w, "NAME is one of: ") || strings.Contains(w, "on Ceiling") {
		t.Error("the model hears other names than it can say: ", w)
	}
	s.press(t, c, "Do all 5")
	reads(t, s, c, "at work", "One after the other.", "!Do all")
	picture(t, s, c, "list-works")
	if p := newWords(s, c); strings.Contains(p, "Keep it") {
		t.Error("it can be kept before it was done")
	}
	s.goes(t)
	all := h.all()
	var lamps, coffee, reading int
	for i, a := range all {
		switch {
		case strings.Contains(a, "Switch.Set"):
			coffee = i
			if a != "/rpc/Switch.Set?id=1&on=true" {
				t.Error("another plug: ", a)
			}
		case strings.Contains(a, hueID+"0"):
			reading = i
			if strings.Contains(a, "false") {
				t.Error("it blinks: ", a)
			}
		default:
			lamps = i
		}
	}
	if len(all) != 6 || lamps != 3 || coffee != 4 || reading != 5 {
		t.Errorf("%d %d %d %q", lamps, coffee, reading, all)
	}
	if h.hue[hueID+"0"]["bri"] != 30.0 || h.hue[hueID+"1"]["on"] != false || h.shelf["on"] != false || !h.relays[1] || !s.own.Ready || !s.resting || !s.dark {
		t.Error(h.hue, h.shelf, h.relays, s.own.Ready, s.resting)
	}
	// It is all still there when somebody comes back
	s.resting = false
	if s.draw(c); s.at().page != "home" {
		t.Error(s.at().page)
	}
	s.open(visit{page: "ask"})
	reads(t, s, c, "All 5 are done.", "Keep it as a button", "!Do all")
	picture(t, s, c, "list-done")
	// Another question, and it is gone
	s.question = make(chan string, 1)
	for i, other := range []func(){s.again, func() { s.put("Is everything all right?") }} {
		s.once.left = false
		if other(); s.once.here() {
			t.Error("it is still there: ", i)
		}
	}
}

// One thing stays what it was: a button that leads to its page
func TestAtOnceAlone(t *testing.T) {
	_, s, c := lit(t)
	for _, x := range [][3]string{
		{"DO switch off Reading lamp", "switch off Reading lamp", ""},
		{"DO switch off Reading lamp\nDO show Media server", "switch off Reading lamp|show Media server", ""},
		{"DO switch off Reading lamp\nDO SWITCH OFF reading lamp", "switch off Reading lamp", ""},
		{"DO lights off\nDO rest\nDO show Media server\nDO news\nDO lights", "show Media server|news", "lights off|rest"},
		{"DO off\nDO lights off\nDO computer\nDO rest", "off|computer", "lights off|rest"},
		{"DO lights off\nDO rest\nDO lamp times\nDO keep Media server", "lamp times|keep Media server", "lights off|rest"},
	} {
		s.asks("x", x[0])
		list, _, alone := s.together()
		var a, l []string
		for _, d := range alone {
			a = append(a, d.do)
		}
		for _, d := range list {
			l = append(l, d.do)
		}
		if strings.Join(a, "|") != x[1] || strings.Join(l, "|") != x[2] {
			t.Errorf("%q: %q and %q", x[0], a, l)
		}
	}
	s.asks("lights off, your screen too, and show me the media server and what was new", "DO lights off\nDO rest\nDO show Media server\nDO news\nOne press does the first two.")
	if s.draw(c); !offered(s, "Do both") || !offered(s, "Show Media server") {
		t.Error("the page lacks something")
	}
	picture(t, s, c, "list-both")
	s.do("show Media server")
	if s.at().check != "Media server" || s.asked == "" {
		t.Error("the list is gone after the other button")
	}
}

// Nothing that opens a page, asks for a number, writes, installs, copies or switches this device off
func TestAtOnceOnlyWhatEnds(t *testing.T) {
	_, s, _ := lit(t)
	g := giver(t, nil)
	s.shelf, s.door = g.shelf, g.door
	s.fleet.all = []mine{{Name: aName(1), Label: "Dell", Since: 1, Cards: []string{"02:00:00:00:00:01"}}}
	s.buttons.all = []*keptButton{{"Good night", []string{"lights off"}}}
	for _, a := range s.every() {
		what, _, _ := strings.Cut(a.do, " ")
		ok := slices.Contains([]string{"half", "full", "rest", "stop", "wake"}, what) || a.do == "lights off" || what == "switch"
		if (a.does != nil) != ok {
			t.Errorf("%s: %v", a.do, a.does != nil)
		}
	}
}

func TestAtOncePlugs(t *testing.T) {
	h, s, c := lit(t)
	h.set(func() { h.relays = [2]bool{true, true} })
	// The model has taken "everything" for the freezer as well
	s.asks("everything off, all plugs and lamps in the house", "DO lights off\nDO switch off Freezer\nDO lamp time 23:00 once off Coffee machine\nDO rest")
	list, _, alone := s.together()
	if len(list) != 2 || len(alone) != 2 || alone[0].do != "switch off Freezer" {
		t.Error(list, alone)
	}
	reads(t, s, c, "A plug: what hangs on it goes off", "Do both")
	picture(t, s, c, "list-plug")
	s.press(t, c, "Do both")
	s.goes(t)
	if h.set(func() {
		if h.relays != [2]bool{true, true} {
			t.Error("a plug went off: ", h.asked)
		}
	}); h.shelf["on"] != false {
		t.Error("the lamps are on")
	}
	s.resting = false
	// Named by itself it is in the list, and its row says what it is
	s.asks("lights off and the coffee machine at eleven, and the freezer", "DO lights off\nDO switch off Freezer\nDO lamp time 23:00 once off Coffee machine")
	if list, _, alone = s.together(); len(list) != 2 || len(alone) != 1 || alone[0].do != "switch off Freezer" { // it may mean the freezer at eleven too
		t.Error(list, alone)
	}
	s.asks("lights off and the freezer off", "DO lights off\nDO switch off Freezer")
	if list, _, _ = s.together(); len(list) != 2 {
		t.Error(list)
	}
	s.asks("lights off and the coffee machine at eleven, and the freezer", "DO lights off\nDO switch off Freezer\nDO lamp time 23:00 once off Coffee machine")
	reads(t, s, c, "Once. It is a plug: what hangs on it goes off", "A plug: what hangs on it goes off", "Not what hangs on a plug")
	// Nothing but plugs, and "lights off" says so
	for _, id := range []string{"hue 001788fffe100491", "wled 60019423b441"} {
		s.removeLamps(id)
	}
	s.once = &atOnce{}
	if o := s.goDark(); o == nil {
		t.Error("nothing")
	} else if over, why := o(s); !over || why == "" {
		t.Error(over, why)
	}
}

func TestMentions(t *testing.T) {
	for _, x := range []struct {
		asked, name string
		ok          bool
	}{
		{"switch off the lamp in the kitchen and charge up", "Kitchen freezer", false}, {"lights off and switch off the computer in the living room", "Living room freezer", false},
		{"everything off except the freezer", "Freezer", false}, {"all off but leave the freezer on", "Freezer", false}, {"living room freezer off", "Living room freezer", true},
		{"switch off the cellar freezer", "Kitchen freezer", false}, {"the desk lamp off", "Desk plug", false}, {"the 2 lamps off", "Plug 2", false}, {"switch a lamp off", "Plug A", false},
		{"good night, lights off", "Night light", false}, {"I go to the office", "Office", false}, {"switch off the computer", "Computer", false}, {"everything off, the freezer has to run", "Freezer", false},
		{"all off other than the freezer", "Freezer", false}, {"all off, the freezer doesn't", "Freezer", false}, {"the garage plug off", "Garage plug", true}, {"the plug in the garage off", "Garage plug", false}, {"the lamp in the garage off", "Garage plug", false},
		{"switch off the 2 plugs in the living room", "Plug 2", false}, {"everything off, the freezer on", "Freezer", false}, {"all off, no freezer", "Freezer", false}, {"all off, the freezer isn't", "Freezer", false},
		{"all off, the freezer remains on", "Freezer", false}, {"all off, freezer alone", "Freezer", false}, {"all off, the freezer excepted", "Freezer", false}, {"the freezer lamp off", "Freezer", false},
		{"the kitchen freezer off", "Freezer", false}, {"the freezer off at 10 pm", "Freezer", false}, {"alles aus außer der Freezer", "Freezer", false}, {"lights off, the coffee machine off, and charge up please", "Coffee machine", true},
		{"good night, all lights off and the coffee machine too", "Coffee machine", true}, {"dim the ceiling to 30 percent and switch the heater off", "Heater", true}, {"I'm in bed, turn the TV off", "TV", true},
		{"charge up", "Wheelchair charger", false}, {"coffee machine off", "Washing machine", false}, {"good night", "Night heater", false}, {"I leave home", "Homelab", false},
		{"I go to work", "Workshop fridge", false}, {"set me free", "Freezer", false}, {"kitchen lights off", "Kitchen", false}, {"\u0441\u0432\u0435\u0442 \u043d\u0430", "\u041d\u0430\u0441\u043e\u0441", false},
		{"plug 1 off", "Plug 1", true}, {"plug 2 off", "Plug 1", false}, {"heater off in the bath", "Heater (Bath)", false}, {"heater bath off", "Heater (Bath)", true},
		{"the coffee machine off", "Coffee machine", true}, {"kill the COFFEE machines", "Coffee machine", true}, {"kill the coffee maker", "Coffee machine", false}, {"everything off", "Freezer", false}, {"all the plugs off", "Plug 1", false},
		{"the lamps off", "Lamp plug", false}, {"freezers off", "Freezer", true}, {"the TV off", "TV", true}, {"", "Freezer", false}, {"lights off and the heater", "Heater (Bath)", false},
	} {
		if mentions(x.asked, &bulb{Name: x.name}, true, false, []*bulb{{Name: "Ceiling", Room: "Living room"}, {Name: "Counter", Room: "Kitchen"}}) != x.ok {
			t.Errorf("%q: %q", x.asked, x.name)
		}
	}
	if !mentions("lights off, but the coffee machine on", &bulb{Name: "Coffee machine"}, false, false, nil) {
		t.Error("that one was named")
	}
	if mentions("all lamps on except the heater", &bulb{Name: "Heater"}, false, false, nil) {
		t.Error("and that one was left out")
	}
	two := []*bulb{{Name: "Freezer", Room: "Garage"}, {Name: "Freezer", Room: "Kitchen"}, {Name: "Fan"}, {Name: "Fan left"}, {Name: "Heater", Room: "Bath"}}
	for asked, x := range map[string]struct {
		b  int
		ok bool
	}{"the kitchen freezer off": {1, false}, "freezer off": {0, false}, "the fan left off": {2, false}, "the fan off": {2, true}, "fan left off": {3, true}, "the bath heater off": {4, true}} {
		if mentions(asked, two[x.b], true, false, two) != x.ok {
			t.Error(asked, two[x.b].Name)
		}
	}
	if !mentions("switch off the old Dell and the fan", two[2], true, false, two, "Old Dell 6400") {
		t.Error("it does not know the name of a computer")
	}
	for asked, ok := range map[string]bool{"the fan off, the heater on": true, "the heater on, the fan off": true, "lights off, the fan and the heater on": false, "lights on, the fan": false,
		"switch the fan and the heater off": true, "switch the fan and the heater on": false, "all off, the fan on": false, "the fan off at ten": false, "the fan off at 10": false} {
		if mentions(asked, two[2], true, false, two) != ok {
			t.Error(asked)
		}
	}
	for asked, ok := range map[string]bool{"the fan off at ten": true, "fan off every weekday at 10:30 pm": true, "all off at ten, not the fan": false, "at ten all off, the fan on": false} {
		if mentions(asked, two[2], true, true, two) != ok {
			t.Error("at a time: ", asked)
		}
	}
}

// What the owner has done since the press counts more than the list
func TestAtOnceSince(t *testing.T) {
	_, s, _ := lit(t)
	s.own.Battery, s.own.Limit = 60, 80
	os.MkdirAll(s.root+kept, 0o755)
	do := func(name string) (bool, string) {
		list, _ := s.lookUp([]string{name})
		return list[0].does(s)(s)
	}
	s.way = []visit{{page: "home"}, {page: "ask"}}
	s.once = &atOnce{page: "ask", began: time.Now()}
	if _, why := do("full"); why == meanwhile {
		t.Error("nobody has touched it")
	}
	s.own.Battery, s.own.Limit = 60, 80
	if _, why := do("half"); why == meanwhile {
		t.Error("that was the list itself")
	}
	time.Sleep(2 * time.Millisecond)
	s.setCare(80, false)
	s.own.Battery, s.own.Limit = 60, 80
	if _, why := do("full"); why != meanwhile {
		t.Error("it does not matter what somebody wants: ", why)
	}
	s.way[1].page = "words"
	if _, why := do(theRest); why != stillHere || s.resting {
		t.Error("it goes dark while somebody writes: ", why)
	}
	s.way[1].page = "ask"
	if _, why := do(theRest); why != "" || !s.resting {
		t.Error("it stays: ", why)
	}
	s.fleet = fleet{read: true, all: []mine{{Name: aName(1), Label: "Dell"}}, called: map[string]time.Time{aName(1): time.Now()}}
	if over, why := s.switchesOff(aName(1))(s); !over || why != startsNow {
		t.Error("it goes off while it starts: ", why)
	}
	s.fleet.called[aName(1)] = time.Now().Add(-10 * time.Hour)
	if _, why := s.switchesOff(aName(1))(s); why == startsNow {
		t.Error("that was this morning")
	}
	s.resting, s.once.left = false, true
	if _, why := do(theRest); why != stillHere || s.resting {
		t.Error("it goes dark while somebody waits for an answer: ", why)
	}
	for b := range 30 { // whatever is cut off, the name is one that will be read again
		if name := calledSo(strings.Repeat("a", b) + ". b. c. d"); name != calledSo(name) {
			t.Errorf("%q", name)
		}
	}
}

// One fails, one never answers, one is gone, and the others are done all the same
func TestAtOnceFails(t *testing.T) {
	h, s, c := lit(t)
	old := mostOne
	defer func() { mostOne = old }()
	mostOne = 700 * time.Millisecond
	l, err := net.Listen("tcp", "127.0.0.1:0") // it takes the call and says nothing
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	s.asks("coffee machine off, shelf off, ceiling off, night light off, floor lamp on", "DO switch off Coffee machine\nDO switch off Shelf\nDO switch off Ceiling\nDO switch off Night light\nDO switch on Floor lamp")
	s.draw(c)
	s.lamps.home("shelly 0a1b2c3d4e5f").Address = l.Addr().String()
	s.lamps.bulbs()[slices.IndexFunc(s.lamps.bulbs(), func(b *bulb) bool { return b.Name == "Night light" })].is.Gone = true
	s.press(t, c, "Do all 5")
	hue := s.lamps.home("hue 001788fffe100491")
	hue.Bulbs = slices.DeleteFunc(hue.Bulbs, func(b *bulb) bool { return b.Name == "Ceiling" }) // somebody takes it away meanwhile
	s.goes(t)
	went := s.once.ways()
	for i, want := range []string{"switch off Coffee machine 3 " + takesLong, "switch off Shelf 2 ", "switch off Ceiling 3 " + notHere, "switch off Night light 3 it has no power", "switch on Floor lamp 2 "} {
		if went[i] != want {
			t.Errorf("%q, not %q", went[i], want)
		}
	}
	if h.hue[hueID+"2"]["on"] != true {
		t.Error("the last one was not done")
	}
	reads(t, s, c, "3 of 5 did not work, the others are done.", "It takes too long, so I go on without it", "It has no power", "Not here any more, so I leave it out")
	picture(t, s, c, "list-fails")
	// All lamps at once: which one of them has not done it
	s.asks("all off", "DO lights off\nDO half\nDO full")
	s.lamp("Reading lamp").is.Gone = true
	s.press(t, c, "Do both")
	s.goes(t)
	reads(t, s, c, "1 of 2 did not work, the other one is done.", "Not Night light, Reading lamp: it has no power")
	h.set(func() { h.dead = true })
	s.asks("all off", "DO switch off Reading lamp\nDO switch on Floor lamp")
	s.press(t, c, "Do both")
	s.goes(t)
	reads(t, s, c, "None of it worked.")
}

// Of two presses one counts, and only one list is at work
func TestAtOnceTwice(t *testing.T) {
	h, s, c := lit(t)
	s.asks("shelf and coffee machine off", "DO switch off Shelf\nDO switch off Coffee machine")
	s.draw(c)
	i := slices.IndexFunc(s.places, func(p place) bool { return p.say == "Do both" })
	press := s.places[i].do
	press(s)
	first := s.once
	press(s)
	if s.once != first {
		t.Error("it begins once more")
	}
	if s.calm.Before(time.Now()) {
		t.Error("the second of two quick taps hits what comes to this place")
	}
	s.air = &overAir{root: s.root}
	if why := s.needed(time.Now(), time.Time{}); why != "I am switching something" { // no new version starts in between
		t.Error(why)
	}
	// Somebody goes away, and it goes on
	s.way = s.way[:1]
	s.draw(c)
	s.asks("the reading lamp and the floor lamp on", "DO switch on Reading lamp\nDO switch on Floor lamp")
	s.once = first
	s.once.left = true
	reads(t, s, c, "I am still at another list.", "!Do both")
	s.doAll("", s.offers)
	if s.once != first {
		t.Error("two at once")
	}
	s.goes(t)
	if n := len(h.all()); n != 2 {
		t.Error(h.all())
	}
	if s.draw(c); !offered(s, "Do both") {
		t.Error("the next one has no button")
	}
	// The list is another one than under the finger that came down
	p := s.places[slices.IndexFunc(s.places, func(p place) bool { return p.say == "Do both" })]
	s.calm = time.Time{}
	s.hold(p.rect.x+20, p.rect.y+20)
	s.offers = []string{"switch off Shelf", "switch off Freezer"}
	s.asked = "the freezer"
	s.draw(c)
	if s.release(p.rect.x+20, p.rect.y+20); s.once != first {
		t.Error("it does what nobody has read")
	}
	s.hold(p.rect.x+20, p.rect.y+20)
	if s.release(p.rect.x+20, p.rect.y+20); s.once == first {
		t.Error("the press does not count")
	}
	s.goes(t)
}

func (s *Screen) lamp(name string) *bulb {
	for _, b := range s.lamps.bulbs() {
		if b.Name == name {
			return b
		}
	}
	return nil
}

// A person is newer than the list, and the list is newer than a set time
func TestAtOnceTouched(t *testing.T) {
	h, s, c := lit(t)
	shelf, floor := s.lamp("Shelf"), s.lamp("Floor lamp")
	shelf.timed = &timedWish{on: true, until: time.Now().Add(time.Hour)}
	s.asks("coffee machine on, shelf off, floor lamp on", "DO switch on Coffee machine\nDO switch off Shelf\nDO switch on Floor lamp")
	time.Sleep(2 * time.Millisecond)
	s.press(t, c, "Do all 3")
	time.Sleep(2 * time.Millisecond)
	s.setBulb(floor, false, 0) // a finger, while the coffee machine is at work
	s.goes(t)
	s.quits(t)
	if shelf.timed != nil || h.shelf["on"] != false {
		t.Error("the set time is still there")
	}
	if h.hue[hueID+"2"]["on"] != false || s.once.steps[2].why != meanwhile {
		t.Error("the list is stronger than a finger", s.once.ways())
	}
	// Not only when it has worked: else the set time would try again against the finger
	shelf.timed = &timedWish{on: true, until: time.Now().Add(time.Hour)}
	s.doAll("", []string{"switch off Shelf"})
	if shelf.timed != nil {
		t.Error("the set time is still there")
	}
	s.goes(t)
	// The same with all of them
	s.asks("the coffee machine off and lights off", "DO switch off Coffee machine\nDO lights off")
	s.press(t, c, "Do both")
	time.Sleep(2 * time.Millisecond)
	s.setBulb(floor, true, 0)
	s.goes(t)
	s.quits(t)
	if h.hue[hueID+"2"]["on"] != true || h.hue[hueID+"0"]["on"] != false {
		t.Error("the list is stronger than a finger", h.hue)
	}
	// While it is on its way as well
	s.asks("the shelf on and the coffee machine on", "DO switch on Shelf\nDO switch on Coffee machine")
	s.press(t, c, "Do both")
	time.Sleep(2 * time.Millisecond)
	s.setBulb(shelf, false, 0)
	s.goes(t)
	s.quits(t)
	if h.shelf["on"] != false || s.once.steps[0].why != meanwhile || s.once.steps[1].how != isDone {
		t.Error(h.shelf, s.once.ways())
	}
	// A set time that comes to it afterwards tries again without being taken for a finger
	before := shelf.touched
	shelf.timed, shelf.settled = &timedWish{on: true, until: time.Now().Add(time.Hour)}, time.Time{}
	s.tendTimes(time.Now())
	if s.quits(t); shelf.touched != before {
		t.Error("a set time is taken for a finger")
	}
}

// The address belongs to another device now: its number is compared before, as always
func TestAtOnceMoved(t *testing.T) {
	h, s, c := lit(t)
	var switched atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			switched.Store(true)
		}
		io.WriteString(w, `{"success":true,"state":{"on":true,"bri":9},"info":{"name":"Fish tank","ver":"0.15","mac":"600194999999"}}`)
	}))
	defer other.Close()
	was := s.lamps.home("wled 60019423b441")
	was.Address, was.seen = other.Listener.Addr().String(), time.Time{} // it has not answered lately
	s.lamps.near = func(context.Context) []lights.Place { return nil }
	s.asks("shelf off and floor lamp on", "DO switch off Shelf\nDO switch on Floor lamp")
	s.press(t, c, "Do both")
	s.goes(t)
	if switched.Load() || h.hue[hueID+"2"]["on"] != true || s.once.steps[0].how != isNot || s.once.steps[1].how != isDone {
		t.Error(h.all(), s.once.ways())
	}
}

func TestAtOnceTimes(t *testing.T) {
	_, s, c := lit(t)
	s.asks("all lamps off at eleven every day, and the shelf on at seven", "DO lamp time 23:00 every day off all lamps\nDO lamp time 07:00 weekdays on Shelf")
	reads(t, s, c, "11:00 PM  All lamps off", "Every day. Plugs are left as they are", "7:00 AM  Shelf on")
	s.press(t, c, "Do both")
	s.goes(t)
	if x := s.lamps.times; len(x) != 2 || x[0].At != 7*60 || x[0].Name != "Shelf" || !x[0].On || x[1].At != 23*60 || x[1].Place != "" || x[1].Last == "" {
		t.Fatalf("%+v %+v", x[0], x[1])
	}
	reads(t, s, c, "Both are done.", "set")
	names := s.once.names()
	s.once = nil
	if s.doAll("", names); s.once.busy() || len(s.lamps.times) != 2 {
		t.Error("the same time stands there twice", len(s.lamps.times))
	}
	b, _ := os.ReadFile(filepath.Join(s.root, lampTimes))
	if !strings.Contains(string(b), "Shelf") {
		t.Errorf("not written: %s", b)
	}
	for len(s.lamps.times) < mostSet {
		s.lamps.times = append(s.lamps.times, &lampTime{At: len(s.lamps.times), Days: everyDay})
	}
	if s.doAll("", []string{"lamp time 08:00 once on Shelf", "rest"}); s.once.steps[0].how != isNot || len(s.lamps.times) != mostSet {
		t.Error(s.once.ways())
	}
}

// Eight are the most. The ninth is named, and not done
func TestAtOnceMany(t *testing.T) {
	h, s, c := lit(t)
	eight := []string{"switch on Reading lamp", "switch on Ceiling", "switch on Floor lamp", "switch on Night light", "switch on Shelf", "switch on Coffee machine", "full", "rest"}
	s.asks("on: reading lamp, ceiling, floor lamp, night light, shelf, coffee machine, and charge, and dark", "DO "+strings.Join(eight, "\nDO "))
	reads(t, s, c, "Reading lamp", "Ceiling", "Floor lamp", "Night light", "Shelf", "Coffee machine", "Charge", "Rest the screen", "!More than")
	if !offered(s, "Do all 8") {
		t.Error("no button")
	}
	picture(t, s, c, "list-eight")
	s.asks("on: reading lamp, ceiling, floor lamp, night light, shelf, coffee machine, freezer, and charge, and dark", "DO "+strings.Join(append(eight, "switch on Freezer"), "\nDO ")+"\nDO show Media server\nDO news")
	list, over, _ := s.together()
	if len(list) != 8 || len(over) != 1 || over[0].do != "rest" {
		t.Error(list, over)
	}
	reads(t, s, c, "More than 8 at once is too much for me. Ask for the rest once more: Rest the screen", "Switch on Freezer")
	picture(t, s, c, "list-nine")
	// The most that this page can have to show
	s.conf.Outside = &outside.Model{Name: "A company"}
	name := s.lamp("Freezer").Name
	s.lamp("Freezer").Name = "Freezer in the cellar behind the shelf"
	s.offers[8], s.asked = "switch on Freezer in the cellar behind the shelf", s.asked+", freezer in the cellar behind the shelf"
	reads(t, s, c, "Switch on Freezer in the cellar behind the shelf")
	picture(t, s, c, "list-nine-full")
	s.lamp("Freezer in the cellar behind the shelf").Name, s.offers[8], s.asked, s.conf.Outside = name, "switch on Freezer", strings.TrimSuffix(s.asked, ", freezer in the cellar behind the shelf"), nil
	s.press(t, c, "Do all 8")
	s.goes(t)
	if len(h.all()) != 7 || s.resting {
		t.Error(h.all(), s.resting)
	}
	picture(t, s, c, "list-nine-done")
}

func TestAtOnceLocked(t *testing.T) {
	_, s, c := lit(t)
	s.buttons.all = []*keptButton{{"Good night", []string{"lights off", "rest"}}}
	s.asks("lights and coffee machine off", "DO lights off\nDO switch off Coffee machine")
	s.lock = &lock{Salt: []byte("a"), Hash: hashOf("2580", []byte("a"))}
	press := func() bool { return offered(s, "Do both") }
	if s.draw(c); !press() {
		t.Fatal("not there before")
	}
	s.press(t, c, "Do both")
	s.sleep()
	s.resting = false
	if !s.shut() {
		t.Fatal("it is open")
	}
	s.goes(t) // it goes on
	if s.once.steps[1].how != isDone {
		t.Error(s.once.ways())
	}
	for _, v := range []visit{{page: "ask"}, {page: "buttons"}, {page: "button", check: "Good night"}, {page: "home"}} {
		s.way = []visit{{page: "home"}, v}
		if p := newWords(s, c); press() || strings.Contains(p, "Good night") || strings.Contains(p, "Coffee") || strings.Contains(p, "at work") {
			t.Error(v, p)
		}
	}
}

// The screen of a computer that was started from here has no such thing
func TestAtOnceNotOnPC(t *testing.T) {
	s := lockable(t)
	s.buttons.all = nil
	s.pc = &pc{}
	os.WriteFile(filepath.Join(s.root, ownButtons), []byte(`[{"name":"Good night","do":["rest"]}]`), 0o600)
	if s.readButtons(); len(s.buttons.all) != 0 {
		t.Error("it has buttons")
	}
	s.asked, s.offers = "x", []string{"half", "full", "rest"}
	c, _ := newCanvas(1440, 2560, topLeft)
	s.open(visit{page: "ask"})
	if s.draw(c); offered(s, "Do both") || offered(s, "Do all 3") {
		t.Error("it has a list")
	}
}

func TestAtOnceComputers(t *testing.T) {
	s, found := ourPhone(t)
	c, _ := newCanvas(1440, 2560, topLeft)
	calls := make(chan bool, 9)
	shout = func(_, _ string, cards []string) int { calls <- true; return 1 }
	phone := door.Public(s.door.key)
	off := 0
	dell, at := oneOfOurs(t, phone, func(w http.ResponseWriter) { off++; io.WriteString(w, "02:00:00:00:00:01") })
	hp, at2 := oneOfOurs(t, phone, func(w http.ResponseWriter) {
		http.Error(w, "it gives somebody a copy of the files just now", http.StatusConflict)
	})
	button, at3 := oneOfOurs(t, phone, func(w http.ResponseWriter) { http.Error(w, "only its button", http.StatusPreconditionRequired) })
	for i, m := range []mine{{Name: dell, Label: "Dell"}, {Name: hp, Label: "HP"}, {Name: button, Label: "Lenovo"}, {Name: aName(1), Label: "Sleeper", Off: true, Cards: []string{"02:00:00:00:00:09"}}, {Name: aName(2), Label: "Away"}} {
		m.Since = int64(i + 1)
		if err := s.remember(m); err != nil {
			t.Fatal(err)
		}
	}
	found[dell], found[hp], found[button] = []string{at}, []string{at2}, []string{at3}
	s.asks("switch off the Dell, the HP, the Lenovo and Away, call Sleeper, and your screen off", "DO stop Dell\nDO stop HP\nDO switch off Lenovo\nDO stop away\nDO wake Sleeper\nDO rest")
	reads(t, s, c, "Switch off Dell", "Its programs end", "Call Sleeper awake", "Do all 6")
	picture(t, s, c, "list-computers")
	s.press(t, c, "Do all 6")
	if off > 0 {
		t.Fatal("too early")
	}
	s.goes(t)
	went := s.once.ways()
	for i, want := range []string{"stop Dell 2 ", "stop HP 3 it gives somebody a copy of the files just now", "stop Lenovo 3 only its button could start it again, so I left it on", "stop Away 3 it does not answer, so it may be off already", "wake Sleeper 2 ", "rest 2 "} {
		if went[i] != want {
			t.Errorf("%q, not %q", went[i], want)
		}
	}
	for range 3 {
		<-calls
	}
	if off != 1 || !s.our(dell).Off || s.our(button).Off {
		t.Error(off)
	}
	s.resting = false
	s.open(visit{page: "ask"})
	reads(t, s, c, "3 of 6 did not work, the others are done.", "goes off", "called")
	picture(t, s, c, "list-computers-done")
	s.calm = time.Time{}
	// Off already
	delete(found, dell)
	s.offers = nil
	s.asks("stop the Dell, screen off", "DO stop Dell\nDO rest")
	s.press(t, c, "Do both")
	if s.goes(t); s.once.steps[0].how != isDone || off != 1 {
		t.Error(s.once.ways())
	}
	s.resting = false
}

// It interrupts nobody
func TestAtOnceComputerBusy(t *testing.T) {
	s, found := ourPhone(t)
	c, _ := newCanvas(1440, 2560, topLeft)
	off := 0
	name, at := oneOfOurs(t, door.Public(s.door.key), func(w http.ResponseWriter) { off++ })
	s.remember(mine{Name: name, Label: "Dell", Since: 1})
	found[name] = []string{at}
	for _, x := range []struct {
		what     string
		on, quit func()
	}{
		{"gets a program", func() { s.giving.busy, s.giving.to = true, name }, func() { s.giving.busy, s.giving.to = false, "" }},
		{"gets BytesOS", func() { s.copy.busy, s.copy.who = true, name }, func() { s.copy.busy, s.copy.who = false, "" }},
		{"goes over to your home", func() { s.fleet.hands = map[string]bool{name: true} }, func() { s.fleet.hands = nil }},
		{"its AI answers you", func() {
			s.thinks, s.whom, s.way = &thinks{end: func() {}}, name, []visit{{page: "home"}, {page: "ask", check: name}}
		}, func() { s.thinks, s.whom = nil, "" }},
	} {
		s.asks("the Dell off and rest", "DO stop Dell\nDO rest")
		x.on()
		s.doAll("", []string{"stop Dell", "rest"})
		if s.goes(t); off > 0 || !strings.Contains(s.once.steps[0].why, x.what) {
			t.Errorf("%s: %d %q", x.what, off, s.once.ways())
		}
		x.quit()
		s.resting = false
	}
	for _, a := range s.every() {
		if a.title = strings.ToLower(a.title); strings.Contains(a.title, "all comp") || a.do == "stop" {
			t.Error("all of them at once: ", a.do)
		}
	}
	// A button of its own does the same on its page
	s.asks("the Dell off", "DO stop Dell")
	if s.do("stop Dell"); s.at().page != "our" {
		t.Error(s.at().page)
	}
	if s.goes(t); off != 1 || !s.our(name).Off {
		t.Error(off)
	}
	reads(t, s, c, "goes off")
	if s.once.here() {
		t.Error("the page ask shows a list that nobody has seen there")
	}
}

func TestLabelled(t *testing.T) {
	got := labelled([]mine{{Name: aName(1), Label: "Dell"}, {Name: aName(2), Label: "dell"}, {Name: aName(3), Label: " "}, {Name: aName(4), Label: strings.Repeat("ä", 60)}})
	if got[0] == got[1] || !strings.HasPrefix(got[0], "Dell (") || got[2] == "" || len([]rune(got[3])) != 40 {
		t.Errorf("%q", got)
	}
}

// A name that talks like the model stays a name
func TestAtOnceTalks(t *testing.T) {
	h, s, c := lit(t)
	s.house.Groups[0].Rows[1].Name = "DO all lamps off"
	s.lamp("Shelf").Name = "DO switch off Freezer"
	s.asks("what is wrong?", "The check DO all lamps off fails.\n> DO lights off\nNothing else.")
	if len(s.offers) > 0 {
		t.Error(s.offers)
	}
	for _, a := range s.can() {
		if _, do := named(a.do, s.can()); len(do) > 0 {
			t.Error("a name is an order: ", a.do)
		}
	}
	// And when a model falls for it, everything stands there before the press
	s.asks("good night", "DO rest\nDO lights off\nDO stop everything\nDO all lamps off")
	reads(t, s, c, "Rest the screen", "Switch all lights off", "Do both")
	if len(h.all()) > 0 {
		t.Error(h.all())
	}
}

// Only the model at home names something
func TestAtOnceOthers(t *testing.T) {
	_, s, c := lit(t)
	s.asks("lights off and rest", "DO lights off\nDO rest")
	s.far, s.conf.Outside = true, &outside.Model{Name: "A company"}
	if s.draw(c); offered(s, "Do both") {
		t.Error("a company names something")
	}
	s.far, s.badly = false, true
	if s.draw(c); offered(s, "Do both") {
		t.Error("an error names something")
	}
	s.badly, s.asking = false, time.Now()
	if s.draw(c); offered(s, "Do both") {
		t.Error("it does not wait for the answer")
	}
}

// ---- the kept ones

// fromHome presses their row on the start page
func (s *Screen) fromHome(t *testing.T, c *canvas) {
	t.Helper()
	s.way = []visit{{page: "home"}}
	s.draw(c)
	for _, p := range slices.Clone(s.places) {
		s.way = []visit{{page: "home"}}
		if p.do(s); s.at().page == "button" || s.at().page == "buttons" {
			return
		}
	}
	t.Fatal("the start page has no row for them")
}

func keeps(t *testing.T, s *Screen, c *canvas, name string) {
	t.Helper()
	s.press(t, c, "Keep it as a button")
	if s.at().page != "words" {
		t.Fatal(s.at().page)
	}
	s.typed = name
	s.typedWords(s.typed)
}

func TestOwnButtons(t *testing.T) {
	h, s, c := lit(t)
	rows := func() string { s.way = []visit{{page: "home"}}; return newWords(s, c) }
	if p := rows(); strings.Contains(p, "button") {
		t.Error("a row for nothing: ", p)
	}
	s.asks("lights off, the coffee machine off, and dark", "DO lights off\nDO switch off Coffee machine\nDO rest")
	s.press(t, c, "Do all 3")
	s.goes(t)
	s.resting = false
	s.open(visit{page: "ask"})
	s.press(t, c, "Keep it as a button")
	picture(t, s, c, "button-name")
	write(s, c, strings.Split("abcdefghijklmnopqrstuvwxyzabcd", "")...)
	if len(s.typed) != mostName {
		t.Errorf("%q", s.typed)
	}
	s.typed = "  Good   night. "
	if s.typedWords(s.typed); s.at().page != "ask" {
		t.Fatal(s.at().page)
	}
	reads(t, s, c, "Good night", "is a button on the start page now", "!Keep it")
	picture(t, s, c, "button-kept")
	var file []keptButton
	b, _ := os.ReadFile(filepath.Join(s.root, ownButtons))
	if json.Unmarshal(b, &file); len(file) != 1 || file[0].Name != "Good night" || !slices.Equal(file[0].Do, []string{"lights off", "switch off Coffee machine", "rest"}) {
		t.Fatalf("%s", b)
	}
	// One press from the start page, and one there
	h.forget()
	rows()
	picture(t, s, c, "home-button")
	s.fromHome(t, c)
	if s.at().page != "button" {
		t.Fatal(s.at().page)
	}
	reads(t, s, c, "Switch all lights off", "Switch off Coffee machine", "A plug", "Rest the screen")
	picture(t, s, c, "button")
	if len(h.all()) > 0 {
		t.Error("it begins without a press")
	}
	s.press(t, c, "Do all 3")
	picture(t, s, c, "button-works")
	if s.goes(t); len(h.all()) != 6 || !s.resting {
		t.Error(h.all())
	}
	s.resting = false
	s.open(visit{page: "button", check: "Good night"})
	reads(t, s, c, "All 3 are done.", "Do all 3")
	picture(t, s, c, "button-done")
	s.once.ended = time.Now().Add(-wentFor)
	reads(t, s, c, "!are done", "One press does all of this")
	// The model finds it
	if w := inWords(s.can()); !strings.Contains(w["press NAME"], "NAME is one of: Good night") {
		t.Error(w)
	}
	s.asks("good night", "DO press good night\nIt does all of that.")
	s.asks("I go to bed", "DO good night") // a model leaves out the first word now and then
	if s.draw(c); !offered(s, `Your button "Good night"`) {
		t.Error("not offered")
	}
	if s.do("press Good night"); s.at().page != "button" || s.once.busy() {
		t.Error(s.at())
	}
	// After the next start as well
	again := &Screen{root: s.root, now: s.now, conf: s.conf}
	if again.recall(); len(again.buttons.all) != 1 {
		t.Error("it is gone")
	}
	// One is not there any more: it is named, and left out
	s.removeLamps("shelly 0a1b2c3d4e5f")
	h.forget()
	s.way = []visit{{page: "home"}, {page: "button", check: "Good night"}}
	reads(t, s, c, "Switch off Coffee machine", "Not here any more, so I leave it out", "Do the other 2")
	picture(t, s, c, "button-gone")
	s.press(t, c, "Do the other 2")
	if s.goes(t); s.once.steps[1].how != isMissing || !s.resting || len(h.all()) != 5 {
		t.Error(s.once.ways(), h.all())
	}
	s.resting = false
	s.way = []visit{{page: "home"}, {page: "button", check: "Good night"}}
	reads(t, s, c, "Both are done.")
	// Away, after a second press
	s.press(t, c, "Take it away")
	picture(t, s, c, "button-away")
	if s.calm.Before(time.Now()) || len(s.buttons.all) != 1 {
		t.Error("the yes lies under the same finger")
	}
	s.press(t, c, "Yes, take it away")
	if b, _ := os.ReadFile(filepath.Join(s.root, ownButtons)); len(s.buttons.all) != 0 || strings.Contains(string(b), "Good") || s.at().page != "home" {
		t.Errorf("%s %s", b, s.at().page)
	}
	if p := rows(); strings.Contains(p, "Good night") {
		t.Error("its row is still there")
	}
}

func TestOwnButtonsMany(t *testing.T) {
	_, s, c := lit(t)
	s.asks("the shelf and the ceiling", "DO switch on Shelf\nDO switch on Ceiling")
	s.press(t, c, "Do both")
	s.goes(t)
	keeps(t, s, c, "Work")
	s.once.named = ""
	// The same name twice
	s.press(t, c, "Keep it as a button")
	s.typed = "work"
	s.typedWords(s.typed)
	if len(s.buttons.all) != 1 || s.at().page != "words" {
		t.Error("two of one name")
	}
	reads(t, s, c, "There is a button with this name already.")
	picture(t, s, c, "button-twice")
	s.typed = "   "
	if s.typedWords(s.typed); len(s.buttons.all) != 1 || s.at().page != "ask" {
		t.Error("a button without a name")
	}
	for _, n := range []string{"Breakfast", "Film", "Reading", "Guests arrive", "Leaving the house", "Coming home", "Nobody is at home today"} {
		s.once.named = ""
		keeps(t, s, c, n)
	}
	s.once.named = ""
	if reads(t, s, c, "You have 8 buttons already."); offered(s, "Keep it as a button") {
		t.Error("nine")
	}
	picture(t, s, c, "button-full")
	s.nameButton()
	s.typed = "Ninth"
	if s.typedWords(s.typed); len(s.buttons.all) != mostKept {
		t.Error(len(s.buttons.all))
	}
	s.way = s.way[:1]
	reads(t, s, c, "Buttons", "Work")
	picture(t, s, c, "home-buttons")
	s.fromHome(t, c)
	if s.at().page != "buttons" {
		t.Error(s.at())
	}
	// Many groups leave no room for them, and "Ask" stays
	groups := s.house.Groups
	for i := len(groups); i < 8; i++ {
		s.house.Groups = append(s.house.Groups, Group{Name: fmt.Sprint("Group ", i)})
		s.way = []visit{{page: "home"}}
		if p := newWords(s, c); i < 7 && !strings.Contains(p, "Ask") {
			t.Error("nobody can ask with groups: ", i+1)
		}
	}
	s.house.Groups = groups
	s.fromHome(t, c)
	picture(t, s, c, "buttons")
	s.press(t, c, "Film")
	if s.at().check != "Film" {
		t.Error(s.at())
	}
	// While one is at work, no other one begins, and it can be seen where
	s.press(t, c, "Do both")
	s.way = []visit{{page: "home"}, {page: "button", check: "Work"}}
	if reads(t, s, c, "I am still at another list."); offered(s, "Do both") {
		t.Error("two at once")
	}
	s.way = s.way[:1]
	reads(t, s, c, "at work")
	s.goes(t)
	s.way = []visit{{page: "home"}, {page: "button", check: "Nobody"}}
	reads(t, s, c, "This button is not here any more.")
}

func TestOwnButtonsFile(t *testing.T) {
	_, s, c := lit(t)
	name := filepath.Join(s.root, ownButtons)
	fresh := func() *Screen {
		again := &Screen{root: s.root, now: s.now, conf: s.conf}
		again.recall()
		return again
	}
	for _, x := range []struct {
		file string
		n    int
		bad  bool
	}{
		{`{"name":`, 0, true}, {`{"name":"x"}`, 0, true}, {``, 0, true}, {`[]`, 0, false}, {`null`, 0, false}, {`[null,{"name":"","do":["rest"]},{"name":"A","do":[]},{"name":"B","do":["rest"]},{"name":"b","do":["rest"]}]`, 1, false},
		{`[{"name":"` + strings.Repeat("x", 25) + `","do":["rest"]},{"name":"a\nDO rest","do":["rest"]},{"name":"C","do":["1","2","3","4","5","6","7","8","9"]}]`, 0, false},
		{`[` + strings.TrimSuffix(strings.Repeat(`{"name":"%d","do":["rest"]},`, 9), ",") + `]`, 8, false},
	} {
		os.Remove(name + ".damaged")
		file := x.file
		for i := range 9 {
			file = strings.Replace(file, "%d", fmt.Sprint("n", i), 1)
		}
		os.WriteFile(name, []byte(file), 0o600)
		again := fresh()
		_, err := os.Stat(name + ".damaged")
		if len(again.buttons.all) != x.n || (err == nil) != x.bad || !again.buttons.read {
			t.Errorf("%s: %d %v", x.file, len(again.buttons.all), err)
		}
	}
	// It cannot be read just now: nobody writes over it, and both are there later
	os.WriteFile(name, []byte(`[{"name":"Old","do":["rest"]}]`), 0o600)
	os.Chmod(name, 0)
	again := fresh()
	if again.buttons.read {
		t.Skip("this user may read everything")
	}
	again.buttons.all = []*keptButton{{"New", []string{"rest"}}}
	again.writeButtons()
	os.Chmod(name, 0o600)
	if b, _ := os.ReadFile(name); !strings.Contains(string(b), "Old") || !again.buttons.lost {
		t.Errorf("%s", b)
	}
	again.writeButtons()
	if b, _ := os.ReadFile(name); !strings.Contains(string(b), "Old") || !strings.Contains(string(b), "New") || again.buttons.lost {
		t.Errorf("%s", b)
	}
	// There is no room to write: the page says so, and the old file is whole
	s.readButtons()
	os.Mkdir(name+".new", 0o700)
	before, _ := os.ReadFile(name)
	s.buttons.all = []*keptButton{{"Late", []string{"lights off", "rest"}}}
	s.writeButtons()
	s.way = []visit{{page: "home"}, {page: "button", check: "Late"}}
	reads(t, s, c, "I could not write my buttons down.")
	picture(t, s, c, "button-lost")
	if b, _ := os.ReadFile(name); string(b) != string(before) {
		t.Errorf("%s", b)
	}
	os.Remove(name + ".new")
}

// By voice a name is not longer either
func TestOwnButtonHeard(t *testing.T) {
	_, s, _ := lit(t)
	s.nameButton()
	s.ears = &hearing{stop: func() {}}
	s.hears(heard{over: true, text: "good night and sleep well everybody in this house"})
	if s.typed != "good night and sleep wel" {
		t.Errorf("%q", s.typed)
	}
	if s.notMixed(); s.typed == "" || !s.typing { // what is half typed is thrown away on other pages
		t.Error("the name is gone")
	}
}
