// SPDX-License-Identifier: GPL-2.0-only
package main

import "encoding/binary"

// finger is what one finger does, in points of the screen.
type finger struct {
	kind string // down, move, up, or lost when nobody knows how it went on
	x, y int
	two  bool // and there is another one
	more bool // which has come down in the same moment, and is told next
}

// Numbers from the kernel's input-event-codes.h
const (
	evSyn, evKey, evAbs              = 0, 1, 3
	synDropped                       = 3
	absSlot, absX, absY, absTracking = 0x2f, 0x35, 0x36, 0x39
)

// mostFingers it follows
const mostFingers = 10

// fingers turns the kernel's touch events into those of one finger. When a second one
// comes, the first counts as lifted, and the new one is followed: whoever writes with two
// thumbs does not wait. The same as in ../plug/touch.go, where nobody needs the moves.
type fingers struct {
	maxX, maxY int // the largest values of the sensor
	w, h       int // the size of the screen
	slot       int
	one        int // the finger that is followed
	on, was    [mostFingers]bool
	x, y       [mostFingers]int
	moved      bool
	torn       bool   // the kernel had to throw some of it away
	again      func() // asks the kernel where the fingers are
}

const eventSize = 24 // two 64-bit times, type, code, value

func (f *fingers) read(b []byte) (out []finger) {
	for ; len(b) >= eventSize; b = b[eventSize:] {
		kind, code := binary.LittleEndian.Uint16(b[16:]), binary.LittleEndian.Uint16(b[18:])
		v := int(int32(binary.LittleEndian.Uint32(b[20:])))
		switch {
		case kind == evSyn && code == synDropped:
			f.torn = true
		case kind == evSyn && code == 0 && f.torn:
			if f.was[f.one] {
				out = append(out, finger{kind: "lost"})
			}
			f.on, f.was, f.torn, f.moved = [mostFingers]bool{}, [mostFingers]bool{}, false, false
			if f.again != nil {
				f.again()
				return out // the rest is older than what the kernel says now
			}
		case f.torn:
		case kind == evSyn && code == 0:
			out = append(out, f.news()...)
		case kind != evAbs:
		case code == absSlot:
			f.slot = v
		case f.slot < 0 || f.slot >= mostFingers:
		case code == absTracking:
			f.on[f.slot] = v >= 0
		case code == absX:
			f.x[f.slot], f.moved = v, f.moved || f.slot == f.one
		case code == absY:
			f.y[f.slot], f.moved = v, f.moved || f.slot == f.one
		}
	}
	return out
}

// news is what has changed since the last report
func (f *fingers) news() (out []finger) {
	at := func(kind string, two bool) {
		out = append(out, finger{kind: kind, x: scale(f.x[f.one], f.maxX, f.w), y: scale(f.y[f.one], f.maxY, f.h), two: two})
	}
	held, two, more := f.was[f.one], false, 0
	for i, on := range f.on {
		if two = two || on && f.was[i] && i != f.one; on {
			more++
		}
	}
	if held && !f.on[f.one] {
		at("up", two)
		held = false
	}
	still := held
	for i := range f.on {
		if f.on[i] && !f.was[i] {
			if held {
				if n := len(out) - 1; n >= 0 && out[n].kind == "down" {
					out[n].more = true
				}
				at("up", true)
			}
			f.one = i
			at("down", more > 1)
			held, still = true, false
		}
	}
	if still && f.moved {
		at("move", false)
	}
	f.was, f.moved = f.on, false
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
	off          bool // it does nothing
}

const (
	stillWithin = 60  // a finger is never quite still
	swipeFrom   = 400 // about a sixth of the wide side
)

func (g *gesture) take(kind string, x, y int) (what string) {
	if g.off && kind != "down" {
		return ""
	}
	switch kind {
	case "lost":
		g.off = true
		return "let go"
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
