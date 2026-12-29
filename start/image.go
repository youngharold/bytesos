// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"image"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
)

// A picture from somewhere else on the canvas, larger or smaller than it is. The canvas is kept
// as the screen wants it, which can be sideways, so this goes over it in small squares: then
// what it reads and what it writes are both close together, and a slow processor does not wait
// for its memory all the time.

// laid is how such a picture lies there
type laid struct {
	area   rect // where it can be seen
	w, h   int  // its own size
	dw, dh int  // how large all of it would be on the canvas
	ox, oy int  // which point of that is at the corner of the area
}

// lay puts it into the area. At a zoom of 1 all of it fits on the canvas, and mx, my is what
// should be in the middle, from 0 to 1.
func lay(c *canvas, area rect, w, h int, zoom, mx, my float64) laid {
	l := laid{area: area, w: w, h: h, dw: c.w, dh: max(1, h*c.w/w)}
	if l.dh > c.h {
		l.dw, l.dh = max(1, w*c.h/h), c.h
	}
	l.dw, l.dh = int(float64(l.dw)*zoom), int(float64(l.dh)*zoom)
	one := func(at, room *int, all int, middle float64) (from int) {
		if all <= *room {
			*at, *room = *at+(*room-all)/2, all
			return 0
		}
		return max(0, min(all-*room, int(middle*float64(all))-*room/2))
	}
	l.ox = one(&l.area.x, &l.area.w, l.dw, mx)
	l.oy = one(&l.area.y, &l.area.h, l.dh, my)
	return l
}

// middle is what lay needs to put it there again
func (l laid) middle() (mx, my float64) {
	return (float64(l.ox) + float64(l.area.w)/2) / float64(l.dw), (float64(l.oy) + float64(l.area.h)/2) / float64(l.dh)
}

// point is which one of the picture lies under a point of the canvas
func (l laid) point(x, y int) (px, py int) {
	return max(0, min(l.w-1, (x-l.area.x+l.ox)*l.w/l.dw)), max(0, min(l.h-1, (y-l.area.y+l.oy)*l.h/l.dh))
}

// covers is where a part of the picture is on the canvas, with the points beside it that change too
func (l laid) covers(r image.Rectangle) rect {
	x0, y0 := (r.Min.X-1)*l.dw/l.w-1, (r.Min.Y-1)*l.dh/l.h-1
	x1, y1 := ((r.Max.X+1)*l.dw+l.w-1)/l.w+1, ((r.Max.Y+1)*l.dh+l.h-1)/l.h+1
	at := func(v, o, room int) int { return max(0, min(room, v-o)) }
	x0, x1, y0, y1 = at(x0, l.ox, l.area.w), at(x1, l.ox, l.area.w), at(y0, l.oy, l.area.h), at(y1, l.oy, l.area.h)
	return rect{l.area.x + x0, l.area.y + y0, x1 - x0, y1 - y0}
}

// scales says for each point between from and to which one of the picture it is, and how much of
// the one after it is in it, in 256ths
func scales(from, to, own, all int) (at []int, part []uint32) {
	at, part = make([]int, to-from), make([]uint32, to-from)
	for i := range at {
		if all%own == 0 { // whole points, so that letters stay sharp
			at[i] = (from + i) * own / all
			continue
		}
		v := max(0, (2*(from+i)+1)*own*128/all-128)
		if at[i], part[i] = v>>8, uint32(v&255); at[i] >= own-1 {
			at[i], part[i] = own-1, 0
		}
	}
	return
}

// image draws the part of it that lies in r, which must be in the area
func (c *canvas) image(pix []uint32, l laid, r rect) {
	x0, y0 := max(0, r.x), max(0, r.y)
	x1, y1 := min(c.w, r.x+r.w), min(c.h, r.y+r.h)
	if x0 >= x1 || y0 >= y1 {
		return
	}
	c.touch(x0, y0, x1, y1)
	xs, xp := scales(x0-l.area.x+l.ox, x1-l.area.x+l.ox, l.w, l.dw)
	ys, yp := scales(y0-l.area.y+l.oy, y1-l.area.y+l.oy, l.h, l.dh)
	nx, ny := (x1-x0+square-1)/square, (y1-y0+square-1)/square
	var next atomic.Int32
	work := func() {
		var part squares
		for {
			n := int(next.Add(1)) - 1
			if n >= nx*ny {
				return
			}
			ax, ay := n%nx*square, n/nx*square
			bx, by := min(ax+square, x1-x0), min(ay+square, y1-y0)
			if l.h > smallest*l.dh {
				c.rough(pix, l.w, x0+ax, y0+ay, xs[ax:bx], ys[ay:by])
				continue
			}
			c.square(&part, pix, l.w, x0+ax, y0+ay, xs[ax:bx], ys[ay:by], xp[ax:bx], yp[ay:by])
		}
	}
	if nx*ny < 8 {
		work()
		return
	}
	var all sync.WaitGroup
	for range min(4, runtime.GOMAXPROCS(0)) {
		all.Add(1)
		go func() { defer all.Done(); work() }()
	}
	all.Wait()
}

const (
	square   = 64
	smallest = 4                   // below a fourth of its size nobody can read it anyway
	most     = smallest*square + 2 // lines of the picture in a square
)

type squares [square][most]uint32

// rough takes every so many points and leaves the others out
func (c *canvas) rough(pix []uint32, wide, x, y int, xs, ys []int) {
	for j, n := range ys {
		for k, at := range xs {
			c.pix[c.base+(x+k)*c.sx+(y+j)*c.sy] = pix[n*wide+at]
		}
	}
}

// square is one of them. First all lines of the picture that it needs, already as wide as they
// will be and lying on their side, then what is between two of them.
func (c *canvas) square(part *squares, pix []uint32, wide, x, y int, xs, ys []int, xp, yp []uint32) {
	first, last := ys[0], ys[len(ys)-1]
	if yp[len(yp)-1] > 0 {
		last++
	}
	for n := first; n <= last; n++ {
		row, to := pix[n*wide:(n+1)*wide], n-first
		for i, at := range xs {
			a := row[at]
			if p := xp[i]; p > 0 {
				a = between(a, row[at+1], p)
			}
			part[i][to] = a
		}
	}
	if c.sx == 1 || c.sx == -1 {
		for j, n := range ys {
			from, down, i := n-first, yp[j], c.base+x*c.sx+(y+j)*c.sy
			if down == 0 {
				for k := range xs {
					c.pix[i] = part[k][from]
					i += c.sx
				}
				continue
			}
			for k := range xs {
				c.pix[i] = between(part[k][from], part[k][from+1], down)
				i += c.sx
			}
		}
		return
	}
	at := c.base + x*c.sx + y*c.sy
	for k := range xs {
		from := at + k*c.sx
		if c.sy < 0 {
			from -= len(ys) - 1
		}
		line := c.pix[from : from+len(ys)]
		if k > 0 && xs[k] == xs[k-1] && xp[k]|xp[k-1] == 0 { // the same again
			copy(line, c.pix[from-c.sx:from-c.sx+len(ys)])
			continue
		}
		row := &part[k]
		for j, n := range ys {
			a := row[n-first]
			if p := yp[j]; p > 0 {
				a = between(a, row[n-first+1], p)
			}
			if c.sy > 0 {
				line[j] = a
			} else {
				line[len(line)-1-j] = a
			}
		}
	}
}

// between is a colour, part/256 of the way from a to b
func between(a, b, part uint32) uint32 {
	const rb, g = 0xff00ff, 0x00ff00
	return 0xff000000 | ((a&rb)*(256-part)+(b&rb)*part)>>8&rb | ((a&g)*(256-part)+(b&g)*part)>>8&g
}

// ring marks a place around a finger
func (c *canvas) ring(x, y, radius, wide int, k rgb) {
	c.touch(x-radius-1, y-radius-1, x+radius+2, y+radius+2)
	r, g, b := c.shade(k)
	for j := -radius; j <= radius; j++ {
		for i := -radius; i <= radius; i++ {
			if d := math.Hypot(float64(i), float64(j)); d <= float64(radius) && d >= float64(radius-wide) {
				c.mix(x+i, y+j, r, g, b, 255)
			}
		}
	}
}
