// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
)

// Only the squares with something on them are cleared, compared and sent. It must look as if
// all of them were, whatever is drawn and however the device is held.
func TestTiles(t *testing.T) {
	dice := rand.New(rand.NewPCG(1, 2))
	for _, size := range [][2]int{{1440, 2560}, {333, 517}, {64, 128}} {
		c, err := newCanvas(size[0], size[1], topLeft)
		if err != nil {
			t.Fatal(err)
		}
		all, _ := newCanvas(size[0], size[1], topLeft)
		old, seen := make([]uint32, len(c.pix)), make([]uint32, len(c.pix))
		sent := 0
		for n := range 60 {
			turn := dice.IntN(4)
			c.face(turn)
			all.face(turn)
			c.dx, c.dy = dice.IntN(37)-18, dice.IntN(37)-18
			all.dx, all.dy = c.dx, c.dy
			for i := range all.tiles {
				all.tiles[i] = inked
			}
			c.clear()
			all.clear()
			for range dice.IntN(6) {
				x, y, w, h, k := dice.IntN(c.w+200)-100, dice.IntN(c.h+200)-100, dice.IntN(400), dice.IntN(90), rgb{uint8(dice.IntN(256)), 200, 90}
				kind := dice.IntN(3)
				for _, c := range []*canvas{c, all} {
					switch kind {
					case 0:
						c.fill(rect{x, y, w, h}, k)
					case 1:
						c.dot(x, y, float64(1+h), k)
					case 2:
						c.text("title", x, y, k, "Programs, 12:46")
					}
				}
			}
			if !slices.Equal(c.pix, all.pix) {
				t.Fatalf("%v, picture %d: something is left from the one before", size, n)
			}
			if n%7 == 5 { // one that nobody has sent
				continue
			}
			for _, l := range c.changes(old) {
				copy(seen[l[0]*c.nw:l[1]*c.nw], c.pix[l[0]*c.nw:l[1]*c.nw])
				sent += l[1] - l[0]
			}
			if !slices.Equal(seen, all.pix) || !slices.Equal(old, all.pix) {
				t.Fatalf("%v, picture %d: the screen shows something else", size, n)
			}
		}
		if len(c.changes(old)) > 0 {
			t.Error("the same picture is sent again")
		}
		t.Logf("%v: %d %% of the lines were sent", size, 100*sent/(60*size[1]))
	}
}

func BenchmarkClock(b *testing.B) {
	c, _ := newCanvas(1440, 2560, topLeft)
	old := make([]uint32, len(c.pix))
	for i := 0; b.Loop(); i++ {
		c.clear()
		c.fill(rect{100, 236, 2360, 2}, deep)
		c.text("title", 160, 170, white, "Clock")
		c.text("title", 160, 470, white, fmt.Sprint(i))
		c.changes(old)
	}
}
