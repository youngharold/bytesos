// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"testing"
	"time"
)

// Whatever the day and the hour, the day does not run into AM or PM
func TestTheDayHasRoom(t *testing.T) {
	c, err := newCanvas(1440, 2560, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	for d := time.Date(2026, 9, 1, 1, 11, 0, 0, time.UTC); d.Year() < 2028; d = d.Add(24*time.Hour + 61*time.Minute) {
		c.clear()
		c.time(margin, 170, d)
		// Between the two nothing is drawn: a gap of 40 points somewhere left of AM
		end := margin - 18 + c.width("clock", d.Format("3:04")) - 18 - c.width("body", d.Format("PM"))
		for x := end - 30; x < end-4; x++ {
			for y := 110; y < 190; y++ {
				if c.pix[c.base+x*c.sx+y*c.sy]&0xffffff != 0 {
					t.Fatalf("%s: something stands before AM or PM at %d, %d", d.Format("Monday, January 2, 3:04 PM"), x, y)
				}
			}
		}
	}
}
