// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"bytesos/outside"
)

func sample(bad bool) *Screen {
	h := &House{State: "ok", Summary: "All 37 work", Up: "3 days"}
	h.At = time.Date(2026, 12, 28, 10, 56, 0, 0, time.UTC)
	for _, g := range []struct {
		name string
		n    int
	}{{"At home", 7}, {"Websites", 30}} {
		o := Group{Name: g.name}
		for i := range g.n {
			o.Rows = append(o.Rows, Row{Name: fmt.Sprintf("%s-example.org", strings.Repeat("shop", 1+i%4)), State: "ok", Text: "works", MS: int64(20 + 37*i%900), Since: "3 days", Good: 99.8})
			o.Rows[i].Name = fmt.Sprintf("%d%s", i+1, o.Rows[i].Name)
		}
		h.Groups = append(h.Groups, o)
	}
	h.Events = []Event{{At: h.At.Add(-49 * time.Minute), Text: "Media server works again after 4 minutes"}, {At: h.At.Add(-53 * time.Minute), Bad: true, Text: "Media server: connection refused, and this is a long story that goes on and on until it needs a second line and then a bit more, because errors are like that sometimes"}}
	if bad {
		h.State, h.Summary = "down", "2 of 37 have a problem"
		r := &h.Groups[1].Rows[3]
		r.State, r.Text = "down", "certificate is not valid for this name, which is a longer text than usual"
		h.Groups[0].Rows[2].State = "down"
		h.Groups[1].Rows[9].State = "cert"
	}
	return &Screen{conf: Config{Name: "BytesOS", Agent: &Agent{Name: "the desk computer", Questions: []string{"Is everything all right?", "What happened lately?", "What should I look at first?"}}},
		now: h.At, house: h, way: []visit{{page: "home"}}, question: make(chan string, 1),
		own: Own{Battery: 55, Limit: 70, MilliW: 851, Charging: "resting", Heat: 38, MHz: 460, MemUsed: 170, MemAll: 2734, Up: 76 * time.Hour, Linux: "7.4.0"}}
}

// Every page must stay inside the screen. With PICTURES set, they are kept.
func TestPages(t *testing.T) {
	long := strings.Repeat("Everything works at the moment and nothing needs you. ", 9)
	for name, make := range map[string]func() *Screen{
		"home": func() *Screen { return sample(false) },
		"speak": func() *Screen {
			s := sample(false)
			s.conf.Listen = &Ears{}
			s.open(visit{page: "words"})
			s.typed = ""
			return s
		},
		"speak-now": func() *Screen {
			s := sample(false)
			s.conf.Listen = &Ears{}
			s.open(visit{page: "words"})
			s.ears = &hearing{sign: "ready", stop: func() {}}
			return s
		},
		"speak-text": func() *Screen {
			s := sample(false)
			s.conf.Listen = &Ears{}
			s.open(visit{page: "words"})
			s.typed = "Which computers in the house are switched on right now?"
			return s
		},
		"speak-more": func() *Screen {
			s := sample(false)
			s.conf.Listen = &Ears{}
			s.open(visit{page: "words"})
			s.typed, s.ears = "Which computers are on, and", &hearing{sign: "speech", stop: func() {}}
			return s
		},
		"speak-none": func() *Screen {
			s := sample(false)
			s.conf.Listen = &Ears{}
			s.open(visit{page: "words", group: "make", check: "A shopping list for the whole family"})
			s.typed, s.deaf = "Which computers are on, and", "I heard nobody. Tap and try again"
			return s
		},
		"speak-nobody": func() *Screen {
			s := sample(false)
			s.conf.Listen = &Ears{}
			s.open(visit{page: "words"})
			s.deaf = "I heard nobody. Tap and try again"
			return s
		},
		"home-bad": func() *Screen { return sample(true) },
		"home-new": func() *Screen {
			s := sample(false)
			s.house = nil
			s.own = Own{Battery: -1, MilliW: -1, Heat: -1}
			return s
		},
		"websites": func() *Screen { s := sample(true); s.open(visit{page: "group", group: "Websites"}); return s },
		"at-home":  func() *Screen { s := sample(true); s.open(visit{page: "group", group: "At home"}); return s },
		"check": func() *Screen {
			s := sample(true)
			s.open(visit{page: "check", group: "Websites", check: s.house.Groups[1].Rows[3].Name})
			return s
		},
		"device": func() *Screen { s := sample(false); s.open(visit{page: "device"}); return s },
		"battery": func() *Screen {
			s := sample(false)
			s.open(visit{page: "device"})
			s.open(visit{page: "battery"})
			s.unsaved = true
			return s
		},
		"send":      func() *Screen { s := withOutside(sample(true)); s.write(); return s },
		"send-bare": func() *Screen { s := withOutside(sample(true)); s.write(); s.letter.bare = true; return s },
		"ask-more":  func() *Screen { return withOutside(sample(true)) },
		"ask-wait": func() *Screen {
			s := withOutside(sample(true))
			s.answer, s.far, s.asking = "", true, s.now.Add(-7*time.Second)
			return s
		},
		"ask-far": func() *Screen {
			s := withOutside(sample(true))
			s.answer, s.far, s.by = "First the certificate. "+long+"\n\nThen "+long, true, "OpenRouter"
			return s
		},
		"ask-far-bad": func() *Screen {
			s := withOutside(sample(true))
			s.answer, s.far, s.badly, s.by = string(outside.NoCredit), true, true, "OpenRouter"
			return s
		},
		"plug-off": func() *Screen { s := sample(false); s.plug.Ready = true; s.open(visit{page: "plug"}); return s },
		"plug-leave": func() *Screen {
			s := sample(false)
			s.plug = Plug{Ready: true, Off: true, Power: true, Why: "USB did not work. Try again."}
			s.open(visit{page: "plug"})
			return s
		},
		"plug-home": func() *Screen {
			s := sample(false)
			s.plug, s.loose = Plug{Ready: true, Off: true}, true
			s.open(visit{page: "plug"})
			return s
		},
		"plug-wait": func() *Screen {
			s := sample(false)
			s.plug, s.keys = Plug{Ready: true, Card: "plug0", Heard: true}, keying{maker: "Dell", key: "F12", at: s.now}
			s.open(visit{page: "plug"})
			return s
		},
		"plug-hears": func() *Screen { // its BIOS takes our keys
			s := sample(false)
			s.plug, s.keys = Plug{Ready: true, Card: "plug0", Heard: true, Key: "F12", Taken: 3, Pressing: true}, keying{maker: "Dell", key: "F12"}
			s.open(visit{page: "plug"})
			return s
		},
		"plug-deaf": func() *Screen {
			s := sample(false)
			s.plug, s.keys = Plug{Ready: true, Card: "plug0", Heard: true, Key: "F12", Waits: 4, Pressing: true}, keying{maker: "Dell", key: "F12", deaf: true}
			s.open(visit{page: "plug"})
			return s
		},
		"plug-found": func() *Screen {
			s := sample(false)
			s.plug = Plug{Ready: true, Card: "plug0", Heard: true}
			s.computer = &Computer{Locked: true, Rows: [][2]string{
				{"Computer", "Dell Latitude E6430, BIOS from 2013"}, {"Started by", "BIOS"}, {"Processor", "Intel Core i5-3320M, 2 cores"},
				{"Memory", "7.7 GB, reads 17.3 GB in a second"}, {"Disks", "250 GB hard disk, HGST HTS7250, with Windows, start area or FAT, worn: 12 places were replaced"},
				{"Network", "the plug, cable (e1000e), Wi-Fi, not used yet"}, {"Battery", "81 %, holds 55 % of what it did when new"},
				{"AI on it", "room for a model of 5.0 GB, roughly 2.1 word pieces a second (estimated)"}}}
			s.open(visit{page: "plug"})
			s.door, s.learned = &Way{Code: "482 113", computer: "x"}, true
			return s
		},
		"plug-open": func() *Screen {
			s := sample(false)
			s.plug = Plug{Ready: true, Card: "plug0", Heard: true}
			s.computer = &Computer{Locked: true, Rows: [][2]string{{"Computer", "Dell Latitude E6430, BIOS from 2013"}}}
			s.door = &Way{Code: "482 113", stop: func() {}}
			s.open(visit{page: "plug"})
			return s
		},
		"plug-erase": func() *Screen {
			s := sample(false)
			s.plug = Plug{Ready: true, Card: "plug0", Heard: true}
			s.computer = &Computer{Locked: true}
			s.reading = &Wish{Disk: "sda", Is: "250 GB hard disk, HGST HTS7250 (sda)", On: "Windows, start area or FAT", answer: make(chan bool, 1)}
			s.door = &Way{Code: "482 113", stop: func() {}, wish: s.reading}
			s.open(visit{page: "plug"})
			return s
		},
		"plug-alone": func() *Screen {
			s := sample(false)
			s.plug = Plug{Ready: true, Card: "plug0", Alone: true}
			s.open(visit{page: "plug"})
			return s
		},
		"device-home": func() *Screen {
			s := sample(false)
			s.air = &overAir{sum: "x", sure: true, built: s.now.Unix()}
			s.open(visit{page: "device"})
			return s
		},
		"device-back": func() *Screen {
			s := sample(false)
			s.air = &overAir{bad: true, built: s.now.Unix()}
			s.open(visit{page: "device"})
			return s
		},
		"home-plug": func() *Screen { s := sample(false); s.plug = Plug{Ready: true, Card: "plug0"}; return s },
		"log":       func() *Screen { s := sample(false); s.open(visit{page: "log"}); return s },
		"ask":       func() *Screen { s := sample(false); s.open(visit{page: "ask"}); return s },
		"words": func() *Screen {
			s := sample(false)
			s.open(visit{page: "ask"})
			s.open(visit{page: "words"})
			return s
		},
		"words-many": func() *Screen {
			s := sample(false)
			s.open(visit{page: "ask"})
			s.open(visit{page: "words"})
			s.typed, s.big = long[:300], true
			return s
		},
		"ask-four": func() *Screen {
			s := sample(false)
			s.open(visit{page: "ask"})
			s.conf.Agent.Questions, s.typed = append(s.conf.Agent.Questions, "Which lights are on?"), "Is the printer on"
			return s
		},
		"thinking": func() *Screen {
			s := sample(false)
			s.open(visit{page: "ask"})
			s.asked, s.asking = "What happened lately?", s.now.Add(-4*time.Second)
			return s
		},
		"answer": func() *Screen {
			s := sample(false)
			s.open(visit{page: "ask"})
			s.asked, s.answer = "What happened lately?", long
			return s
		},
		"rest":     func() *Screen { s := sample(false); s.resting = true; return s },
		"rest-bad": func() *Screen { s := sample(true); s.resting = true; return s },
	} {
		for _, turn := range []int{topLeft, topRight, upright, topDown} {
			s := make()
			c, err := newCanvas(1440, 2560, turn)
			if err != nil {
				t.Fatal(err)
			}
			s.draw(c)
			ink := 0
		look:
			for y := range c.h {
				for x := range c.w {
					if c.pix[c.base+x*c.sx+y*c.sy]&0xffffff != 0 {
						ink++
						if x < 40 || y < 40 || x >= c.w-40 || y >= c.h-40 {
							t.Errorf("%s, turn %d: something is drawn at the edge, at %d, %d", name, turn, x, y)
							break look
						}
					}
				}
			}
			if ink < 5000 {
				t.Errorf("%s, turn %d: the page is empty", name, turn)
			}
			t.Logf("%s: %.1f %% of the points are lit", name, 100*float64(ink)/float64(c.w*c.h))
			if dir := os.Getenv("PICTURES"); dir != "" && (turn == topLeft || turn == upright) {
				f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d.png", name, turn)))
				if err != nil {
					t.Fatal(err)
				}
				png.Encode(f, c.picture())
				f.Close()
			}
		}
	}
}

// A finger must meet what the eye sees, however the device is held.
func TestTurn(t *testing.T) {
	for _, turn := range []int{topLeft, topRight, upright, topDown} {
		c, _ := newCanvas(1440, 2560, turn)
		for _, p := range [][2]int{{0, 0}, {c.w - 1, 0}, {0, c.h - 1}, {c.w - 1, c.h - 1}, {123, 456}} {
			i := c.base + p[0]*c.sx + p[1]*c.sy
			if x, y := c.seen(i%c.nw, i/c.nw); x != p[0] || y != p[1] {
				t.Errorf("turn %d: %v is seen at %d, %d", turn, p, x, y)
			}
		}
	}
}

// A page that was turned must look like one that was always held that way.
func TestTurnWhileRunning(t *testing.T) {
	for _, page := range []string{"home", "device", "log", "ask"} {
		s := sample(false)
		if page != "home" {
			s.open(visit{page: page})
		}
		c, _ := newCanvas(1440, 2560, topRight)
		s.draw(c)
		for _, turn := range []int{upright, topLeft, topDown, topRight, topLeft, upright} {
			c.face(turn)
			s.draw(c)
			places := len(s.places)
			fresh, _ := newCanvas(1440, 2560, turn)
			s.draw(fresh)
			if !slices.Equal(c.pix, fresh.pix) || places != len(s.places) {
				t.Errorf("%s, turn %d: not the same as a fresh picture", page, turn)
			}
			if x, y := c.seen(700, 1300); x < 0 || y < 0 || x >= c.w || y >= c.h {
				t.Errorf("%s, turn %d: a finger is outside, at %d, %d", page, turn, x, y)
			}
		}
	}
}

func events(e ...[3]int) (b []byte) {
	for _, v := range e {
		r := make([]byte, eventSize)
		binary.LittleEndian.PutUint16(r[16:], uint16(v[0]))
		binary.LittleEndian.PutUint16(r[18:], uint16(v[1]))
		binary.LittleEndian.PutUint32(r[20:], uint32(int32(v[2])))
		b = append(b, r...)
	}
	return b
}

func TestFingers(t *testing.T) {
	f := &fingers{maxX: 1439, maxY: 2559, w: 1440, h: 2560}
	got := f.read(events(
		[3]int{evAbs, absTracking, 7}, [3]int{evAbs, absX, 700}, [3]int{evAbs, absY, 1200}, [3]int{evSyn, 0, 0},
		[3]int{evAbs, absX, 710}, [3]int{evSyn, 0, 0},
		[3]int{evAbs, absSlot, 1}, [3]int{evAbs, absTracking, 8}, [3]int{evAbs, absX, 5}, [3]int{evSyn, 0, 0}, // a second finger
		[3]int{evAbs, absSlot, 0}, [3]int{evAbs, absTracking, -1}, [3]int{evSyn, 0, 0}))
	want := []finger{{"down", 700, 1200, false, false}, {"move", 710, 1200, false, false}, {"up", 710, 1200, true, false}, {"down", 5, 0, true, false}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	got = f.read(events([3]int{evAbs, absSlot, 1}, [3]int{evAbs, absX, 9}, [3]int{evSyn, 0, 0}, [3]int{evAbs, absTracking, -1}, [3]int{evSyn, 0, 0}, // it is followed now
		[3]int{evAbs, absSlot, 11}, [3]int{evAbs, absTracking, 3}, [3]int{evSyn, 0, 0}, [3]int{evAbs, absSlot, -1}, [3]int{evAbs, absX, 3}, [3]int{evSyn, 0, 0},
		[3]int{evAbs, absSlot, 0}, [3]int{evAbs, absTracking, 9}, [3]int{evSyn, 0, 0}, [3]int{evAbs, absSlot, 1}, [3]int{evAbs, absX, 700}, [3]int{evSyn, 0, 0}))
	want = []finger{{"move", 9, 0, false, false}, {"up", 9, 0, false, false}, {"down", 710, 1200, false, false}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// The kernel had to throw something away: nobody knows which fingers are there
	asked := 0
	f = &fingers{maxX: 1439, maxY: 2559, w: 1440, h: 2560, again: func() { asked++ }}
	got = f.read(events([3]int{evAbs, absTracking, 7}, [3]int{evSyn, 0, 0}, [3]int{evSyn, synDropped, 0}, [3]int{evAbs, absTracking, 8}, [3]int{evSyn, 0, 0}, [3]int{evAbs, absTracking, 9}, [3]int{evSyn, 0, 0}))
	got = append(got, f.read(events([3]int{evAbs, absX, 5}, [3]int{evSyn, 0, 0}, [3]int{evAbs, absTracking, -1}, [3]int{evSyn, 0, 0}, [3]int{evAbs, absTracking, 9}, [3]int{evSyn, 0, 0}))...)
	want = []finger{{"down", 0, 0, false, false}, {"lost", 0, 0, false, false}, {"down", 5, 0, false, false}}
	if fmt.Sprint(got) != fmt.Sprint(want) || asked != 1 {
		t.Errorf("got %v, want %v, asked %d", got, want, asked)
	}
	// A thumb rests somewhere, and another finger taps twice
	f = &fingers{maxX: 1439, maxY: 2559, w: 1440, h: 2560}
	one, two := [3]int{evAbs, absTracking, -1}, [3]int{evAbs, absTracking, 9}
	for i, p := range f.read(events([3]int{evAbs, absTracking, 7}, [3]int{evSyn, 0, 0}, [3]int{evAbs, absSlot, 1}, two, [3]int{evSyn, 0, 0}, one, [3]int{evSyn, 0, 0}, two, [3]int{evSyn, 0, 0}, one, [3]int{evSyn, 0, 0})) {
		if p.two != (i > 0) {
			t.Error(i, p)
		}
	}
	var g gesture
	if g.take("down", 100, 700); g.take("lost", 0, 0) != "let go" || g.take("up", 100, 700) != "" {
		t.Error("lost")
	}
	g.take("down", 100, 700)
	if g.off = true; g.take("move", 1000, 700) != "" || g.take("up", 1000, 700) != "" || g.take("down", 100, 700) != "press" || g.take("up", 100, 700) != "click" {
		t.Error("off")
	}
	for _, c := range []struct {
		dx, dy int
		want   string
	}{{20, 10, "click"}, {900, 60, "back"}, {-900, 60, "let go"}, {500, 600, "let go"}} {
		g.take("down", 1000, 700)
		g.take("move", 1000+c.dx, 700+c.dy)
		if got := g.take("up", 1000+c.dx, 700+c.dy); got != c.want {
			t.Errorf("%d, %d: %s, want %s", c.dx, c.dy, got, c.want)
		}
	}
}

// Go through the pages like a finger does.
func TestWay(t *testing.T) {
	s, c := sample(true), (*canvas)(nil)
	c, _ = newCanvas(1440, 2560, topLeft)
	click := func(x, y int) {
		s.draw(c)
		for i := len(s.places) - 1; i >= 0; i-- {
			if s.places[i].has(x, y) {
				s.places[i].do(s)
				return
			}
		}
		t.Fatalf("nothing to touch at %d, %d on %s", x, y, s.at().page)
	}
	for _, step := range []struct {
		x, y int
		want string
	}{{2000, 500, "group"}, {300, 400, "check"}, {100, 100, "group"}, {100, 100, "home"}, {2000, 700, "device"},
		{100, 100, "home"}, {400, 800, "log"}, {100, 100, "home"}, {2000, 1250, "ask"}, {500, 400, "words"}, {100, 100, "ask"}, {500, 600, "ask"}} {
		click(step.x, step.y)
		if s.at().page != step.want {
			t.Fatalf("after %d, %d: %s, want %s", step.x, step.y, s.at().page, step.want)
		}
	}
	if s.asking.IsZero() || len(s.question) != 1 {
		t.Error("the question was not asked")
	}
}

func TestBattery(t *testing.T) {
	root := t.TempDir()
	put := func(name, text string) {
		t.Helper()
		name = filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(name), 0o755)
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("sys/class/power_supply/battery/capacity", "55\n")
	if o := readOwn(root); o.Limit != 0 || o.shown() != 55 {
		t.Errorf("without the setting: %d %d", o.Limit, o.shown())
	}
	put("tmp/battery-care", "70 half\n")
	put("data/settings/other", "")
	s := sample(false)
	s.root, s.own = root, readOwn(root)
	for _, c := range [][3]int{{70, 70, 100}, {70, 55, 76}, {70, 5, 0}, {70, 2, 0}, {70, 90, 100}, {100, 100, 100}, {60, 45, 72}} {
		if got := (Own{Limit: c[0], Battery: c[1]}).shown(); got != c[2] {
			t.Errorf("limit %d, level %d: %d, want %d", c[0], c[1], got, c[2])
		}
	}
	s.setCare(80, true)
	for _, f := range []string{"tmp/battery-care", "data/settings/battery-care"} {
		if b, _ := os.ReadFile(filepath.Join(root, f)); string(b) != "80 full\n" {
			t.Errorf("%s: %q", f, b)
		}
	}
	if s.unsaved || s.own.Limit != 80 || !s.own.Ready {
		t.Errorf("%+v", s.own)
	}
	for _, bad := range []string{"", "full", "7", "500 full", "-3 half"} {
		put("tmp/battery-care", bad)
		if o := readOwn(root); o.Limit != 70 {
			t.Errorf("%q: %d", bad, o.Limit)
		}
	}
	// The way a finger goes: This device, Battery, 80 %, stay charged
	put("tmp/battery-care", "70 half")
	s.own = readOwn(root)
	for _, turn := range []int{topLeft, 0} {
		c, _ := newCanvas(1440, 2560, turn)
		s.way = []visit{{page: "home"}, {page: "device"}}
		s.setCare(70, false)
		click := func(x, y int) {
			t.Helper()
			s.draw(c)
			for i := len(s.places) - 1; i >= 0; i-- {
				if s.places[i].has(x, y) {
					s.places[i].do(s)
					return
				}
			}
			t.Fatalf("nothing to touch at %d, %d on %s", x, y, s.at().page)
		}
		click(1100, c.h-200)
		if s.at().page != "battery" {
			t.Fatal(s.at().page)
		}
		click(c.w/2, 480)
		click(c.w-300, 810)
		if s.own.Limit != 80 || !s.own.Ready {
			t.Errorf("turned %d: %+v", turn, s.own)
		}
	}
	os.RemoveAll(filepath.Join(root, "tmp"))
	if s.setCare(60, false); !s.unsaved {
		t.Error("nobody was told that it was not saved")
	}
}

func TestAsk(t *testing.T) {
	var got struct {
		Model    string
		Messages []struct{ Role, Content string }
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Error(r.URL.Path)
		}
		json.NewDecoder(r.Body).Decode(&got)
		fmt.Fprint(w, `{"choices":[{"message":{"content":" All is well. ","reasoning_content":"hm"}}]}`)
	}))
	defer srv.Close()
	s := sample(true)
	a := &Agent{URL: srv.URL + "/v1/", Model: "m"}
	text, err := a.ask(t.Context(), "Is all well?", s.house, s.own, nil)
	if err != nil || text != "All is well." {
		t.Error(text, err)
	}
	if got.Model != "m" || len(got.Messages) != 2 || !strings.Contains(got.Messages[1].Content, "2 of 37") ||
		!strings.Contains(got.Messages[1].Content, "neither used nor charged") {
		t.Errorf("%+v", got)
	}
}

func BenchmarkHome(b *testing.B) {
	s := sample(false)
	c, _ := newCanvas(1440, 2560, topLeft)
	for b.Loop() {
		s.draw(c)
	}
}

func TestComputer(t *testing.T) {
	c, err := readComputer(strings.NewReader(`{"rows":[["Computer","A\u001b[2J` + strings.Repeat("ä", 400) + `"]],"disks_locked":true}`))
	if err != nil || !c.Locked || len(c.Rows[0][1]) > 300 || strings.Contains(c.Rows[0][1], "\x1b") || !utf8.ValidString(c.Rows[0][1]) {
		t.Errorf("%v %+v", err, c)
	}
	for _, bad := range []string{"", "{}", "[]", `{"rows":[]}`, `{"rows":[["a"` + strings.Repeat(`],["a"`, 40) + `]]}`, `{"rows":"x"}`} {
		if _, err := readComputer(strings.NewReader(bad)); err == nil {
			t.Errorf("believed %q", bad)
		}
	}
	// The keys on the screen are the ones in the book of computers
	b, err := os.ReadFile("../computers/computers.json")
	if err != nil {
		t.Fatal(err)
	}
	var book []struct {
		Maker string
		Menu  []string
	}
	if err := json.Unmarshal(b, &book); err != nil {
		t.Fatal(err)
	}
	keys := map[string]string{}
	for _, m := range book {
		keys[m.Maker] = m.Menu[0]
	}
	for _, m := range makers {
		if keys[m[0]] != m[1] {
			t.Errorf("%s: %s here, %q in the book", m[0], m[1], keys[m[0]])
		}
	}
}

// What the phone knows about itself as a plug, and what goes on to the house
func TestPlugState(t *testing.T) {
	root := t.TempDir()
	put := func(name, s string) {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if p := readPlug(root); p != (Plug{}) {
		t.Errorf("%+v", p)
	}
	put("data/plug/plug.img", "x")
	put("sys/class/udc/a/state", "configured\n")
	put("sys/class/power_supply/charger/online", "1\n")
	put("tmp/plug-off", "")
	put("tmp/plug-why", "Because.\n")
	if p := readPlug(root); p != (Plug{Ready: true, Off: true, Power: true, Why: "Because."}) {
		t.Errorf("%+v", p)
	}
	// The cable is in, but the phone uses up its battery on purpose
	put("sys/class/power_supply/charger/online", "0\n")
	if p := readPlug(root); p.Power {
		t.Error("power without a cable")
	}
	put("sys/class/power_supply/battery/charge_behaviour", "auto inhibit-charge [force-discharge]\n")
	if p := readPlug(root); !p.Power {
		t.Error("it believes to be off the cable while it only uses up its battery")
	}
	put("sys/class/power_supply/battery/charge_behaviour", "[auto] inhibit-charge force-discharge\n")
	if p := readPlug(root); p.Power {
		t.Error("power without a cable")
	}
	put("tmp/plug-alone", "") // left over
	if p := readPlug(root); p.Alone {
		t.Error("only a drive, and no plug at all")
	}
	put("tmp/plug-on", "plug0\n")
	if p := readPlug(root); !p.Heard || p.Off || !p.Alone || p.Card != "plug0" {
		t.Errorf("%+v", p)
	}
	c, err := readComputer(strings.NewReader(`{"rows":[["Computer","A\u001b[2J\u009b\u202e"]],"disks_locked":true,"more":"<script>"}`))
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(root, "computer.json")
	if err := c.tell(f); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != `{"rows":[["Computer","A [2J  "]],"disks_locked":true}` {
		t.Errorf("more than the cleaned lines goes on: %s", b)
	}
}

// The way back must be there even when the drive or the storage is gone.
func TestPlugRow(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	for _, p := range []struct {
		plug Plug
		row  bool
	}{{Plug{}, false}, {Plug{Ready: true}, true}, {Plug{Off: true}, true}, {Plug{Card: "plug0"}, true}} {
		s := sample(false)
		s.plug = Plug{}
		s.draw(c)
		without := len(s.places)
		s.plug = p.plug
		if s.draw(c); (len(s.places) > without) != p.row {
			t.Errorf("%+v: %d places, %d without", p.plug, len(s.places), without)
		}
	}
}

// What worked with a computer is kept, with the key only if it was pressed for it.
func TestLearn(t *testing.T) {
	s := sample(false)
	s.root = t.TempDir()
	s.plug, s.keys = Plug{Card: "plug0", Heard: true, Key: "F12", Taken: 2}, keying{key: "F12", at: time.Now().Add(-9 * time.Second)}
	s.mindKeys()
	c, err := readComputer(strings.NewReader(`{"rows":[["Computer","X"]],"maker":"Dell Inc.","model":"E1","bios":"A07","disks":[],"network":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	s.learn(c)
	b, err := os.ReadFile(filepath.Join(s.root, "data/learned/dell-inc-e1-a07.json"))
	if err != nil || !s.learned || !strings.Contains(string(b), `"key": "F12"`) || !strings.Contains(string(b), `"after": 9`) {
		t.Errorf("%v %s", err, b)
	}
}

// Only a whole description is kept, and one computer cannot fill the storage
func TestDescribe(t *testing.T) {
	var whole bytes.Buffer
	z := gzip.NewWriter(&whole)
	io.WriteString(z, strings.Repeat("what it is made of ", 9000))
	z.Close()
	say := whole.Bytes()
	at := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/machine" {
			t.Error(r.URL.Path)
		}
		w.Write(say)
	}))
	defer at.Close()
	dir := t.TempDir()
	c := &Computer{from: at.URL, name: "dell-e1"}
	file := filepath.Join(dir, "dell-e1.tgz")
	if err := c.describe(dir); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{say[:len(say)-9], []byte("<html>"), nil} {
		say = bad
		if err := c.describe(dir); err == nil {
			t.Errorf("kept %d bytes that are not all of it", len(bad))
		}
		if b, _ := os.ReadFile(file); !bytes.Equal(b, whole.Bytes()) {
			t.Error("the good one is gone")
		}
	}
	say = whole.Bytes()
	for i := range mostOfAll {
		os.WriteFile(filepath.Join(dir, fmt.Sprint(i, ".tgz")), nil, 0o644)
	}
	if err := (&Computer{from: at.URL, name: "one-more"}).describe(dir); err == nil {
		t.Error("the storage has no end")
	}
	if all, _ := filepath.Glob(dir + "/*.new"); len(all) > 0 {
		t.Error("left over: ", all)
	}
}

// A pulled cable must not cost the description: it is asked for until it is whole
func TestDescribeAgain(t *testing.T) {
	var whole bytes.Buffer
	z := gzip.NewWriter(&whole)
	io.WriteString(z, strings.Repeat("what it is made of ", 9000))
	z.Close()
	asked := make(chan bool, 9)
	cut := atomic.Bool{}
	cut.Store(true)
	at := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if cut.Load() {
			w.Write(whole.Bytes()[:50])
		} else {
			w.Write(whole.Bytes())
		}
		asked <- true
	}))
	defer at.Close()
	s := sample(false)
	s.root = t.TempDir()
	meet := func() {
		s.learn(&Computer{from: at.URL, raw: []byte(`{"maker":"Dell","model":"E6430","bios":"A2","rows":[["a","b"]]}`)})
	}
	file := func() bool {
		all, _ := filepath.Glob(filepath.Join(s.root, "data/learned/*.tgz"))
		return len(all) == 1
	}
	meet()
	<-asked
	time.Sleep(100 * time.Millisecond)
	if file() {
		t.Error("half a description was kept")
	}
	cut.Store(false)
	meet()
	<-asked
	for i := 0; i < 50 && s.described.Load() == nil; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !file() {
		t.Error("it was not asked for again")
	}
	meet()
	select {
	case <-asked:
		t.Error("asked for although it is there")
	case <-time.After(150 * time.Millisecond):
	}
}

func TestPlugTouch(t *testing.T) {
	var ran []string
	old := command
	defer func() { command = old }()
	done := make(chan bool, 4)
	command = func(name string, arg ...string) { ran = append(ran, name+" "+strings.Join(arg, " ")); done <- true }
	s := sample(false)
	c, _ := newCanvas(1440, 2560, topLeft)
	s.plug.Ready = true
	s.open(visit{page: "plug"})
	touch := func(x, y int) {
		s.draw(c)
		for i := len(s.places) - 1; i >= 0; i-- {
			if s.places[i].has(x, y) {
				s.places[i].do(s)
				<-done
				return
			}
		}
		t.Fatalf("nothing at %d, %d", x, y)
	}
	touch(400, c.h-200)
	if s.draw(c); len(s.places) != 1 {
		t.Error("while it changes, the button must be gone")
	}
	s.switching, s.plug.Card = time.Time{}, "plug0"
	s.draw(c)
	n := len(s.places)
	for i := range makers {
		p := s.places[n-2-len(makers)+i]
		p.do(s)
		<-done
	}
	touch(1100, c.h-200) // it is not in the menu of that computer
	if s.draw(c); len(s.places) == 0 || s.places[len(s.places)-1].x > 1000 {
		t.Error("it takes a second tap while it changes")
	}
	s.changing = time.Time{}
	s.plug.Alone = true
	touch(1100, c.h-200)
	s.changing = time.Time{}
	s.plug.Alone = false
	touch(400, c.h-200)
	// Stopped: no way back while it may still be on that computer
	s.switching, s.plug = time.Time{}, Plug{Ready: true, Off: true, Power: true}
	if s.draw(c); len(s.places) != 1 {
		t.Error("it offers to go home before it was taken off")
	}
	s.loose = true
	touch(400, c.h-200)
	want := "plug on,keys start F12 30,keys start Esc 30,keys start F12 30,keys start F9 30,keys start F12 30,keys start F12 30,plug alone,plug all,plug off,plug home"
	if got := strings.Join(ran, ","); got != want {
		t.Errorf("%s", got)
	}
}

func TestNoWrongClock(t *testing.T) {
	picture := func(now time.Time) []uint32 {
		s := sample(false)
		s.root, s.now = t.TempDir(), now
		c, _ := newCanvas(1440, 2560, topLeft)
		s.draw(c)
		return slices.Clone(c.pix)
	}
	// The picture moves a little every minute, and is in the same place after 49
	a := time.Date(1970, 1, 1, 8, 0, 0, 0, time.UTC)
	b := a.Add(49 * time.Minute)
	if !slices.Equal(picture(a), picture(b)) {
		t.Error("a clock is shown although the time is not known")
	}
	if c := time.Date(2026, 12, 28, 8, 0, 0, 0, time.UTC); slices.Equal(picture(a), picture(c)) {
		t.Error("no clock is shown although the time is known")
	}
}

// A touch belongs to the picture it began on
func TestTouchThatOutlivesItsPage(t *testing.T) {
	old := command
	defer func() { command = old }()
	asked := &Wish{Disk: "sda", Is: "250 GB hard disk", On: "Windows", answer: make(chan bool, 1)}
	for _, turn := range []int{topLeft, upright} {
		s := sample(false)
		s.plug = Plug{Ready: true, Card: "plug0", Heard: true}
		s.computer = &Computer{Locked: true}
		shut := false
		s.door = &Way{Code: "482 113", stop: func() { shut = true }, wish: asked}
		s.open(visit{page: "plug"})
		c, _ := newCanvas(1440, 2560, turn)
		find := func(say string) (x, y int) {
			s.draw(c)
			for _, p := range s.places {
				if p.say == say {
					return p.x + p.w/2, p.y + p.h/2
				}
			}
			t.Fatalf("there is no %q", say)
			return
		}
		none := func(why string) {
			select {
			case <-asked.answer:
				t.Error("an answer that nobody gave: ", why)
			default:
			}
		}
		var did []string
		command = func(name string, arg ...string) { did = append(did, name) }
		x, y := find("Home asks about a disk")
		s.hold(x, y)
		s.release(x, y)
		if s.reading != asked {
			t.Fatal("the question does not open")
		}
		s.draw(c)
		s.hold(x, y) // tapped twice
		s.release(x, y)
		none("tapped twice")
		x, y = find("Yes, erase it")
		s.hold(x, y)
		s.release(x, y)
		none("in the first second")
		s.readAt = time.Now().Add(-2 * time.Second)
		// It is silent for a moment, and a finger is on the way to something else
		for _, say := range []string{"Yes, erase it", "No, leave it"} {
			x, y = find(say)
			keep := s.computer
			s.computer = nil
			s.draw(c)
			s.hold(x, y)
			s.computer = keep
			s.draw(c)
			s.release(x, y)
			none("the page came under the finger")
		}
		x, y = find("Yes, erase it")
		s.hold(x, y)
		s.release(x, y)
		if yes := <-asked.answer; !yes {
			t.Error("yes means no")
		}
		s.door.wish = nil // the answer has gone out, and the finger comes down once more
		s.draw(c)
		s.hold(x, y)
		s.release(x, y)
		if len(did) > 0 || shut {
			t.Error("the second tap does ", did, shut)
		}
	}
}
