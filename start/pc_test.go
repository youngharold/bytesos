// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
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

func paper(w, h, bits int) (*glass, []byte) {
	g := &glass{w: w, h: h, size: bits / 8, step: w*bits/8 + 64, lay: [3][2]int{{16, 8}, {8, 8}, {0, 8}}}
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
		for _, page := range []string{"home", "first", "meeting", "computer", "code", "off", "busy", "ask", "typing", "answer", "all"} {
			s := pcScreen(map[string]string{"first": "home", "meeting": "home", "busy": "off", "typing": "ask", "answer": "ask", "all": "home"}[page])
			switch page {
			case "home", "computer", "code", "off", "ask":
				s = pcScreen(page)
			case "first":
				s.pc.look = Look{Name: "Dell Inc. OptiPlex 755", Safe: true}
			case "all": // everything that a computer from a stick with an AI can offer
				s.pc.look = Look{Name: "Dell Inc. OptiPlex 755", Done: true, Safe: true, Rows: sampleLook().Rows, Brain: "It needs 600 MB of memory", Wakes: true, Windows: true, Room: true, Air: true, Open: true, Strong: "qwen4-35b at home", Works: []string{"clock"}}
			case "busy":
				s.pc.look.Doing = "Samsung HD161HJ"
			case "typing":
				s.pc.typed, s.pc.keys = strings.Repeat("Why is this computer so slow today ", 4), true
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
	b, _ := json.Marshal(look)
	put("/look", b)
	put("/keys", []byte("l"))
	if o := next(); o.Do != "look" {
		t.Error("L:", o)
	}
	put("/keys", []byte("aHow old is it?\r"))
	o := next()
	if o.Do != "ask" || !strings.Contains(string(o.Body), "How old is it?") || !strings.Contains(string(o.Body), "3.8 GB") {
		t.Errorf("ask: %s %s", o.Do, o.Body)
	}
	put("/answer?status=200", []byte(`{"choices":[{"message":{"content":"It is from 2008."}}]}`))
	put("/keys", []byte("\x1b")) // back
	mice <- move{dx: -127, dy: 127}
	for range 30 { // into the corner, and then to the last row on the right
		mice <- move{dx: 127, dy: 127}
	}
	mice <- move{dx: -40, dy: -20}
	mice <- move{left: true}
	mice <- move{}
	time.Sleep(800 * time.Millisecond) // so soon after another key it would be part of a word
	put("/keys", []byte("r"))
	if o := next(); o.Do != "restart" {
		t.Error("R:", o)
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
