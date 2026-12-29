package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"bytesos/programs"
	"bytesos/programs/run"
)

const (
	onRun   = "on-run"
	runUser = 60206
	runRoom = "/run/little"
)

// What a small program's room may ask the kernel for: memory, the time, and its two pipes
var runAsks = []int{
	syscall.SYS_READ, syscall.SYS_WRITE, syscall.SYS_CLOSE, syscall.SYS_MMAP, syscall.SYS_MPROTECT, syscall.SYS_MUNMAP, syscall.SYS_MADVISE,
	syscall.SYS_RT_SIGACTION, syscall.SYS_RT_SIGPROCMASK, syscall.SYS_RT_SIGRETURN, syscall.SYS_SIGALTSTACK, syscall.SYS_SCHED_YIELD, syscall.SYS_NANOSLEEP,
	syscall.SYS_GETPID, syscall.SYS_GETTID, syscall.SYS_TGKILL, syscall.SYS_FUTEX, syscall.SYS_SCHED_GETAFFINITY, syscall.SYS_CLOCK_GETTIME, syscall.SYS_CLOCK_NANOSLEEP,
	syscall.SYS_EXIT, syscall.SYS_EXIT_GROUP, syscall.SYS_EPOLL_CREATE1, syscall.SYS_EPOLL_CTL, syscall.SYS_EPOLL_PWAIT, syscall.SYS_EVENTFD2, syscall.SYS_FCNTL,
	318, // getrandom
}

type runOrder struct {
	programs.Step
	Check bool `json:"check,omitempty"`
}

// runMain is the room. It gets steps one after the other, and has nothing but them.
func runMain() {
	debug.SetMemoryLimit(90 << 20)
	debug.SetMaxStack(32 << 20)
	out := json.NewEncoder(os.Stdout)
	if err := lockHelper(runUser, runAsks, nil, nil); err != nil {
		out.Encode(programs.Shown{Error: "its room could not be locked: " + err.Error()})
		os.Exit(1)
	}
	for in := json.NewDecoder(os.Stdin); ; {
		var o runOrder
		if in.Decode(&o) != nil {
			os.Exit(0)
		}
		var s programs.Shown
		if !o.Check {
			s = run.Do(o.Step)
		} else if err := programs.Check(o.Text, run.Do); err != nil {
			s.Error = err.Error()
		}
		if out.Encode(s) != nil {
			os.Exit(0)
		}
	}
}

// runners has a room for the program that is on the screen. It stays for a minute after the
// last step, so a clock does not need a new one each second.
type runners struct {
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

const (
	mostStep    = 20 * time.Second // an old computer is slow
	mostTime    = 5 * time.Second  // nobody waits for a clock
	mostCheck   = 3 * time.Minute
	mostWriting = 20 * time.Minute
	mostAnswer  = 1 << 20
	idleRoom    = time.Minute
)

func newRoom() (*cellar, error) {
	c, group, err := helper{mode: onRun, room: runRoom, user: runUser, group: "little", share: "100000 100000"}.ready(nil)
	if err != nil {
		return nil, err
	}
	defer group.Close()
	r := &cellar{c: c}
	c.Stdin = nil
	if r.in, err = c.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	r.left = &io.LimitedReader{R: out, N: mostAnswer}
	r.out = json.NewDecoder(r.left)
	return r, c.Start()
}

func (r *cellar) close() {
	r.c.Process.Kill()
	r.in.Close()
	r.c.Wait()
}

var errRoom = errors.New("it needs too much memory, or it never ends")

func (r *cellar) ask(o runOrder, most time.Duration) (s programs.Shown, err error) {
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

func (r *runners) step(name string, s programs.Step) programs.Shown {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.idle != nil {
		r.idle.Stop()
	}
	if r.name != name {
		r.leave()
	}
	if r.room == nil {
		n, err := newRoom()
		if err != nil {
			return programs.Shown{Error: "there is no room for it: " + err.Error()}
		}
		r.room, r.name = n, name
	}
	most := mostStep
	if s.Do == "time" {
		most = mostTime
	}
	r.now.Store(&stepping{name, r.room})
	out, err := r.room.ask(runOrder{Step: s}, most)
	r.now.Store(nil)
	if err != nil {
		r.leave()
		return programs.Shown{Error: err.Error()}
	}
	this := r.room
	r.idle = time.AfterFunc(idleRoom, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.room == this {
			r.leave()
		}
	})
	return out
}

// leave needs r.mu
func (r *runners) leave() {
	if r.room != nil {
		r.room.close()
	}
	r.room, r.name = nil, ""
}

func (r *runners) end(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.name == name {
		r.leave()
	}
}

func (r *runners) stop(name string) {
	if w := r.now.Load(); w != nil && w.name == name {
		w.room.c.Process.Kill()
	}
}

func (r *runners) check(ctx context.Context, text string) error {
	n, err := newRoom()
	if err != nil {
		return err
	}
	defer n.close()
	defer context.AfterFunc(ctx, func() { n.c.Process.Kill() })()
	s, err := n.ask(runOrder{Step: programs.Step{Text: text}, Check: true}, mostCheck)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil && s.Error != "" {
		err = errors.New(s.Error)
	}
	return err
}

// wall is the time that somebody in this room would say
func (f *face) wall() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.look.wall()
}

// step does what somebody has pressed in a program
func (f *face) step(ctx context.Context, h *http.Client, d deed) {
	p := f.programs.Load()
	if p == nil || ctx.Err() != nil {
		return
	}
	r := p.do(d, f.wall())
	if d.Do == "away" {
		select {
		case f.news <- struct{}{}: // the list is another one
		default:
		}
		return
	}
	tell := func(r running) error {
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
	if d.Do == "open" {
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
	if o == nil || time.Since(o.at) > 10*time.Second {
		return nil
	}
	if o.Wish = typed(o.Wish); o.Wish == escape || len(o.Wish) > 2*mostAsked {
		return nil
	}
	old := little{}
	if o.Change != "" {
		var ok bool
		if old, ok = h.programs.get(o.Change); !ok || o.Repair && old.fault == "" {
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
	seen, text := o.order(old)
	if !mayMake(f.at, plainText(seen), plainAll(text), s.name(), m) {
		return nil
	}
	l, err := o.write(old, s.name(), func(try int, text string) (string, error) {
		what := s.name() + " writes your program."
		if try > 1 {
			what = "The program is there, but there was still a mistake in it. " + s.name() + " repairs it."
		}
		return waitingFor(mostWriting, f, s.name(), what+" That can take some minutes, with a large AI at home up to twenty.", func(ctx context.Context) (string, error) { return askRaw(ctx, w, s, text) })
	}, func(text string) error {
		_, err := waitingFor(mostCheck+time.Minute, f, "the program", "This computer tries the program. It presses everything that can be pressed.", func(ctx context.Context) (string, error) {
			if err := h.programs.run.check(ctx, text); err != nil {
				return "", err
			}
			return "", h.programs.mayFit(text, o.Change, f.wall())
		})
		return err
	})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	if err != nil {
		return err
	}
	name, err := h.programs.add(l, o.Change, f.wall())
	if err != nil {
		return err
	}
	f.opening.Store(&name)
	return nil
}

// keepLittles writes them onto the disk of an installation, like keepFar
func (h *hardware) keepLittles(all []little) error {
	where, own, err := ownHome("/sys", "/dev")
	if err != nil {
		return err
	}
	if own.Key == "" || h.guestOf(own) {
		h.programs.belong("", true)
		return nil
	}
	if !h.programs.has(own.Key) { // nobody has read yet what is there
		found, err := littlesOf(where, own)
		if err != nil {
			return err
		}
		if all, err = h.programs.join(own.Key, found); err != nil {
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
		h.programs.belong(own.Key, false)
	}
	return err
}

func littlesOf(disk string, own Own) ([]little, error) {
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
