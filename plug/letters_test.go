package main

import (
	"slices"
	"testing"
)

func TestDoubled(t *testing.T) {
	from := make([]byte, 2*letterRows)
	from[letterRows], from[letterRows+1], from[letterRows+15] = 0x80, 0x40, 0xff // the second letter: a step, and a line at the bottom
	b := doubled(from, 2)
	if len(b) != 2*letterRows*2 || slices.Max(b[:letterRows*2]) != 0 {
		t.Fatal("an empty letter is not empty")
	}
	row := func(y int) uint16 { return uint16(b[letterRows*2+2*y])<<8 | uint16(b[letterRows*2+2*y+1]) }
	if row(30) != 0xffff || row(31) != 0xffff || row(29) != 0 {
		t.Errorf("the line: %x %x %x", row(29), row(30), row(31))
	}
	// Two points that touch at a corner become a slanted line without a gap
	if row(0) != 0xc000 || row(1) != 0xe000 || row(2) != 0x7000 || row(3) != 0x3000 {
		t.Errorf("the step: %016b %016b %016b %016b", row(0), row(1), row(2), row(3))
	}
}

// The keys on the screen are such blocks
func TestDoubledBlock(t *testing.T) {
	from := make([]byte, letterRows)
	for y := range 8 {
		from[y] = 0xff
	}
	for i, b := range doubled(from, 1) {
		if want := byte(0xff); i < 32 && b != want || i >= 32 && b != 0 {
			t.Fatalf("a notch in row %d: %x", i/2, b)
		}
	}
}
