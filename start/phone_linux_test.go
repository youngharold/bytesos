// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bufio"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestPhoneForReal is the whole program on the virtual phone, see tools/virtual-pc.py in Second Shift.
// Its screen is a file, so that somebody can look at it afterwards. A word on the input is a tap on the
// place where that stands on the screen, with _ for a space. What the page says comes out.
func TestPhoneForReal(t *testing.T) {
	root := os.Getenv("PHONE")
	if root == "" {
		t.Skip("no PHONE")
	}
	const w, h = 1440, 2560
	f, err := os.Create(filepath.Join(root, "tmp/panel"))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := newCanvas(w, h, topLeft)
	mine, err := newCanvas(w, h, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	house := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("{}")) }))
	defer house.Close()
	s := newScreen(root, Config{Name: "Phone", House: house.URL, Rest: 600})
	loop, touches, taps := s.later(), make(chan finger), make(chan string)
	go run(s, &panel{f: f, w: w, h: h, step: w, old: make([]uint32, w*h)}, c, touches, nil, nil)
	go func() {
		for l := bufio.NewScanner(os.Stdin); l.Scan(); {
			taps <- l.Text()
		}
		close(taps)
	}()
	// where is this word? Only what can be touched there counts
	where := func(s *Screen, what string) *finger {
		var all [][2]int
		mine.heard = func(t string, x, y int) {
			if strings.Contains(t, what) {
				all = append(all, [2]int{x + 4, y - 8})
			}
		}
		s.draw(mine)
		mine.heard = nil
		for _, a := range all {
			for _, p := range s.places {
				if r, x, y := p.rect, a[0], a[1]; x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h {
					i := mine.base + x*mine.sx + y*mine.sy
					return &finger{x: i % w, y: i / w}
				}
			}
		}
		return nil
	}
	for began, was := time.Now(), ""; ; {
		said := make(chan string, 1)
		loop <- func(s *Screen) { said <- newWords(s, mine) }
		if now := <-said; now != was {
			fmt.Printf("%.1f s: %s\n", time.Since(began).Seconds(), now)
			was = now
		}
		select {
		case l, ok := <-taps:
			if !ok {
				return
			}
			for _, what := range strings.Fields(l) {
				at := make(chan *finger, 1)
				loop <- func(s *Screen) { at <- where(s, strings.ReplaceAll(what, "_", " ")) }
				p := <-at
				if p == nil {
					fmt.Println("nobody can tap", what)
					break
				}
				touches <- finger{kind: "down", x: p.x, y: p.y}
				time.Sleep(70 * time.Millisecond)
				touches <- finger{kind: "up", x: p.x, y: p.y}
				time.Sleep(150 * time.Millisecond)
			}
		case <-time.After(300 * time.Millisecond):
		}
	}
}
