package main

import (
	"encoding/binary"
	"strconv"
	"strings"
)

// touch is a finger on the screen. The first program reads touch screens itself: it knows
// when one comes, and the start screen needs no more devices. That one is only told where
// a finger went down and where it left, in parts of 65536 of the whole screen.
type touch struct {
	Kind string `json:"kind"` // down, up, or lost when nobody knows how it went on. here: there is a screen for it
	X    int    `json:"x"`
	Y    int    `json:"y"`
	Two  bool   `json:"two,omitempty"` // and there is another finger
}

// Numbers from the kernel's input-event-codes.h
const (
	inSyn, inKey, inAbs        = 0, 1, 3
	synReport, synDropped      = 0, 3
	keyLeft, keyPen, keyFinger = 0x110, 0x140, 0x145
	keyTouch                   = 0x14a
	absX, absY                 = 0x00, 0x01
	mtSlot, mtX, mtY, mtFinger = 0x2f, 0x35, 0x36, 0x39
	liePad, lieDirect          = 0, 1 // a pad beside the picture, or the finger lies on the picture itself
	inputEvent                 = 24
)

// span is what a sensor counts from one edge to the other
type span struct{ from, to int }

func (s span) part(v int) int {
	if s.to <= s.from {
		return 0
	}
	return max(0, min(65535, (v-s.from)*65536/(s.to-s.from+1)))
}

// mostFingers it follows. A screen that knows more is told about by these
const mostFingers = 10

// pane turns what one touch screen says into the touches of one finger. When a second one
// comes, the first counts as lifted, and the new one is followed: whoever writes with two
// thumbs does not wait. As long as another finger lies there, each touch says so.
type pane struct {
	x, y    span
	many    bool // it knows its fingers by number
	slot    int
	one     int // the finger that is followed
	on, was [mostFingers]bool
	px, py  [mostFingers]int
	torn    bool // the kernel had to throw some of it away
}

func (p *pane) read(b []byte) (out []touch) {
	for ; len(b) >= inputEvent; b = b[inputEvent:] {
		kind, code := binary.LittleEndian.Uint16(b[16:]), binary.LittleEndian.Uint16(b[18:])
		v := int(int32(binary.LittleEndian.Uint32(b[20:])))
		i := 0
		if p.many {
			i = p.slot
		}
		known := i >= 0 && i < mostFingers
		switch {
		case kind == inSyn && code == synDropped:
			if p.torn = true; p.was[p.one] {
				out = append(out, p.at("lost", false))
			}
			p.on, p.was = [mostFingers]bool{}, [mostFingers]bool{}
		case kind == inSyn && code == synReport && p.torn:
			return out // the rest may be about another finger, see again
		case kind == inSyn && code == synReport:
			out = append(out, p.news()...)
		case p.torn:
		case !p.many && kind == inKey && code == keyTouch:
			p.on[0] = v != 0
		case kind != inAbs:
		case p.many && code == mtSlot:
			p.slot = v
		case !known:
		case p.many && code == mtFinger:
			p.on[i] = v >= 0
		case p.many && code == mtX || !p.many && code == absX:
			p.px[i] = v
		case p.many && code == mtY || !p.many && code == absY:
			p.py[i] = v
		}
	}
	return out
}

func (p *pane) at(kind string, two bool) touch {
	return touch{Kind: kind, X: p.x.part(p.px[p.one]), Y: p.y.part(p.py[p.one]), Two: two}
}

// news is what has changed since the last report
func (p *pane) news() (out []touch) {
	held, two, more := p.was[p.one], false, 0
	for i, on := range p.on {
		if two = two || on && p.was[i] && i != p.one; on {
			more++
		}
	}
	if held && !p.on[p.one] {
		out, held = append(out, p.at("up", two)), false
	}
	for i := range p.on {
		if p.on[i] && !p.was[i] {
			if held {
				out = append(out, p.at("up", true))
			}
			p.one = i
			out, held = append(out, p.at("down", more > 1)), true
		}
	}
	p.was = p.on
	return out
}

// touchScreen says from the kernel's description of an input device whether it is one. A
// touchpad is none: the finger there moves the arrow, and that is what the mouse is for.
func touchScreen(lies, abs, keys string) (is, many bool) {
	many = bit(abs, mtSlot) && bit(abs, mtFinger) && bit(abs, mtX) && bit(abs, mtY)
	single := bit(abs, absX) && bit(abs, absY) && bit(keys, keyTouch)
	if bit(lies, lieDirect) {
		return many || single, many
	}
	// Older ones do not say where they lie. Pads name their tool, and a mouse has a left button
	other := bit(lies, liePad) || bit(keys, keyLeft) || bit(keys, keyPen) || bit(keys, keyFinger)
	return single && !other, many
}

// bit looks into such a description: words of 64 bits, the last one has the lowest
func bit(words string, n int) bool {
	f := strings.Fields(words)
	i := len(f) - 1 - n/64
	if i < 0 {
		return false
	}
	v, err := strconv.ParseUint(f[i], 16, 64)
	return err == nil && v>>(n%64)&1 == 1
}
