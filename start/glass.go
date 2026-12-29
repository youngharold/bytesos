// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"fmt"
	"hash/maphash"
	"unsafe"
)

// glass is the screen of an ordinary computer. They have all sizes and ways to
// keep a colour, so the picture is always drawn large, on a sheet, and made
// smaller here. That also makes the letters smooth. The arrow of the mouse lies
// over it and is not part of the sheet.
//
// The screen of many tablets is built in on its side. The sheet has the same shape
// as the screen then, and the canvas writes on it the way somebody holds the tablet.
type glass struct {
	w, h       int
	turn       int       // where the top of the picture is, as in canvas.go
	step, size int       // bytes from one line to the next, and for one point
	lay        [3][2]int // red, green and blue: where in the point, and how many bits
	put        func(b []byte, at int64) error

	sw, sh int // the sheet
	across []share
	down   []share
	now    []byte // what the screen shows without the arrow, three bytes a point
	rows   []uint64
	seed   maphash.Seed
	made   [2][]uint32 // lines of the sheet that are already narrow
	which  [2]int
	x, y   int // the tip of the arrow
	arrow  bool
}

// share is the part of the sheet that one line or column of the screen shows
type share struct {
	from int
	part []uint32
}

func shares(from, to int) []share {
	all := make([]share, to)
	for i := range all {
		a, b := i*from, (i+1)*from
		all[i].from = a / to
		for j := a / to; j*to < b; j++ {
			all[i].part = append(all[i].part, uint32(min(b, (j+1)*to)-max(a, j*to)))
		}
	}
	return all
}

// quarters says what the kernel means when it turns its own letters
func quarters(n int) (turn int) {
	switch n {
	case 1:
		return topLeft
	case 2:
		return topDown
	case 3:
		return topRight
	}
	return upright
}

// lies says whether the picture lies on its side for the screen
func (g *glass) lies() bool { return g.turn == topLeft || g.turn == topRight }

// wide is how many points of the screen the picture is wide
func (g *glass) wide() int {
	if g.lies() {
		return g.h
	}
	return g.w
}

// along turns a way on the picture into one on the screen, and back tells the opposite
func (g *glass) along(dx, dy int) (x, y int) {
	switch g.turn {
	case topLeft:
		return -dy, dx
	case topRight:
		return dy, -dx
	case topDown:
		return -dx, -dy
	}
	return dx, dy
}

func (g *glass) back(x, y int) (dx, dy int) {
	switch g.turn {
	case topLeft:
		return y, -x
	case topRight:
		return -y, x
	case topDown:
		return -x, -y
	}
	return x, y
}

// sheetFor is how large the picture is drawn for a screen of this size
func sheetFor(w, h int) (sw, sh int) {
	sw = max(2560, w)
	if w < h {
		sw = max(1440, w)
	}
	return sw, sw * h / w
}

// lay out everything that depends on the sizes
func (g *glass) ready() {
	if g.lies() {
		g.sh, g.sw = sheetFor(g.h, g.w)
	} else {
		g.sw, g.sh = sheetFor(g.w, g.h)
	}
	g.across, g.down = shares(g.sw, g.w), shares(g.sh, g.h)
	g.now, g.rows, g.seed = make([]byte, 3*g.w*g.h), make([]uint64, g.sh), maphash.MakeSeed()
	for i := range g.made {
		g.made[i] = make([]uint32, 3*g.w)
	}
	g.x, g.y = g.w/2, g.h/2
}

func raw(p []uint32) []byte { return unsafe.Slice((*byte)(unsafe.Pointer(&p[0])), 4*len(p)) }

// narrow makes one line of the sheet as wide as the screen
func (g *glass) narrow(pix []uint32, y int) []uint32 {
	k := y & 1
	if g.which[k] == y {
		return g.made[k]
	}
	line, out := pix[y*g.sw:(y+1)*g.sw], g.made[k]
	for i, s := range g.across {
		var r, gr, b uint32
		for j, p := range s.part {
			v := line[s.from+j]
			r += p * (v >> 16 & 255)
			gr += p * (v >> 8 & 255)
			b += p * (v & 255)
		}
		out[3*i], out[3*i+1], out[3*i+2] = r, gr, b
	}
	g.which[k] = y
	return out
}

// show brings a new sheet to the screen, and only the lines that have changed.
func (g *glass) show(pix []uint32) error {
	fresh := make([]bool, g.sh)
	for y := range g.sh {
		h := maphash.Bytes(g.seed, raw(pix[y*g.sw:(y+1)*g.sw])) | 1 // never what stands there at the start
		fresh[y] = h != g.rows[y]
		g.rows[y] = h
	}
	g.which = [2]int{-1, -1}
	sum, all := make([]uint32, 3*g.w), uint32(g.sw*g.sh)
	from := -1
	for y := 0; y <= g.h; y++ {
		changed := false
		if y < g.h {
			for j := range g.down[y].part {
				changed = changed || fresh[g.down[y].from+j]
			}
		}
		if !changed {
			if from >= 0 {
				if err := g.send(0, from, g.w, y); err != nil {
					return err
				}
				from = -1
			}
			continue
		}
		if from < 0 {
			from = y
		}
		clear(sum)
		for j, p := range g.down[y].part {
			for i, v := range g.narrow(pix, g.down[y].from+j) {
				sum[i] += p * v
			}
		}
		for i, v := range sum {
			g.now[3*g.w*y+i] = uint8((v + all/2) / all)
		}
	}
	return nil
}

// send writes a part of what the screen should show, with the arrow over it.
func (g *glass) send(x0, y0, x1, y1 int) error {
	x0, y0, x1, y1 = max(0, x0), max(0, y0), min(g.w, x1), min(g.h, y1)
	if x0 >= x1 {
		return nil
	}
	b := make([]byte, 0, (x1-x0)*g.size)
	for y := y0; y < y1; y++ {
		b = b[:0]
		for x := x0; x < x1; x++ {
			c := [3]byte(g.now[3*(y*g.w+x):])
			if g.arrow {
				dx, dy := g.back(x-g.x, y-g.y)
				if v, on := tip(dx, dy, g.scale()); on {
					c = [3]byte{v, v, v}
				}
			}
			v := uint32(0)
			for i, l := range g.lay {
				v |= uint32(c[i]) >> (8 - l[1]) << l[0]
			}
			for range g.size {
				b = append(b, byte(v))
				v >>= 8
			}
		}
		if err := g.put(b, int64(y*g.step+x0*g.size)); err != nil {
			return err
		}
	}
	return nil
}

func (g *glass) scale() int { return max(1, (min(g.w, g.h)+300)/700) }

// The arrow of the mouse: # is its edge, . is what it is filled with
var arrowIs = [...]string{
	"#",
	"##",
	"#.#",
	"#..#",
	"#...#",
	"#....#",
	"#.....#",
	"#......#",
	"#.......#",
	"#........#",
	"#.....#####",
	"#..#..#",
	"#.# #..#",
	"##  #..#",
	"#    #..#",
	"     #..#",
	"      ##",
}

const arrowHigh = len(arrowIs)

func tip(x, y, scale int) (v byte, on bool) {
	if x < 0 || y < 0 || y >= arrowHigh*scale || x >= len(arrowIs[y/scale])*scale {
		return
	}
	switch arrowIs[y/scale][x/scale] {
	case '#':
		return 0, true
	case '.':
		return 255, true
	}
	return
}

// point moves the arrow, or takes it away.
func (g *glass) point(x, y int, on bool) error {
	x, y = max(0, min(g.w-1, x)), max(0, min(g.h-1, y))
	was, ox, oy := g.arrow, g.x, g.y
	if was == on && x == ox && y == oy {
		return nil
	}
	g.x, g.y, g.arrow = x, y, on
	if was {
		if err := g.near(ox, oy); err != nil {
			return err
		}
	}
	if !on {
		return nil
	}
	return g.near(x, y)
}

// near writes everything that an arrow with its tip at this point covers
func (g *glass) near(x, y int) error {
	n := (arrowHigh + 1) * g.scale()
	ex, ey := g.along(n, n) // the corner on the other side
	return g.send(min(x, x+ex), min(y, y+ey), max(x, x+ex)+1, max(y, y+ey)+1)
}

// push moves the arrow as a mouse says
func (g *glass) push(m move) error {
	dx, dy := g.along(far(m.dx, g.wide()), far(m.dy, g.wide()))
	return g.point(g.x+dx, g.y+dy, true)
}

// spot is the place on the sheet under the tip of the arrow
func (g *glass) spot() (x, y int) {
	return (2*g.x + 1) * g.sw / (2 * g.w), (2*g.y + 1) * g.sh / (2 * g.h)
}

// mouse puts together what a mouse says: three bytes for each move, as the
// kernel gives them for all mice and touchpads together.
type mouse struct{ rest []byte }

type move struct {
	dx, dy int // dy is down
	left   bool
}

func (m *mouse) read(b []byte) (out []move) {
	m.rest = append(m.rest, b...)
	for len(m.rest) >= 3 {
		a, x, y := m.rest[0], int(m.rest[1]), int(m.rest[2])
		if a&8 == 0 { // the first byte always has this bit
			m.rest = m.rest[1:]
			continue
		}
		if a&16 != 0 {
			x -= 256
		}
		if a&32 != 0 {
			y -= 256
		}
		out = append(out, move{x, -y, a&1 != 0})
		m.rest = m.rest[3:]
	}
	return
}

// far makes a quick hand go further than a slow one
func far(d, w int) int {
	k := 2 + min(4, abs(d)/6)
	if d *= k * max(w, 800); d < 0 {
		return -((-d + 1300) / 2600)
	}
	return (d + 1300) / 2600
}

// fits says whether colours lie in each point as this program can write them
func (g *glass) fits(bits int) error {
	ok := g.w >= 320 && g.h >= 200 && g.w <= 8192 && g.h <= 8192 && (bits == 16 || bits == 24 || bits == 32) && g.step >= g.w*g.size
	for _, l := range g.lay {
		ok = ok && l[0] >= 0 && l[1] >= 4 && l[1] <= 8 && l[0]+l[1] <= bits
	}
	if !ok || g.w*g.h > 9_000_000 { // more needs more memory than this program gets
		return fmt.Errorf("a screen of %dx%d with %d bits is not supported yet", g.w, g.h, bits)
	}
	return nil
}
