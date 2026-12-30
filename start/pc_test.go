// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func sampleLook() Look {
	return Look{Name: "Dell Inc. OptiPlex 755", Done: true, Safe: true, Clock: true, Asks: true, Own: true, Works: []string{"model"},
		Rows: [][2]string{{"Computer", "Dell Inc. OptiPlex 755"}, {"Processor", "Intel Core 2 Duo E8400, 2 cores"}, {"Memory", "3.8 GB"},
			{"Disk", "Samsung HD161HJ, 160 GB, locked"}, {"Network", "connected by cable"}, {"Graphics", "Intel Q35"}, {"Start", "the old way (BIOS)"}},
		Notes: []Remark{{Text: "Every disk is locked. Nothing on them can change."}, {Text: "Home can reach this computer.", Loud: true}}}
}

func pcScreen(page string) *Screen {
	s := newPC(make(chan Order, 3))
	s.now = time.Date(2026, 12, 28, 21, 36, 0, 0, time.UTC)
	s.pc.look = sampleLook()
	if page != "home" {
		s.open(visit{page: page})
	}
	return s
}

// screens that ordinary computers have
var sizes = [][2]int{{640, 480}, {1024, 768}, {1280, 1024}, {1366, 768}, {1920, 1080}, {1200, 1920}}

func paper(w, h, bits int) (*glass, []byte) { return paperTurned(w, h, bits, upright) }

func paperTurned(w, h, bits, turn int) (*glass, []byte) {
	g := &glass{w: w, h: h, turn: turn, size: bits / 8, step: w*bits/8 + 64, lay: [3][2]int{{16, 8}, {8, 8}, {0, 8}}}
	if bits == 16 {
		g.lay = [3][2]int{{11, 5}, {5, 6}, {0, 5}}
	}
	mem := make([]byte, g.step*h)
	g.put = func(b []byte, at int64) error {
		if at < 0 || int(at)+len(b) > len(mem) || int(at)%g.step+len(b) > w*g.size {
			return fmt.Errorf("outside: %d bytes at %d", len(b), at)
		}
		copy(mem[at:], b)
		return nil
	}
	g.ready()
	return g, mem
}

func (g *glass) picture(mem []byte) *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, g.w, g.h))
	for y := range g.h {
		for x := range g.w {
			v := uint32(0)
			for i := range g.size {
				v |= uint32(mem[y*g.step+x*g.size+i]) << (8 * i)
			}
			i := y*m.Stride + 4*x
			for k, l := range g.lay {
				m.Pix[i+k] = uint8(v >> l[0] << (8 - l[1]))
			}
			m.Pix[i+3] = 255
		}
	}
	return m
}

// Every page on every size of screen, with all ways to keep a colour. With
// PICTURES set, they are kept.
func TestComputerPages(t *testing.T) {
	for i, size := range sizes {
		g, mem := paper(size[0], size[1], []int{16, 24, 32}[i%3])
		c, err := newCanvas(g.sw, g.sh, upright)
		if err != nil {
			t.Fatal(err)
		}
		for _, page := range []string{"home", "first", "meeting", "computer", "code", "off", "busy", "ask", "typing", "words", "answer", "offer", "offers", "waits", "all", "tall"} {
			s := pcScreen(map[string]string{"first": "home", "meeting": "home", "busy": "off", "typing": "ask", "answer": "ask", "offer": "ask", "offers": "ask", "waits": "ask", "all": "home", "tall": "off"}[page])
			switch page {
			case "home", "computer", "code", "off", "ask", "words":
				s = pcScreen(page)
			case "first":
				s.pc.look = Look{Name: "Dell Inc. OptiPlex 755", Safe: true}
			case "all": // everything that a computer from a stick with an AI can offer
				s.pc.look = Look{Name: "Dell Inc. OptiPlex 755", Done: true, Safe: true, Rows: sampleLook().Rows, Brain: "It needs 600 MB of memory", Wakes: true, Windows: true, Room: true, Air: true, Open: true, Strong: "qwen4-35b at home", Works: []string{"clock"}}
			case "offer", "offers", "waits":
				l := &s.pc.look
				l.Windows, l.Open, l.Doing, l.Code, s.pc.keys, s.pc.focus = true, true, "", "", true, 1
				s.asked, s.by = "Nothing may get lost, and why does it take ten minutes until I see the desktop?", "this computer"
				if s.pc.offers, s.pc.sure = l.offers([]float64{0.1, 0.9, 0, 0, 0, 0, 0, 0, 0}); page != "offer" {
					s.pc.offers, s.pc.sure = l.offers([]float64{0.4, 0.35, 0, 0, 0, 0, 0, 0, 0.25})
					s.answer = strings.Repeat("This computer has 3.8 GB of memory. ", 12)
				}
				if page == "waits" {
					s.answer, s.asking = "", s.now.Add(-7*time.Second)
				}
			case "busy":
				s.pc.look.Doing = "Samsung HD161HJ"
			case "tall":
				s.pc.look.Tall, s.pc.look.Rises = true, true
			case "typing":
				s.typed, s.pc.keys = strings.Repeat("Why is this computer so slow today ", 4), true
			case "answer":
				s.asked, s.answer, s.by = "How much memory does it have?", strings.Repeat("This computer has 3.8 GB of memory. ", 12), "this computer"
			}
			if page == "code" || page == "meeting" {
				s.pc.look.Code, s.pc.look.Who = "428 913", "phone"
			}
			s.draw(c)
			for _, p := range s.places {
				if page == "all" && p.h < 120 && c.h < c.w {
					t.Errorf("%v: a row of the list has only %d", size, p.h)
				}
				if p.w < 100 || p.h < 80 || p.x+p.w > c.w+40 || p.y+p.h > c.h+1 || p.x < 0 || p.y < 0 {
					t.Errorf("%v %s: a place to press at %v", size, page, p.rect)
				}
			}
			if err := g.show(c.pix); err != nil {
				t.Fatal(err)
			}
			if err := g.point(g.w/2, g.h/2, page == "off"); err != nil {
				t.Fatal(err)
			}
			if dir := os.Getenv("PICTURES"); dir != "" {
				var b bytes.Buffer
				png.Encode(&b, g.picture(mem))
				os.WriteFile(filepath.Join(dir, fmt.Sprintf("pc-%d-%s.png", size[0], page)), b.Bytes(), 0o644)
			}
		}
	}
}

// What is on the glass after many small changes must be the same as after one large one.
func TestGlassKeepsUp(t *testing.T) {
	g, mem := paper(1366, 768, 32)
	c, _ := newCanvas(g.sw, g.sh, upright)
	for i, page := range []string{"home", "off", "computer", "ask", "home"} {
		pcScreen(page).draw(c)
		if err := g.show(c.pix); err != nil {
			t.Fatal(err)
		}
		for _, p := range [][2]int{{0, 0}, {5, 5}, {1365, 767}, {-9, 9000}, {700, 300}} {
			if err := g.point(p[0]+i, p[1], true); err != nil {
				t.Fatal(err)
			}
		}
		if err := g.point(0, 0, false); err != nil {
			t.Fatal(err)
		}
		all, whole := paper(1366, 768, 32)
		all.show(c.pix)
		if !bytes.Equal(mem, whole) {
			t.Fatal(page, "looks different after small changes")
		}
	}
}

// The screen of a tablet is built in on its side. Whoever holds it right has to see
// the same as on a computer, to the last point, and mouse and finger mean the same.
func TestTurnedGlass(t *testing.T) {
	even, mem := paper(1280, 800, 32)
	flat, _ := newCanvas(even.sw, even.sh, even.turn)
	for quarter := range 5 {
		w, h, turn := 1280, 800, quarters(quarter)
		g := &glass{turn: turn}
		if g.lies() {
			w, h = h, w
		}
		g, own := paperTurned(w, h, 32, turn)
		c, _ := newCanvas(g.sw, g.sh, g.turn)
		if c.w != 2560 || c.h != 1600 || g.wide() != 1280 {
			t.Fatal(quarter, c.w, c.h, g.wide())
		}
		// where a point of the picture lies on this screen
		on := func(x, y int) (int, int) {
			switch quarter {
			case 1: // the letters' top is on the right
				return 799 - y, x
			case 2:
				return 1279 - x, 799 - y
			case 3:
				return y, 1279 - x
			}
			return x, y
		}
		for _, page := range []string{"home", "off", "ask"} {
			pcScreen(page).draw(flat)
			pcScreen(page).draw(c)
			for _, p := range [][2]int{{640, 400}, {0, 0}, {1279, 799}, {3, 795}, {1270, 2}} {
				if err := errors.Join(even.show(flat.pix), even.point(p[0], p[1], true), g.show(c.pix)); err != nil {
					t.Fatal(err)
				}
				x, y := on(p[0], p[1])
				if err := g.point(x, y, true); err != nil {
					t.Fatal(err)
				}
				for _, m := range []move{{dx: 9, dy: 4}, {dx: -2, dy: -30}, {}} { // the hand moves the same way
					if err := errors.Join(even.push(m), g.push(m)); err != nil {
						t.Fatal(err)
					}
				}
				a, b := even.picture(mem), g.picture(own)
				for y := range 800 {
					for x := range 1280 {
						if px, py := on(x, y); a.RGBAAt(x, y) != b.RGBAAt(px, py) {
							t.Fatalf("turned by %d, %s, arrow at %v: other colours at %d, %d", quarter, page, p, x, y)
						}
					}
				}
				ax, ay := flat.seen(even.spot())
				bx, by := c.seen(g.spot())
				if abs(ax-bx) > 1 || abs(ay-by) > 1 {
					t.Errorf("turned by %d: the arrow points at %d, %d, not at %d, %d", quarter, bx, by, ax, ay)
				}
			}
		}
	}
}

// Only a screen that can lie on its side offers to turn the picture
func TestTurnThePicture(t *testing.T) {
	c, _ := newCanvas(1440, 2304, upright)
	for _, tall := range []bool{true, false} {
		s := pcScreen("off")
		s.pc.look.Tall = tall
		s.draw(c)
		if n := len(s.places); n != 4 && !tall || n != 5 && tall {
			t.Fatal(tall, n)
		}
		if tall {
			r := s.places[4].rect
			t.Log("it is at", r)
			s.hold(r.x+99, r.y+99)
			s.release(r.x+99, r.y+99)
		} else {
			s.stroke("t")
		}
		select {
		case o := <-s.pc.orders:
			if !tall || o.Do != "turn" {
				t.Error(tall, o)
			}
		default:
			if tall {
				t.Error("nothing happens")
			}
		}
	}
	s := pcScreen("home")
	s.pc.look.Tall = true
	s.draw(c)
	if s.stroke("t"); len(s.pc.orders) != 1 {
		t.Error("the letter does nothing")
	}
}

func TestStrokes(t *testing.T) {
	for in, want := range map[string]string{"\x1b[A": "up", "\x1b[B\r": "down enter", "a\tb": "a down b", "\x1b": "back", "\x1b[15~": "", "\x7f": "erase",
		"é!": "é !", "\x01\x02": "", "\xff": ""} {
		if got := strings.Join(strokes([]byte(in)), " "); got != want {
			t.Errorf("%q: %q, not %q", in, got, want)
		}
	}
}

func TestMouse(t *testing.T) {
	var m mouse
	got := m.read([]byte{0x00, 0x09, 5, 0})    // the first byte is what was left of an older move
	got = append(got, m.read([]byte{0x38})...) // one move in two parts
	got = append(got, m.read([]byte{0xfe, 0xff})...)
	if want := []move{{5, 0, true}, {-2, 1, false}}; !slices.Equal(got, want) {
		t.Error(got, want)
	}
	for _, d := range []int{1, 3, 20, 127} {
		if far(d, 1920) < d || far(-d, 1920) != -far(d, 1920) {
			t.Error(d, far(d, 1920), far(-d, 1920))
		}
	}
}

func TestStrangeScreens(t *testing.T) {
	for _, x := range []struct {
		g    glass
		bits int
	}{{glass{w: 720, h: 400, step: 90, size: 0}, 4}, {glass{w: 0, h: 0}, 32}, {glass{w: 800, h: 600, step: 800, size: 4, lay: [3][2]int{{16, 8}, {8, 8}, {0, 8}}}, 32},
		{glass{w: 7680, h: 4320, step: 30720, size: 4, lay: [3][2]int{{16, 8}, {8, 8}, {0, 8}}}, 32},
		{glass{w: 800, h: 600, step: 3200, size: 4, lay: [3][2]int{{30, 8}, {8, 8}, {0, 8}}}, 32}} {
		if x.g.fits(x.bits) == nil {
			t.Error("accepted", x)
		}
	}
}

// The whole program with a pretended first program, by keyboard and by mouse.
func TestStartOnComputer(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "pc")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	l, err := net.Listen("unix", dir+"/s")
	if err != nil {
		t.Fatal(err)
	}
	was := models
	defer func() { models = was }()
	g, _ := paper(800, 600, 32)
	c, _ := newCanvas(g.sw, g.sh, upright)
	in, orders, answers, mice, ended := make(chan told), make(chan Order, 8), make(chan *http.Response, 1), make(chan move), make(chan error, 1)
	models = &http.Client{Transport: wire{orders, answers}}
	go serve(l, in, orders, answers)
	over := make(chan error, 1)
	go func() { over <- pcRun(g, c, mice, in, orders, ended) }()
	h := &http.Client{Timeout: 20 * time.Second, Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return net.Dial("unix", dir+"/s") }}}
	put := func(path string, b []byte) {
		t.Helper()
		r, _ := http.NewRequest("PUT", "http://x"+path, bytes.NewReader(b))
		a, err := h.Do(r)
		if err != nil || a.StatusCode != 200 {
			t.Fatal(path, a, err)
		}
		a.Body.Close()
	}
	next := func() (o Order) {
		t.Helper()
		a, err := h.Get("http://x/order")
		if err != nil {
			t.Fatal(err)
		}
		defer a.Body.Close()
		json.NewDecoder(a.Body).Decode(&o)
		return
	}
	look := sampleLook()
	look.Windows = true
	b, _ := json.Marshal(look)
	put("/look", b)
	put("/keys", []byte("l"))
	if o := next(); o.Do != "look" {
		t.Error("L:", o)
	}
	letters := func(p map[string]float64) []byte { // as llama.cpp answers
		var top []map[string]any
		for k, v := range p {
			top = append(top, map[string]any{"token": k, "logprob": math.Log(v)})
		}
		b, _ := json.Marshal(map[string]any{"completion_probabilities": []any{map[string]any{"top_logprobs": top}}})
		return b
	}
	put("/keys", []byte("a")) // while somebody types, the model reads the list
	o := next()
	if o.Do != "recall" || string(o.Body) != `{"filename":"wishes.state"}` {
		t.Errorf("warm: %s %s", o.Do, o.Body)
	}
	put("/keys", []byte("How old is it?\r"))
	put("/answer?status=404", nil) // it has not come along
	if o = next(); o.Do != "wish" || !strings.Contains(string(o.Body), `=\u003e I\n =\u003e"`) {
		t.Errorf("warm: %s %s", o.Do, o.Body)
	}
	put("/answer?status=200", letters(map[string]float64{" A": 1})) // and nobody hears of that
	o = next()
	if o.Do != "wish" || !strings.Contains(string(o.Body), `How old is it? =\u003e"`) || strings.Contains(string(o.Body), "3.8 GB") {
		t.Errorf("wish: %s %s", o.Do, o.Body)
	}
	put("/answer?status=200", letters(map[string]float64{" I": 0.8, " A": 0.1, "x": 0.1}))
	o = next()
	if o.Do != "ask" || !strings.Contains(string(o.Body), "How old is it?") || !strings.Contains(string(o.Body), "3.8 GB") {
		t.Errorf("ask: %s %s", o.Do, o.Body)
	}
	from, words := io.Pipe() // word by word, and the first ones are there before the last
	r, _ := http.NewRequest("PUT", "http://x/answer?status=200", from)
	came := make(chan error, 1)
	go func() {
		a, err := h.Do(r)
		if err == nil {
			a.Body.Close()
		}
		came <- err
	}()
	io.WriteString(words, piece("It is"))
	select {
	case err := <-came:
		t.Error("it ended after the first word: ", err)
	case <-time.After(300 * time.Millisecond):
	}
	io.WriteString(words, piece(" from 2008.")+atEnd)
	words.Close()
	if err := <-came; err != nil {
		t.Error(err)
	}
	time.Sleep(200 * time.Millisecond)
	put("/keys", []byte("\r")) // too early, nobody has read the answer yet
	time.Sleep(1100 * time.Millisecond)
	put("/keys", []byte("\rnothing may get lost =>\r")) // the first one is "Ask something else"
	if o := next(); o.Do != "wish" || !strings.Contains(string(o.Body), `nothing may get lost =\u003e"`) {
		t.Errorf("wish: %s %s", o.Do, o.Body)
	}
	put("/answer?status=200", letters(map[string]float64{" B": 0.9, " I": 0.1}))
	time.Sleep(200 * time.Millisecond)
	put("/keys", []byte("\r")) // too early, it was meant for the question
	time.Sleep(1100 * time.Millisecond)
	put("/keys", []byte("\r"))
	if o := next(); o.Do != "files" { // and the model was not asked for words
		t.Errorf("the offer: %s %s", o.Do, o.Body)
	}
	put("/keys", []byte("\x1b"))
	time.Sleep(600 * time.Millisecond)
	mice <- move{dx: -127, dy: 127}
	for range 30 { // into the corner, and then to the last row on the right
		mice <- move{dx: 127, dy: 127}
	}
	mice <- move{dx: -40, dy: -20}
	mice <- move{left: true}
	mice <- move{}
	for _, k := range []string{"down", "up"} { // the second tap of two quick ones, "Switch off" lies there now
		put("/touch", []byte(`{"kind":"`+k+`","x":32768,"y":13200}`))
	}
	time.Sleep(800 * time.Millisecond) // so soon after another key it would be part of a word
	put("/keys", []byte("r"))
	if o := next(); o.Do != "restart" {
		t.Error("R:", o)
	}
	// A finger on "Switch off", which is on this page now. One that got lost presses nothing
	for _, k := range []string{"down", "lost", "up", "down", "up"} {
		put("/touch", []byte(`{"kind":"`+k+`","x":32768,"y":13200}`))
	}
	if o := next(); o.Do != "off" || len(orders) > 0 {
		t.Error("a finger:", o, len(orders))
	}
	for _, bad := range []string{`{"kind":"down","x":65536}`, `{"kind":"down","y":-1}`, "x"} {
		r, _ := http.NewRequest("PUT", "http://x/touch", strings.NewReader(bad))
		if a, err := h.Do(r); err != nil || a.StatusCode != 400 {
			t.Error(bad, a, err)
		}
	}
	// The code comes by itself, whatever is on the screen, and never goes to the model
	look.Code, look.Who = "428 913", "home"
	look.Notes = append(look.Notes, Remark{"The code is 428 913", true})
	if strings.Contains(look.facts(), "428") {
		t.Error("the model gets the code")
	}
	b, _ = json.Marshal(look)
	put("/look", b)
	ended <- io.EOF
	if err := <-over; err != io.EOF {
		t.Error(err)
	}
}

// A letter that belongs to a question must not switch the computer off.
func TestLettersInAWord(t *testing.T) {
	s := pcScreen("ask")
	c, _ := newCanvas(2560, 1440, upright)
	press := func(after time.Duration, keys ...string) {
		s.now = s.now.Add(after)
		for _, k := range keys {
			s.draw(c)
			s.stroke(k)
		}
	}
	none := func(what string) {
		t.Helper()
		if n := len(s.pc.orders); n != 0 {
			t.Fatal(what, "gives", n, "orders: ", <-s.pc.orders)
		}
	}
	press(time.Second, "h", "i", "enter", "s", "o")
	press(time.Second, "o")
	none("typing on after Enter")
	if s.asked != "hi" {
		t.Error("asked:", s.asked)
	}
	s.asking, s.answer = time.Time{}, "Hello."
	press(time.Second, "r")
	none("a letter under an answer")
	s.way = []visit{{page: "home"}}
	press(time.Second, "n", "o")
	press(300*time.Millisecond, "r")
	none("a word on the first page")
	s.pc.deaf = s.now.Add(2 * time.Second)
	press(time.Second, "o", "enter")
	if none("a page that came by itself"); len(s.way) != 1 {
		t.Error("Enter has opened", s.at())
	}
	press(2*time.Second, "O")
	if len(s.pc.orders) != 1 || (<-s.pc.orders).Do != "off" {
		t.Error("O alone must switch it off")
	}
	for range 20 {
		s.pc.want("look")
	}
	s.pc.want("off")
	last := Order{}
	for len(s.pc.orders) > 0 {
		last = <-s.pc.orders
	}
	if last.Do != "off" {
		t.Error("off was lost")
	}
}

func TestCut(t *testing.T) {
	c, _ := newCanvas(2560, 1440, upright)
	long := strings.Repeat("A long answer, with words. ", 40000)
	began := time.Now()
	for _, w := range []int{0, 10, 500, 2000} {
		got := c.cut("title", long, w)
		if w >= 500 && (c.width("title", got) > w || c.width("title", got) < w-120) || !strings.HasSuffix(got, "…") {
			t.Error(w, c.width("title", got), got)
		}
	}
	if d := time.Since(began); d > 3*time.Second {
		t.Error("it took", d)
	}
}

func TestOffByMouse(t *testing.T) {
	s := pcScreen("home")
	c, _ := newCanvas(2560, 1440, upright)
	s.draw(c)
	press := func(n int) {
		p := s.places[n]
		s.hold(p.x+p.w/2, p.y+p.h/2)
		s.release(p.x+p.w/2, p.y+p.h/2)
		s.draw(c)
	}
	press(len(s.places) - 1)
	if s.at().page != "off" || len(s.pc.orders) != 0 {
		t.Fatal("one press must not switch it off:", s.at(), len(s.pc.orders))
	}
	press(1)
	if len(s.pc.orders) != 1 || (<-s.pc.orders).Do != "off" || s.at().page != "home" {
		t.Error("it stays on")
	}
	s.pc.look.Doing = "a disk"
	s.open(visit{page: "off"})
	s.draw(c)
	if len(s.places) != 1 { // only the way back
		t.Error("it can be switched off while a disk is written", s.places)
	}
}

func TestOffers(t *testing.T) {
	l := sampleLook()
	l.Done, l.Windows, l.Room, l.Air, l.Open, l.Strong, l.Doing, l.Code = true, true, true, true, true, "", "", ""
	names := func(l Look, much ...float64) string {
		all, sure := l.offers(much)
		s := ""
		for _, d := range all {
			s += d.do + " "
		}
		if sure {
			s += "sure"
		}
		return s
	}
	for want, much := range map[string][]float64{
		"check sure":    {0.9, 0.1, 0, 0, 0, 0, 0, 0, 0},
		"files check ":  {0.3, 0.4, 0.2, 0, 0, 0, 0, 0, 0.1},
		"wifi ":         {0, 0, 0.3, 0, 0, 0, 0, 0, 0.7},
		"":              {0.1, 0.1, 0, 0, 0, 0, 0, 0, 0.8},
		"off sure":      {0, 0, 0, 0, 0, 0, 0.95, 0.05, 0},
		"install home ": {0, 0, 0, 0.5, 0.4, 0, 0, 0, 0.1},
		"key sure":      {0, 0, 0, 0, 0, 1, 0, 0, 0},
	} {
		if got := names(l, much...); got != want {
			t.Errorf("%v: %q instead of %q", much, got, want)
		}
	}
	if names(l) != "" {
		t.Error("without the model there is no offer")
	}
	l.Strong = "Claude"
	if got := names(l, 0, 0, 0, 0, 0, 1, 0, 0, 0); got != "strong sure" {
		t.Error(got)
	}
	l.Doing = "sda" // now only the stronger AI is left
	for i := range wishes {
		much := make([]float64, len(wishes))
		much[i] = 1
		if got := names(l, much...); got != "" && got != "strong sure" {
			t.Errorf("while a disk is written: %q", got)
		}
	}
	l.Doing, l.Windows, l.Room, l.Air, l.Open = "", false, false, false, false
	if got := names(l, 0.8, 0.2, 0, 0, 0, 0, 0, 0, 0); got != "" {
		t.Errorf("without a Windows: %q", got)
	}
}

// Enter is a yes only when somebody has seen the offer and means it.
func TestEnterIsNoYes(t *testing.T) {
	c, _ := newCanvas(2560, 1440, upright)
	var s *Screen
	press := func(after time.Duration, keys ...string) {
		s.now = s.now.Add(after)
		for _, k := range keys {
			s.draw(c)
			s.stroke(k)
			s.draw(c)
		}
	}
	offer := func(do string) {
		s = pcScreen("ask")
		s.pc.look.Windows = true
		much := make([]float64, len(wishes))
		much[slices.Index(wishes, do)] = 1
		s.asked, s.pc.focus, s.pc.keys = "something", 1, true
		s.pc.offers, s.pc.sure = s.pc.look.offers(much)
	}
	none := func(what string) {
		t.Helper()
		if len(s.pc.orders) != 0 {
			t.Error(what, "gives", <-s.pc.orders)
		}
	}
	offer("files")
	if press(time.Second, "enter"); len(s.pc.orders) != 1 || (<-s.pc.orders).Do != "files" {
		t.Error("Enter on an offer")
	}
	offer("files")
	press(time.Second, "n", "o", "w")
	if none("typing on"); s.typed != "now" || s.asked != "" || len(s.pc.offers) != 0 {
		t.Errorf("a letter begins a new question: %q %q", s.typed, s.asked)
	}
	if press(5*time.Second, "enter"); s.asked != "now" || len(s.question) != 1 {
		t.Error("and Enter asks it")
	}
	none("Enter after a new question")
	for _, k := range []string{"enter", "x", "erase", "enter"} { // it still thinks
		press(1200*time.Millisecond, k)
	}
	press(900*time.Millisecond, "o", "r")
	if none("typing while it thinks"); s.at().page != "ask" || s.asked != "now" {
		t.Error("it is still the same question:", s.at().page, s.asked)
	}
	press(2*time.Second, "back")
	s.pc.offers, s.pc.sure = s.pc.look.offers(func() []float64 { // the offer comes when nobody is there
		much := make([]float64, len(wishes))
		much[slices.Index(wishes, "files")] = 1
		return much
	}())
	s.asking = time.Time{}
	if press(time.Second, "a", "enter"); len(s.pc.offers) != 1 || s.asked != "now" {
		t.Error("then it waits:", s.pc.offers, s.asked)
	}
	none("Enter on a page that has just come")
	if press(time.Second, "down", "enter"); len(s.pc.orders) != 1 || (<-s.pc.orders).Do != "files" {
		t.Error("the frame comes with an arrow key")
	}
	press(time.Second, "enter")
	none("a second Enter on an offer")
	offer("files")
	s.pc.deaf = s.now.Add(2 * time.Second)
	press(1500*time.Millisecond, "t")
	press(700*time.Millisecond, "o", "enter")
	press(1200*time.Millisecond, "enter")
	if none("an offer while somebody writes"); len(s.pc.offers) != 1 {
		t.Error("the offer is still there to be read")
	}
	offer("files")
	s.pc.keys = false // the mouse was used
	press(time.Second, "enter")
	none("Enter without a frame")
	if press(time.Second, "enter"); len(s.pc.orders) != 1 || (<-s.pc.orders).Do != "files" {
		t.Error("then the frame is there")
	}
	// A code takes over while somebody writes
	s = pcScreen("code")
	s.pc.look.Code, s.pc.deaf, s.pc.keys = "123456", s.now.Add(2*time.Second), true
	for _, k := range "for our photos or more" {
		press(300*time.Millisecond, string(k))
	}
	press(5*time.Second, "o", "r")
	none("a letter on a page with a code")
	s = pcScreen("home")
	s.pc.deaf, s.pc.last = s.now.Add(time.Second), s.now
	for range 9 {
		press(900*time.Millisecond, "o")
	}
	none("writing on when the code is gone")
	s.pc.deaf = s.now.Add(2 * time.Second)
	if until := s.pc.deaf; true {
		if press(300*time.Millisecond, "x"); s.pc.deaf.Before(until) {
			t.Error("a letter makes the pause shorter")
		}
	}
	if press(2*time.Second, "o"); len(s.pc.orders) != 1 || (<-s.pc.orders).Do != "off" {
		t.Error("later the letters work again")
	}
	// Half a question does not hide the frame of another page
	s = pcScreen("home")
	frame := func() (n int) {
		s.draw(c)
		for _, p := range c.pix {
			if p == 0xff<<24|uint32(accent.r)<<16|uint32(accent.g)<<8|uint32(accent.b) {
				n++
			}
		}
		return
	}
	s.pc.keys = true
	with := frame()
	if s.typed = "half a ques"; frame() != with {
		t.Error("the frame is gone")
	}
	offer("off")
	s.draw(c)
	s.hold(s.places[1].x+9, s.places[1].y+9)
	s.release(s.places[1].x+9, s.places[1].y+9)
	if s.pc.focus = s.chosen(); s.at().page != "off" || s.pc.focus != 0 {
		t.Error("the same with the mouse:", s.at().page, s.pc.focus)
	}
	offer("off")
	if press(time.Second, "enter"); s.at().page != "off" || s.pc.focus != 0 {
		t.Error("switching off has a page of its own:", s.at().page, s.pc.focus)
	}
	press(time.Second, "enter")
	none("a second Enter")
	offer("files")
	press(time.Second, "back")
	press(time.Second, "a")
	if len(s.pc.offers) != 0 || s.asked != "" {
		t.Error("an old offer is still there")
	}
	offer("files")
	s.pc.look.Doing = "sda"
	press(time.Second, "enter")
	none("an offer that cannot be done any more")
}
