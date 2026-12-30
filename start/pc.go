// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"bytesos/outside"
	"bytesos/programs/keep"
)

// On an ordinary computer the start screen is a program without any rights: it has
// the screen and the mouse, and nothing else of the machine. The first program of
// that computer, see ../plug/face.go, tells it through one socket what there is to
// see and which keys were pressed, and hears what the person wants.

// Look is what the first program knows about this computer.
type Look struct {
	Name  string      `json:"name"`
	Done  bool        `json:"done"` // it has looked at everything
	Rows  [][2]string `json:"rows"`
	Notes []Remark    `json:"notes"`
	Code  string      `json:"code"` // that home or the phone must show as well
	Who   string      `json:"who"`  // which of the two: "phone" or "home"
	Doing string      `json:"doing"`
	Works []string    `json:"works"`
	Asks  bool        `json:"asks"`  // a model runs here
	Spent string      `json:"spent"` // what its last answer has taken, in words
	Own   bool        `json:"own"`   // it has a home
	Safe  bool        `json:"safe"`  // all disks are locked
	Clock bool        `json:"clock"` // it is right
	Ahead int64       `json:"ahead"` // when so many seconds are added to it
	Room  bool        `json:"room"`  // BytesOS can go on a disk of this computer
	Open  bool        `json:"open"`  // a home can be let in
	Air   bool        `json:"air"`   // it can join a Wi-Fi
	Brain string      `json:"brain"` // how the AI is that its stick has brought, as long as it does not run
	Wakes bool        `json:"wakes"` // and it can be woken

	Strong  string `json:"strong"`  // the stronger AI of a company that it may ask
	Windows bool   `json:"windows"` // there is one on its disk, and it can be read
	Found   string `json:"found"`   // what that one says about itself, once somebody wanted to know
	Tall    bool   `json:"tall"`    // the picture can be turned
	Rises   bool   `json:"rises"`   // it can be set when it starts by itself
	Gives   bool   `json:"gives"`   // it can start another computer

	Makes    bool     `json:"makes"`    // small programs can run here
	Programs []string `json:"programs"` // and these are there, the last one first
}

type Remark struct {
	Text string `json:"text"`
	Loud bool   `json:"loud"`
}

// Order is what the person wants, or a question to the model.
type Order struct {
	Do   string `json:"do"` // off, restart, look, install, home, wifi, wake, ask, wish, recall, key, strong, check, files, turn, bios, next, make, program
	Body []byte `json:"body,omitempty"`
}

type pc struct {
	look   Look
	focus  int  // the place that Enter would press, counted from 0
	keys   bool // somebody uses the keyboard, so the focus can be seen
	moved  int  // so far the mouse has gone since then
	orders chan Order
	last   time.Time // when a key was pressed
	deaf   time.Time // until then keys were meant for what was on the screen before
	offers []deed    // what it could do about the question on the page "ask"
	sure   bool      // and that this is all that was meant
}

func (p *pc) want(do string) { p.order(Order{Do: do}) }

func (p *pc) order(o Order) {
	for do := o.Do; ; {
		select {
		case p.orders <- o:
			return
		default: // too many are waiting already
		}
		if do != "off" && do != "restart" {
			return
		}
		select { // but nobody has to press this twice
		case <-p.orders:
		default:
		}
	}
}

// spoken is an answer on its way to whoever has asked
type spoken struct {
	io.Reader
	begun atomic.Bool
	once  sync.Once
	done  chan bool
}

func (a *spoken) Read(b []byte) (int, error) {
	a.begun.Store(true)
	return a.Reader.Read(b)
}

func (a *spoken) Close() error {
	a.once.Do(func() { close(a.done) })
	return nil
}

// wire carries the questions to the model through the first program.
type wire struct {
	orders  chan<- Order
	answers <-chan *http.Response
}

func (w wire) RoundTrip(r *http.Request) (*http.Response, error) {
	b, err := io.ReadAll(r.Body)
	if err != nil {
		return nil, err
	}
	select { // an answer that came too late the last time
	case a := <-w.answers:
		a.Body.Close()
	default:
	}
	do := "ask"
	switch r.URL.Path {
	case wishPath:
		do = "wish"
	case recallPath:
		do = "recall"
	}
	select {
	case w.orders <- Order{do, b}:
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	select {
	case a := <-w.answers:
		return a, nil
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
}

const pcRole = `You are the agent of BytesOS on this computer. Answer the question in at most 40 plain words. ` +
	`Use only the facts. If they do not say it, say that you do not know. You can look but not change anything.`

// facts are what the model gets to know: what stands on this screen.
func (l Look) facts() string {
	var b strings.Builder
	name := ""
	for _, r := range l.Rows {
		name = cmp.Or(r[0], name) // a second disk is one as well
		fmt.Fprintf(&b, "%s: %s\n", name, r[1])
	}
	for _, n := range l.Notes {
		if l.Code == "" || !strings.Contains(n.Text, l.Code) {
			b.WriteString(n.Text + "\n")
		}
	}
	return b.String() + l.Found
}

var pcAgent = Agent{URL: "http://model/v1", Model: "own", Name: "this computer",
	Questions: []string{"What is this computer good for?", "Is anything wrong with it?", "How much memory does it have?"}}

type told struct {
	look  *Look
	run   *Running
	keys  []byte
	touch *Touch
	done  chan bool
}

// Touch is a finger on the screen, see ../plug/touch.go. X and Y are parts of 65536.
type Touch struct {
	Kind string `json:"kind"` // down, up or lost
	X    int    `json:"x"`
	Y    int    `json:"y"`
	Two  bool   `json:"two"` // and there is another finger
}

var waitsFor = 10 * time.Second // an answer that nobody reads. Shorter in a test

// serve is the side of the first program. It waits until each piece of news is on
// the screen. So it notices when this program hangs.
func serve(l net.Listener, in chan<- told, orders <-chan Order, answers chan<- *http.Response) error {
	mux := http.NewServeMux()
	pass := func(w http.ResponseWriter, r *http.Request, n told) {
		n.done = make(chan bool)
		select {
		case in <- n:
		case <-r.Context().Done():
			return
		}
		select {
		case <-n.done:
		case <-r.Context().Done():
		}
	}
	body := func(w http.ResponseWriter, r *http.Request) []byte {
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return nil
		}
		return b
	}
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "here\n") })
	mux.HandleFunc("PUT /look", func(w http.ResponseWriter, r *http.Request) {
		b := body(w, r)
		if b == nil {
			return
		}
		var k Look
		if err := json.Unmarshal(b, &k); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		pass(w, r, told{look: &k})
	})
	mux.HandleFunc("PUT /program", func(w http.ResponseWriter, r *http.Request) {
		b := body(w, r)
		if b == nil {
			return
		}
		var k Running
		if err := json.Unmarshal(b, &k); err != nil || k.Name == "" {
			http.Error(w, "no program", http.StatusBadRequest)
			return
		}
		pass(w, r, told{run: &k})
	})
	mux.HandleFunc("PUT /keys", func(w http.ResponseWriter, r *http.Request) {
		if b := body(w, r); b != nil {
			pass(w, r, told{keys: b})
		}
	})
	mux.HandleFunc("PUT /touch", func(w http.ResponseWriter, r *http.Request) {
		b := body(w, r)
		if b == nil {
			return
		}
		var t Touch
		if err := json.Unmarshal(b, &t); err != nil || t.X < 0 || t.X > 65535 || t.Y < 0 || t.Y > 65535 {
			http.Error(w, "no touch", http.StatusBadRequest)
			return
		}
		pass(w, r, told{touch: &t})
	})
	mux.HandleFunc("PUT /answer", func(w http.ResponseWriter, r *http.Request) {
		// It can come in pieces, as fast as the model finds its words
		b := &spoken{Reader: http.MaxBytesReader(w, r.Body, 1<<20), done: make(chan bool)}
		code, _ := strconv.Atoi(r.URL.Query().Get("status"))
		w.Header().Set("Connection", "close") // or the rest would still be read to its end after nobody wants it
		select {
		case answers <- &http.Response{StatusCode: code, Header: http.Header{}, Body: b}:
		default:
			return
		}
		for {
			select {
			case <-b.done:
				return
			case <-r.Context().Done():
				return
			case <-time.After(waitsFor):
				if !b.begun.Load() { // nobody waits for it any more
					return
				}
			}
		}
	})
	mux.HandleFunc("GET /order", func(w http.ResponseWriter, r *http.Request) {
		select {
		case o := <-orders:
			json.NewEncoder(w).Encode(o)
		case <-time.After(20 * time.Second):
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		}
	})
	return (&http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}).Serve(l)
}

// strokes makes names of what a keyboard sends.
func strokes(b []byte) (out []string) {
	named := []struct{ code, name string }{{"\x1b[A", "up"}, {"\x1b[B", "down"}, {"\x1b[C", "right"}, {"\x1b[D", "left"},
		{"\x1b[Z", "up"}, {"\t", "down"}, {"\r", "enter"}, {"\n", "enter"}, {"\x7f", "erase"}, {"\b", "erase"}}
next:
	for s := string(b); s != ""; {
		for _, n := range named {
			if r, ok := strings.CutPrefix(s, n.code); ok {
				out, s = append(out, n.name), r
				continue next
			}
		}
		if s[0] == 0x1b {
			if len(s) == 1 {
				return append(out, "back")
			}
			return out // a key without a job here, and what belongs to it
		}
		r, n := utf8.DecodeRuneInString(s)
		if s = s[n:]; r >= ' ' && r != utf8.RuneError {
			out = append(out, string(r))
		}
	}
	return
}

const (
	noPlace   = -1  // nothing is chosen, and Enter does nothing
	lastPlace = 999 // the last one of the page, whichever that is
)

// chosen is the place that Enter means when a page has just come.
func (s *Screen) chosen() int {
	switch n := len(s.way); {
	case n < 2:
		return 0
	case s.at().page == "words", s.at().page == "ask" && s.asked != "", // it thinks, or has offers from before
		s.at().page == "program" && s.little.now == nil: // it comes soon
		return noPlace
	case s.at().page == "off" && s.way[n-2].page == "ask": // a model has understood it that way
		return 0
	case s.at().page == "away": // an Enter too many takes nothing away
		return 2
	}
	return 1 // the way back is there too, but it is not what somebody comes for
}

// stroke does what one key means on this page.
func (s *Screen) stroke(k string) {
	p, page := s.pc, s.at().page
	typing := (page == "ask" || page == "words") && s.asked == ""
	quick := s.now.Sub(p.last) < 700*time.Millisecond
	p.last = s.now
	if s.now.Before(p.deaf) {
		if utf8.RuneCountInString(k) == 1 { // somebody still writes
			if t := s.now.Add(time.Second); t.After(p.deaf) {
				p.deaf = t
			}
			if page == "ask" && !typing {
				p.focus = noPlace
			}
		}
		return
	}
	seen := p.keys
	p.keys, p.moved = true, 0
	if page == "ask" && !typing && utf8.RuneCountInString(k) == 1 { // somebody writes on, and an Enter after it is no yes to an offer
		if s.asking.IsZero() {
			s.again()
			s.typed, p.focus = strings.TrimSpace(k), 1
		} else {
			p.focus, p.deaf = noPlace, s.now.Add(time.Second)
		}
		return
	}
	switch k {
	case "up", "left", "down", "right":
		if page == "words" { // whoever has these keys has the others too
			return
		}
	}
	if page == "program" {
		switch k {
		case "up", "left", "down", "right":
			p.focus = s.near(k)
			return
		}
		if seen && utf8.RuneCountInString(k) == 1 && s.writeOn(k) || s.pressSaid(k) {
			return
		}
	}
	switch k {
	case "up", "left":
		p.focus = max(0, p.focus-1)
		return
	case "down", "right":
		p.focus = min(len(s.places)-1, max(0, p.focus)+1)
		return
	case "back":
		if s.back(); page != "words" { // from there the words come along
			s.typed = ""
		}
		p.focus = s.chosen()
		return
	case "erase":
		if r := []rune(s.typed); typing && len(r) > 0 {
			s.typed = string(r[:len(r)-1])
		} else if page != "ask" && page != "words" { // there somebody wants to take back a letter
			s.back()
			p.focus = s.chosen()
		}
		return
	case "enter":
		if typing && strings.TrimSpace(s.typed) != "" {
			s.askTyped()
			p.focus = s.chosen()
			return
		}
		if !seen { // with a mouse the frame is not there. Nobody says yes to what they cannot see
			return
		}
		if p.focus >= 0 && p.focus < len(s.places) {
			was := len(s.way)
			s.places[p.focus].do(s)
			if len(s.way) != was || page == "ask" {
				p.focus = s.chosen()
			}
		}
		return
	}
	if typing {
		if len(s.typed) < mostTyped {
			s.typed += k
		}
		return
	}
	// The same letters as on the plain page of text. One in the middle of a word is
	// no order: whoever writes a question must not switch the computer off with it
	k = strings.ToLower(k)
	do := map[string]string{"o": "off", "r": "restart", "l": "look", "i": "install", "h": "home", "w": "wifi", "k": "key", "s": "strong", "c": "check", "f": "files", "t": "turn", "b": "bios", "n": "next"}[k]
	switch {
	case page == "ask" || page == "code" || page == "program" || do == "install" && !p.look.Room, do == "home" && !p.look.Open, do == "wifi" && !p.look.Air, do == "strong" && p.look.Strong == "", (do == "check" || do == "files") && !p.look.Windows, do == "turn" && !p.look.Tall, do == "bios" && !p.look.Rises, do == "next" && !p.look.Gives:
	case do != "" && !quick:
		p.want(do)
	case k == "a" && p.look.Asks:
		s.open(visit{page: "ask"})
		p.focus = s.chosen()
	case k == "p" && p.look.Makes:
		s.open(visit{page: "programs"})
		p.focus = s.chosen()
	case k == "a" && p.look.Wakes:
		p.want("wake")
	}
}

// pcMain is this program on a computer.
func pcMain(turned int) error {
	debug.SetMemoryLimit(130 << 20) // the first program allows a little more, see ../plug/face_linux.go
	g, err := openGlass("/dev/fb0", quarters(turned))
	if err != nil {
		return err
	}
	l, err := net.Listen("unix", os.Getenv("DOOR"))
	if err != nil {
		return err
	}
	mice := make(chan move, 64)
	if err := openMice("/dev/mice", mice); err != nil {
		log.Print("no mouse: ", err)
	}
	c, err := newCanvas(g.sw, g.sh, g.turn)
	if err != nil {
		return err
	}
	in, orders, answers := make(chan told), make(chan Order, 8), make(chan *http.Response, 1)
	models = &http.Client{Transport: wire{orders, answers}}
	ended := make(chan error, 1)
	go func() { ended <- serve(l, in, orders, answers) }()
	return pcRun(g, c, mice, in, orders, ended)
}

func newPC(orders chan Order) *Screen {
	a := pcAgent
	return &Screen{conf: Config{Name: "BytesOS", Rest: 600, Agent: &a}, now: time.Now(), way: []visit{{page: "home"}},
		question: make(chan string, 1), pc: &pc{orders: orders}}
}

func pcRun(g *glass, c *canvas, mice <-chan move, in <-chan told, orders chan Order, ended <-chan error) error {
	s := newPC(orders)
	p := s.pc
	answers, wanted := make(chan reply, 1), make(chan []float64, 1)
	var model sync.Mutex // one question after the other
	warm := false        // it has read the list of what somebody can want
	last, down := time.Now(), false
	show := func() error {
		s.now = time.Now()
		s.draw(c)
		err := g.show(c.pix)
		s.drawnNow()
		return err
	}
	awake := func() (was bool) {
		last, was = time.Now(), s.resting
		s.resting = false
		return was
	}
	ask := func() {
		select {
		case q := <-s.question:
			facts, look, tell := p.look.facts(), p.look, s.listens(1500*time.Millisecond)
			p.offers, p.sure, warm = nil, false, true
			p.look.Spent = "" // that was the answer before
			go func() {
				model.Lock()
				defer model.Unlock()
				ctx, stop := context.WithTimeout(context.Background(), 2*mostThink)
				defer stop()
				much, err := s.conf.Agent.wish(ctx, q)
				if err != nil {
					log.Print("wish: ", err)
				}
				wanted <- much
				if _, sure := look.offers(much); sure {
					answers <- reply{by: "this computer"}
					return
				}
				t, err := s.conf.Agent.say(ctx, map[string]any{"max_tokens": 120, "chat_template_kwargs": map[string]bool{"enable_thinking": false}}, tell, pcRole, facts+"\nThe question: "+q)
				answers <- reply{text: t, by: "this computer", err: err}
			}()
		default:
			if !p.look.Asks {
				warm = false // the next one has to read it again
			} else if !warm && s.at().page == "ask" {
				// An old computer needs a while for that list. So it reads it while somebody types
				warm = true
				go func() {
					model.Lock()
					defer model.Unlock()
					ctx, stop := context.WithTimeout(context.Background(), mostThink)
					defer stop()
					s.conf.Agent.recall(ctx)
				}()
			}
		}
	}
	for {
		now := time.Now()
		w := p.wall(now)
		wait := w.Truncate(time.Minute).Add(time.Minute + 20*time.Millisecond).Sub(w)
		if !s.asking.IsZero() { // the model needs the processor more than this number does
			every := time.Second
			if now.Sub(s.asking) > 10*time.Second {
				every = 5 * time.Second
			}
			wait = min(wait, every)
		}
		if t, ok := s.due(); ok {
			wait = min(wait, max(10*time.Millisecond, time.Until(t)))
		}
		if g.arrow { // it gets out of the way
			wait = min(wait, max(time.Millisecond, time.Until(last.Add(15*time.Second))))
		}
		select {
		case err := <-ended:
			return err
		case m := <-mice:
			if awake() {
				if err := show(); err != nil {
					return err
				}
			}
			if err := g.push(m); err != nil {
				return err
			}
			if m.left == down {
				if p.moved += abs(m.dx) + abs(m.dy); !p.keys || p.moved < 12 { // some mice tremble by themselves
					continue
				}
				p.keys = false // nobody needs the frame of the keyboard any more
				break
			}
			down = m.left
			x, y := c.seen(g.spot())
			if p.keys = false; down {
				if time.Now().After(s.calm) {
					s.hold(x, y)
				}
			} else {
				s.release(x, y)
				p.focus = s.chosen()
			}
			ask()
		case n := <-in:
			if n.look != nil {
				// A new code has to be seen, whatever is on the screen
				if n.look.Code != "" && n.look.Code != p.look.Code {
					awake()
					p.deaf, p.keys = time.Now().Add(2*time.Second), true
					s.drop()
					s.way = []visit{{page: "home"}, {page: "code"}}
					p.focus = 1
				} else if n.look.Code == "" && s.at().page == "code" {
					s.way = s.way[:1]
					p.focus, p.deaf = 0, time.Now().Add(time.Second)
				}
				p.look = *n.look
				s.conf.Outside = nil
				if p.look.Strong != "" {
					s.conf.Outside = &outside.Model{Name: p.look.Strong}
				}
			}
			s.now = time.Now()
			if n.run != nil {
				if _, ended := s.arrived(n.run); ended {
					last = s.now
				}
			}
			if n.keys != nil && awake() { // the first key only wakes it
				p.last, p.deaf = s.now, s.now.Add(time.Second)
			} else if n.keys != nil {
				for _, k := range strokes(n.keys) {
					s.draw(c) // the places of this page
					s.stroke(k)
				}
				ask()
				if err := g.point(g.x, g.y, false); err != nil {
					return err
				}
			}
			if t := n.touch; t != nil {
				woke := awake()
				x, y := c.seen(t.X*g.sw>>16, t.Y*g.sh>>16)
				switch p.keys = false; {
				case t.Two && !s.mayTwo():
					s.held, s.pressed = place{}, nil
				case t.Kind == "down" && !woke && time.Now().After(s.calm): // the first one only wakes it
					s.hold(x, y)
				case t.Kind == "up":
					s.release(x, y)
					p.focus = s.chosen()
					ask()
				default:
					s.held, s.pressed = place{}, nil
				}
				if err := g.point(g.x, g.y, false); err != nil {
					return err
				}
			}
			err := show()
			close(n.done)
			if err != nil {
				return err
			}
			continue
		case f := <-s.help.later:
			f(s)
		case much := <-wanted:
			if p.offers, p.sure = p.look.offers(much); len(p.offers) > 0 && s.at().page == "ask" {
				p.focus, p.deaf = 1, time.Now().Add(time.Second) // Enter was for the question
				awake()
			}
		case a := <-answers:
			s.asking, s.answer, s.badly, s.by = time.Time{}, onlyWords(a.text), a.err != nil, a.by
			if s.at().page == "ask" && len(p.offers) == 0 {
				p.focus, p.deaf = lastPlace, time.Now().Add(time.Second) // "Ask something else"
			}
			if a.err != nil {
				log.Print("ask: ", a.err)
				s.answer = "It is not ready yet. Please ask again in a minute"
			}
			awake()
		case <-time.After(wait):
			if g.arrow && time.Since(last) >= 15*time.Second {
				if err := g.point(g.x, g.y, false); err != nil {
					return err
				}
			}
			rest := time.Duration(s.conf.Rest) * time.Second
			if s.moves(time.Now(), rest) { // a timer stays on the screen for longer
				rest = max(rest, time.Hour)
			}
			if t, ok := s.due(); ok && !time.Now().Before(t) {
				s.now = time.Now()
				s.little.next = s.now.Add(10 * time.Second) // if no answer comes
				s.step(keep.Deed{Do: "time"})
			}
			if time.Since(last) >= rest && s.asking.IsZero() && p.look.Code == "" && p.look.Doing == "" {
				s.drop()
				s.resting, s.way, s.typed = true, s.way[:1], ""
			}
		}
		if err := show(); err != nil {
			return err
		}
	}
}

// wall is what the clock on the wall shows. The one in an old computer can be anywhere.
func (p *pc) wall(t time.Time) time.Time { return t.Add(time.Duration(p.look.Ahead) * time.Second) }

// mostThink is more than the first program allows for one question, see mostThinking in
// ../plug/work.go. So it always answers first, and no answer comes to the wrong question.
const mostThink = 11 * time.Minute

// pcDraw is the page of a computer that has just been asked for.
func (s *Screen) pcDraw(c *canvas) {
	c.dx, c.dy, c.dim = 0, 0, 1 // nothing burns into such a screen
	if s.resting {
		if s.pc.look.Clock && knows(s.pc.wall(s.now)) {
			now := s.now
			s.now = s.pc.wall(now)
			s.rest(c, s.now.Hour()*60+s.now.Minute())
			s.now = now
		}
		return
	}
	switch s.at().page {
	case "computer":
		s.pcAll(c)
	case "code":
		s.pcCode(c)
	case "off":
		s.pcOff(c)
	case "ask":
		s.ask(c)
	case "words":
		s.words(c)
	case "programs":
		s.programList(c)
	case "ready":
		s.readyList(c)
	case "program":
		s.program(c)
	case "about":
		s.aboutProgram(c)
	case "away":
		s.awayProgram(c)
	default:
		s.pcHome(c)
	}
	p := s.pc
	p.focus = max(noPlace, min(p.focus, len(s.places)-1))
	s.stay()
	typing := (s.at().page == "ask" || s.at().page == "words") && s.asked == "" && s.typed != ""
	if p.keys && !typing && len(s.places) > 0 && (p.focus > 0 || p.focus == 0 && len(s.way) == 1) { // the way back has its own sign
		r := s.places[p.focus].rect
		x0, y0, x1, y1 := max(12, r.x), max(12, r.y), min(c.w-12, r.x+r.w), min(c.h-12, r.y+r.h)
		for _, l := range []rect{{x0, y0, x1 - x0, 6}, {x0, y1 - 6, x1 - x0, 6}, {x0, y0, 6, y1 - y0}, {x1 - 6, y0, 6, y1 - y0}} {
			c.fill(l, accent)
		}
	}
}

// state is the one sentence that counts now
func (l Look) state() (string, rgb) {
	switch {
	case !l.Done:
		return "Looking at this computer", grey
	case l.Doing != "":
		return "BytesOS goes onto the disk " + l.Doing + ". Please leave it switched on", accent
	case l.Code != "":
		return "Is it the same code?", accent
	case !l.Safe:
		return "A disk could not be locked", paint["down"]
	case len(l.Works) > 0:
		return "It works for its home", paint["ok"]
	case l.Own:
		return "Ready for its home", paint["ok"]
	}
	return "Ready", paint["ok"]
}

func (l Look) row(name string) string {
	for _, r := range l.Rows {
		if r[0] == name {
			return r[1]
		}
	}
	return ""
}

func (s *Screen) pcHome(c *canvas) {
	l := s.pc.look
	split := c.w * 47 / 100
	x, y, w := margin, 170, split-2*margin
	if c.w < c.h {
		w = c.w - 2*margin
	}
	brand := func(style string, x, y int) {
		c.text(style, c.text(style, x, y, white, "Bytes"), y, accent, "OS")
	}
	now := s.pc.wall(s.now)
	if clock := l.Clock && knows(now); !clock {
		brand("big", x-6, y+30)
		y += 210
	} else {
		c.text("body", x, y, grey, now.Format("Monday, January 2"))
		end := c.text("clock", x-18, y+360, white, now.Format("3:04"))
		c.text("body", end+20, y+360, grey, now.Format("PM"))
		y += 560
	}
	say, k := l.state()
	for _, t := range c.lines("title", say, w, 3) {
		c.text("title", x, y, k, t)
		y += 106
	}
	for _, n := range l.Notes {
		k := grey
		if n.Loud {
			k = accent
		}
		for _, t := range c.lines("small", n.Text, w, 3) {
			if y > c.h-margin-90 && c.w > c.h {
				break
			}
			c.text("small", x, y, k, t)
			y += 60
		}
		y += 14
	}
	if c.w > c.h {
		if l.Clock {
			brand("small", margin, c.h-margin+20)
		}
	}

	type row struct{ page, title, right, small string }
	memory, _, _ := strings.Cut(l.row("Memory"), ",")
	all := []row{{"computer", cmp.Or(l.Name, "This computer"), "", strings.Join(slices.DeleteFunc([]string{l.row("Processor"), memory}, empty), "  ·  ")}}
	if !l.Done {
		all[0].small = "Nothing on its disks is changed"
	}
	if l.Code != "" {
		all = append(all, row{"code", "Code", l.Code, "Compare it with the " + cmp.Or(l.Who, "phone")})
	}
	if l.Done && l.Code == "" { // with the code there is no room for everything
		all = append(all, row{"computer", "Network", "", l.row("Network")})
	}
	if len(l.Works) > 0 {
		all = append(all, row{"computer", "At work", strings.Join(l.Works, ", "), "Programs that its home has started here"})
	}
	if l.Asks {
		right := "local AI"
		if !s.asking.IsZero() {
			right = "thinking…"
		} else if s.answer != "" && !s.badly {
			right = "has answered"
		}
		all = append(all, row{"ask", "Ask", right, "Say what you want, or what is wrong"})
	}
	if l.Makes {
		say := "Say what you need, and an AI writes it"
		if len(l.Programs) > 0 {
			say = strings.Join(l.Programs, ", ")
		}
		all = append(all, row{"programs", "Programs", "", say})
	}
	if l.Brain != "" && !l.Asks {
		title := "Its AI"
		if l.Wakes {
			title = "Wake its AI"
		}
		all = append(all, row{"wake", title, "", l.Brain})
	}
	for _, do := range []string{"check", "files", "install", "next", "wifi", "home", "strong", "key"} {
		d, ok := l.offer(do)
		if !ok || do == "wifi" && strings.Contains(l.row("Network"), "joined") || do == "strong" && l.Asks ||
			do == "key" && len(all) >= 9 { // it is the least important one, and K does it too
			continue
		}
		all = append(all, row{do, d.title, "", d.small})
	}
	also := "Or restart, or look at everything again"
	if l.Tall {
		also = "Or restart, or turn the picture"
	} else if l.Rises {
		also = "Or restart, or set when it starts by itself"
	}
	all = append(all, row{"off", "Switch off", "", also})
	left, top, wide, high := split, margin-20, c.w-margin-split, c.h-2*margin+40
	if c.w < c.h {
		left, wide, top = margin, c.w-2*margin, y+40
		high = c.h - margin - top
	}
	const both = 190          // so high is a row with a second line
	if high/len(all) < both { // the network stands on the page of the computer as well
		all = slices.DeleteFunc(all, func(r row) bool { return r.title == "Network" })
	}
	each := min(high/len(all), 300)
	top += (high - each*len(all)) / 2
	for i, a := range all {
		r := rect{left, top + i*each, wide, each}
		s.touchable(c, r, func(s *Screen) {
			switch a.page {
			case "install", "next", "home", "wifi", "key", "strong", "check", "files": // the first program asks everything about it
				s.pc.want(a.page)
				return
			case "wake":
				if l.Wakes {
					s.pc.want("wake")
				}
				return
			}
			s.open(visit{page: a.page})
		})
		if i > 0 {
			c.fill(rect{r.x + 40, r.y - 1, r.w - 80, 2}, faint)
		}
		mid, k := r.y+r.h/2, white
		if a.page == "ask" || a.page == "code" || a.page == "wake" && l.Wakes {
			k = accent
		}
		if each < both {
			if a.page == "wake" && !l.Wakes { // why it cannot is more than a second line
				a.right = a.small
			}
			a.small, mid = "", mid+48
		}
		right := c.cut("body", a.right, r.w/2)
		c.right("body", r.x+r.w-40, mid-20, grey, right)
		c.text("title", r.x+40, mid-16, k, c.cut("title", a.title, r.w-120-c.width("body", right)))
		c.text("small", r.x+40, mid+76, grey, c.cut("small", a.small, r.w-80))
	}
}

func empty(s string) bool { return s == "" }

// pcAll is everything that was found.
func (s *Screen) pcAll(c *canvas) {
	l := s.pc.look
	top := s.head(c, cmp.Or(l.Name, "This computer"), "", grey) + 40
	for _, size := range []struct {
		style string
		step  int
	}{{"body", 68}, {"small", 56}} {
		names, y, fits := 420, top+50, true
		for _, dry := range []bool{true, false} {
			if y = top + 50; !dry && !fits {
				break
			}
			for _, r := range l.Rows {
				if !dry {
					c.text(size.style, margin, y, grey, r[0])
				}
				for _, t := range c.lines(size.style, r[1], c.w-2*margin-names, 4) {
					if !dry {
						c.text(size.style, margin+names, y, white, t)
					}
					y += size.step
				}
				y += 14
			}
			fits = y < c.h-margin/2 || size.style == "small"
		}
		if fits {
			return
		}
	}
}

func (s *Screen) pcCode(c *canvas) {
	l := s.pc.look
	y := s.head(c, "Is it the same code?", "", grey)
	a, b, _ := strings.Cut(l.Code, " ")
	const gap = 130
	w := c.width("clock", a) + gap + c.width("clock", b)
	mid := y + (c.h-y)/2
	x := c.text("clock", (c.w-w)/2, mid+40, white, a)
	c.text("clock", x+gap, mid+40, white, b)
	where := "Your phone"
	if l.Who == "home" {
		where = "The computer at home"
	}
	for i, t := range c.lines("title", where+" must show the same six digits. Only then say yes there.", c.w-2*margin, 2) {
		c.text("title", (c.w-c.width("title", t))/2, mid+260+i*106, grey, t)
	}
}

func (s *Screen) pcOff(c *canvas) {
	l := s.pc.look
	y := s.head(c, "Switch off", "", grey) + 40
	if l.Doing != "" {
		for _, t := range c.lines("title", "Not now: BytesOS goes onto the disk "+l.Doing+". It can be switched off when that is finished.", c.w-2*margin, 4) {
			c.text("title", margin, y+100, accent, t)
			y += 110
		}
		return
	}
	all := [][3]string{{"Switch off", "O", "off"}, {"Restart", "R", "restart"}, {"Look at everything again", "L", "look"}}
	if l.Tall {
		all = append(all, [3]string{"Turn the picture", "T", "turn"})
	}
	if l.Rises {
		all = append(all, [3]string{"Start by itself", "B", "bios"})
	}
	for _, a := range all {
		r := rect{margin - 40, y, c.w - 2*margin + 80, 230}
		s.touchable(c, r, func(s *Screen) {
			s.pc.want(a[2])
			s.way = s.way[:1]
		})
		c.text("title", margin, y+146, white, a[0])
		c.right("title", c.w-margin, y+146, grey, a[1])
		y += 230
	}
}
