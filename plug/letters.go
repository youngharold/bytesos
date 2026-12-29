package main

import "slices"

// A question on the page of text has only a few lines, and somebody stands in front
// of it. So its letters are twice as large as those of the console, where the
// screen has room for that.

// The kernel keeps 32 rows for each letter, however high it is
const letterRows = 32

// doubled makes letters of 16 by 32 points out of those of 8 by 16. A step in a
// slanted line is rounded (Scale2x), so that they do not look like bricks.
func doubled(from []byte, count int) []byte {
	to := make([]byte, count*letterRows*2)
	for c := range count {
		one := from[c*letterRows : c*letterRows+16]
		// The keys on the screen are made of blocks, which lie side by side without notches
		block := !slices.ContainsFunc(one, func(b byte) bool { return b != 0 && b != 0xff })
		at := func(x, y int) bool { return x >= 0 && x < 8 && y >= 0 && y < 16 && one[y]>>(7-x)&1 == 1 }
		for y := range 16 {
			for x := range 8 {
				p, up, down, left, right := at(x, y), at(x, y-1), at(x, y+1), at(x-1, y), at(x+1, y)
				four := [4]bool{p, p, p, p}
				if up != down && left != right && !block {
					if left == up {
						four[0] = up
					}
					if right == up {
						four[1] = up
					}
					if left == down {
						four[2] = down
					}
					if right == down {
						four[3] = down
					}
				}
				for i, on := range four {
					if on {
						px, py := 2*x+i%2, 2*y+i/2
						to[c*letterRows*2+py*2+px/8] |= 0x80 >> (px % 8)
					}
				}
			}
		}
	}
	return to
}
