package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// face is what this computer shows on its own screen. There are two of them: a
// page of text, which this program writes itself and which always works, and the
// start screen, ../start/pc.go. That one is a program without any rights, locked in
// like the programs of home, with the screen and the mouse as its only devices.
// Whenever it does not do its work, the page of text is there again.
type face struct {
	tty   *os.File
	texts chan string
	keys  *presses // for the first program
	shop  atomic.Pointer[workshop]

	mu    sync.Mutex
	page  string
	look  screenful
	start *http.Client  // the start screen, or nil while the page of text is shown
	fail  func(error)   // ends it
	news  chan struct{} // look has changed
	last  time.Time     // when a key was pressed
	deaf  time.Time     // until then keys were meant for the start screen
}

func newFace(tty *os.File, keys *presses) *face {
	f := &face{tty: tty, keys: keys, texts: make(chan string, 1), news: make(chan struct{}, 1)}
	// One key can stop a console, and whoever writes there waits. So this program
	// never does it itself, and only the newest page counts
	go func() {
		for s := range f.texts {
			if tty != nil {
				// Our purple in place of the one the console came with
				fmt.Fprint(tty, "\x1b]PDb07cf0\x1b[H\x1b[2J\x1b[?25l"+strings.ReplaceAll(s, "\n", "\r\n"))
			}
		}
	}()
	return f
}

func (f *face) show(l screenful, page string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.look, f.page = l, page
	if f.start == nil {
		f.write()
	}
	select {
	case f.news <- struct{}{}:
	default:
	}
}

// write brings the page of text to the console. f.mu is locked.
func (f *face) write() {
	select {
	case <-f.texts:
	default:
	}
	select {
	case f.texts <- f.page:
	default:
	}
}

// typed takes what the keyboard sent. Who shows something also gets the keys. On
// the page of text a letter in the middle of a word is no order.
func (f *face) typed(b []byte) {
	now := time.Now()
	f.mu.Lock()
	h, fail := f.start, f.fail
	alone := len(b) == 1 && now.Sub(f.last) > 700*time.Millisecond && now.After(f.deaf)
	f.last = now
	f.mu.Unlock()
	if h == nil {
		if alone {
			f.keys.add(b[0])
		}
	} else if err := put(h, "/keys", b); err != nil {
		fail(err)
	}
}

const faceMB = 160

// run keeps the start screen on the screen. When it fails three times in a short
// time nobody tries again.
func (f *face) run() {
	if _, err := os.Stat("/dev/fb0"); err != nil {
		note("no start screen: this screen shows only text")
		return
	}
	if mb := field("/proc/meminfo", "MemTotal:") >> 10; mb < 700 {
		note("no start screen: %d MB of memory are too few", mb)
		return
	}
	for tries := 0; tries < 3; tries++ {
		began := time.Now()
		note("the start screen: %v", f.once())
		if time.Since(began) > 10*time.Minute {
			tries = 0
		}
		time.Sleep(3 * time.Second)
	}
}

func (f *face) once() error {
	if err := limits(); err != nil {
		return err
	}
	in := inside{Dir: "/run/face", Files: map[string]string{"start": "/start"}, Run: []string{"start", "-computer"}, User: 60100, MemoryMB: faceMB, Screen: true}
	if err := os.MkdirAll(in.Dir, 0o755); err != nil {
		return err
	}
	says := new(tail)
	wait, end, err := beginLocked("face", Job{MemoryMB: faceMB, Percent: 100}, in, says)
	if err != nil {
		return err
	}
	ctx, fail := context.WithCancelCause(context.Background())
	defer fail(nil)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		if err := wait(); err == nil {
			fail(errors.New("it has ended"))
		} else {
			fail(err)
		}
	}()
	defer func() {
		end()
		<-gone
	}()
	socket := filepath.Join(in.Dir, "talk", "door.sock")
	h := &http.Client{Transport: &http.Transport{MaxResponseHeaderBytes: 4 << 10, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialDoor(ctx, socket)
	}}}
	defer h.CloseIdleConnections()
	for began := time.Now(); ; {
		_, err := get(ctx, h, "/hello", 5*time.Second)
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return fmt.Errorf("%w. %s", context.Cause(ctx), says)
		}
		if time.Since(began) > 30*time.Second {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}

	// From here on the console keeps its letters to itself
	f.console(true)
	f.mu.Lock()
	f.start, f.fail = h, fail
	f.mu.Unlock()
	defer func() {
		f.console(false)
		f.mu.Lock()
		f.start, f.deaf = nil, time.Now().Add(2*time.Second)
		f.write()
		f.mu.Unlock()
	}()
	go f.orders(ctx, h)
	for {
		f.mu.Lock()
		b, err := json.Marshal(f.look)
		f.mu.Unlock()
		if err != nil {
			return err
		}
		if err := put(h, "/look", b); err != nil {
			fail(err)
		}
		select {
		case <-f.news:
		case <-time.After(time.Minute): // does it still do its work?
		case <-ctx.Done():
			return fmt.Errorf("%w. %s", context.Cause(ctx), says)
		}
	}
}

// console stops the kernel's own writing on this screen, and the keys that would
// change to another one, or allows both again.
func (f *face) console(quiet bool) {
	if f.tty == nil {
		return
	}
	const setMode, lock, unlock = 0x4b3a, 0x560b, 0x560c
	mode, switching := uintptr(0), uintptr(unlock)
	if quiet {
		mode, switching = 1, lock
	}
	call(syscall.SYS_IOCTL, f.tty.Fd(), setMode, mode)
	call(syscall.SYS_IOCTL, f.tty.Fd(), switching, 0)
}

// orders does what the person at the start screen wants, and not faster than a
// person can want it. The model gets one question at a time.
func (f *face) orders(ctx context.Context, h *http.Client) {
	var busy atomic.Bool
	for ; ctx.Err() == nil; time.Sleep(50 * time.Millisecond) {
		b, err := get(ctx, h, "/order", time.Minute)
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		var o struct {
			Do   string `json:"do"`
			Body []byte `json:"body"`
		}
		if len(b) == 0 || json.Unmarshal(b, &o) != nil {
			continue
		}
		switch o.Do {
		case "off", "restart", "look":
			f.keys.add(o.Do[0])
		case "ask":
			if len(o.Body) > 64<<10 || !busy.CompareAndSwap(false, true) {
				put(h, "/answer?status=429", nil)
				continue
			}
			go func() {
				defer busy.Store(false)
				status, answer := f.shop.Load().ask(ctx, o.Body)
				put(h, fmt.Sprintf("/answer?status=%d", status), answer)
			}()
		}
	}
}

func get(ctx context.Context, h *http.Client, path string, most time.Duration) ([]byte, error) {
	return speak(ctx, h, "GET", path, nil, most)
}

// put waits until the start screen has shown it. Even a slow computer needs less
// than a second for that, so one that takes this long hangs.
func put(h *http.Client, path string, b []byte) error {
	_, err := speak(context.Background(), h, "PUT", path, b, 20*time.Second)
	return err
}

func speak(ctx context.Context, h *http.Client, how, path string, b []byte, most time.Duration) ([]byte, error) {
	ctx, stop := context.WithTimeout(ctx, most)
	defer stop()
	r, err := http.NewRequestWithContext(ctx, how, "http://start"+path, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	a, err := h.Do(r)
	if err != nil {
		return nil, err
	}
	defer a.Body.Close()
	if a.StatusCode >= 300 {
		return nil, errors.New("it answers with " + a.Status)
	}
	return io.ReadAll(io.LimitReader(a.Body, 1<<20))
}
