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
	dx, dy int     // everything moves by this much, so that nothing burns in
	dim    float64 // 1 is full
}

func newCanvas(nw, nh, turn int) (*canvas, error) {
	l, err := loadLetters()
	if err != nil {
		return nil, err
	}
	c := &canvas{letters: l, nw: nw, nh: nh, dim: 1, pix: make([]uint32, nw*nh)}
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

func (c *canvas) clear() {
	for i := range c.pix {
		c.pix[i] = 0xff000000
	}
}

func (c *canvas) shade(k rgb) (r, g, b uint32) {
	return uint32(float64(k.r) * c.dim), uint32(float64(k.g) * c.dim), uint32(float64(k.b) * c.dim)
}

func (c *canvas) fill(a rect, k rgb) {
	x0, y0 := max(0, a.x+c.dx), max(0, a.y+c.dy)
	x1, y1 := min(c.w, a.x+c.dx+a.w), min(c.h, a.y+c.dy+a.h)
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
	cr, cg, cb := c.shade(k)
	at := (x + c.dx) * 64
	for _, r := range s {
		g := c.glyph(style, r)
		px, py := (at+32)/64+g[4], y+c.dy-g[5]
		for j := range g[3] {
			from := c.grey.Pix[(g[1]+j)*c.grey.Stride+g[0]:]
			for i := range g[2] {
				c.mix(px+i, py+j, cr, cg, cb, uint32(from[i]))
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
