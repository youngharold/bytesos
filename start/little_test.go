// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/programs"
	"bytesos/programs/keep"
)

func pagesOf() map[string][]programs.Line {
	keys := func(wide int, all string) programs.Line {
		l := programs.Line{Kind: "grid", Wide: wide}
		for i, k := range strings.Fields(all) {
			l.Cells = append(l.Cells, programs.Cell{Text: k, ID: fmt.Sprint("k", i)})
		}
		return l
	}
	title := func(s string) programs.Line { return programs.Line{Kind: "title", Text: s} }
	buttons := func(n int) (all []programs.Line) {
		for i := range n {
			all = append(all, programs.Line{Kind: "button", Text: strings.Repeat("Press ", 1+i%5), ID: fmt.Sprint("b", i)})
		}
		return
	}
	list := []programs.Line{title("Shopping"), {Kind: "field", Text: "Add something", ID: "add"}}
	for i := range 40 {
		list = append(list, programs.Line{Kind: "row", Text: fmt.Sprintf("Thing number %d", i+1), Side: "2 bottles", ID: fmt.Sprint("t", i)})
	}
	board := keys(3, "X O X O X O . . .")
	board.Cells[6], board.Cells[7] = programs.Cell{Text: " "}, programs.Cell{Text: " ", ID: "k7"}
	return map[string][]programs.Line{
		"eggs":  {title("Eggs"), {Kind: "big", Text: "4:32"}, {Kind: "bar", Part: 0.4}, {Kind: "button", Text: "Stop", ID: "stop"}, {Kind: "row", Text: "One minute less", ID: "less"}, {Kind: "row", Text: "One minute more", ID: "more"}},
		"sum":   {{Kind: "big", Text: "1,234.50"}, keys(4, "7 8 9 / 4 5 6 x 1 2 3 - 0 . = +")},
		"board": {title("Tic tac toe"), {Kind: "text", Text: "It is your turn. You play with X, and this computer with O."}, board, {Kind: "button", Text: "New game", ID: "new"}},
		"tips":  {title("Tips"), {Kind: "field", Text: "Bill: 84.20", ID: "bill"}, {Kind: "button", Text: "15 %", ID: "a"}, {Kind: "button", Text: "18 %", ID: "b"}, {Kind: "button", Text: "20 %", ID: "c"}, {Kind: "row", Text: "Tip", Side: "12.63"}, {Kind: "row", Text: "Together", Side: "96.83"}, {Kind: "row", Text: "Each of 4 people", Side: "24.21"}},
		"list":  list,
		"plain": {{Kind: "text", Text: strings.Repeat("A sentence about nothing. ", 30)}},
		"wide":  {title(strings.Repeat("Long name ", 20)), {Kind: "big", Text: strings.Repeat("0123456789", 6)}, keys(12, strings.Repeat("Monday ", 60)), {Kind: "button", Text: strings.Repeat("press ", 20), ID: "x"}},
		"empty": {},
		"many":  append([]programs.Line{title("Many")}, buttons(60)...),
		"tall":  {title("Tall"), keys(1, strings.Repeat("a ", 40)), {Kind: "text", Text: "Below"}, keys(5, strings.Repeat("b ", 140))},
	}
}

// Every page of a program has to be usable on every size of a screen: whatever can be
// pressed lies on the screen somewhere, and is large enough for a finger.
func TestProgramPages(t *testing.T) {
	for i, size := range sizes {
		g, mem := paper(size[0], size[1], []int{16, 24, 32}[i%3])
		c, err := newCanvas(g.sw, g.sh, upright)
		if err != nil {
			t.Fatal(err)
		}
		picture := func(name string) {
			g.show(c.pix)
			if dir := os.Getenv("PICTURES"); dir != "" {
				var b bytes.Buffer
				png.Encode(&b, g.picture(mem))
				os.WriteFile(filepath.Join(dir, fmt.Sprintf("prog-%d-%s.png", size[0], name)), b.Bytes(), 0o644)
			}
		}
		check := func(s *Screen, name string) {
			t.Helper()
			for j, p := range s.places {
				if p.w < 70 || p.h < 70 || p.x+p.w > c.w+40 || p.y+p.h > c.h+1 || p.x < 0 || p.y < 0 {
					t.Errorf("%v %s: a place to press at %v", size, name, p.rect)
				}
				for _, q := range s.places[:j] {
					if p.x < q.x+q.w-1 && q.x < p.x+p.w-1 && p.y < q.y+q.h-1 && q.y < p.y+p.h-1 {
						t.Errorf("%v %s: %v lies on %v", size, name, p.rect, q.rect)
					}
				}
			}
		}
		for name, page := range pagesOf() {
			s := pcScreen("home")
			s.openProgram("Something")
			s.arrived(&Running{Name: "Something", By: "Qwen at home", Wish: "a timer for eggs", Shown: programs.Shown{Page: page}})
			want, got := map[string]bool{}, map[string]bool{}
			for _, l := range page {
				if l.ID != "" {
					want[l.ID] = true
				}
				for _, k := range l.Cells {
					if k.ID != "" {
						want[k.ID] = true
					}
				}
			}
			for leaf := range 40 {
				s.little.leaf = leaf
				s.draw(c)
				if leaf == 0 {
					picture(name)
				}
				check(s, name)
				for _, p := range s.places {
					before, l := len(s.way), s.little
					for len(s.pc.orders) > 0 {
						<-s.pc.orders
					}
					p.do(s)
					if len(s.pc.orders) > 0 {
						var d keep.Deed
						json.Unmarshal((<-s.pc.orders).Body, &d)
						got[d.ID] = true
					} else if v := s.at(); v.group == "field" {
						got[v.check] = true
					}
					if s.little = l; len(s.way) > before {
						s.way = s.way[:before]
					} else if len(s.way) < before {
						s.open(visit{page: "program"})
					}
				}
			}
			for id := range want {
				if !got[id] {
					t.Errorf("%v %s: nobody can press %s", size, name, id)
				}
			}
		}
		for _, name := range []string{"programs", "ready", "none", "about", "away", "broken", "waits", "make", "change", "type"} {
			s := pcScreen("home")
			s.pc.look.Makes = true
			for i := range 14 {
				s.pc.look.Programs = append(s.pc.look.Programs, fmt.Sprintf("Program %d", i+1))
			}
			switch name {
			case "programs":
				s.open(visit{page: "programs"})
			case "ready":
				s.open(visit{page: "ready"})
			case "none":
				s.pc.look.Programs = nil
				s.open(visit{page: "programs"})
			default:
				s.openProgram("Egg timer")
				r := &Running{Name: "Egg timer", By: "Qwen at home", Wish: "a timer for eggs that rings", Shown: programs.Shown{Page: pagesOf()["tips"]}}
				if name == "broken" {
					r.Page, r.Error = nil, "in tap: line 24: key \"left\" is not there"
				}
				if name != "waits" {
					s.arrived(r)
				}
				switch name {
				case "about", "away":
					s.open(visit{page: name})
				case "make":
					s.open(visit{page: "words", group: "make"})
				case "change":
					s.open(visit{page: "words", group: "make", check: "Egg timer"})
				case "type":
					s.open(visit{page: "words", group: "field", check: "bill"})
				}
			}
			s.draw(c)
			picture("page-" + name)
			check(s, name)
		}
	}
}

func orderOf(t *testing.T, s *Screen, do string, into any) {
	t.Helper()
	select {
	case o := <-s.pc.orders:
		if o.Do != do {
			t.Fatalf("%s instead of %s", o.Do, do)
		}
		if err := json.Unmarshal(o.Body, into); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("no order, but should be ", do)
	}
}

func TestUseProgram(t *testing.T) {
	c, _ := newCanvas(2732, 1536, upright)
	s := pcScreen("home")
	s.pc.look.Makes, s.pc.look.Programs = true, []string{"Eggs", "Tips"}
	s.pc.keys = true
	press := func(keys ...string) {
		for _, k := range keys {
			s.now = s.now.Add(time.Second)
			s.draw(c)
			s.stroke(k)
		}
		s.draw(c)
	}
	var d keep.Deed
	var m keep.Wish

	// A new one, with the keyboard
	press("p")
	if s.at().page != "programs" {
		t.Fatal(s.at().page)
	}
	press("enter")
	if v := s.at(); v.page != "words" || v.group != "make" {
		t.Fatal(v)
	}
	press("a", " ", "o", "f", "f", " ", "t", "e", "a", "enter")
	orderOf(t, s, "make", &m)
	if m.Wish != "a off tea" || m.Change != "" || s.at().page != "programs" || s.typed != "" {
		t.Error(m, s.at().page, s.typed)
	}

	// It is ready, and opens by itself. But it does not push somebody away
	s.arrived(&Running{Name: "Tea", Shown: programs.Shown{Page: pagesOf()["tips"], Every: 1}})
	if s.at().page != "programs" {
		t.Error("a late answer of one that is gone opens it again")
	}
	s.arrived(&Running{Name: "Tea", New: true, Shown: programs.Shown{Page: pagesOf()["tips"], Every: 1}})
	if s.at().page != "program" || s.little.name != "Tea" {
		t.Fatal(s.at().page)
	}
	if at, ok := s.due(); !ok || at.Sub(s.now) != time.Second {
		t.Error(at, ok)
	}
	s.open(visit{page: "about"})
	if _, ok := s.due(); ok {
		t.Error("it runs although nobody sees it")
	}
	s.arrived(&Running{Name: "Other", New: true, Shown: programs.Shown{Page: pagesOf()["eggs"]}})
	if s.at().page != "about" || s.little.name != "Tea" {
		t.Error("another one takes the screen")
	}
	s.back()

	// The keys of its page, also with the signs on them
	s.draw(c)
	places := len(s.places)
	press("enter")
	if v := s.at(); v.page != "words" || v.group != "field" || s.fieldName(v.check) != "Bill: 84.20" {
		t.Fatal(v, places)
	}
	press("1", "2", ".", "5", "0", "enter")
	orderOf(t, s, "program", &d)
	if d != (keep.Deed{Name: "Tea", Do: "tap", ID: "bill", Said: "12.50"}) || s.at().page != "program" {
		t.Error(d, s.at().page)
	}
	// The frame stays on the field, also when something new stands above it. So the next
	// words go there too, and an Enter too many presses nothing else
	s.draw(c)
	if s.places[s.pc.focus].id != "field:bill" {
		t.Error("the frame is on", s.places[s.pc.focus])
	}
	s.arrived(&Running{Name: "Tea", Shown: programs.Shown{Page: append([]programs.Line{{Kind: "button", Text: "Clear all", ID: "clear"}}, pagesOf()["tips"]...)}})
	s.draw(c)
	if s.places[s.pc.focus].id != "field:bill" {
		t.Error("the frame is on", s.places[s.pc.focus])
	}
	press("o", "i", "l")
	if v := s.at(); v.page != "words" || s.typed != "oil" {
		t.Fatal(v, s.typed)
	}
	press("enter", "enter", "back")
	d = keep.Deed{}
	if orderOf(t, s, "program", &d); d != (keep.Deed{Name: "Tea", Do: "tap", ID: "bill", Said: "oil"}) || len(s.pc.orders) != 0 || s.at().page != "program" {
		t.Error(d, len(s.pc.orders), s.at().page)
	}
	// The page after it has no field: then the frame is nowhere, and not on something else
	twins := []programs.Line{{Kind: "title", Text: "List"}, {Kind: "row", Text: "Milk", ID: "milk"}, {Kind: "row", Text: "Milk", ID: "milk"}, {Kind: "row", Text: "Eggs", ID: "eggs"}, {Kind: "button", Text: "Delete all", ID: "all"}}
	s.arrived(&Running{Name: "Tea", Shown: programs.Shown{Page: twins}})
	press("enter")
	if s.pc.focus != noPlace || len(s.pc.orders) != 0 {
		t.Error("somebody has pressed what they did not see", s.pc.focus)
	}
	// Two things with the same id: the keys come past them
	seen := []string{}
	for range 6 {
		press("down")
		s.arrived(&Running{Name: "Tea", Shown: programs.Shown{Page: twins}})
		s.draw(c)
		seen = append(seen, s.places[s.pc.focus].id)
	}
	if !slices.Contains(seen, "tap:eggs") || !slices.Contains(seen, "tap:all") {
		t.Error("the keys do not reach everything:", seen)
	}
	s.arrived(&Running{Name: "Tea", Shown: programs.Shown{Page: append([]programs.Line{{Kind: "button", Text: "Clear all", ID: "clear"}}, pagesOf()["tips"]...)}})
	s.draw(c)
	s.little.on = "field:bill"
	s.draw(c)
	press("down")
	if id := s.places[s.pc.focus].id; !strings.HasPrefix(id, "tap:") || id == "tap:clear" {
		t.Error("the frame cannot leave the field:", id)
	}
	s.little.sent = s.now // a clock does not press when nobody has answered yet
	if s.step(keep.Deed{Do: "time"}); len(s.pc.orders) != 0 {
		t.Error("it asks again and again")
	}

	s.arrived(&Running{Name: "Tea", Shown: programs.Shown{Page: pagesOf()["sum"]}})
	for _, k := range []struct{ key, id string }{{"7", "k0"}, {"+", "k15"}, {"=", "k14"}, {"x", "k7"}} {
		press(k.key)
		d = keep.Deed{}
		if orderOf(t, s, "program", &d); d.ID != k.id {
			t.Error(k, d)
		}
	}
	press("o", "r", "w", "p") // they mean nothing here, least of all to switch it off
	if len(s.pc.orders) != 0 || s.at().page != "program" {
		t.Error("a letter was an order", s.at().page)
	}

	// The way around a grid with the arrows
	at := func() string {
		if i := s.pc.focus; i >= 0 && i < len(s.places) {
			return s.places[i].say
		}
		return "?"
	}
	s.pc.focus, s.little.on = 1, ""
	s.draw(c)
	for _, w := range []struct{ key, on string }{{"", "7"}, {"right", "8"}, {"down", "5"}, {"down", "2"}, {"left", "1"}, {"up", "4"}, {"right", "5"}} {
		if w.key != "" {
			press(w.key)
		}
		if at() != w.on {
			t.Errorf("%s leads to %s, not to %s", w.key, at(), w.on)
		}
	}

	// Anew, but not by accident
	s.open(visit{page: "about"})
	s.draw(c)
	s.places[len(s.places)-2].do(s)
	if v := s.at(); v.page != "away" || v.group != "anew" || len(s.pc.orders) != 0 {
		t.Fatal(v)
	}
	s.pc.keys, s.pc.focus = true, s.chosen()
	if press("enter"); s.at().page != "about" || len(s.pc.orders) != 0 {
		t.Error("an Enter too many has done it", s.at().page)
	}
	s.draw(c)
	s.places[len(s.places)-2].do(s)
	s.draw(c)
	s.places[1].do(s)
	d = keep.Deed{}
	if orderOf(t, s, "program", &d); d.Do != "anew" || s.at().page != "program" || s.little.name != "Tea" {
		t.Error(d, s.at().page)
	}

	// While it comes, an Enter too many opens nothing
	s.openProgram("Tips")
	s.pc.focus = s.chosen()
	d = keep.Deed{}
	orderOf(t, s, "program", &d)
	if press("enter", "enter"); s.at().page != "program" || len(s.pc.orders) != 0 {
		t.Error("it has opened", s.at().page)
	}
	s.arrived(&Running{Name: "Tips", Shown: programs.Shown{Page: twins}})
	if s.draw(c); s.places[max(0, s.pc.focus)].id != "tap:milk" {
		t.Error("nothing is chosen when it is there", s.pc.focus)
	}
	s.openProgram("Tea")
	orderOf(t, s, "program", &d)
	s.arrived(&Running{Name: "Tea", Shown: programs.Shown{Page: pagesOf()["sum"]}})

	// Away with it
	s.open(visit{page: "about"})
	s.draw(c)
	s.places[len(s.places)-1].do(s)
	if s.at().page != "away" {
		t.Fatal(s.at().page)
	}
	s.draw(c)
	s.places[1].do(s)
	d = keep.Deed{}
	if orderOf(t, s, "program", &d); d.Do != "away" || d.Name != "Tea" || s.at().page != "programs" || s.little.name != "" {
		t.Error(d, s.at().page)
	}
}
