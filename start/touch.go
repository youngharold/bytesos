// SPDX-License-Identifier: GPL-2.0-only
package main

import "encoding/binary"

// finger is what one finger does, in points of the screen.
type finger struct {
	kind string // down, move, up
	x, y int
}

// Numbers from the kernel's input-event-codes.h
const (
	evSyn, evKey, evAbs              = 0, 1, 3
	absSlot, absX, absY, absTracking = 0x2f, 0x35, 0x36, 0x39
)

// fingers turns the kernel's touch events into those of the first finger.
// Others are ignored until there is something for two of them.
type fingers struct {
	maxX, maxY int // the largest values of the sensor
	w, h       int // the size of the screen
	slot       int
	on, was    bool
	x, y       int
	moved      bool
}

const eventSize = 24 // two 64-bit times, type, code, value

func (f *fingers) read(b []byte) (out []finger) {
	for ; len(b) >= eventSize; b = b[eventSize:] {
		kind, code := binary.LittleEndian.Uint16(b[16:]), binary.LittleEndian.Uint16(b[18:])
		v := int(int32(binary.LittleEndian.Uint32(b[20:])))
		switch {
		case kind == evAbs && code == absSlot:
			f.slot = v
		case kind == evAbs && f.slot != 0:
		case kind == evAbs && code == absTracking:
			f.on = v >= 0
		case kind == evAbs && code == absX:
			f.x, f.moved = v, true
		case kind == evAbs && code == absY:
			f.y, f.moved = v, true
		case kind == evSyn && code == 0:
			p := finger{x: scale(f.x, f.maxX, f.w), y: scale(f.y, f.maxY, f.h)}
			switch {
			case f.on && !f.was:
				p.kind = "down"
			case !f.on && f.was:
				p.kind = "up"
			case f.on && f.moved:
				p.kind = "move"
			}
			f.was, f.moved = f.on, false
			if p.kind != "" {
				out = append(out, p)
			}
		}
	}
	return out
}

func scale(v, most, size int) int {
	if most <= 0 {
		return max(0, min(size-1, v))
	}
	return max(0, min(size-1, v*size/(most+1)))
}

// gesture makes a click of a short touch, like a mouse would, and a swipe of
// a long way.
type gesture struct {
	x0, y0, x, y int
	far          bool
}

const (
	stillWithin = 60  // a finger is never quite still
	swipeFrom   = 400 // about a sixth of the wide side
)

func (g *gesture) take(kind string, x, y int) (what string) {
	switch kind {
	case "down":
		*g = gesture{x0: x, y0: y, x: x, y: y}
		return "press"
	case "move":
		g.x, g.y = x, y
		if !g.far && abs(x-g.x0)+abs(y-g.y0) > stillWithin {
			g.far = true
			return "let go"
		}
	case "up":
		switch {
		case !g.far:
			return "click"
		case g.x-g.x0 > swipeFrom && abs(g.y-g.y0) < swipeFrom/2:
			return "back"
		}
		return "let go"
	}
	return ""
}

func abs(n int) int { return max(n, -n) }
