// SPDX-License-Identifier: GPL-2.0-only

// Package room is where a small program runs: a process of its own that gets one step after
// the other through a pipe, and has nothing but them. Serve is inside, Rooms is outside.
package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime/debug"
	"runtime/metrics"
	"sync"
	"sync/atomic"
	"time"

	"bytesos/programs"
	"bytesos/programs/keep"
)

type order struct {
	programs.Step
	Check bool          `json:"check,omitempty"`
	Most  time.Duration `json:"most"`
}

const (
	mostStep   = 10 * time.Second // an old computer is slow
	mostTime   = 5 * time.Second  // nobody waits for a clock
	mostCheck  = 3 * time.Minute
	mostAnswer = 1 << 20
	mostLive   = 64 << 20 // memory in use after cleaning up, during one step
	idle       = time.Minute
)

// Serve is the room. lock takes everything away from it before the first step.
func Serve(lock func() error, do func(programs.Step) programs.Shown) {
	debug.SetMemoryLimit(90 << 20)
	debug.SetMaxStack(32 << 20)
	out := json.NewEncoder(os.Stdout)
	if err := lock(); err != nil {
		out.Encode(programs.Shown{Error: "its room could not be locked: " + err.Error(), Ours: true})
		os.Exit(1)
	}
	for in := json.NewDecoder(os.Stdin); ; {
		var o order
		if in.Decode(&o) != nil {
			os.Exit(0)
		}
		// Whoever sent it ends this process when it takes too long. But somebody has to do
		// that as well when that one is gone
		alone := time.AfterFunc(o.Most+2*time.Second, func() { os.Exit(1) })
		done := make(chan bool)
		go tooMuch(done)
		var s programs.Shown
		if !o.Check {
			s = do(o.Step)
		} else if err := programs.Check(o.Text, do); err != nil {
			s.Error = err.Error()
		}
		alone.Stop()
		close(done)
		if out.Encode(s) != nil {
			os.Exit(0)
		}
	}
}

// tooMuch ends a step that keeps more and more. The limits of the room would stop it as
// well, but on a slow device only after many seconds: until then Go cleans up all the time.
func tooMuch(done <-chan bool) {
	live := []metrics.Sample{{Name: "/gc/heap/live:bytes"}}
	for look := time.NewTicker(50 * time.Millisecond); ; {
		select {
		case <-done:
			look.Stop()
			return
		case <-look.C:
			if metrics.Read(live); live[0].Value.Kind() == metrics.KindUint64 && live[0].Value.Uint64() > mostLive {
				os.Exit(1)
			}
		}
	}
}

// Rooms has a room for the program that is on the screen. It stays for a minute after the
// last step, so a clock does not need a new one each second.
type Rooms struct {
	// New makes ready to start the process that calls Serve. The second one is for
	// afterwards, whether it has started or not.
	New func() (*exec.Cmd, func(), error)

	mu   sync.Mutex
	name string
	room *cellar
	idle *time.Timer

	now atomic.Pointer[stepping] // the step that is being done
}

type stepping struct {
	name string
	room *cellar
}

// cellar is such a room, as long as it is there
type cellar struct {
	c    *exec.Cmd
	in   io.WriteCloser
	out  *json.Decoder
	left *io.LimitedReader
}

func (r *Rooms) open() (*cellar, error) {
	c, after, err := r.New()
	if err != nil {
		return nil, err
	}
	defer after()
	n := &cellar{c: c}
	c.Stdin = nil
	if n.in, err = c.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	n.left = &io.LimitedReader{R: out, N: mostAnswer}
	n.out = json.NewDecoder(n.left)
	return n, c.Start()
}

func (r *cellar) close() {
	r.c.Process.Kill()
	r.in.Close()
	r.c.Wait()
}

var errRoom = errors.New("it needs too much memory, or it never ends")

func (r *cellar) ask(o order, most time.Duration) (s programs.Shown, err error) {
	o.Most = most
	b, err := json.Marshal(o)
	if err != nil {
		return s, err
	}
	end := time.AfterFunc(most, func() { r.c.Process.Kill() })
	defer end.Stop()
	r.left.N = mostAnswer
	if _, err := r.in.Write(append(b, '\n')); err != nil {
		return s, errRoom
	}
	if r.out.Decode(&s) != nil {
		return s, errRoom
	}
	return s, nil
}

func noRoom(err error) error { return fmt.Errorf("there is no room to run it in: %w", err) }

func (r *Rooms) Step(name string, s programs.Step) programs.Shown {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.idle != nil {
		r.idle.Stop()
	}
	if r.name != name {
		r.leave()
	}
	if r.room == nil {
		n, err := r.open()
		if err != nil {
			return programs.Shown{Error: noRoom(err).Error(), Ours: true}
		}
		r.room, r.name = n, name
	}
	most := mostStep
	if s.Do == "time" {
		most = mostTime
	}
	r.now.Store(&stepping{name, r.room})
	out, err := r.room.ask(order{Step: s}, most)
	r.now.Store(nil)
	if err != nil {
		r.leave()
		return programs.Shown{Error: err.Error()}
	}
	if out.Ours { // this room is over, the next step gets another one
		r.leave()
		return out
	}
	this := r.room
	r.idle = time.AfterFunc(idle, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.room == this {
			r.leave()
		}
	})
	return out
}

// leave needs r.mu
func (r *Rooms) leave() {
	if r.room != nil {
		r.room.close()
	}
	r.room, r.name = nil, ""
}

// End closes the room of this one
func (r *Rooms) End(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.name == name {
		r.leave()
	}
}

// Stop does so in the middle of a step
func (r *Rooms) Stop(name string) {
	if w := r.now.Load(); w != nil && w.name == name {
		w.room.c.Process.Kill()
	}
}

// Check tries a new one in a room of its own
func (r *Rooms) Check(ctx context.Context, text string) error {
	n, err := r.open()
	if err != nil {
		return keep.NotIts{Err: noRoom(err)}
	}
	defer n.close()
	defer context.AfterFunc(ctx, func() { n.c.Process.Kill() })()
	s, err := n.ask(order{Step: programs.Step{Text: text}, Check: true}, mostCheck)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && s.Error != "" {
		if err = errors.New(s.Error); s.Ours {
			err = keep.NotIts{Err: err}
		}
	}
	return err
}
