package main

import (
	"encoding/binary"
	"strconv"
	"strings"
)

// touch is a finger on the screen. The first program reads touch screens itself: it knows
// when one comes, and the start screen needs no more devices. That one is only told where
// the first finger went down and where it left, in parts of 65536 of the whole screen.
type touch struct {
	Kind string `json:"kind"` // down, up, or lost when nobody knows how it went on. here: there is a screen for it
	X    int    `json:"x"`
	Y    int    `json:"y"`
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

// pane turns what one touch screen says into the touches of its first finger
type pane struct {
	x, y    span
	many    bool // it knows its fingers by number
	slot    int
	on, was bool
	px, py  int
	torn    bool // the kernel had to throw some of it away
}

func (p *pane) read(b []byte) (out []touch) {
	for ; len(b) >= inputEvent; b = b[inputEvent:] {
		kind, code := binary.LittleEndian.Uint16(b[16:]), binary.LittleEndian.Uint16(b[18:])
		v := int(int32(binary.LittleEndian.Uint32(b[20:])))
		first := !p.many || p.slot == 0
		switch {
		case kind == inSyn && code == synDropped:
			p.torn = true
		case kind == inSyn && code == synReport:
			t := touch{X: p.x.part(p.px), Y: p.y.part(p.py)}
			switch {
			case p.torn:
				if p.on = false; p.was {
					t.Kind = "lost"
				}
			case p.on && !p.was:
				t.Kind = "down"
			case !p.on && p.was:
				t.Kind = "up"
			}
			if p.was = p.on; t.Kind != "" {
				out = append(out, t)
			}
			if p.torn {
				return out // the rest may be about another finger, see again
			}
		case p.torn:
		case !p.many && kind == inKey && code == keyTouch:
			p.on = v != 0
		case kind != inAbs:
		case p.many && code == mtSlot:
			p.slot = v
		case p.many && code == mtFinger && first:
			p.on = v >= 0
		case p.many && code == mtX && first || !p.many && code == absX:
			p.px = v
		case p.many && code == mtY && first || !p.many && code == absY:
			p.py = v
		}
	}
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
