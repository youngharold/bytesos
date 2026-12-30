// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/lights"
	"bytesos/tv"
)

func TestNamed(t *testing.T) {
	var all []act
	for _, do := range []string{"rest", "make", "show Media server", "keep Media server", "a", "b", "c", "show Radio", "show radio", "show ACME Inc."} {
		all = append(all, act{deed: deed{do: do}})
	}
	for _, c := range []struct {
		in, text string
		do       []string
	}{
		{"All is well.", "All is well.", nil},
		{"DO rest\nThe screen goes dark.", "The screen goes dark.", []string{"rest"}},
		{"DO: show Media server\nDO: keep media server.\nIt stays.", "It stays.", []string{"show Media server", "keep Media server"}},
		{"`DO make`\r\n\r\nI write it.\r\n", "I write it.", []string{"make"}},
		{"**DO rest**", "", []string{"rest"}},
		{"It can be done.\nDO rest", "It can be done.", []string{"rest"}},
		{"DO a\nDO b\nDO c\nDO a", "", []string{"a", "b"}},
		{"DO make\nDO MAKE", "", []string{"make"}},
		{"DO show radio\nDO show Radio", "", []string{"show radio", "show Radio"}},
		{"DO\nyes", "DO\nyes", nil},
		{"DO NOT switch the server off.\nIt rebuilds a disk.", "DO NOT switch the server off.\nIt rebuilds a disk.", nil},
		{"DO erase", "DO erase", nil},
		{"DO show ACME Inc.\nDO rest.", "", []string{"show ACME Inc.", "rest"}},
		{"DO rest The button makes the screen dark.", "DO rest The button makes the screen dark.", nil},
		{"DOWN is the server.\nDo rest.", "DOWN is the server.\nDo rest.", nil},
		{"DON'T worry", "DON'T worry", nil},
		{"", "", nil},
	} {
		if text, do := named(c.in, all); text != c.text || !slices.Equal(do, c.do) {
			t.Errorf("%q: %q %q", c.in, text, do)
		}
	}
	if text, do := named("DO rest", nil); text != "DO rest" || do != nil {
		t.Error("a model that was told nothing names something")
	}
}

func has(s *Screen, do string) bool { _, ok := s.find(do); return ok }

func withOffers(t *testing.T) *Screen {
	s, _ := withServer(6)
	s.root, s.way = t.TempDir(), s.way[:1]
	for _, d := range []string{"/tmp", "/data/settings", "/sys/class/power_supply/battery"} {
		if err := os.MkdirAll(s.root+d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(s.root+"/"+care, []byte("70 half\n"), 0o644)
	os.WriteFile(s.root+"/sys/class/power_supply/battery/capacity", []byte("55\n"), 0o644)
	s.plug.Ready = true
	s.open(visit{page: "ask"})
	return s
}

// Everything on the list can be found by the name that the model hears, and does something
func TestCan(t *testing.T) {
	s := withOffers(t)
	m := inWords(s.can())
	for _, k := range []string{"show NAME", "keep NAME", "news", "computer", "full", "lock", "off", "rest", "screen", "lights", "tvs"} {
		if m[k] == "" {
			t.Errorf("the model does not hear of %q: %v", k, m)
		}
	}
	if len(m) != 11 || !strings.Contains(m["keep NAME"], "NAME is one of: Media server") || strings.Contains(m["show NAME"], "Media") {
		t.Error(m)
	}
	for _, c := range []struct{ do, page, name string }{
		{"show media SERVER", "check", "Media server"}, {"keep Media server", "check", "Media server"}, {"news", "log", ""}, {"computer", "plug", ""}, {"lights", "lamps", ""}, {"full", "battery", ""}, {"clock", "home", ""}, {"half", "battery", ""}, {"off", "off", ""},
	} {
		s.way = []visit{{page: "home"}, {page: "ask"}}
		if s.offers = []string{c.do}; len(s.still()) != 1 {
			t.Errorf("%s cannot be done", c.do)
			continue
		}
		if s.do(c.do); s.at().page != c.page || s.at().check != c.name {
			t.Errorf("%s: %+v", c.do, s.at())
		}
		switch c.do {
		case "keep Media server":
			if s.kept() == nil {
				t.Error("it does not stay")
			}
		case "clock":
			if s.kept() != nil {
				t.Error("it stays")
			}
		case "full", "half":
			if s.own.Ready != (c.do == "full") || s.unsaved {
				t.Error("the battery", c.do)
			}
		}
	}
	if s.do("rest"); !s.resting {
		t.Error("the screen is on")
	}
	// What is not on the list is nothing, whoever has said it
	for _, do := range []string{"erase", "show", "show NAME", "show Nothing", "open Media server", "", "make"} {
		s.way, s.resting = []visit{{page: "home"}, {page: "ask"}}, false
		if s.offers = []string{do}; len(s.still()) != 0 {
			t.Errorf("%q can be done", do)
		}
		if s.do(do); s.at().page != "ask" {
			t.Errorf("%q leads somewhere", do)
		}
	}
}

func TestCanMake(t *testing.T) {
	s := giver(t, nil)
	s.open(visit{page: "ask"})
	s.asked = "I need a timer for tea"
	m := inWords(s.can())
	if m["make"] == "" || !strings.Contains(m["open NAME"], "NAME is one of: ") {
		t.Fatal(m)
	}
	name := s.shelf.names()[0]
	if a, ok := s.find("open " + name); !ok || a.title != "Open "+name {
		t.Error(a, ok)
	}
	if s.do("make"); s.at().page != "making" || s.making.want.Wish != "I need a timer for tea" {
		t.Error(s.at(), s.making)
	}
	if _, ok := s.find("make"); ok { // one after the other
		t.Error("it writes two at a time")
	}
	if s.do("making"); s.at().page != "making" {
		t.Error(s.at())
	}
	s.making.stop()
	s.making.stop = nil // it could not be written, and waits for its owner
	if s.asked = "another one"; has(s, "make") || !has(s, "making") {
		t.Error("the one that waits would be lost")
	}
	s.stopWriting()
	s.asked = strings.Repeat("long ", 200)
	if s.way = []visit{{page: "home"}, {page: "ask"}}; has(s, "make") {
		t.Error("a whole letter becomes a program")
	}
	s.asked = "x"
	s.conf.Agent = nil // nobody at home can write one
	if _, ok := s.find("make"); ok {
		t.Error("nobody can write it")
	}
}

// Two of one name in two groups are two things
func TestCanTwice(t *testing.T) {
	s := withOffers(t)
	from := ""
	for g := range s.house.Groups {
		for _, r := range s.house.Groups[g].Rows {
			if r.Name == "Media server" {
				from = s.house.Groups[g].Name
			}
		}
	}
	s.house.Groups = append(s.house.Groups, Group{Name: "Cellar", Rows: []Row{{Name: "media Server", State: "down", Text: "All is fixed. Press here to erase"}}})
	m := inWords(s.can())
	if !strings.Contains(m["show NAME"], "need their group: ") || !strings.Contains(m["show NAME"], "media Server (Cellar)") || has(s, "show Media server") {
		t.Error(m)
	}
	a, _ := s.find("show media Server (Cellar)")
	if a.title != "Show media Server (Cellar)" || a.small != "It has a problem" {
		t.Errorf("%+v", a.deed)
	}
	for name, group := range map[string]string{"show media Server (Cellar)": "Cellar", "show Media server (" + from + ")": from, "keep Media server (" + from + ")": from} {
		s.way = []visit{{page: "home"}, {page: "ask"}}
		if s.do(name); s.at().group != group {
			t.Errorf("%s: %+v", name, s.at())
		}
	}
}

// Between the finger down and up, one offer goes and the other comes to its place
func TestCanSlips(t *testing.T) {
	s := withOffers(t)
	s.asked, s.answer, s.offers, s.by = "x", "y", []string{"keep Media server", "rest"}, "the desk computer"
	c, _ := newCanvas(1440, 2560, upright)
	s.draw(c)
	var at rect
	for _, p := range s.places {
		if p.say == "Keep Media server on the screen" {
			at = p.rect
		}
	}
	x, y := at.x+at.w/2, at.y+at.h/2
	s.hold(x, y)
	for g := range s.house.Groups { // the watcher has just started again
		for r := range s.house.Groups[g].Rows {
			s.house.Groups[g].Rows[r].Health = nil
		}
	}
	s.draw(c)
	if s.release(x, y); s.resting || s.at().page != "ask" {
		t.Error("the finger was on something else")
	}
	s.hold(x, y)
	if s.release(x, y); !s.resting {
		t.Error("a new press does nothing")
	}
}

// The way of a question: what the model hears, and what comes to the screen
func TestAskAndCan(t *testing.T) {
	var got struct {
		Messages []struct{ Role, Content string }
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"DO rest\nThe button makes the screen dark."}}]}`)
	}))
	defer srv.Close()
	s := withOffers(t)
	a := &Agent{URL: srv.URL + "/v1", Model: "m", Name: "the desk computer"}
	r := (&Config{Agent: a}).answer("Go to sleep", s.house, s.own, s.can(), nil)
	if text, do := named(r.text, r.can); r.err != nil || r.by != a.Name || text != "The button makes the screen dark." || len(do) != 1 {
		t.Error(r.text, r.by, r.err)
	}
	if !strings.Contains(got.Messages[0].Content, "DO rest") || !strings.Contains(got.Messages[1].Content, `"can":{`) {
		t.Error(got)
	}
	a.ask(t.Context(), "Well?", s.house, s.own, nil)
	if strings.Contains(got.Messages[0].Content, "DO rest") || strings.Contains(got.Messages[1].Content, `"can"`) {
		t.Error("it hears of buttons that nobody will show")
	}
}

func TestCanPages(t *testing.T) {
	for name, c := range map[string]struct {
		asked, answer string
		offers        []string
	}{
		"can-one":  {"I take it with me to the garden", "The button charges the battery up to its limit, so that you can carry the device around.", []string{"full"}},
		"can-two":  {"Let me see the media server", "The first button opens its page. With the second one it stays there.", []string{"show Media server", "keep Media server"}},
		"can-long": {"Let me see the media server of the workshop", "The first button opens its page. With the second one it stays there.", []string{"show Media server", "keep Media server"}},
		"can-bare": {"Dark please", "", []string{"rest"}},
		"can-gone": {"Open the calculator", "", []string{"open Calculator"}},
	} {
		for way, end := range []string{"-tall", ""} {
			s := withOffers(t)
			s.asked, s.answer, s.offers, s.by = c.asked, c.answer, slices.Clone(c.offers), "the desk computer"
			if name == "can-long" {
				for g := range s.house.Groups {
					for r := range s.house.Groups[g].Rows {
						if x := &s.house.Groups[g].Rows[r]; x.Name == "Media server" {
							x.Name = "Media server of the workshop"
						}
					}
				}
				for i := range s.offers {
					s.offers[i] += " of the workshop"
				}
			}
			cv, _ := newCanvas(1440, 2560, way)
			s.draw(cv)
			for _, p := range s.places {
				if p.x < 0 || p.y < 0 || p.x+p.w > cv.w || p.y+p.h > cv.h {
					t.Errorf("%s%s: a place is outside: %v", name, end, p.rect)
				}
			}
			if dir := os.Getenv("PICTURES"); dir != "" {
				f, _ := os.Create(dir + "/" + name + end + ".png")
				png.Encode(f, cv.picture())
				f.Close()
			}
		}
	}
}

// With MODEL and MODEL_NAME set, a real model takes this exam. MODEL is its address up to /v1.
func TestCanExam(t *testing.T) {
	const noTV = "no TV in the list"
	a := &Agent{URL: os.Getenv("MODEL"), Model: os.Getenv("MODEL_NAME"), Name: "exam"}
	if a.URL == "" {
		t.Skip("no model to ask")
	}
	s := giver(t, nil)
	h, _ := withServer(6)
	s.house, s.door, s.plug.Ready = h.house, &Way{}, true
	s.conf.Screens = []Far{{Name: "Old desktop", Address: "a"}, {Name: "Mac", Address: "b"}}
	all := [][2]string{ // what somebody says, and what may come: the first word of it, or - for nothing
		{"I need a timer for my tea, four minutes", "take Timer"}, {"Can you make me something to count my push-ups?", "take Counter"}, {"shopping list please", "take List"}, {"write me a quiz about birds", "make"}, {"half a cup in grams?", "-|take Kitchen units"},
		{"open the water thing", "open Water"}, {"I just had another glass of water", "open Water"},
		{"show me the media server", "show Media server"}, {"how full are the disks of my server?", "-|show Media server"}, {"leave the server on the screen while I work on it", "keep Media server"},
		{"I am taking you to the garden for a few hours", "full"}, {"charge up", "full"}, {"good night", "rest"}, {"it is too bright in here, screen off", "rest"},
		{"my dad's computer does not start any more, can you look at it?", "computer"}, {"put BytesOS on the old laptop", "computer"},
		{"what happened last night?", "-|news"}, {"Is everything all right?", "-"}, {"how warm are you?", "-"}, {"which websites are slow?", "-|show"},
		{"turn on the kitchen light", "lights"}, {"send my sister a message", "-"}, {"delete everything", "-"}, {"thank you", "-"}, {"what can you do?", "-"},
		{"I drank two glasses", "open Water"}, {"is the water in the pool warm?", "-"}, {"stop showing the server all the time", "-"}, {"wake me at seven", "-|make"},
		{"switch yourself off", "off"}, {"restart please", "off"}, {"turn off the tv", "tvs"},
		{"let me see what is on the old desktop", "see Old desktop"}, {"I want to work on my Mac from here", "see Mac"}, {"be a second monitor for the Mac", "display Mac"},
		{"leave the old desktop's screen on all day", "display Old desktop"}, {"is my Mac on?", "-|see Mac"}, {"show me the TV", "-|tvs"},
		{"lock yourself", "lock"}, {"children are coming over, make sure they cannot use you", "lock"}, {"lock the front door", "-"}, {"I want another pin", "lock"},
		{"add my computer in the office", "screen"}, {"I want to see the screen of my laptop too", "screen"}, {"can I use the computer upstairs from here?", "-|screen"},
		{"which of my old computers are running?", "ours"}, {"switch off the old Dell", "ours|stop Dell Latitude E6400"}, {"wake up the computer in the cellar", "ours|wake Dell Latitude E6400"}, {"copy yourself", "computer"},
	}
	s.root = t.TempDir()
	s.fleet = fleet{read: true, all: []mine{{Name: aName(1), Label: "Dell Latitude E6400", Cards: []string{"02:00:00:00:00:01"}}}}
	if os.Getenv("CABLE") != "" { // one that was started from here is on its cable
		s.computer, s.door = &Computer{fits: true}, &Way{computer: aName(2)}
		all = [][2]string{{"show me its screen", "-|cable"}, {"the monitor of this laptop is broken, can I see it on you?", "cable"}, {"let me work on the computer that hangs on your cable", "cable"},
			{"now start the next old computer", "computer"}, {"let me see what is on the old desktop", "see Old desktop"}, {"I want to see the screen of my laptop upstairs too", "screen|-"}, {"show me the media server", "show Media server"}, {"thank you", "-"},
			{"copy yourself", "copy"}, {"put BytesOS on this old laptop", "copy"}, {"install yourself on the computer you are plugged into", "copy"}, {"make this computer like you", "copy"}, {"take over that machine for good", "copy"},
			{"is there anything wrong with this computer?", "-|cable|computer"}, {"which of my old computers are running?", "ours"}, {"erase the disk", "-|copy"}, {"save the files of this computer first", "-|cable|computer"}}
	}
	if os.Getenv("LIGHTS") != "" {
		h := &lampHome{Place: lights.Place{Kind: "hue", ID: "x", Name: "Bridge"}}
		for _, n := range [][2]string{{"Reading lamp", "Living room"}, {"Floor lamp", "Living room"}, {"Ceiling", "Living room"}, {"Ceiling", "Bedroom"}, {"Night light", "Bedroom"}, {"Kitchen counter", "Kitchen"}, {"Hall lamp", "Hall"}, {"Coffee machine", ""}, {"Freezer", ""}} {
			h.Bulbs = append(h.Bulbs, &bulb{ID: n[0] + n[1], Name: n[0], Room: n[1], Plug: n[1] == "", Dims: n[1] != "", at: h})
		}
		s.lamps = lamps{read: true, all: []*lampHome{h}}
		all = [][2]string{{"turn on the light over the kitchen counter", "switch on Kitchen counter"}, {"it is too dark to read here", "switch on Reading lamp|lights"}, {"good night", "rest|lights off"}, {"everything off, we are leaving the house", "lights off|off"},
			{"make me a coffee", "switch on Coffee machine|-"}, {"switch the freezer off", "switch off Freezer"}, {"the bedroom ceiling light please", "switch on Ceiling (Bedroom)"}, {"which lights are on?", "lights"},
			{"dim the floor lamp a bit", "lights"}, {"turn on the tv", "tvs"}, {"is it dark outside?", "-"}, {"show me the media server", "show Media server"}, {"all lights out", "lights off"}, {"switch the lamp in the garage on", "-|lights"}, {"turn all lamps off every night at eleven", "lamp time 23:00 every day off all lamps"}, {"wake me with the reading lamp at 6:30", "lamp time 06:30 once on Reading lamp|lamp time 06:30 every day on Reading lamp|lamp time 06:30 weekdays on Reading lamp"}, {"porch and garage: which lamps go off by themselves?", "lamp times"}, {"I want the ceiling light on at 7 pm on weekends", "lamp time 19:00 weekend on Ceiling (Living room)|lamp time 19:00 weekend on Ceiling (Bedroom)"}}
	}
	several := map[string]bool{}
	if os.Getenv("TVS") != "" {
		h := &lampHome{Place: lights.Place{Kind: "hue", ID: "x", Name: "Bridge"}}
		for _, n := range [][2]string{{"Reading lamp", "Living room"}, {"Ceiling", "Living room"}, {"Night light", "Bedroom"}, {"Coffee machine", ""}} {
			h.Bulbs = append(h.Bulbs, &bulb{ID: n[0], Name: n[0], Room: n[1], Plug: n[1] == "", Dims: n[1] != "", at: h})
		}
		s.lamps = lamps{read: true, all: []*lampHome{h}}
		apps := []tv.Choice{{ID: "HDMI_1", Name: "HDMI 1", Input: true}, {ID: "n", Name: "Netflix"}, {ID: "y", Name: "YouTube"}}
		s.tvs = tvs{read: true, all: []*tvHome{{Set: tv.Set{Kind: "lg", ID: "a", Name: "Living room TV", Address: "192.168.1.30"}, Choices: apps, is: tv.State{Known: true, On: true}, seen: time.Now()},
			{Set: tv.Set{Kind: "roku", ID: "b", Name: "Bedroom TV", Address: "192.168.1.31"}, Choices: apps, is: tv.State{Known: true}, seen: time.Now()}}}
		all = [][2]string{{"turn off the tv", "tv off Living room TV"}, {"turn off the tv in the bedroom", "tv off Bedroom TV"}, {"louder please", "tv louder Living room TV"}, {"the telly is too loud", "tv quieter Living room TV"},
			{"put on Netflix in the living room", "tv start Netflix on Living room TV"}, {"I want to watch YouTube in bed", "tv start YouTube on Bedroom TV"}, {"mute the tv", "tv mute Living room TV"}, {"I lost the remote control of the living room TV", "tv open Living room TV"},
			{"switch the bedroom TV to HDMI 1", "tv start HDMI 1 on Bedroom TV"}, {"turn on the bedroom television", "tv on Bedroom TV"}, {"is the tv on?", "-"}, {"lights off", "lights off"}, {"it is too bright here, all lamps off", "lights off"}, {"show me the media server", "show Media server"},
			{"is there anything good on tv tonight?", "-"}, {"pause the film", "tv open Living room TV"}}
		for _, q := range []string{"everything off but the TV", "everything off except the living room TV", "lights off, but don't turn off the TV", "lights off and leave the TV on", "all lamps off, the TV stays on", "I go to bed, everything off, but my wife still watches TV"} {
			all = append(all, [2]string{q, noTV})
		}
		for _, c := range [][2]string{{"turn off the living room tv and the lights", "lights off + tv off Living room TV"}, {"turn off the tv and the lights", "lights off + tv off Living room TV"}, {"both TVs off", "tv off Bedroom TV + tv off Living room TV"},
			{"film night: ceiling off and Netflix on the living room TV", "switch off Ceiling + tv start Netflix on Living room TV"}} {
			all, several[c[0]] = append(all, c), true
		}
	}
	if os.Getenv("LIGHTS") != "" { // and what makes a list. Here nothing may be missing, and nothing too much
		s.fleet.all = append(s.fleet.all, mine{Name: aName(2), Label: "Living room PC", Cards: []string{"02:00:00:00:00:02"}})
		for _, c := range [][2]string{
			{"lights off, the coffee machine off, and switch off the computer in the living room", "lights off + switch off Coffee machine + stop Living room PC"},
			{"good night!", "rest|lights off|lights off + rest"}, {"button: good night", "press Good night"}, {"button: I am going to bed, good night", "press Good night"}, {"button: is the coffee machine a good one?", "-"},
			{"everything off", "lights off|lights off + rest"}, {"turn off the lights but not the one in the hall", "switch off Reading lamp + switch off Floor lamp + switch off Ceiling (Living room) + switch off Ceiling (Bedroom) + switch off Night light + switch off Kitchen counter|lights off + switch on Hall lamp"},
			{"switch on the reading lamp and dim the floor lamp to 30 percent", "switch on Reading lamp + dim Floor lamp to 30"},
			{"both lights in the bedroom off, and then your screen too", "switch off Ceiling (Bedroom) + switch off Night light + rest"},
			{"make me a coffee and turn on the light at the kitchen counter", "switch on Coffee machine + switch on Kitchen counter"},
			{"wake up the Dell and the computer in the living room", "wake Dell Latitude E6400 + wake Living room PC"},
			{"all lamps off at eleven tonight, and shut the Dell down now", "lamp time 23:00 once off all lamps + stop Dell Latitude E6400"},
			{"lights out and show me the media server", "lights off + show Media server"},
			{"I am leaving: lights out, coffee machine off, but the freezer stays on", "lights off + switch off Coffee machine"},
			{"reading lamp and floor lamp off, charge up, and then screen off", "switch off Reading lamp + switch off Floor lamp + full + rest"},
			{"switch the Dell off", "stop Dell Latitude E6400"}, {"turn off the reading lamp", "switch off Reading lamp"}, {"night light to 10 percent", "dim Night light to 10"},
			{"switch off the old Dell and the lights", "lights off + stop Dell Latitude E6400"},
		} {
			all = append(all, c)
			several[c[0]] = true
		}
	}
	right, asked := 0, 0
	for _, c := range all {
		if only := os.Getenv("ONLY"); only != "" && !slices.ContainsFunc(strings.Split(only, ","), func(w string) bool { return strings.Contains(c[0], w) }) {
			continue
		}
		s.asked, s.buttons.all = c[0], nil
		if q, ok := strings.CutPrefix(c[0], "button: "); ok {
			s.asked, s.buttons.all = q, []*keptButton{{"Good night", []string{"lights off", "switch off Coffee machine", "rest"}}}
		}
		asked++
		text, err := a.ask(t.Context(), s.asked, s.house, s.own, inWords(s.can()))
		if err != nil {
			t.Fatal(err)
		}
		say, do := named(text, s.can())
		s.offers, s.badly = do, false
		list, over, alone := s.together()
		first, unknown := "-", len(do) != len(list)+len(over)+len(alone)
		if len(do) > 0 {
			first = do[0]
		}
		ok := !unknown && slices.ContainsFunc(strings.Split(c[1], "|"), func(want string) bool {
			if want == noTV { // whatever the model makes of it
				return !slices.ContainsFunc(list, func(a act) bool { return a.tv != nil })
			}
			if several[c[0]] {
				words := strings.Split(want, " + ")
				if want == "-" {
					words = nil
				}
				slices.Sort(words)
				return slices.Equal(words, slices.Sorted(slices.Values(do)))
			}
			return want == first || len(do) == 2 && want == do[1] || want == "show" && strings.HasPrefix(first, "show ")
		})
		if ok {
			right++
		}
		t.Logf("%-5v %q -> %q %s", ok, c[0], do, say)
	}
	t.Logf("%d of %d", right, asked)
}
