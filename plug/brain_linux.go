package main

import (
	"errors"
	"io"
	"os"
	"runtime/debug"
	"time"

	"bytesos/ai"
)

// wake brings the AI of the stick into the memory and starts it. With keep it
// also goes onto the disk of this computer and starts there again by itself.
func (h *hardware) wake(shop *workshop, keep bool) (err error) {
	if shop == nil {
		return errors.New("no programs can run here")
	}
	if !h.brain.begin() {
		return errors.New("it is on its way already")
	}
	defer func() {
		if r := recover(); r != nil { // whatever is on a drive must not stop the first program
			note("%v\n%s", r, debug.Stack())
			err = errors.New("something on the drive is broken")
		}
		if h.brain.end(err); err != nil {
			note("the AI of the drive: %v", err)
		}
		h.redraw()
	}()
	return h.bring(shop, keep)
}

func (h *hardware) bring(shop *workshop, keep bool) error {
	h.redraw()
	if shop.isClosed() {
		return errMoved
	}
	w := shop.running(aiName)
	if w == nil {
		j, need, err := h.unpack(shop, keep)
		if err == nil {
			w, err = shop.startNew(aiName, j)
		}
		if err != nil {
			shop.drop(need) // it would only take memory
			return err
		}
		h.woken.Store(w)
	}
	if !keep {
		return nil
	}
	return shop.store(aiName, w)
}

// unpack brings its files into the memory, if there is room for them and for the
// work with them
func (h *hardware) unpack(shop *workshop, keep bool) (j Job, need []piece, err error) {
	var l load
	_, sum := carriesAI(text("/proc/cmdline"))
	f, done, err := h.drive(func(f *os.File) (err error) { l, err = loadOn(f, sum); return err })
	if err != nil {
		return
	}
	defer done()
	if j, need, err = l.job(text("/proc/cpuinfo"), h.cores, h.memoryMB); err != nil {
		return
	}
	j.Keep = keep
	need, err = j.bring(ai.Wishes, need, func(need []piece) error { // what is here already does not come again
		if err := shop.fits(j, need); err != nil {
			return err
		}
		return h.fetch(shop, f, need)
	}, note)
	return
}

// fetch copies files from the drive into the memory. Each must have its sum.
func (h *hardware) fetch(shop *workshop, f io.ReaderAt, need []piece) error {
	var all, here int64
	for _, p := range need {
		all += p.Size
	}
	for _, p := range need {
		// A multiple of 5, so that the screen is not drawn all the time
		from := io.TeeReader(io.NewSectionReader(f, p.At, p.Size), counter(func(n int64) {
			if here += n; h.brain.at(int(here * 20 / all * 5)) {
				h.redraw()
			}
		}))
		if err := shop.take(p.Sum, p.Size, from); err != nil {
			return err
		}
	}
	return nil
}

// keepAI does it for the disk that has just got BytesOS
func (h *hardware) keepAI(f *face) error {
	for range 900 { // until the first program works with the new installation, a slow disk needs a while
		if made, now := h.made.Load(), h.shelved.Load(); made != nil && now != nil && *made == *now {
			return h.wake(f.shop.Load(), true)
		}
		time.Sleep(200 * time.Millisecond)
	}
	return errors.New("the new system on the disk cannot be used yet")
}
