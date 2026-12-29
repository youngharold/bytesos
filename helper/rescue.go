package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Somebody closes the window, signs out or switches the computer off while a
// repair runs. Windows then gives the helper about five seconds. hold says
// beforehand what has to be put right in that time, and release takes it back.
func (h *helper) hold(back func()) (release func()) {
	h.guard.Lock()
	defer h.guard.Unlock()
	h.holds++
	n := h.holds
	h.held[n] = back
	return func() { h.together(func() { delete(h.held, n) }) }
}

// together does something that a rescue must not come in the middle of
func (h *helper) together(do func()) {
	h.guard.Lock()
	defer h.guard.Unlock()
	do()
}

// rescue puts right what is held, the newest first, and clears up. It keeps the
// lock, so that the repair cannot go on beside it: the program ends right after.
func (h *helper) rescue() {
	h.hurry() // whoever has the lock and waits for a service lets go of it
	h.guard.Lock()
	for n := h.holds; n > 0; n-- {
		if back := h.held[n]; back != nil {
			back()
		}
	}
	h.throwAway()
}

// inTime is ctx, but it ends four seconds after a rescue has begun. It is for what
// is done under the lock, for which the rescue has to wait.
func (h *helper) inTime(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	forget := context.AfterFunc(h.last, func() { time.AfterFunc(4*time.Second, cancel) })
	return ctx, func() { forget(); cancel() }
}

// keep makes a folder that only administrators can open, for the way back and
// for what programs of Windows write. It is gone when the helper ends.
func (h *helper) keep(in string) (dir string, err error) {
	h.together(func() {
		if dir, err = h.c.private(in); err == nil {
			h.kept = append(h.kept, dir)
		}
	})
	return
}

// clear leaves nothing behind
func (h *helper) clear() { h.together(h.throwAway) }

func (h *helper) throwAway() {
	for _, k := range h.kept {
		os.RemoveAll(k)
	}
	h.kept = nil
}

const keptName = "bytesos-kept-"

// leftovers clears up after a helper that could not do it itself, because the
// computer lost its power
func (h *helper) leftovers() {
	for _, d := range []string{h.c.folder("windows temp"), filepath.Dir(h.c.folder("print jobs"))} {
		if all, _ := os.ReadDir(d); filepath.IsAbs(d) {
			for _, e := range all {
				if e.IsDir() && len(e.Name()) > len(keptName) && e.Name()[:len(keptName)] == keptName && !slices.Contains(h.kept, filepath.Join(d, e.Name())) {
					os.RemoveAll(filepath.Join(d, e.Name()))
				}
			}
		}
	}
}
