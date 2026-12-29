package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestKeysHaveEverySign(t *testing.T) {
	l := &line{text: "Type it", taps: true, done: make(chan string, 1)}
	have := map[string]bool{" ": true}
	for _, b := range []board{lowerCase, upperCase, signs} {
		for i, r := range l.keys(b) {
			n := 0
			for _, k := range r {
				n += k.wide
				have[k.name] = true
			}
			if n != 10 {
				t.Errorf("row %d of %d is %d wide", i, b, n)
			}
		}
	}
	for c := ' '; c <= '~'; c++ {
		if !have[string(c)] {
			t.Errorf("no key for %q", c)
		}
	}
	for _, c := range []struct{ text, want string }{
		{"Press Enter to go on.", "Enter"}, {"Esc stops it.", "Esc"}, {"Type yes and press Enter. Esc says no.", "Keys Esc Enter"}, {"That can take a minute. Esc\n  stops it.", "Esc"}, {"Only to read", ""},
	} {
		l.text = c.text
		got := []string{}
		for _, s := range lay(l.keys(noBoard), 1, 64, 24) {
			got = append(got, s.name)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%q: %q", c.text, got)
		}
	}
	if l.taps = false; l.keys(lowerCase) != nil {
		t.Error("keys without a touch screen")
	}
}

// On every screen the keys lie on it, and none on another one or on the text
func TestLay(t *testing.T) {
	l := &line{text: "Type it and press Enter. Esc goes back.", taps: true, done: make(chan string, 1)}
	for _, s := range [][2]int{{64, 24}, {80, 25}, {85, 24}, {100, 37}, {120, 33}, {128, 48}, {240, 67}, {60, 60}} {
		for _, b := range []board{noBoard, lowerCase, upperCase, signs} {
			for _, lines := range []int{3, 12, 14} {
				all := lay(l.keys(b), lines, s[0], s[1])
				if len(all) == 0 {
					t.Error("no keys", s, b, lines)
				}
				for i, k := range all {
					if k.x < 0 || k.x+k.w >= s[0] || k.y < lines || k.y+k.h > s[1] || k.w < 4 || k.h < 2 {
						t.Error(s, b, lines, k)
					}
					if got, ok := hit(all, k.x+k.w/2, k.y+k.h-1); !ok || got != k {
						t.Error("another key lies there:", k, got)
					}
					for _, o := range all[:i] {
						if o.y == k.y && o.x+o.w >= k.x {
							t.Error("one on another:", o, k)
						}
					}
				}
			}
		}
	}
	if lay(l.keys(lowerCase), 21, 64, 24) != nil || lay(l.keys(lowerCase), 3, 40, 24) != nil {
		t.Error("keys where there is no room for them")
	}
}

func TestCell(t *testing.T) {
	for _, c := range []struct {
		at              touch
		points, letters [2]int
		x, y            int
	}{
		{touch{X: 32768, Y: 32768}, [2]int{1280, 800}, [2]int{80, 25}, 40, 12}, {touch{X: 65535, Y: 65535}, [2]int{1366, 768}, [2]int{85, 24}, 85, 23},
		{touch{X: 65535, Y: 56000}, [2]int{1024, 600}, [2]int{64, 18}, 63, 16}, {touch{X: 65535, Y: 65535}, [2]int{}, [2]int{80, 25}, 79, 24},
		{touch{X: 65535, Y: 65535}, [2]int{1280, 800}, [2]int{}, -1, -1},
	} {
		if x, y := cell(c.at, c.points, c.letters); x != c.x || y != c.y {
			t.Errorf("%+v: %d %d", c, x, y)
		}
	}
	// A picture of 800 x 1280 whose console is turned: its first letter lies in another corner
	for turn, at := range map[string]touch{"0": {X: 100, Y: 100}, "1": {X: 65400, Y: 100}, "2": {X: 65400, Y: 65400}, "3": {X: 100, Y: 65400}} {
		letters := [2]int{80, 25}
		if turn == "0" || turn == "2" {
			letters = [2]int{50, 40}
		}
		a, points := turned(at, [2]int{800, 1280}, turn)
		if x, y := cell(a, points, letters); x != 0 || y != 0 {
			t.Errorf("turned by %s: %d %d", turn, x, y)
		}
	}
}

func TestEntriesAndTight(t *testing.T) {
	p := whichDisk([]Disk{{Name: "nvme0n1", GB: 512, Kind: "NVMe SSD", Contents: "Windows", Raid: true}, {Name: "sda", GB: 500, Kind: "SSD"}})
	for _, page := range []string{p, tight(p)} {
		l := strings.Split(page, "\n")
		all := entries(page+"\n  > 1   x", 64)
		if len(all) != 2 || all[0].h != 3 || all[1].h != 2 || all[0].name != "1" || all[1].name != "2" || !strings.Contains(l[all[1].y], "2   500 GB") {
			t.Errorf("%+v\n%s", all, page)
		}
	}
	if strings.Contains(strings.TrimSpace(tight(p))[20:], "\n\n\n") || strings.Count(tight(p), "\n\n") != 1 || len(strings.Fields(tight(p))) != len(strings.Fields(p))-1 {
		t.Error(tight(p))
	}
	if a := entries(whichWifi([]string{"home", "2   other"}, 1), 64); len(a) != 2 || a[1].name != "2" || a[1].h != 1 {
		t.Error(a)
	}
	// Too long for the board, and then for the screen
	q := &line{text: p, taps: true, done: make(chan string, 1)}
	n := strings.Count(q.page(), "\n") + 1
	few := spotsOf(leaf{text: q.page(), keys: q.keys(lowerCase), few: q.keys(noBoard)}, [2]int{64, n + 3})
	if len(few) != 5 || few[1].name != "Esc" || !few[4].entry {
		t.Errorf("%+v", few)
	}
	if a := spotsOf(leaf{text: q.page(), keys: q.keys(lowerCase), few: q.keys(noBoard)}, [2]int{64, n - 1}); a != nil {
		t.Error("they are not where the page is:", a)
	}
	if a := entries(sheet("What it says", "1   one thing\n2   another"), 64); a != nil {
		t.Error("nobody shall choose there:", a)
	}
	if s := tight(isItYours("482 113")); !strings.Contains(s, "482 113") || strings.Count(s, "\n") > 12 {
		t.Error(s)
	}
}

// Somebody answers with nothing but a finger
func TestAnswerByFinger(t *testing.T) {
	f := &face{texts: make(chan leaf, 1), news: make(chan struct{}, 1), points: [2]int{1024, 768}}
	drawn := func() leaf { // what the console shows now, as newFace does it
		t.Helper()
		p := <-f.texts
		f.drawn(p, spotsOf(p, [2]int{64, 24}), [2]int{64, 24})
		f.calm = time.Time{}
		return p
	}
	f.touch(touch{Kind: "here"})
	at := func(name string) touch {
		t.Helper()
		i := slices.IndexFunc(f.spots, func(s spot) bool { return s.name == name })
		if i < 0 {
			t.Fatalf("no %q in %+v", name, f.spots)
		}
		s := f.spots[i]
		return touch{X: (s.x*2 + s.w) * 65536 / 128, Y: (s.y*2 + s.h) * 65536 / 48}
	}
	do := func(kind string, x touch) { x.Kind = kind; f.touch(x) }
	tap := func(names ...string) {
		t.Helper()
		for _, n := range names {
			x := at(n)
			do("down", x)
			if p := drawn(); p.down.name != n {
				t.Fatalf("%q is not seen: %+v", n, p.down)
			}
			do("up", x)
			drawn()
		}
	}
	said := func(l *line) string {
		select {
		case s := <-l.done:
			return s
		default:
			return "nothing"
		}
	}
	show := func(text string) (*line, func()) {
		l := &line{text: text, done: make(chan string, 1)}
		end := f.take(l)
		drawn()
		return l, end
	}
	disks := whichDisk([]Disk{{Name: "sda", GB: 512}, {Name: "sdb", GB: 500}})
	l, end := show(disks)
	x := at("Enter")
	do("up", x) // it began on the page before
	do("down", x)
	drawn()
	do("lost", x)
	drawn()
	do("up", x)
	do("down", x)
	drawn()
	do("up", at("Esc")) // it slid away
	drawn()
	if s := said(l); s != "nothing" {
		t.Errorf("%q", s)
	}
	if tap("2"); said(l) != "2" {
		t.Error("a line of the list")
	}
	end()
	l, end = show(sheet("Its password", "Type the password and press Enter. Esc goes back."))
	tap("Keys", "p", "ABC", "W", "#+=", "?", "abc", "Space", "7", "7", "Del", "Enter")
	if s := said(l); s != "pW? 7" {
		t.Errorf("%q", s)
	}
	end()
	l, end = show(maySheet(Disk{Name: "sda", GB: 512}, false)) // the keys stay for the next question
	do("down", at("e"))
	if drawn(); said(l) != "nothing" {
		t.Error("a finger that still lies there")
	}
	do("up", at("e"))
	drawn()
	tap("r", "a", "s", "e", "Enter")
	if s := said(l); s != "erase" {
		t.Errorf("%q", s)
	}
	end()
	// The second of two quick taps finds another page, and what is not drawn yet cannot be pressed
	l = &line{text: disks, done: make(chan string, 1)}
	end = f.take(l)
	x = at("e")
	do("down", x)
	do("up", x)
	p := <-f.texts
	f.drawn(p, spotsOf(p, [2]int{64, 24}), [2]int{64, 24})
	do("down", at("Enter"))
	do("up", at("Enter"))
	if s := said(l); s != "nothing" || len(l.in) > 0 {
		t.Errorf("%q %q", s, l.in)
	}
	f.calm = time.Time{}
	tap("Hide", "Esc")
	if said(l) != escape {
		t.Error("Esc")
	}
	end()
	// A page that shows how far something is comes again and again
	l, end = show(sheet("The files go to the drive", "12 files.", "Esc stops it."))
	x = at("Esc")
	do("down", x)
	drawn()
	end()
	l, end = show(sheet("The files go to the drive", "13 files.", "Esc stops it."))
	if do("up", x); said(l) != escape {
		t.Error("it goes on")
	}
	end()
	// The same title can be another question: the password was too short
	l, end = show(sheet("Its password", "Type the password and press Enter. Esc goes back."))
	f.calm = time.Time{}
	x = at("Enter")
	do("down", x)
	drawn()
	do("up", x)
	drawn()
	if s := said(l); s != "" {
		t.Errorf("%q", s)
	}
	end()
	l = &line{text: sheet("Its password", "Too short.", "Type the password and press Enter. Esc goes back."), done: make(chan string, 1)}
	end = f.take(l)
	for range 2 { // not drawn yet, and then only just
		do("down", x)
		do("up", x)
		p := <-f.texts
		f.drawn(p, spotsOf(p, [2]int{64, 24}), [2]int{64, 24})
		f.write()
	}
	if s := said(l); s != "nothing" {
		t.Errorf("a second tap answers the next question: %q", s)
	}
	end()
	drawn()
	l, end = show(sheet("Which stronger AI?", "1   One\n0   None, and forget the key", "Type a number and press Enter. Esc goes back."))
	tap("0")
	if s := said(l); s != "nothing" || string(l.in) != "0" {
		t.Errorf("one tap forgets a key: %q", s)
	}
	if tap("Enter"); said(l) != "0" {
		t.Error("Enter")
	}
	end()
	// A touch screen that comes while somebody is asked
	f.taps = false
	l, end = show(sheet("Something", "Press Enter to go on."))
	if len(f.spots) != 0 {
		t.Error("keys without a touch screen")
	}
	f.touch(touch{Kind: "here"})
	if drawn(); len(f.spots) != 1 {
		t.Error("no keys for it")
	}
	end()
	// Two thumbs write. Without the board they press nothing
	l, end = show(sheet("What do you call it?", "Type a name and press Enter. Esc goes back."))
	tap("Keys")
	f.calm = time.Time{}
	a, b := at("a"), at("b")
	do("down", a)
	for _, t := range []touch{{Kind: "up", X: a.X, Y: a.Y, Two: true}, {Kind: "down", X: b.X, Y: b.Y, Two: true}, {Kind: "up", X: b.X, Y: b.Y}} {
		f.touch(t)
	}
	drawn()
	if string(l.in) != "ab" {
		t.Errorf("two thumbs: %q", string(l.in))
	}
	tap("Hide")
	f.calm = time.Time{}
	x = at("Esc")
	do("down", x)
	f.touch(touch{Kind: "up", X: x.X, Y: x.Y, Two: true})
	if s := said(l); s != "nothing" {
		t.Errorf("two fingers: %q", s)
	}
	drawn()
	end()
	// The board of the question before is no reason to press Enter here
	l, end = show(sheet("What do you call it?", "Type a name and press Enter. Esc goes back."))
	tap("Keys")
	end()
	l, end = show(sheet("Something", "Press Enter to go on."))
	f.calm = time.Time{}
	x = at("Enter")
	do("down", x)
	f.touch(touch{Kind: "up", X: x.X, Y: x.Y, Two: true})
	if s := said(l); s != "nothing" || f.board == noBoard {
		t.Errorf("two fingers on a page without a board: %q %v", s, f.board)
	}
	drawn()
	end()
}
