// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"encoding/binary"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPresses(t *testing.T) {
	ev := func(kind, code uint16, v uint32) []byte {
		b := make([]byte, eventSize)
		binary.LittleEndian.PutUint16(b[16:], kind)
		binary.LittleEndian.PutUint16(b[18:], code)
		binary.LittleEndian.PutUint32(b[20:], v)
		return b
	}
	b := slices.Concat(ev(1, 116, 1), ev(0, 0, 0), ev(1, 116, 2), ev(1, 115, 1), ev(3, 116, 1), ev(1, 116, 0), ev(0, 0, 0), []byte("half"))
	if got := presses(b); !slices.Equal(got, []bool{true, false}) {
		t.Error(got)
	}
}

func TestButton(t *testing.T) {
	s, b, now := withOffers(t), button{}, time.Now()
	press := func(ms int) {
		b.take(s, true, now)
		if c := b.long(now); c == nil {
			t.Fatal("nobody waits for a long press")
		}
		if now = now.Add(time.Duration(ms) * time.Millisecond); ms >= 1000 {
			b.held(s)
		}
		b.take(s, false, now)
		if b.long(now) != nil {
			t.Fatal("it is still held")
		}
	}
	if press(200); !s.resting {
		t.Error("the screen does not rest")
	}
	if press(200); s.resting || s.at().page != "home" {
		t.Error("the screen does not wake")
	}
	if press(1500); s.resting || s.at().page != "off" {
		t.Error("nobody is asked:", s.at())
	}
	if press(200); !s.resting {
		t.Error("the page stays")
	}
	if press(1500); s.resting || s.at().page != "off" { // from the dark
		t.Error("nobody is asked:", s.at())
	}
	b.take(s, false, now) // it was down before this program began
	if s.resting {
		t.Error("half a press")
	}
	b.take(s, true, now) // the other half is lost
	if b.long(now.Add(2*time.Minute)) != nil {
		t.Error("it is held for ever")
	}
}

// After three bad starts most things are left out, and somebody can try everything again
func TestCarefulPage(t *testing.T) {
	for end, turn := range map[string]int{"": topLeft, "-tall": upright} {
		s := withOffers(t)
		s.root = t.TempDir()
		os.Mkdir(s.root+"/tmp", 0o755)
		c, err := newCanvas(1440, 2560, turn)
		if err != nil {
			t.Fatal(err)
		}
		s.way = []visit{{page: "home"}, {page: "device"}}
		const hint = "A careful start: most things are left out"
		if s.draw(c); strings.Contains(newWords(s, c), hint) || s.isCareful() {
			t.Error("it is an ordinary start")
		}
		os.WriteFile(s.root+careful, nil, 0o644)
		for _, page := range []string{"device", "careful"} {
			s.way = []visit{{page: "home"}, {page: page}}
			s.draw(c)
			for _, p := range s.places {
				if p.x < 0 || p.y < 0 || p.x+p.w > c.w || p.y+p.h > c.h {
					t.Errorf("%s%s: a place is outside: %v", page, end, p.rect)
				}
			}
			if dir := os.Getenv("PICTURES"); dir != "" {
				f, _ := os.Create(dir + "/careful-" + page + end + ".png")
				png.Encode(f, c.picture())
				f.Close()
			}
		}
		if s.press(t, c, "Stay like this"); s.at().page != "home" {
			t.Error("it does not stay: ", s.at())
		}
		if _, err := os.Stat(s.root + please); err == nil {
			t.Error("it starts again and nobody wanted that")
		}
		s.way = []visit{{page: "home"}, {page: "device"}}
		if s.draw(c); !strings.Contains(newWords(s, c), hint) {
			t.Error("nothing leads back to it")
		}
		if s.sleep(); s.at().page != "careful" {
			t.Error("whoever wakes it does not learn why so much is missing")
		}
		s.resting = false
		s.draw(c)
		s.press(t, c, "Start everything")
		if b, _ := os.ReadFile(s.root + please); string(b) != "again\n" || s.at().page != "off" || s.leaving.say == "" {
			t.Errorf("%q %v", b, s.at())
		}
	}
}

func TestOffPage(t *testing.T) {
	for name, set := range map[string]func(s *Screen){
		"off": func(s *Screen) {}, "off-cable": func(s *Screen) { s.plug.Power = true }, "off-plug": func(s *Screen) { s.plug.Card = "usb0" },
		"off-helper": func(s *Screen) { s.helper.Card = "usb0" },
		"off-late":   func(s *Screen) { s.leave("off", "Switching off..."); s.now = s.now.Add(time.Minute) },
		"off-gone":   func(s *Screen) { s.now = time.Now(); s.leave("off", "Switching off...") },
	} {
		for end, turn := range map[string]int{"": topLeft, "-tall": upright} {
			s := withOffers(t)
			set(s)
			s.way = []visit{{page: "home"}, {page: "off"}}
			c, err := newCanvas(1440, 2560, turn)
			if err != nil {
				t.Fatal(err)
			}
			s.draw(c)
			for _, p := range s.places {
				if p.x < 0 || p.y < 0 || p.x+p.w > c.w || p.y+p.h > c.h {
					t.Errorf("%s%s: a place is outside: %v", name, end, p.rect)
				}
			}
			if want := map[string]int{"off": 4, "off-cable": 4, "off-plug": 3, "off-helper": 4, "off-late": 4}[name]; len(s.places) != want {
				t.Errorf("%s%s: %d places", name, end, len(s.places))
			}
			if dir := os.Getenv("PICTURES"); dir != "" {
				f, _ := os.Create(dir + "/" + name + end + ".png")
				png.Encode(f, c.picture())
				f.Close()
			}
		}
	}
	s := withOffers(t)
	s.leave("again", "Starting again...")
	if b, _ := os.ReadFile(s.root + please); string(b) != "again\n" || s.leaving.say == "" {
		t.Errorf("%q", b)
	}
	s.root = "/nowhere"
	c, _ := newCanvas(1440, 2560, upright)
	s.way = []visit{{page: "home"}, {page: "off"}}
	s.leave("off", "Switching off...")
	if s.draw(c); len(s.places) != 4 {
		t.Error("it says that it goes, and stays")
	}
}

// Two quick taps on the offer must not switch it off, wherever its line was
func TestOffTwice(t *testing.T) {
	for _, turn := range []int{topLeft, upright} {
		for _, offers := range [][]string{{"off"}, {"off", "rest"}, {"rest", "off"}, {"keep Media server", "off"}} {
			s := withOffers(t)
			s.asked, s.answer, s.offers, s.by = "x", "y", offers, "the desk computer"
			c, _ := newCanvas(1440, 2560, turn)
			s.draw(c)
			s.drawnNow()
			for _, p := range slices.Clone(s.places) {
				if p.say != "Switch off or start again" {
					continue
				}
				for x := p.x + 1; x < p.x+p.w; x += 50 {
					s.way = []visit{{page: "home"}, {page: "ask"}, {page: "off", group: "asked"}}
					s.draw(c)
					s.hold(x, p.y+p.h/2)
					if s.release(x, p.y+p.h/2); s.leaving.say != "" && turn == upright && len(offers) == 1 {
						t.Errorf("%v: the same place switches it off", offers)
					}
					s.leaving = leaving{}
				}
				s.way, s.drawn = []visit{{page: "home"}, {page: "ask"}}, "2 ask"
				s.offers = offers
				s.do("off")
				s.drawnNow()
				if left := time.Until(s.calm); left < 1500*time.Millisecond {
					t.Errorf("a press counts after %v", left)
				}
			}
		}
	}
	s := withOffers(t) // the button at the side has no such place before it
	(&button{}).held(s)
	if s.drawnNow(); time.Until(s.calm) > time.Second {
		t.Error("whoever held the button has to wait")
	}
}
