package main

import (
	"encoding/binary"
	"slices"
	"testing"
)

// said is what a touch screen says: kind, code and value of each event
func said(all ...[3]int) (b []byte) {
	for _, e := range all {
		x := make([]byte, inputEvent)
		binary.LittleEndian.PutUint16(x[16:], uint16(e[0]))
		binary.LittleEndian.PutUint16(x[18:], uint16(e[1]))
		binary.LittleEndian.PutUint32(x[20:], uint32(int32(e[2])))
		b = append(b, x...)
	}
	return
}

func TestPane(t *testing.T) {
	report, lost := [3]int{inSyn, synReport, 0}, [3]int{inSyn, synDropped, 0}
	id := func(v int) [3]int { return [3]int{inAbs, mtFinger, v} }
	x, y := func(v int) [3]int { return [3]int{inAbs, mtX, v} }, func(v int) [3]int { return [3]int{inAbs, mtY, v} }
	slot := func(v int) [3]int { return [3]int{inAbs, mtSlot, v} }
	old := func(code, v int) [3]int { return [3]int{inAbs, code, v} }
	press := func(v int) [3]int { return [3]int{inKey, keyTouch, v} }
	for name, c := range map[string]struct {
		many bool
		says [][3]int
		want []touch
	}{
		"one finger": {true, [][3]int{id(7), x(100), y(150), report, x(150), report, id(-1), report},
			[]touch{{Kind: "down", X: 0, Y: 32768}, {Kind: "up", X: 32768, Y: 32768}}},
		"two thumbs": {true, [][3]int{id(7), x(100), y(150), report, slot(1), id(8), x(199), y(199), report, slot(0), id(-1), report, slot(1), id(-1), report},
			[]touch{{Kind: "down", Y: 32768}, {Kind: "up", Y: 32768, Two: true}, {Kind: "down", X: 64880, Y: 64880, Two: true}, {Kind: "up", X: 64880, Y: 64880}}},
		"the second leaves first": {true, [][3]int{id(7), x(100), y(150), report, slot(1), id(8), x(199), y(199), report, id(-1), report, slot(0), x(150), report, id(-1), report},
			[]touch{{Kind: "down", Y: 32768}, {Kind: "up", Y: 32768, Two: true}, {Kind: "down", X: 64880, Y: 64880, Two: true}, {Kind: "up", X: 64880, Y: 64880, Two: true}}},
		"both at once": {true, [][3]int{id(7), x(100), y(100), slot(1), id(8), x(150), y(150), report, id(-1), slot(0), id(-1), report},
			[]touch{{Kind: "down", Two: true}, {Kind: "up", Two: true}, {Kind: "down", X: 32768, Y: 32768, Two: true}, {Kind: "up", X: 32768, Y: 32768}}},
		"one goes and one comes": {true, [][3]int{id(7), x(100), y(100), report, id(-1), slot(1), id(8), x(150), y(150), report},
			[]touch{{Kind: "down"}, {Kind: "up"}, {Kind: "down", X: 32768, Y: 32768}}},
		"a thumb stays, and the other one taps twice": {true, [][3]int{id(7), x(100), y(100), report, slot(1), id(8), x(150), y(150), report, id(-1), report, id(9), report, id(-1), report},
			[]touch{{Kind: "down"}, {Kind: "up", Two: true}, {Kind: "down", X: 32768, Y: 32768, Two: true}, {Kind: "up", X: 32768, Y: 32768, Two: true}, {Kind: "down", X: 32768, Y: 32768, Two: true}, {Kind: "up", X: 32768, Y: 32768, Two: true}}},
		"another number for the first":              {true, [][3]int{slot(3), id(8), x(199), y(100), report, id(-1), report}, []touch{{Kind: "down", X: 64880}, {Kind: "up", X: 64880}}},
		"more than it follows":                      {true, [][3]int{slot(12), id(8), x(199), report, id(-1), report, slot(-1), id(3), report}, nil},
		"the same with the mouse's codes beside it": {true, [][3]int{id(7), x(100), y(100), press(1), old(absX, 199), report}, []touch{{Kind: "down", X: 0, Y: 0}}},
		"the old way":                               {false, [][3]int{old(absX, 150), old(absY, 199), press(1), report, press(0), report}, []touch{{Kind: "down", X: 32768, Y: 64880}, {Kind: "up", X: 32768, Y: 64880}}},
		"outside of what it had promised":           {false, [][3]int{old(absX, 90), old(absY, 900), press(1), report}, []touch{{Kind: "down", X: 0, Y: 65535}}},
		"something was thrown away": {true, [][3]int{id(7), x(100), y(100), report, lost, id(-1), id(9), report, id(-1), report},
			[]touch{{Kind: "down", X: 0, Y: 0}, {Kind: "lost", X: 0, Y: 0}}},
		"the rest comes later":        {true, [][3]int{id(7), x(100), y(100), slot(1), id(8), report, lost}, []touch{{Kind: "down", Two: true}, {Kind: "up", Two: true}, {Kind: "down", Two: true}, {Kind: "lost"}}},
		"thrown away before anything": {true, [][3]int{lost, id(7), report}, nil},
	} {
		p := &pane{x: span{100, 199}, y: span{100, 199}, many: c.many}
		if got := p.read(said(c.says...)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v", name, got)
		}
		// The same in any pieces
		p, got := &pane{x: span{100, 199}, y: span{100, 199}, many: c.many}, []touch(nil)
		for _, e := range c.says {
			if got = append(got, p.read(said(e))...); p.torn && e == report {
				p.torn = false
				break
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s, one by one: %v", name, got)
		}
	}
	p := &pane{} // a sensor that says nothing about itself
	if got := p.read(said(old(absX, 5), press(1), report)); !slices.Equal(got, []touch{{Kind: "down", X: 0, Y: 0}}) {
		t.Error(got)
	}
	p.read(make([]byte, 23))
}

func TestTouchScreen(t *testing.T) {
	for name, c := range map[string]struct {
		lies, abs, keys string
		is, many        bool
	}{
		"touch screen of a laptop":        {"2", "3273800000000003", "400 0 0 0 0 0", true, true},
		"touchpad":                        {"5", "2e0800000000003", "e520 10000 0 0 0 0", false, false},
		"a pen on the screen":             {"2", "1000003", "1c01 0 0 0 0 0", true, false},
		"keyboard":                        {"0", "", "402000000 3803078f800d001 feffffdfffefffff fffffffffffffffe", false, false},
		"mouse of a virtual computer":     {"0", "3", "1f0000 0 0 0 0", false, false},
		"direct, but it only knows where": {"2", "3", "0", false, false},
		"an older one that says little":   {"0", "3", "400 0 0 0 0 0", true, false},
		"a drawing pad":                   {"1", "1000003", "1c01 0 0 0 0 0", false, false},
		"a drawing pad that says little":  {"0", "1000003", "1c01 0 0 0 0 0", false, false},
		"an old touchpad":                 {"0", "3", "420 10000 0 0 0 0", false, false},
		"nothing":                         {"", "", "", false, false},
		"no numbers":                      {"2", "zz", "zz", false, false},
	} {
		if is, many := touchScreen(c.lies, c.abs, c.keys); is != c.is || is && many != c.many {
			t.Error(name, is, many)
		}
	}
	if !bit("1 0", 64) || bit("1 0", 0) || bit("1", 64) || !bit("8000000000000000", 63) {
		t.Error("bit")
	}
}
