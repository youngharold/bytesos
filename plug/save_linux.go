package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bytesos/windows"
)

// Home can get a copy of what people have on the disks of this computer. The helper of
// check_linux.go finds and reads the files, and the first program only carries what comes
// out of it to the door. Letters and pictures are private, so each time somebody has to
// say yes at this computer, whatever home may do otherwise.

const (
	slowest = 10 * time.Minute // a dying disk may give no answer for so long
	fullest = time.Hour        // and whoever takes the copy may take nothing for so long
)

// busy: half a system on a disk helps nobody, and half a copy neither. As long as it is
// true, nothing but the plug itself may end this system.
func (h *hardware) busy() bool { return h.doing() != "" || h.saving.Load() || h.mending.Load() }

// saves keeps everybody away who wants to put a system on a disk meanwhile
func (h *hardware) saves() (done func(), err error) {
	if !h.job.TryLock() {
		return nil, errors.New("a disk is being written just now. Try it again when that is done")
	}
	h.saving.Store(true)
	return sync.OnceFunc(func() {
		h.saving.Store(false)
		h.job.Unlock()
	}), nil
}

// files writes the copy to w. began says that something of it is out already.
func (h *hardware) files(ctx context.Context, f *face, w io.Writer) (began bool, err error) {
	from, err := h.sources(ctx)
	if err != nil {
		return false, err
	}
	if !h.setting.CompareAndSwap(false, true) {
		return false, errors.New("somebody is busy at its screen")
	}
	defer h.setting.Store(false)
	done, err := h.saves()
	if err != nil {
		return false, err
	}
	defer done()
	defer f.keep()()
	if a := f.ask(mayCopy(), patience, func() bool { return ctx.Err() != nil }); !isYes(a, "yes") {
		return false, errors.New("nobody at that computer has said yes")
	}
	note("home gets a copy of the files on %v, somebody here has said yes", from.windows)
	return h.carry(ctx, f, from, w, copying)
}

// sources are the parts of the disks with files of a Windows
func (h *hardware) sources(ctx context.Context) (from places, err error) {
	ctx, stop := context.WithTimeout(ctx, 2*time.Minute)
	defer stop()
	from, err = h.places(ctx)
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return from, errors.New("the disk does not answer. It may be dying")
	case err != nil:
		return from, err
	case len(from.windows) == 0 && from.locked:
		return from, errLocked
	case len(from.windows) == 0 && len(from.dead) > 0:
		return from, errors.New("its disk cannot be read. It may be dying, and then only people with special tools can save what is on it")
	case len(from.windows) == 0:
		return from, errors.New("there is no disk with files of a Windows that can be read")
	}
	return from, nil
}

// not says for the last file of the copy what else is there, one in each line
func (p places) not() (all []string) {
	for _, d := range p.dead {
		all = append(all, d+": it cannot be read")
	}
	for _, o := range p.other {
		all = append(all, o+": no Windows has made it, so I have not looked into it")
	}
	if p.locked {
		all = append(all, "Another part of a disk: BitLocker has encrypted it")
	}
	return
}

// carry starts the helper that reads, and gives what it says to w. page is what the
// screen shows meanwhile.
func (h *hardware) carry(ctx context.Context, f *face, from places, w io.Writer, page func(bytes int64) string) (began bool, err error) {
	if !h.alone() {
		return false, errors.New("I am still busy with that disk")
	}
	defer h.looks.Add(-1)
	defer func() { note("the copy has ended: %v", err) }()

	room := diskHelper
	c, group, err := room.ready(fmt.Appendf(nil, "files %d\n%s", len(from.windows), strings.Join(from.not(), "\n")))
	if err != nil {
		return false, err
	}
	defer group.Close()
	for _, p := range from.windows {
		first, stop := context.WithTimeout(ctx, 2*time.Minute)
		d, err := h.open(first, p)
		if stop(); err != nil {
			return false, err
		}
		defer d.Close()
		c.ExtraFiles = append(c.ExtraFiles, d)
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return false, err
	}
	alive, says, err := os.Pipe()
	if err != nil {
		return false, err
	}
	defer alive.Close()
	c.Stderr = says
	err = c.Start()
	says.Close()
	if err != nil {
		return false, err
	}
	h.looks.Add(1)
	ctx, because := context.WithCancelCause(ctx)
	stop := func() { because(errors.New("it was stopped")) }
	defer stop()
	calm := context.AfterFunc(ctx, func() {
		c.Process.Kill()
		out.Close()
		hurry(w) // whoever takes the copy may have stopped taking
	})
	defer calm()
	slow := time.AfterFunc(slowest, func() { because(errors.New("the disk does not answer any more")) })
	defer slow.Stop()
	full := time.AfterFunc(fullest, func() { because(errors.New("nothing of it was taken for an hour")) })
	full.Stop() // until there is something to take
	defer full.Stop()
	var gives atomic.Bool // the disk has time while somebody takes what is there already
	go func() {           // each answer of the disk counts, also when nothing comes of it
		for b := make([]byte, 64); ; {
			if _, err := alive.Read(b); err != nil || ctx.Err() != nil {
				return
			}
			if !gives.Load() {
				slow.Reset(slowest)
			}
		}
	}()

	var bytes atomic.Int64
	shown := make(chan bool)
	go func() { // somebody here can see how far it is, and stop it
		defer close(shown)
		for ctx.Err() == nil {
			next := time.Now().Add(5 * time.Second)
			if f.ask(page(bytes.Load()), patience, func() bool { return ctx.Err() != nil || time.Now().After(next) }) == escape {
				stop()
			}
		}
	}()
	b, whole := make([]byte, 256<<10), false
	for err == nil {
		var n int
		if n, err = out.Read(b); n > 0 {
			gives.Store(true)
			slow.Stop()
			full.Reset(fullest)
			if _, e := w.Write(b[:n]); e != nil {
				err = e
			}
			full.Stop()
			slow.Reset(slowest)
			gives.Store(false)
			bytes.Add(int64(n))
		}
	}
	whole = err == io.EOF
	ended := make(chan error, 1)
	go func() {
		defer h.looks.Add(-1)
		ended <- c.Wait()
	}()
	if whole {
		select {
		case err = <-ended: // it says with its last word whether all went well
		case <-time.After(10 * time.Second):
			err = errors.New("the part that reads the disk does not end")
		}
	}
	calm() // from here on nobody is hurried, the last words are on their way
	if ctx.Err() != nil {
		if err = context.Cause(ctx); errors.Is(err, context.Canceled) {
			err = errors.New("home is gone")
		}
	}
	c.Process.Kill()
	stop()
	<-shown
	return bytes.Load() > 0, err
}

// hurry ends a write that waits for somebody who does not take it
func hurry(w io.Writer) {
	switch w := w.(type) {
	case http.ResponseWriter:
		http.NewResponseController(w).SetWriteDeadline(time.Now())
	case *os.File:
		w.SetWriteDeadline(time.Now())
	}
}

// copyOut is the work of the helper. Its disks are the files from number 3 on. not has
// one line for each part of a disk that nobody can read or that is something else.
func copyOut(w io.Writer, disks int, not string) error {
	c, found := windows.NewCopy(w), 0
	told := time.Now()
	alive := func() { // the first program wants to know that the disk still answers
		if time.Since(told) > 5*time.Second {
			told = time.Now()
			os.Stderr.Write([]byte{'.'})
		}
	}
	for n := range disks {
		name := fmt.Sprintf("Disk %d", n+1)
		f := os.NewFile(uintptr(3+n), name)
		size, err := f.Seek(0, io.SeekEnd)
		var d *windows.Disk
		if err == nil {
			d, err = windows.Open(windows.Weak(f, alive), size)
		}
		if err != nil {
			c.Not(name, err)
			continue
		}
		top := name + "/"
		if _, err := d.Find("Windows/System32/config"); err == nil {
			if found++; found == 1 { // the disk with Windows itself is the one that everybody means
				top = ""
			}
		}
		if err := c.Add(d, top); err != nil {
			return err
		}
	}
	for l := range strings.Lines(not) {
		what, why, _ := strings.Cut(strings.TrimSpace(l), ": ")
		c.Not(what, errors.New(why))
	}
	return c.Close()
}
