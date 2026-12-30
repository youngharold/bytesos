package main

import (
	"bytes"
	"bytesos/energy"
	"bytesos/programs/keep"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	tty      *os.File
	texts    chan leaf
	keys     *presses // for the first program
	shop     atomic.Pointer[workshop]
	programs atomic.Pointer[keep.Programs]
	wished   atomic.Pointer[keep.Wish] // a program that somebody wants
	opening  atomic.Pointer[string]    // the one that was just made
	asked    atomic.Pointer[asked]     // a question for the stronger AI that was typed on the start screen
	spent    atomic.Pointer[string]    // what the last answer has taken, in words

	counts sync.Mutex    // these two
	before *energy.Spent // for the look at the wishes before this question
	wishes bool          // there was such a look

	mu      sync.Mutex
	page    string
	look    screenful
	start   *http.Client  // the start screen, or nil while the page of text is shown
	fail    func(error)   // ends it
	news    chan struct{} // look has changed
	live    bool          // it runs, whether it has the screen or not
	line    *line         // a question of the first program
	painted chan bool     // closed when there is a picture after all
	kept    bool          // for its questions, also between two of them
	last    time.Time     // when a key was pressed
	here    time.Time     // when somebody has done anything
	deaf    time.Time     // until then keys were meant for the start screen
	taps    bool          // there is a touch screen
	board   board         // which keys are on it under a question
	down    spot          // a finger lies on this one
	other   time.Time     // when a question came or went

	// What the console shows now
	of     *line     // this question
	shown  board     // with these keys
	spots  []spot    // here
	room   [2]int    // so many letters beside each other, and lines
	points [2]int    // of the picture
	turn   int       // so many quarters, for one that lies on its side
	want   int       // one more than the quarters it should be turned by, or 0
	calm   time.Time // until then a finger was meant for the page before
}

type asked struct {
	question string
	at       time.Time
}

// leaf is a page of text. asks says that it has a question
type leaf struct {
	text  string
	asks  bool
	of    *line
	keys  [][]key // under it, for a finger
	few   [][]key // when there is no room for those
	board board
	down  spot
}

func newFace(tty *os.File, keys *presses) *face {
	f := &face{tty: tty, keys: keys, texts: make(chan leaf, 1), news: make(chan struct{}, 1), painted: make(chan bool), points: picture(cmp.Or(framebuffer(), "/dev/fb0"))}
	prove := strings.Contains(" "+text("/proc/cmdline")+" ", " plug.prove ")
	// One key can stop a console, and whoever writes there waits. So this program
	// never does it itself, and only the newest page counts
	go func() {
		size := letters{tty: tty}
		for p := range f.texts {
			if tty == nil {
				continue
			}
			need := strings.Count(p.text, "\n") + 1 + lowest*len(p.keys)
			if len(p.keys) > 0 {
				if _, most := size.most(); need > most { // its letters should stay large
					p.text = tight(p.text)
					if need = strings.Count(p.text, "\n") + 1 + lowest*len(p.keys); need < most {
						p.text = "\n" + p.text
						need++
					}
				}
			}
			size.size(p.asks, wide+4, need)
			c, r := size.room()
			all := spotsOf(p, [2]int{c, r})
			// Our purple in place of the one the console came with, and two for the keys
			fmt.Fprint(tty, "\x1b]PDb07cf0\x1b]P42c2c36\x1b]P56f45c8\x1b[H\x1b[2J\x1b[?25l"+strings.ReplaceAll(p.text, "\n", "\r\n")+draw(all, p.down))
			f.drawn(p, all, [2]int{c, r})                    // not before it can be seen
			if prove && len(all) > 0 && p.down == (spot{}) { // a test has to know where to press
				s := ""
				for _, k := range all {
					s += fmt.Sprintf(" %s,%d,%d,%d,%d", k.name, k.x, k.y, k.w, k.h)
				}
				note("keys of %d x %d:%s", c, r, s)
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

// since says when a question came or went on the page of text
func (f *face) since() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.other
}

// gotScreen is for a computer that had none when it started
func (f *face) gotScreen() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.points = picture(framebuffer())
	if f.start == nil {
		f.write()
	}
	select {
	case <-f.painted:
	default:
		close(f.painted)
	}
}

// ask puts the start screen away and asks a question on the page of text. The
// answer is what somebody types until Enter, or escape. It is empty when nobody
// has pressed a key for so long, or when enough says that the question is no longer needed.
func (f *face) ask(question string, most time.Duration, enough func() bool) string {
	l := &line{text: question, done: make(chan string, 1)}
	defer f.take(l)()
	for began := time.Now(); ; {
		select {
		case s := <-l.done:
			return s
		case <-time.After(200 * time.Millisecond):
			f.mu.Lock()
			if f.last.After(began) {
				began = f.last
			}
			if time.Since(began) > most {
				f.deaf = time.Now().Add(2 * time.Second) // what still comes was for the question
				f.mu.Unlock()
				return ""
			}
			f.mu.Unlock()
			if enough != nil && enough() {
				return ""
			}
		}
	}
}

// choose lets somebody take one of so many lines. ok is false when they went back
func (f *face) choose(question string, of int) (n int, ok bool) {
	for {
		a := f.ask(question, patience, nil)
		if a == escape || a == "" {
			return 0, false
		}
		if n, ok = chosen(a, of); ok {
			return
		}
	}
}

// keep is for several questions one after the other
func (f *face) keep() (end func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.kept = true
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.kept = false; !f.live {
			f.write()
		}
	}
}

// hold shows a page without a question until end is called
func (f *face) hold(what string) (end func()) { return f.take(&line{text: what}) }

func (f *face) take(l *line) (end func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.line, l.open, l.taps, f.board = l, !f.live, f.taps, min(f.board, lowerCase)
	if !f.belongs(l) {
		f.down = spot{}
	}
	if f.live {
		f.fail(errAway)
	} else {
		f.write()
	}
	return func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.line == l {
			f.line = nil
			if !f.live && !f.kept {
				f.write()
			}
		}
	}
}

var errAway = errors.New("it makes room for a question")

// write brings the page of text to the console. f.mu is locked.
func (f *face) write() {
	page := leaf{text: f.page}
	if f.line != nil {
		page = leaf{f.line.page(), true, f.line, f.line.keys(f.board), f.line.keys(noBoard), f.board, f.down}
	}
	select {
	case <-f.texts:
	default:
	}
	select {
	case f.texts <- page:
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
	f.last, f.here = now, now
	if f.line != nil {
		if f.line.typed(b) {
			f.write()
		}
		f.mu.Unlock()
		return
	}
	f.mu.Unlock()
	if h == nil {
		if alone {
			f.keys.add(b[0])
		}
	} else if err := put(h, "/keys", b); err != nil {
		fail(err)
	}
}

// idle says that nobody has done anything here for so long, and that nothing waits for an answer
func (f *face) idle(long time.Duration) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.line == nil && !f.kept && time.Since(f.here) > long
}

// touch hands a finger on to the start screen, or presses the keys under a question, see
// board.go. "here" says that there is a touch screen.
func (f *face) touch(t touch) {
	f.mu.Lock()
	f.here = time.Now()
	h, fail := f.start, f.fail
	if t.Kind == "here" {
		if f.taps, h = true, nil; f.line != nil && !f.line.taps {
			f.line.taps = true
			f.write()
		}
	} else if f.line != nil {
		f.press(t)
		h = nil
	}
	f.mu.Unlock()
	if h == nil {
		return
	}
	b, _ := json.Marshal(t)
	if err := put(h, "/touch", b); err != nil {
		fail(err)
	}
}

// belongs says whether what the console shows is this question. A page that shows how far
// something is comes again and again, and a finger may lie on its Esc meanwhile. Where
// Enter counts, the same title can be a new question. f.mu is locked.
func (f *face) belongs(l *line) bool {
	return f.of == l || f.of != nil && f.of.title() == l.title() && !l.says("Enter")
}

// press takes a finger on a question. What it went down on is what it has to leave, so
// somebody can still slide away. f.mu is locked.
func (f *face) press(t touch) {
	was, l := f.down, f.line
	f.last, f.down = time.Now(), spot{}
	// Of a page that is not on the screen yet, or only just, nobody can have meant a key. And
	// two fingers write, but they do not press anything else
	letters := slices.ContainsFunc(f.spots, func(s spot) bool { return s.name == "Space" })
	if (letters || !t.Two) && f.belongs(l) && f.shown == f.board && time.Now().After(f.calm) {
		at, points := turned(t, f.points, f.turn)
		x, y := cell(at, points, f.room)
		s, ok := hit(f.spots, x, y)
		switch {
		case !ok || !l.open:
		case t.Kind == "down":
			f.down = s
		case t.Kind != "up" || s != was || t.Two && s.entry:
		case s.entry:
			if l.in = []rune(s.name); s.name != "0" { // that one forgets something, and no other page asks again
				l.typed([]byte("\r"))
			}
		default:
			switch s.name {
			case "Keys", "abc":
				f.board = lowerCase
			case "ABC":
				f.board = upperCase
			case "#+=":
				f.board = signs
			case "Hide":
				f.board = noBoard
			case "Enter":
				l.typed([]byte("\r"))
			case "Esc":
				l.typed([]byte(escape))
			case "Del":
				l.typed([]byte{0x7f})
			case "Space":
				l.typed([]byte(" "))
			default:
				l.typed([]byte(s.name))
			}
		}
	}
	if f.down != was {
		f.write()
	}
}

// spotsOf says where everything of a page lies that a finger can press
func spotsOf(p leaf, room [2]int) []spot {
	lines := strings.Count(p.text, "\n") + 1
	all := lay(p.keys, lines, room[0], room[1])
	if all == nil { // the page is too long for so many
		all = lay(p.few, lines, room[0], room[1])
	}
	if len(p.keys) > 0 && lines <= room[1] { // else the page has moved up
		all = append(all, entries(p.text, room[0])...)
	}
	return all
}

// drawn notes where the keys of a page are, as soon as it can be seen
func (f *face) drawn(p leaf, all []spot, room [2]int) {
	turn := quarters()
	f.mu.Lock()
	defer f.mu.Unlock()
	// The second of two quick taps was not meant for what lies there now
	if p.of != nil && !f.belongs(p.of) || (p.board == noBoard) != (f.shown == noBoard) {
		f.other = time.Now()
		f.calm = f.other.Add(500 * time.Millisecond)
	}
	f.of, f.shown, f.spots, f.room, f.turn = p.of, p.board, all, room, turn
}

const faceMB = 160

// run keeps the start screen on the screen. When it fails three times in a short
// time nobody tries again.
func (f *face) run() {
	if framebuffer() == "" {
		note("no start screen: this screen shows only text")
		<-f.painted
	}
	if mb := field("/proc/meminfo", "MemTotal:") >> 10; mb < 700 {
		note("no start screen: %d MB of memory are too few", mb)
		return
	}
	for tries := 0; tries < 3; tries++ {
		began := time.Now()
		err := f.once()
		if errors.Is(err, errAway) { // it is wanted again as soon as the question is answered
			tries--
			time.Sleep(200 * time.Millisecond)
			continue
		}
		note("the start screen: %v", err)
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
	ctx, fail := context.WithCancelCause(context.Background())
	defer fail(nil)
	f.mu.Lock()
	if f.line != nil || f.kept {
		f.mu.Unlock()
		return errAway
	}
	f.live, f.fail = true, fail
	f.mu.Unlock()
	run := []string{"start", "-computer"}
	if n := quarters(); n > 0 { // from here on turnTo ends it first
		run = append(run, "-turned", strconv.Itoa(n))
	}
	in := inside{Dir: "/run/face", Files: map[string]string{"start": "/start"}, Run: run, User: 60100, MemoryMB: faceMB, Screen: true}
	defer func() { // only when it has ended can nobody else write on this screen
		f.mu.Lock()
		defer f.mu.Unlock()
		if f.live = false; f.line != nil {
			f.line.open = true
		}
		f.turnNow()
		f.write()
	}()
	if err := os.MkdirAll(in.Dir, 0o755); err != nil {
		return err
	}
	says := new(tail)
	wait, end, err := beginLocked("face", Job{MemoryMB: faceMB, Percent: 100}, in, says)
	if err != nil {
		return err
	}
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
	f.start = h
	f.mu.Unlock()
	defer func() {
		f.console(false)
		f.mu.Lock()
		f.start, f.deaf = nil, time.Now().Add(2*time.Second)
		f.write()
		f.mu.Unlock()
	}()
	deeds := keep.NewQueue()
	go func() {
		for d, ok := deeds.Next(ctx); ok; d, ok = deeds.Next(ctx) {
			f.step(ctx, h, d)
		}
	}()
	go f.orders(ctx, h, deeds)
	for {
		f.mu.Lock()
		l := f.look
		f.mu.Unlock()
		if n := f.spent.Load(); n != nil {
			l.Spent = *n
		}
		if p := f.programs.Load(); p != nil && l.Done {
			l.Makes, l.Programs = l.Doing == "", p.Names()
		}
		b, err := json.Marshal(l)
		if err != nil {
			return err
		}
		if err := put(h, "/look", b); err != nil {
			fail(err)
		}
		if n := f.opening.Swap(nil); n != nil && l.Makes {
			deeds.Put(keep.Deed{Name: *n, Do: "open", Fresh: true})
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
func (f *face) orders(ctx context.Context, h *http.Client, deeds *keep.Queue) {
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
		case "off", "restart", "look", "install", "home", "wifi", "key", "check", "files", "turn", "bios", "next":
			f.keys.add(o.Do[0])
		case "strong": // with a question that was typed there, or without one
			if len(o.Body) <= 4*mostAsked {
				f.asked.Store(&asked{string(o.Body), time.Now()})
				f.keys.add('s')
			}
		case "wake":
			f.keys.add('a')
		case "program":
			var d keep.Deed
			if len(o.Body) > 8<<10 || json.Unmarshal(o.Body, &d) != nil {
				continue
			}
			if p := f.programs.Load(); d.Do == "away" && p != nil {
				p.Stop(d.Name)
			}
			deeds.Put(d)
		case "make":
			w := keep.Wish{At: time.Now()}
			if len(o.Body) <= 8<<10 && json.Unmarshal(o.Body, &w) == nil {
				f.wished.Store(&w)
				f.keys.add('m')
			}
		case "ask", "wish", "recall":
			if len(o.Body) > 64<<10 || !busy.CompareAndSwap(false, true) {
				put(h, "/answer?status=429", nil)
				continue
			}
			go func() {
				var status int
				var answer io.ReadCloser
				f.spent.Store(nil)
				meter := energy.Begin("/")
				if shop := f.shop.Load(); o.Do == "ask" {
					status, answer = shop.answers(ctx, o.Body)
				} else {
					status, answer = shop.ask(ctx, map[string]string{"wish": "/completion", "recall": "/slots/0?action=restore"}[o.Do], o.Body)
				}
				if o.Do == "recall" {
					note("does the AI know the list of wishes already? %v", status == http.StatusOK)
				}
				done := sync.OnceFunc(func() { // once: after that it can be busy with the next question
					end := make(chan *energy.Spent, 1)
					go func() { end <- meter.End() }()
					select {
					case s := <-end:
						f.spends(o.Do, s)
					case <-time.After(3 * time.Second): // a battery that does not answer must not end the talk
						f.spends(o.Do, nil)
					}
					busy.Store(false)
				})
				pour(ctx, h, fmt.Sprintf("/answer?status=%d", status), &ends{answer, done})
				answer.Close()
				done()
			}()
		}
	}
}

// spends keeps what the model has taken. Before most answers it has already looked whether the question
// is a wish, and that is part of the same work
func (f *face) spends(on string, s *energy.Spent) {
	f.counts.Lock()
	defer f.counts.Unlock()
	if on != "ask" {
		if f.before, f.wishes = nil, on == "wish"; f.wishes {
			f.before = s
		}
		return
	}
	if f.wishes {
		s = s.And(f.before)
	}
	f.before, f.wishes = nil, false
	if say := s.Say(); say != "" {
		f.spent.Store(&say)
		note("%.0f joules for an answer after %.0f s, the whole computer: %v", s.Joules, s.Seconds, s.Battery)
		select {
		case f.news <- struct{}{}:
		default:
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

// ends says so at the end, before whoever reads it knows: the next question comes as soon as this answer is there
type ends struct {
	io.Reader
	end func()
}

func (e *ends) Read(b []byte) (int, error) {
	n, err := e.Reader.Read(b)
	if err != nil {
		e.end()
	}
	return n, err
}

// pour passes an answer on while it is still being found
func pour(ctx context.Context, h *http.Client, path string, from io.Reader) error {
	ctx, stop := context.WithTimeout(ctx, mostThinking)
	defer stop()
	r, err := http.NewRequestWithContext(ctx, "PUT", "http://start"+path, from)
	if err != nil {
		return err
	}
	a, err := h.Do(r)
	if err != nil {
		return err
	}
	return a.Body.Close()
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
