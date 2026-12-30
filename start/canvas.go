// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"
)

// The letters: one grey picture and the place of each letter in it, made by
// tools/make-letters.swift from the font Inter (SIL Open Font License 1.1).
//
//go:embed letters.png
var letterPicture []byte

//go:embed letters.json
var letterPlaces []byte

// x, y, width, height, left, top, and the step to the next letter in 1/64
type glyph [7]int

type letters struct {
	grey   *image.Gray
	styles map[string]map[rune]glyph
}

var loadLetters = sync.OnceValues(func() (*letters, error) {
	p, err := png.Decode(bytes.NewReader(letterPicture))
	if err != nil {
		return nil, err
	}
	g, ok := p.(*image.Gray)
	if !ok {
		return nil, fmt.Errorf("the letters are not a grey picture")
	}
	var places map[string]map[string]glyph
	if err := json.Unmarshal(letterPlaces, &places); err != nil {
		return nil, err
	}
	l := &letters{g, map[string]map[rune]glyph{}}
	for style, m := range places {
		l.styles[style] = map[rune]glyph{}
		for s, g := range m {
			r, _ := utf8.DecodeRuneInString(s)
			l.styles[style][r] = g
		}
	}
	return l, nil
})

// Which way the device is held: how its own top points for the one who looks.
const (
	upright = iota
	topLeft
	topRight
	topDown
)

type rgb struct{ r, g, b uint8 }

type rect struct{ x, y, w, h int }

func (r rect) has(x, y int) bool { return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h }

// canvas is drawn in the way it is looked at, w wide and h high, but kept in
// the way the screen wants it. So nothing has to be turned afterwards.
type canvas struct {
	*letters
	w, h   int
	pix    []uint32 // 0xffRRGGBB, line by line as the screen has them
	nw, nh int      // the screen's own size
	base   int      // the point at 0, 0
	sx, sy int      // the steps to the right and down
	turn   int
	tiles  []uint8                // which squares of the screen something was drawn on, line by line
	dx, dy int                    // everything moves by this much, so that nothing burns in
	dim    float64                // 1 is full
	heard  func(string, int, int) // for the tests: every line that is written, and where
}

func newCanvas(nw, nh, turn int) (*canvas, error) {
	l, err := loadLetters()
	if err != nil {
		return nil, err
	}
	c := &canvas{letters: l, nw: nw, nh: nh, dim: 1, pix: make([]uint32, nw*nh)}
	c.tiles = make([]uint8, tilesOf(nw)*tilesOf(nh))
	for i := range c.tiles {
		c.tiles[i] = inked | unsent
	}
	c.face(turn)
	return c, nil
}

// face turns the canvas. What is on it belongs to the old direction, so the
// next picture has to start with clear.
func (c *canvas) face(turn int) {
	c.turn = turn
	switch turn {
	case topLeft:
		c.w, c.h, c.base, c.sx, c.sy = c.nh, c.nw, c.nw-1, c.nw, -1
	case topRight:
		c.w, c.h, c.base, c.sx, c.sy = c.nh, c.nw, (c.nh-1)*c.nw, -c.nw, 1
	case topDown:
		c.w, c.h, c.base, c.sx, c.sy = c.nw, c.nh, c.nw*c.nh-1, -1, -c.nw
	default:
		c.w, c.h, c.base, c.sx, c.sy = c.nw, c.nh, 0, 1, c.nw
	}
}

// seen turns a point of the screen into one of the canvas.
func (c *canvas) seen(px, py int) (x, y int) {
	switch c.turn {
	case topLeft:
		return py, c.nw - 1 - px
	case topRight:
		return c.nh - 1 - py, px
	case topDown:
		return c.nw - 1 - px, c.nh - 1 - py
	}
	return px, py
}

// Most of a page is black. So only the squares with something on them are cleared, compared
// and sent: a clock that changes one digit costs a tenth of what the whole picture would.
const (
	tile   = 64 // points, both ways
	inked  = 1  // it is not black
	unsent = 2  // it may not be what the screen shows
	blind  = 4  // nobody has noted what the screen shows there, see straight
)

var black = func() (l [tile]uint32) {
	for i := range l {
		l[i] = 0xff000000
	}
	return
}()

func tilesOf(points int) int { return (points + tile - 1) / tile }

// touch notes that something is drawn from x0, y0 to just before x1, y1.
func (c *canvas) touch(x0, y0, x1, y1 int) {
	x0, y0, x1, y1 = max(0, x0), max(0, y0), min(c.w, x1), min(c.h, y1)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	a, b := c.base+x0*c.sx+y0*c.sy, c.base+(x1-1)*c.sx+(y1-1)*c.sy
	ax, bx, wide := a%c.nw/tile, b%c.nw/tile, tilesOf(c.nw)
	for ty := min(a, b) / c.nw / tile; ty <= max(a, b)/c.nw/tile; ty++ {
		for tx := min(ax, bx); tx <= max(ax, bx); tx++ {
			c.tiles[ty*wide+tx] |= inked | unsent
		}
	}
}

// each does something with the part of every line that lies in a square with this mark.
func (c *canvas) each(mark uint8, do func(y, from, to int)) {
	for ty, i := 0, 0; ty < tilesOf(c.nh); ty++ {
		for tx := range tilesOf(c.nw) {
			if c.tiles[i]&mark != 0 {
				c.tiles[i] &^= mark
				for y := ty * tile; y < min(c.nh, (ty+1)*tile); y++ {
					do(y, y*c.nw+tx*tile, y*c.nw+min(c.nw, (tx+1)*tile))
				}
			}
			i++
		}
	}
}

func (c *canvas) clear() {
	for i, t := range c.tiles {
		if t&inked != 0 {
			c.tiles[i] |= unsent
		}
	}
	c.each(inked, func(_, from, to int) { copy(c.pix[from:to], black[:]) })
}

// changes says which lines of the screen are not like old any more, from the first one of
// each pair to just before the second, and makes old the same.
func (c *canvas) changes(old []uint32) (all [][2]int) {
	other := make([]bool, c.nh)
	c.each(blind, func(y, from, to int) {
		copy(old[from:to], c.pix[from:to])
		other[y] = true
	})
	c.each(unsent, func(y, from, to int) {
		if a, b := c.pix[from:to], old[from:to]; string(raw(a)) != string(raw(b)) { // faster than one after the other
			copy(b, a)
			other[y] = true
		}
	})
	return ranges(other)
}

// straight is the same for a picture that moves: all that was drawn on has to be sent, and
// comparing it first would take longer than that.
func (c *canvas) straight() [][2]int {
	other := make([]bool, c.nh)
	for ty, i := 0, 0; ty < tilesOf(c.nh); ty++ {
		for range tilesOf(c.nw) {
			if c.tiles[i]&unsent != 0 {
				c.tiles[i] = c.tiles[i]&^unsent | blind
				for y := ty * tile; y < min(c.nh, (ty+1)*tile); y++ {
					other[y] = true
				}
			}
			i++
		}
	}
	return ranges(other)
}

func ranges(other []bool) (all [][2]int) {
	for y := 0; y < len(other); y++ {
		if from := y; other[y] {
			for y < len(other) && other[y] {
				y++
			}
			all = append(all, [2]int{from, y})
		}
	}
	return
}

func (c *canvas) shade(k rgb) (r, g, b uint32) {
	return uint32(float64(k.r) * c.dim), uint32(float64(k.g) * c.dim), uint32(float64(k.b) * c.dim)
}

func (c *canvas) fill(a rect, k rgb) {
	x0, y0 := max(0, a.x+c.dx), max(0, a.y+c.dy)
	x1, y1 := min(c.w, a.x+c.dx+a.w), min(c.h, a.y+c.dy+a.h)
	c.touch(x0, y0, x1, y1)
	r, g, b := c.shade(k)
	v := 0xff000000 | r<<16 | g<<8 | b
	for x := x0; x < x1; x++ {
		i := c.base + x*c.sx + y0*c.sy
		for y := y0; y < y1; y++ {
			c.pix[i] = v
			i += c.sy
		}
	}
}

// mix lays a colour over the point, a from 0 to 255.
// mix is for whoever has called touch before
func (c *canvas) mix(x, y int, r, g, b, a uint32) {
	if a == 0 || x < 0 || y < 0 || x >= c.w || y >= c.h {
		return
	}
	i := c.base + x*c.sx + y*c.sy
	o, n := c.pix[i], 255-a
	f := func(new, old uint32) uint32 { return (new*a + old*n + 127) / 255 }
	c.pix[i] = 0xff000000 | f(r, o>>16&255)<<16 | f(g, o>>8&255)<<8 | f(b, o&255)
}

func (c *canvas) dot(cx, cy int, radius float64, k rgb) {
	r, g, b := c.shade(k)
	n := int(radius) + 2
	c.touch(cx+c.dx-n, cy+c.dy-n, cx+c.dx+n+1, cy+c.dy+n+1)
	for y := -n; y <= n; y++ {
		for x := -n; x <= n; x++ {
			fx, fy := float64(x), float64(y)
			// A soft edge one point wide
			e := (radius*radius-fx*fx-fy*fy)/(2*radius) + .5
			c.mix(cx+c.dx+x, cy+c.dy+y, r, g, b, uint32(255*max(0, min(1, e))))
		}
	}
}

// Letters that other people's text may bring along
var plain = strings.NewReplacer("‘", "'", "’", "'", "“", `"`, "”", `"`, "—", "–", "\u00a0", " ", "\t", " ",
	"•", "·", "‑", "-", "≈", "about ", "≤", "at most ", "≥", "at least ", "×", "x", "ä", "a", "ö", "o", "ü", "u", "é", "e")

func (c *canvas) glyph(style string, r rune) glyph {
	if g, ok := c.styles[style][r]; ok {
		return g
	}
	return c.styles[style]['?']
}

func (c *canvas) width(style, s string) int {
	n := 0
	for _, r := range s {
		n += c.glyph(style, r)[6]
	}
	return (n + 63) / 64
}

// text writes s with its left end at x and its foot at y. It returns the right end.
func (c *canvas) text(style string, x, y int, k rgb, s string) int {
	if c.heard != nil {
		c.heard(s, x, y)
	}
	cr, cg, cb := c.shade(k)
	at := (x + c.dx) * 64
	for _, r := range s {
		g := c.glyph(style, r)
		px, py := (at+32)/64+g[4], y+c.dy-g[5]
		c.touch(px, py, px+g[2], py+g[3])
		for j := range g[3] {
			from := c.grey.Pix[(g[1]+j)*c.grey.Stride+g[0]:]
			for i, a := range from[:g[2]] {
				if a != 0 {
					c.mix(px+i, py+j, cr, cg, cb, uint32(a))
				}
			}
		}
		at += g[6]
	}
	return at/64 - c.dx
}

func (c *canvas) right(style string, x, y int, k rgb, s string) {
	c.text(style, x-c.width(style, s), y, k, s)
}

// cut shortens s until it is at most w wide.
func (c *canvas) cut(style, s string, w int) string {
	if c.width(style, s) <= w {
		return s
	}
	r := []rune(s)
	short := func(n int) string { return strings.TrimRight(string(r[:n]), " .,") + "…" }
	return short(sort.Search(len(r), func(i int) bool { return c.width(style, short(i+1)) > w }))
}

// lines breaks s into at most n lines of w. The last one is cut when it must be.
func (c *canvas) lines(style, s string, w, n int) []string {
	var out []string
	for _, part := range strings.Split(strings.TrimSpace(s), "\n") {
		now := ""
		for _, word := range strings.Fields(part) {
			next := strings.TrimSpace(now + " " + word)
			if now != "" && c.width(style, next) > w {
				out = append(out, now)
				next = word
			}
			now = next
		}
		out = append(out, now)
	}
	if len(out) > n {
		out[n-1] = strings.Join(out[n-1:], " ")
		out = out[:n]
	}
	for i := range out {
		out[i] = c.cut(style, out[i], w)
	}
	return out
}

// picture is the canvas as people see it, for tests and for the web page.
func (c *canvas) picture() *image.RGBA {
	m := image.NewRGBA(image.Rect(0, 0, c.w, c.h))
	for y := range c.h {
		for x := range c.w {
			v, i := c.pix[c.base+x*c.sx+y*c.sy], y*m.Stride+4*x
			m.Pix[i], m.Pix[i+1], m.Pix[i+2], m.Pix[i+3] = uint8(v>>16), uint8(v>>8), uint8(v), 255
		}
	}
	return m
}
