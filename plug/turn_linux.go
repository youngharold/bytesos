// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"os"
	"strconv"
	"time"
)

// The screen of many tablets is built in on its side. The kernel knows about sixty of
// them by their names and turns its letters. For all others somebody has to say it.
const fbcon = "/sys/class/graphics/fbcon/"

// quarters says how far the kernel turns its letters, clockwise
func quarters() int {
	n, _ := strconv.Atoi(text(fbcon + "rotate"))
	return n & 3
}

// tall says whether this screen is higher than it is wide. Only such a one can be built in
// on its side.
func tall() bool {
	p := picture(framebuffer())
	_, err := os.Stat(fbcon + "rotate_all")
	return p[1] > p[0] && err == nil
}

// turnTo brings the picture into another direction, for the letters and the start screen.
// The kernel turns only a console that shows letters. It says nothing when it did not, so
// the start screen has to be gone before.
func (f *face) turnTo(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.want = n + 1; f.live {
		f.fail(errAway) // once does it at its end
		return
	}
	f.turnNow()
	f.write()
}

// turnNow does it. f.mu is locked, and there is no start screen.
func (f *face) turnNow() {
	if f.want == 0 {
		return
	}
	n := f.want - 1
	f.want = 0
	err := os.WriteFile(fbcon+"rotate_all", []byte(strconv.Itoa(n)), 0o200)
	if err != nil || quarters() != n {
		note("the picture does not turn: %v", err)
		return
	}
	note("the picture is turned by %d quarters", n)
}

// turnOn is what somebody at the screen wants: the next direction. A computer that has
// BytesOS on its disk writes it down. When the plug has started it, that is only so for
// what it has just put there itself.
func (h *hardware) turnOn(f *face) {
	n := nextTurn(quarters())
	h.turned.Store(int32(n) + 1)
	f.turnTo(n)
	go func() {
		for range 20 { // the disk may have something else to do
			time.Sleep(3 * time.Second)
			if int(h.turned.Load()) != n+1 { // somebody has turned it again
				return
			}
			if quarters() != n { // not yet, or the kernel did not do it. That must not be written down
				continue
			}
			who := h.belongs
			if h.led.Load() || plugged() {
				made := h.made.Load()
				if made == nil {
					return
				}
				who = func(o Own) bool { return o.Key == *made }
			}
			if !h.busy() && h.retagOf(who, func(t *tag) {
				if int(h.turned.Load()) == n+1 {
					t.Turn = n + 1
				}
			}) == nil {
				return
			}
		}
		note("the direction of the picture could not be written down")
	}()
}

// turnAs brings the picture into the direction that was written down, once
func (h *hardware) turnAs(t tag, f *face) {
	if t.Turn < 1 || t.Turn > 4 || !tall() || !h.turned.CompareAndSwap(0, int32(t.Turn)) || quarters() == t.Turn-1 {
		return
	}
	f.turnTo(t.Turn - 1)
}
