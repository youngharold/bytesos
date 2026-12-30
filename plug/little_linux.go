package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"time"
	"unsafe"

	"bytesos/programs"
	"bytesos/programs/keep"
	cells "bytesos/programs/room"
	"bytesos/programs/run"
)

const (
	onRun   = "on-run"
	runUser = 60206
	runRoom = "/run/little"

	mostTrying  = 4 * time.Minute // a program that has just been written
	mostWriting = 20 * time.Minute
)

// runMain is such a room, see ../programs/room
func runMain() {
	cells.Serve(func() error { return lockHelper(runUser, cells.Asks, nil, nil) }, run.Do)
}

func newRoom() (*exec.Cmd, func(), error) {
	c, group, err := helper{mode: onRun, room: runRoom, user: runUser, group: "little", share: "100000 100000"}.ready(nil)
	if err != nil {
		return nil, nil, err
	}
	return c, func() { group.Close() }, nil
}

// wall is the time that somebody in this room would say
func (f *face) wall() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.look.wall()
}

// step does what somebody has pressed in a program
func (f *face) step(ctx context.Context, h *http.Client, d keep.Deed) {
	p := f.programs.Load()
	if p == nil || ctx.Err() != nil {
		return
	}
	r := p.Do(d, f.wall())
	if d.Do == "away" {
		select {
		case f.news <- struct{}{}: // the list is another one
		default:
		}
		return
	}
	tell := func(r keep.Running) error {
		b, err := json.Marshal(r)
		if err != nil {
			return err
		}
		return put(h, "/program", b)
	}
	if err := tell(r); err != nil && ctx.Err() == nil {
		note("the page of a program: %v", err)
		r.Shown = programs.Shown{Error: "its page could not be shown"}
		tell(r)
	}
	if d.Do == "open" || d.Do == "ready" {
		select {
		case f.news <- struct{}{}:
		default:
		}
	}
}

// wall is what a clock on the wall shows
func (l screenful) wall() time.Time {
	return time.Now().UTC().Add(time.Duration(l.Ahead) * time.Second)
}

// makeHere lets the stronger AI write a program that somebody wants
func (h *hardware) makeHere(f *face, x *far, w *way) error {
	o := f.wished.Swap(nil)
	if o == nil || time.Since(o.At) > 10*time.Second {
		return nil
	}
	if o.Wish = typed(o.Wish); o.Wish == escape || len(o.Wish) > 2*mostAsked {
		return nil
	}
	old := keep.Program{}
	if o.Change != "" {
		var ok bool
		if old, ok = h.programs.Get(o.Change); !ok || o.Repair && old.Fault == "" {
			return nil
		}
	}
	if o.Wish == "" && !o.Repair {
		return nil
	}
	if x.now() == (strong{}) {
		a, gone := f.at(sheet("It takes a stronger AI to write a program", "The small AI of this computer is too small for that. A stronger one can do it: one of a company, with your key, or a larger one in your home.",
			"Press Enter to choose one. Esc goes back."))
		if a == escape || gone {
			return nil
		}
		if err := h.strongHere(f, x, w); err != nil {
			return err
		}
	}
	s := x.now()
	m, err := s.model()
	if err != nil || s == (strong{}) {
		return nil
	}
	seen, text := o.Order(old)
	if !mayMake(f.at, plainText(seen), plainAll(text), s.name(), m) {
		return nil
	}
	l, err := o.Write(old, s.name(), func(try int, text string) (string, error) {
		what := s.name() + " writes your program."
		if try > 1 {
			what = "The program is there, but there was still a mistake in it. " + s.name() + " repairs it."
		}
		return waitingFor(mostWriting, f, s.name(), what+" That can take some minutes, with a large AI at home up to twenty.", func(ctx context.Context) (string, error) { return askRaw(ctx, w, s, text) })
	}, func(text string) error {
		_, err := waitingFor(mostTrying, f, "the program", "This computer tries the program. It presses everything that can be pressed.", func(ctx context.Context) (string, error) {
			if err := h.rooms.Check(ctx, text); err != nil {
				return "", err
			}
			return "", h.programs.MayFit(text, o.Change, f.wall())
		})
		return err
	})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	if err != nil {
		return err
	}
	name, err := h.programs.Add(context.Background(), l, o.Change, f.wall())
	if err != nil {
		return err
	}
	f.opening.Store(&name)
	return nil
}

// receive tries a program that was sent, and puts it into the list
func (h *hardware) receive(ctx context.Context, f *face, l keep.Program, most int) (string, error) {
	if !h.trying.TryLock() {
		return "", errTrying
	}
	defer h.trying.Unlock()
	if name, ok := h.programs.Same(l.Text); ok { // sent once more, the answer was lost
		return name, nil
	}
	if n := len(h.programs.Names()); n >= most {
		return "", fmt.Errorf("there are %d programs already. Take one away first", n)
	}
	ctx, end := context.WithTimeout(ctx, mostTrying)
	defer end()
	if err := h.rooms.Check(ctx, l.Text); err != nil {
		return "", err
	}
	name, err := h.programs.Add(ctx, l, "", f.wall())
	if err != nil {
		return "", err
	}
	select {
	case f.news <- struct{}{}: // the list is another one
	default:
	}
	return name, nil
}

// keepLittles writes them onto the disk of an installation, like keepFar
func (h *hardware) keepLittles(all []keep.Program) error {
	where, own, err := ownHome("/sys", "/dev")
	if err != nil {
		return err
	}
	if own.Key == "" || h.guestOf(own) {
		h.programs.Belong("", true)
		return nil
	}
	if !h.programs.Has(own.Key) { // nobody has read yet what is there
		found, err := littlesOf(where, own)
		if err != nil {
			return err
		}
		if all, err = h.programs.Join(own.Key, found); err != nil {
			return err
		}
	}
	wrote, name, err := h.ownDisk(func(o Own) bool { return o.Key == own.Key }, func(d disk, size, at int64, own Own) error {
		return putLittles(d, size, at, own, all)
	})
	if wrote {
		h.did.Store(&name)
	}
	if err == nil {
		h.programs.Belong(own.Key, false)
	}
	return err
}

func littlesOf(disk string, own Own) ([]keep.Program, error) {
	f, err := os.Open("/dev/" + disk)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var size int64
	if err := control(f, blkgetsize, uintptr(unsafe.Pointer(&size))); err != nil {
		return nil, err
	}
	at, err := keepsAt(f)
	if err != nil {
		return nil, err
	}
	return getLittles(f, size, at, own)
}
