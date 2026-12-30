// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"bytesos/phone"
	"bytesos/phone/link"
)

// Helper is this device as the one that brings the helper to a computer that
// still runs. See docs/helper.md, and helper/phone/gadget for what it does to USB.
type Helper struct {
	Ready bool   // there is a drive with the helper on it
	Card  string // the network card towards the computer, empty when it is no helper
	Heard bool   // a computer has seen the phone on the cable
	Off   bool   // it is no helper any more, but may still be on that computer
	Why   string // why it did not work
}

func readHelper(root string) (h Helper) {
	read := func(file string) string {
		b, _ := os.ReadFile(filepath.Join(root, file))
		return strings.TrimSpace(string(b))
	}
	_, err := os.Stat(filepath.Join(root, "data/plug/helper.img"))
	h.Ready = err == nil
	h.Card = read("tmp/helper-on")
	h.Off = h.Card == "" && read("tmp/plug-off") == "helper"
	h.Why = read("tmp/helper-why")
	all, _ := filepath.Glob(filepath.Join(root, "sys/class/udc/*/state"))
	for _, f := range all {
		b, _ := os.ReadFile(f)
		h.Heard = h.Heard || h.Card != "" && strings.TrimSpace(string(b)) == "configured"
	}
	return
}

// readCable finds out what this device is on the cable: the plug, the helper, or
// itself. It is never two of them.
func (s *Screen) readCable(root string) {
	s.plug, s.helper = readPlug(root), readHelper(root)
	if s.helper.Card != "" {
		s.plug.Off = false // this mark is there from the beginning, in case the helper ends badly
	}
	s.mindKeys()
}

// help is what the screen knows about helping. Only the goroutine of the screen
// touches it. Whoever waits for the computer sends what has happened to later.
type help struct {
	later  chan func(*Screen)
	wake   bool               // something has happened that a person should see
	hush   context.CancelFunc // ends the waiting for a call, nil when nobody waits
	talks  int                // every one about a code, since a person began
	quiet  bool               // it listens no more until a person taps
	note   string             // how the last talk ended
	report string             // about the last computer
	again  bool               // that one needs a restart
	call   *call
}

// call is one computer that has called, from the digits to the goodbye.
type call struct {
	v       *phone.Visit
	rec     *phone.Record
	codeAt  time.Time // since when the digits are on the screen
	same    chan bool // what the person here says about them
	over    chan bool // nobody needs that answer any more
	said    bool
	met     bool
	bye     bool
	gone    bool
	running int // so many wait for an answer of the computer

	looks map[string]*seen
	todo  []string // still to be looked at
	now   string   // what it looks at
	work  *work
	did   []link.Done // in this visit, the oldest first
}

type seen struct {
	link.Found
	why string // it could not look
}

// work is one repair, from the question what it would do to its result.
type work struct {
	name, title string
	plan        *phone.Plan
	why         string    // there is no plan, or no result
	never       bool      // after a yes: it was not begun
	yesAt       time.Time // since when "yes" is on the screen
	agreed      bool
	percent     int
	line        string
	done        *link.Done
	parts       []link.Done // of a list
}

func (w *work) busy() bool {
	return w != nil && w.why == "" && w.done == nil && (w.plan == nil || w.agreed)
}

// failed is for a yes that has brought no result
func (w *work) failed(err error) {
	w.why, w.never = err.Error(), errors.As(err, new(phone.NotBegun))
}

func (w *work) noResult() (state, say string) {
	if w.never {
		return "not begun", "It was not begun, and nothing was changed: " + w.why + "."
	}
	return "not known", "It did not come to an end that I know of: " + w.why + "."
}

// How the looks and repairs are called here. What they do is said by link.Known.
var called = map[string]string{
	"system": "Windows", "space": "Free space", "disks": "Disks", "errors": "Errors", "updates": "Updates",
	"changes": "Changes", "devices": "Devices", "autostart": "Autostart", "virus": "Protection", "network": "Network",
	"load": "How busy", "battery": "Battery", "print": "Printing",

	"fix temp": "Delete old files", "fix print": "Restart printing", "fix network": "Renew the address",
	"fix files": "Repair Windows", "fix scan": "Search for viruses", "fix autostart": "Autostart",
	"fix update": "Try the update again", "fix point": "Make a restore point", "fix report": "Leave the report there",
	"fix undo": "Take it back", "fix script": "A script", "fix steps": "Several steps",
}

func title(name string, fix bool) string {
	if fix {
		name = "fix " + name
	}
	return cmp.Or(called[name], name)
}

// ---- waiting for a call

// listenOn is the only way in: the cable's own card, never the Wi-Fi. See there.
var listenOn = phone.Listen

// waitForCall gives the first one that calls. One computer at a time: while
// somebody is connected, nothing listens.
func waitForCall(ctx context.Context, card string) net.Conn {
	for ctx.Err() == nil {
		l, err := listenOn(card)
		if err != nil { // nobody is on the cable yet
			select {
			case <-ctx.Done():
			case <-time.After(time.Second):
			}
			continue
		}
		stop := context.AfterFunc(ctx, func() { l.Close() })
		conn, err := l.Accept()
		stop()
		l.Close()
		if err == nil {
			return conn
		}
	}
	return nil
}

// tend keeps somebody waiting for a call for as long as this device is the
// helper, and nobody when it is not.
func (s *Screen) tend() {
	h := &s.help
	if s.helper.Card == "" || h.quiet || h.call != nil || h.talks >= mostTalks {
		if h.hush != nil {
			h.hush()
			h.hush = nil
		}
		if s.helper.Card == "" && h.call != nil && !h.call.bye {
			s.goodbye()
		}
		return
	}
	if h.hush != nil {
		return
	}
	if h.later == nil {
		h.later = make(chan func(*Screen), 64)
	}
	ctx, hush := context.WithCancel(context.Background())
	h.hush = hush
	go func(card string) {
		if conn := waitForCall(ctx, card); conn != nil {
			h.later <- func(s *Screen) { s.called(ctx, conn) }
		}
	}(s.helper.Card)
}

// called: every call is a talk about a code and counts, also one that comes to
// nothing. Who tries for a code that fits does not get many chances.
func (s *Screen) called(ctx context.Context, conn net.Conn) {
	h := &s.help
	if ctx.Err() != nil || h.call != nil || h.talks >= mostTalks {
		conn.Close()
		return
	}
	h.talks++
	h.hush()
	h.hush = nil
	c := &call{same: make(chan bool, 1), over: make(chan bool), looks: map[string]*seen{}}
	h.call = c
	go c.meet(conn, filepath.Join(s.root, "data/helper"), h.later)
}

// meet goes with one computer from the first word to the last
func (c *call) meet(conn net.Conn, dir string, later chan<- func(*Screen)) {
	rec, err := phone.NewRecord(dir)
	if err != nil {
		log.Print("record: ", err)
		conn.Close()
		later <- func(s *Screen) {
			s.help.quiet = true
			s.ended(c, "I cannot write down what I do, so I had better do nothing.")
		}
		return
	}
	v, err := phone.Meet(conn, rec)
	if err != nil {
		log.Print("helper: ", err)
		rec.Close()
		later <- func(s *Screen) { s.ended(c, "Somebody called who was not the helper.") }
		return
	}
	later <- func(s *Screen) {
		c.v, c.rec, c.codeAt = v, rec, time.Now()
		s.help.wake, s.way = true, []visit{{page: "home"}, {page: "help"}}
	}
	err = v.Same(func() bool {
		select {
		case yes := <-c.same:
			return yes
		case <-c.over:
			return false
		}
	})
	close(c.over)
	if err != nil {
		later <- func(s *Screen) {
			c.gone = true
			if !s.help.quiet {
				s.help.note = "It came to nothing: " + err.Error() + "."
			}
			s.settle(c)
		}
		return
	}
	later <- func(s *Screen) { c.met, s.help.wake, s.help.note = true, true, "" }
	<-v.Gone()
	later <- func(s *Screen) { c.gone = true; s.settle(c) }
}

// packing are the books that are being closed
var packing sync.WaitGroup

// settle closes the book when the computer is gone and nobody has anything more
// to write into it
func (s *Screen) settle(c *call) {
	if !c.gone || c.running > 0 {
		return
	}
	packing.Go(func() { c.rec.Close() })
	note := s.help.note
	switch {
	case !c.met:
	case c.bye:
		note = "I have said goodbye. The program there ends by itself and clears up."
	case c.work != nil && c.work.agreed && c.work.done == nil:
		note = "The computer is gone in the middle of \"" + c.work.title + "\". It finishes by itself what it has begun. I do not know how it ended."
	default:
		note = "The computer is gone."
	}
	if c.met {
		s.help.report = c.v.Report()
	}
	s.ended(c, note)
}

func (s *Screen) ended(c *call, note string) {
	if s.help.call != c {
		return
	}
	s.help.call, s.help.note, s.help.wake = nil, note, true
	if p := s.at().page; strings.HasPrefix(p, "help") && p != "help-report" {
		s.way = []visit{{page: "home"}, {page: "help"}}
	}
	s.tend()
}

// ---- what a finger does

// setHelper: on, off or home, see helper/phone/gadget/helper
func (s *Screen) setHelper(how string) {
	s.begin()
	if s.help.quiet = how == "off"; how == "on" {
		s.help.report = ""
	}
	s.switching = s.now
	go command("helper", how)
}

// begin is only for the finger of a person: the talks count from zero again
func (s *Screen) begin() {
	s.help.talks, s.help.quiet, s.help.note, s.help.again = 0, false, "", false
	s.tend()
}

func (s *Screen) same(yes bool) {
	c := s.help.call
	if c == nil || c.v == nil || c.said || time.Since(c.codeAt) < time.Second {
		return
	}
	c.said = true
	if !yes {
		s.help.quiet = true
		s.help.note = "The digits were not the same. That can be a mistake, or something else on that computer has called. Close the window there and start the helper again."
	}
	c.same <- yes
}

func (s *Screen) goodbye() {
	if c := s.help.call; c != nil && c.v != nil {
		c.bye, c.todo, s.help.quiet = true, nil, true
		go c.v.End()
	}
}

func (s *Screen) lookAt(names ...string) {
	c := s.help.call
	if c == nil || !c.met {
		return
	}
	for _, n := range c.todo { // what was wanted before comes afterwards
		if !slices.Contains(names, n) {
			names = append(names[:len(names):len(names)], n)
		}
	}
	c.todo = names
	s.next()
}

// next looks at one thing after the other, and not while a repair runs
func (s *Screen) next() {
	c := s.help.call
	if c == nil || c.now != "" || len(c.todo) == 0 || c.work.busy() || c.gone {
		return
	}
	name := c.todo[0]
	c.now, c.todo = name, c.todo[1:]
	c.running++
	go func(later chan<- func(*Screen)) {
		f, err := c.v.Look(name)
		later <- func(s *Screen) {
			c.running--
			c.now, c.looks[name] = "", &seen{Found: f}
			if err != nil {
				c.looks[name].why = err.Error()
			}
			s.settle(c)
			s.next()
		}
	}(s.help.later)
}

// propose asks the computer what a repair would do. Nothing happens yet.
func (s *Screen) propose(name string, with map[string]string) {
	c := s.help.call
	if c == nil || !c.met {
		return
	}
	if c.work.busy() {
		if c.work.agreed {
			s.open(visit{page: "help-work"})
		}
		return
	}
	w := &work{name: name, title: title(name, true)}
	c.work = w
	if s.at().page == "help-done" {
		s.back()
	}
	s.open(visit{page: "help-plan"})
	c.running++
	go func(later chan<- func(*Screen)) {
		p, err := c.v.Plan(name, with)
		later <- func(s *Screen) {
			c.running--
			if w.plan = p; err != nil {
				w.why = err.Error()
			}
			s.settle(c)
			s.next()
		}
	}(s.help.later)
}

func (s *Screen) refuse() {
	if c := s.help.call; c != nil && c.work != nil && c.work.plan != nil && !c.work.agreed {
		c.work.plan.No()
	}
	s.back()
}

// agree is the yes. It comes from here and from nowhere else.
func (s *Screen) agree() {
	c := s.help.call
	if c == nil || c.work == nil || c.gone || c.bye {
		return
	}
	w := c.work
	if w.plan == nil || w.agreed || w.yesAt.IsZero() || time.Since(w.yesAt) < time.Second {
		return
	}
	w.agreed = true
	s.way[len(s.way)-1] = visit{page: "help-work"}
	c.running++
	later := s.help.later
	w.plan.Each = func(d link.Done) { later <- func(*Screen) { w.parts = append(w.parts, d); c.see(d.Check) } }
	go func() {
		var last time.Time
		d, err := w.plan.Yes(func(percent int, line string) {
			if time.Since(last) < 3*time.Second { // the screen looks after itself when it has heard nothing for two
				return
			}
			last = time.Now()
			select {
			case later <- func(*Screen) { w.percent, w.line = percent, line }:
			default:
			}
		})
		later <- func(s *Screen) {
			c.running--
			if err != nil {
				w.failed(err)
			} else {
				w.done = &d
				s.help.again = s.help.again || d.Restart
				c.see(d.Check)
			}
			c.did = c.v.Did()
			if s.help.call == c {
				s.help.wake = true
				if v := s.at(); v.page == "help-work" {
					v.page, v.shift = "help-done", 0
				} else {
					s.way = []visit{{page: "home"}, {page: "help"}, {page: "help-done"}}
				}
			}
			s.settle(c)
			s.next()
		}
	}()
}

func (c *call) see(f *link.Found) {
	if f != nil && c.v.Action(f.What, false) != nil {
		c.looks[f.What] = &seen{Found: *f}
	}
}

// ---- the pages

// The places for the buttons are the same on all pages of the helper. The third
// one is only for a yes that counts: nothing else is ever there. The fourth one
// turns the page.
const (
	first = iota
	other
	yes
	turn
)

func slot(c *canvas, n int) rect {
	wide := c.w - 2*margin
	if c.w < c.h {
		w := (wide - 24) * 73 / 100
		if n == turn {
			return rect{margin + w + 24, c.h - 270, wide - w - 24, 150}
		}
		return rect{margin, c.h - 270 - 180*n, w, 150}
	}
	room := wide - 3*24
	a, b := room*306/1000, room*22/100
	x := [...]int{0, a + 24, 2 * (a + 24), 2*(a+24) + b + 24}
	return rect{margin + x[n], c.h - 270, [...]int{a, a, b, room - 2*a - b}[n], 150}
}

// end is where the text of a page of the helper ends
func end(c *canvas) int { return pick(c.w < c.h, c.h-660, c.h-300) }

func (s *Screen) helpRow(c *canvas, r rect) {
	mid := r.y + r.h/2
	h := &s.help
	say, k := "", grey
	switch {
	case s.helper.Off:
		say, k = "take me off the cable", paint["down"]
	case s.helper.Card == "":
	case h.call != nil && h.call.work.busy():
		say, k = "working", accent
	case h.call != nil && h.call.met:
		say, k = "connected", paint["ok"]
	case h.call != nil && h.call.v != nil && !h.call.said:
		say, k = "compare the digits", accent
	case h.quiet || h.talks >= mostTalks:
		say = "stopped"
	default:
		say = "waiting"
	}
	c.right("body", r.x+r.w-40, mid-20, k, say)
	c.text("title", r.x+40, mid-16, white, helpName(c, r.w-140-c.width("body", say)))
	c.text("small", r.x+40, mid+76, grey, c.cut("small", "Plug me into one that runs", r.w-80))
}

func helpName(c *canvas, room int) string {
	if long := "Help a computer that runs"; c.width("title", long) <= room {
		return long
	}
	return c.cut("title", "Help a computer", room)
}

// part is a piece of a page: some text, or something to touch
type part struct {
	style string
	k     rgb
	say   string
	do    func(*Screen)
	stay  bool // it is the title of the next one, and never alone at the end of a page
}

func (s *Screen) helpPage(c *canvas, v *visit) {
	switch v.page {
	case "help-look":
		s.lookPage(c, v)
	case "help-plan":
		s.planPage(c)
	case "help-work":
		s.workPage(c)
	case "help-done":
		s.donePage(c)
	case "help-did":
		s.didPage(c)
	case "help-report":
		s.reportPage(c)
	default:
		s.helperPage(c)
	}
}

func (s *Screen) button(c *canvas, n int, say string, chosen bool, do func(*Screen)) {
	s.choice(c, slot(c, n), say, chosen, do)
}

func (s *Screen) helperPage(c *canvas) {
	h := &s.help
	moving := !s.switching.IsZero() && s.now.Sub(s.switching) < 6*time.Second
	name := helpName(c, c.w-2*margin-140-c.width("body", "finished"))
	stop := func() { s.button(c, first, "Stop being the helper", true, func(s *Screen) { s.setHelper("off") }) }
	switch call := h.call; {
	case s.helper.Off && !moving:
		y := s.head(c, name, "stopped", grey) + 120
		p := []part{}
		if why := cmp.Or(s.helper.Why, s.plug.Why); why != "" { // the way home is the plug's
			p = append(p, part{say: why, k: paint["down"]})
		}
		if s.plug.Power && !s.loose { // see the same page of the plug
			s.paper(c, y, append(p, part{say: "Now take me off that computer."}))
			return
		}
		s.paper(c, y, append(p, part{say: "Am I off that computer? Then I can be myself again."}))
		s.button(c, first, "Yes, you are", true, func(s *Screen) { s.setHelper("home") })
	case s.helper.Card == "" || moving:
		y := s.head(c, name, "", grey) + 120
		p := []part{
			{say: "For a computer that still starts Windows, but something is wrong with it. I bring it a small program. It looks at everything, and it repairs only what you agree to here."},
			{say: "Somebody has to sit at that computer and allow it there. Nothing of it stays."},
			{say: "Only for computers that belong to you, or whose owner has asked you.", k: grey}}
		if moving {
			s.paper(c, y, append(p, part{say: "One moment…", k: grey}))
			return
		}
		if s.helper.Why != "" {
			p = append(p, part{say: s.helper.Why, k: paint["down"]})
		}
		s.paper(c, y, p)
		s.button(c, first, "Be the helper", true, func(s *Screen) { s.setHelper("on") })
		if h.report != "" {
			s.button(c, other, "Show the last report", false, func(s *Screen) { s.open(visit{page: "help-report"}) })
		}
	case call != nil && call.met:
		s.looksPage(c, call)
	case call != nil && call.v != nil:
		s.digitsPage(c, call)
	case h.quiet && h.report != "":
		y := s.head(c, name, "finished", paint["ok"]) + 120
		p := []part{{say: h.note}}
		if h.again {
			p = append(p, part{say: "That computer needs a restart. Take me off first, then restart it.", k: paint["slow"]})
		}
		s.paper(c, y, append(p, part{say: "All of it is written down on this phone.", k: grey}, part{say: "Tap Again if the helper there should call me once more.", k: grey}))
		stop()
		s.button(c, other, "Show the report", false, func(s *Screen) { s.open(visit{page: "help-report"}) })
		s.button(c, turn, "Again", false, func(s *Screen) { s.begin() })
	case h.quiet || h.talks >= mostTalks:
		y := s.head(c, name, "stopped", grey) + 120
		p := []part{}
		if h.note != "" {
			p = append(p, part{say: h.note})
		}
		if h.talks >= mostTalks {
			p = append(p, part{say: "Those were too many tries for the digits. Something on that computer calls again and again, so I do not listen any more.", k: paint["down"]})
		}
		s.paper(c, y, p)
		stop()
		s.button(c, turn, "Again", false, func(s *Screen) { s.begin() })
	default:
		y := s.head(c, name, "waiting", grey) + 100
		p := []part{}
		if h.note != "" {
			p = append(p, part{say: h.note, k: paint["slow"]})
		}
		if s.helper.Heard {
			p = append(p, part{say: "A computer sees me.", k: paint["ok"]})
		} else {
			p = append(p, part{say: "There is no computer on the cable yet.", k: grey})
		}
		s.paper(c, y, append(p,
			part{say: "1. Plug me into the computer while Windows runs. A small drive appears there."},
			part{say: "2. Open it and start helper-amd64. If the computer has an ARM processor, helper-arm64."},
			part{say: "3. Windows asks whether it may make changes. Its owner says yes. It calls the publisher unknown, because nobody has signed the program yet."},
			part{say: "4. Then six digits show up here and there."},
			part{say: "If Windows does not let it start at all, leave it at that.", k: grey}))
		stop()
		if h.report != "" {
			s.button(c, other, "Show the last report", false, func(s *Screen) { s.open(visit{page: "help-report"}) })
		}
	}
}

func (s *Screen) digitsPage(c *canvas, l *call) {
	y := s.head(c, "Help a computer", "it calls", accent) + 120
	if l.said {
		s.paper(c, y, []part{{say: "Now the same at the computer: type Y there, then Enter."}, {say: l.v.Code, style: "title"}})
		s.button(c, first, "Break it off", true, func(s *Screen) { s.help.note = "You broke it off."; s.goodbye() })
		return
	}
	ask := c.wrap("title", "Are these digits on its screen too?", c.w-2*margin)
	for i, t := range ask {
		c.text("title", margin, y+106*i, white, t)
	}
	y += 106 * (len(ask) - 1)
	style, foot := "clock", y+440
	if c.width("clock", "000000")+120 > c.w-2*margin {
		style, foot = "big", y+280
	}
	a, b, _ := strings.Cut(l.v.Code, " ")
	c.text(style, c.text(style, margin, foot, accent, a)+pick(style == "clock", 120, 50), foot, accent, b)
	s.paper(c, foot+140, []part{{say: "Say yes only when all six are the same.", k: grey}})
	s.button(c, first, "No", true, func(s *Screen) { s.same(false) })
	s.button(c, yes, "Yes, the same", false, func(s *Screen) { s.same(true) })
}

// looksPage is the list of everything that the helper can look at
func (s *Screen) looksPage(c *canvas, l *call) {
	var all []string
	bad, careful, none := 0, 0, 0
	for _, a := range l.v.Actions {
		if a.Fix {
			continue
		}
		all = append(all, a.Name)
		switch f := l.looks[a.Name]; {
		case f == nil:
			none++
		case f.State == link.Bad:
			bad++
		case f.State == link.Careful:
			careful++
		}
	}
	say, k := "connected", paint["ok"]
	switch {
	case l.now != "":
		say, k = "looking", accent
	case bad > 0:
		say, k = fmt.Sprintf("%d bad", bad), paint["down"]
	case careful > 0:
		say, k = fmt.Sprintf("%d to watch", careful), paint["slow"]
	case none == 0:
		say = "nothing found"
	}
	y := s.head(c, "This computer", say, k) + 20
	columns := pick(c.w < c.h, 1, 3)
	rows := len(all)
	if len(l.did) > 0 {
		rows++
	}
	lines := (rows + columns - 1) / columns
	each := min(170, (end(c)+20-y)/max(1, lines))
	w := (c.w - 2*margin - (columns-1)*50) / columns
	row := func(i int) rect { return rect{margin + i/lines*(w+50), y + i%lines*each, w, each} }
	if len(l.did) > 0 {
		r := row(len(all))
		s.touchable(c, r, func(s *Screen) { s.open(visit{page: "help-did"}) })
		s.places[len(s.places)-1].say = "What was done"
		c.right("small", r.x+w-20, r.y+each/2+16, accent, "›")
		c.text("body", r.x+60, r.y+each/2+18, white, "What was done")
	}
	for i, name := range all {
		r := row(i)
		s.touchable(c, r, func(s *Screen) {
			s.open(visit{page: "help-look", check: name})
			if l.looks[name] == nil && l.now == "" {
				s.lookAt(name)
			}
		})
		foot := r.y + each/2 + 18
		f, say, k := l.looks[name], "", grey
		switch {
		case l.now == name:
			say, k = "looking…", accent
		case f != nil && f.why != "":
			say = "not known"
		case f != nil:
			say, k = f.State, stateColor(f.State)
		}
		if f != nil {
			c.dot(r.x+20, foot-18, 13, k)
		} else {
			c.dot(r.x+20, foot-18, 7, faint)
		}
		c.right("small", r.x+w-20, foot-2, k, say)
		c.text("body", r.x+60, foot, white, c.cut("body", title(name, false), w-100-c.width("small", say)))
	}
	switch {
	case l.bye:
		c.text("body", margin, c.h-180, grey, "Saying goodbye…")
		return
	case l.work.busy() && l.work.agreed:
		s.button(c, first, "Back to the work", true, func(s *Screen) { s.open(visit{page: "help-work"}) })
	case l.now != "":
		s.button(c, first, "Stop looking", true, func(s *Screen) { l.todo = nil; l.v.Stop() })
	default:
		s.button(c, first, "Look at everything", none > 0, func(s *Screen) { s.lookAt(all...) })
	}
	s.button(c, other, "Report and goodbye", none == 0, func(s *Screen) { s.open(visit{page: "help-report"}) })
}

func stateColor(state string) rgb {
	switch state {
	case link.Good:
		return paint["ok"]
	case link.Careful:
		return paint["slow"]
	case link.Bad:
		return paint["down"]
	}
	return paint["new"]
}

const switchedOff = ", switched off" // so the helper ends the words of those that are

func (s *Screen) lookPage(c *canvas, v *visit) {
	l, name := s.help.call, v.check
	if l == nil || !l.met {
		s.head(c, title(name, false), "", grey)
		return
	}
	f := l.looks[name]
	say, k := "", grey
	if f != nil && f.why == "" {
		say, k = f.State, stateColor(f.State)
	}
	y := s.head(c, title(name, false), say, k) + 90
	var p []part
	if a := l.v.Action(name, false); a != nil {
		p = append(p, part{style: "small", k: grey, say: "What it looks at: " + a.Does + "."})
	}
	switch {
	case l.now == name:
		s.paper(c, y, append(p, part{say: "Looking…", k: accent}))
		return
	case f == nil:
		p = append(p, part{say: "Not looked at yet."})
	case f.why != "":
		p = append(p, part{say: f.why + ".", k: paint["down"]})
	default:
		p = append(p, s.found(f)...)
	}
	s.paper(c, y, p)
	say = "Look again"
	if f == nil {
		say = "Look"
	}
	s.button(c, first, say, f == nil, func(s *Screen) { s.lookAt(name) })
}

// found is a finding with the repairs that fit to it
func (s *Screen) found(f *seen) (p []part) {
	items := map[string]bool{}
	for _, i := range f.Items {
		items[i.Text] = true
	}
	for _, t := range f.Lines {
		if !items[t] { // those come below, as something to touch
			p = append(p, part{say: t})
		}
	}
	for _, name := range f.Fix {
		switch name {
		case "autostart", "update": // these are about one of the items
		case "scan":
			p = append(p, part{say: "Search for viruses, a few minutes", do: func(s *Screen) { s.propose("scan", map[string]string{"how": "quick"}) }},
				part{say: "Search everything, this can take hours", do: func(s *Screen) { s.propose("scan", map[string]string{"how": "full"}) }})
		default:
			p = append(p, part{say: title(name, true), do: func(s *Screen) { s.propose(name, nil) }})
		}
	}
	for _, i := range f.Items {
		switch f.What {
		case "autostart":
			say, to := "Switch off: "+i.Text, "off"
			if i.Off {
				say, to = "Switch on again: "+strings.TrimSuffix(i.Text, switchedOff), "on"
			}
			p = append(p, part{say: say, do: func(s *Screen) { s.propose("autostart", map[string]string{"entry": i.ID, "switch": to}) }})
		case "updates":
			p = append(p, part{say: "Try again: " + i.Text, do: func(s *Screen) { s.propose("update", map[string]string{"update": i.ID}) }})
		}
	}
	return append(p, onlyHere(f.Screen)...)
}

func onlyHere(l []string) (p []part) {
	if len(l) > 0 {
		p = append(p, part{style: "small", k: accent, say: "Only on this screen, and written down nowhere:", stay: true})
	}
	for _, t := range l {
		p = append(p, part{style: "small", k: grey, say: t})
	}
	return
}

func (s *Screen) planPage(c *canvas) {
	l := s.help.call
	if l == nil || l.work == nil {
		s.head(c, "A repair", "", grey)
		return
	}
	w := l.work
	y := s.head(c, w.title, "a proposal", grey) + 100
	switch {
	case w.why != "":
		s.paper(c, y, []part{{say: "That is not possible: " + w.why + "."}})
		s.button(c, first, "Back", true, func(s *Screen) { s.back() })
		return
	case w.plan == nil:
		say := "Asking the computer what it would do…"
		if l.now != "" {
			say = "One moment, it still looks at something…"
		}
		s.paper(c, y, []part{{say: say, k: accent}})
		return
	}
	last := s.paper(c, y, planned(w.plan))
	s.button(c, first, "No, leave it", true, func(s *Screen) { s.refuse() })
	if last && !w.agreed && !l.gone && !l.bye { // only who has turned all the pages can say yes
		if w.yesAt.IsZero() {
			w.yesAt = time.Now()
		}
		s.button(c, yes, "Yes, do it", false, func(s *Screen) { s.agree() })
	}
}

// planned is everything that a person has to see before a yes, see phone.Plan
func planned(p *phone.Plan) (all []part) {
	add := func(p link.Plan) {
		for _, t := range p.Lines {
			all = append(all, part{say: t})
		}
		if p.Script != nil {
			all = append(all, part{say: "This is a script. It can change everything on that computer. Word for word:", k: paint["down"], stay: true})
			all = append(all, script(p.Script.Text)...)
			if p.Script.Undo != "" {
				all = append(all, part{say: "And this one is meant to take it back:", k: paint["slow"], stay: true})
				all = append(all, script(p.Script.Undo)...)
			}
		}
		if p.Back != "" {
			all = append(all, part{say: "The way back: " + p.Back, k: grey})
		}
		all = append(all, onlyHere(p.Screen)...)
	}
	for i, t := range p.Why {
		if t != "" && i >= len(p.Steps) {
			all = append(all, part{say: "Why: " + t, k: grey})
		}
	}
	add(p.Plan)
	for i, t := range p.Steps {
		all = append(all, part{say: fmt.Sprintf("%d. %s", i+1, title(t.Name, !t.Look)), k: accent, stay: true})
		if i < len(p.Why) && p.Why[i] != "" {
			all = append(all, part{say: "Why: " + p.Why[i], k: grey})
		}
		add(t)
	}
	long := "about a minute"
	if p.Minutes > 1 {
		long = fmt.Sprintf("about %d minutes", p.Minutes)
	}
	return append(all, part{say: "It takes " + long + ".", k: grey})
}

// script numbers its lines, so that one which goes on below is not taken for two
func script(text string) (all []part) {
	for i, t := range strings.Split(text, "\n") {
		all = append(all, part{style: "small", say: fmt.Sprintf("%d   %s", i+1, strings.ReplaceAll(t, "\t", "        "))})
	}
	return
}

func (s *Screen) workPage(c *canvas) {
	l := s.help.call
	if l == nil || l.work == nil {
		s.head(c, "Working", "", grey)
		return
	}
	w, wide := l.work, c.w-2*margin
	y := s.head(c, w.title, "working", accent) + 260
	c.text("big", margin-6, y, white, fmt.Sprintf("%d %%", w.percent))
	c.fill(rect{margin, y + 70, wide, 12}, faint)
	c.fill(rect{margin, y + 70, wide * w.percent / 100, 12}, accent)
	p := []part{{say: cmp.Or(w.line, "It has begun…")}}
	for _, d := range w.parts {
		p = append(p, part{say: title(d.Name, true) + ": " + ended(d.State), k: stateColor(d.State)})
	}
	// What must not be left half done goes on until it is finished
	stop := w.name == "scan" || w.plan != nil && (w.plan.Script != nil || len(w.plan.Steps) > 0)
	say := "Please leave the cable in. This cannot be stopped half way."
	if stop {
		say = "Please leave the cable in."
	}
	s.paper(c, y+200, append(p, part{say: say, k: grey}))
	if stop {
		s.button(c, first, "Stop it", true, func(s *Screen) { l.v.Stop() })
	}
}

func ended(state string) string {
	switch state {
	case link.Good:
		return "it worked"
	case link.Careful:
		return "only in part"
	case link.Bad:
		return "it did not work"
	}
	return "not known"
}

func (s *Screen) donePage(c *canvas) {
	l := s.help.call
	if l == nil || l.work == nil {
		s.head(c, "A repair", "", grey)
		return
	}
	w := l.work
	home := func(s *Screen) { s.way = []visit{{page: "home"}, {page: "help"}} }
	if w.done == nil {
		state, say := w.noResult()
		y := s.head(c, w.title, state, grey) + 100
		s.paper(c, y, []part{{say: say}})
		s.button(c, first, "Back to the list", true, home)
		return
	}
	d := *w.done
	y := s.head(c, w.title, ended(d.State), stateColor(d.State)) + 100
	var p []part
	add := func(d link.Done) {
		for _, t := range d.Lines {
			p = append(p, part{say: t})
		}
		if d.Output != "" {
			p = append(p, part{say: "The script said:", k: grey, stay: true})
			for _, t := range strings.Split(d.Output, "\n") {
				p = append(p, part{style: "small", say: t})
			}
		}
		if d.Check != nil {
			p = append(p, part{say: title(d.Check.What, false) + " afterwards: " + d.Check.State + ".", k: stateColor(d.Check.State)})
		}
		if d.Back != "" {
			p = append(p, part{say: "The way back: " + d.Back, k: grey})
		}
	}
	for i, o := range w.parts {
		p = append(p, part{say: fmt.Sprintf("%d. %s: %s", i+1, title(o.Name, true), ended(o.State)), k: accent, stay: true})
		add(o)
	}
	add(d)
	if d.Restart {
		p = append(p, part{say: "The computer needs a restart. Say goodbye and take me off first.", k: paint["slow"]})
	}
	s.paper(c, y, p)
	s.button(c, first, "Back to the list", true, home)
	if d.Undo {
		s.button(c, other, "Take it back", false, func(s *Screen) { s.propose("undo", map[string]string{"record": strconv.Itoa(d.Record)}) })
	}
}

// didPage lists the repairs of this visit. What can be taken back is offered here
// for as long as the helper runs, also when the page with its result is gone.
func (s *Screen) didPage(c *canvas) {
	l := s.help.call
	y := s.head(c, "What was done", "", grey) + 90
	if l == nil || !l.met {
		return
	}
	var p []part
	for _, d := range l.did {
		p = append(p, part{say: fmt.Sprintf("%d. %s: %s.", d.Record, title(d.Name, true), ended(d.State)), k: stateColor(d.State), stay: true})
		switch {
		case d.Undo:
			p = append(p, part{say: fmt.Sprintf("Take back number %d", d.Record), do: func(s *Screen) { s.propose("undo", map[string]string{"record": strconv.Itoa(d.Record)}) }})
		case d.Back != "" && (d.State != link.Bad || d.Ran):
			p = append(p, part{style: "small", say: "The way back: " + d.Back, k: grey})
		}
	}
	s.paper(c, y, p)
	s.button(c, first, "Back to the list", true, func(s *Screen) { s.back() })
}

func (s *Screen) reportPage(c *canvas) {
	l, text := s.help.call, s.help.report
	if l != nil && l.met {
		text = l.v.Report()
	}
	y := s.head(c, "Report", "", grey) + 90
	var p []part
	for _, t := range strings.Split(strings.TrimSpace(text), "\n") {
		switch {
		case strings.TrimSpace(t) == "":
		case strings.HasPrefix(t, " "):
			p = append(p, part{style: "small", say: strings.TrimPrefix(t, "  ")})
		default:
			p = append(p, part{say: t, k: grey, stay: true})
		}
	}
	s.paper(c, y, p)
	if l == nil || !l.met || l.bye {
		return
	}
	if l.work.busy() {
		c.text("small", margin, c.h-180, grey, "A repair still runs.")
		return
	}
	s.button(c, first, "Say goodbye", true, func(s *Screen) { s.goodbye(); s.back() })
	if l.v.Action("report", true) != nil {
		s.button(c, other, "Leave it on its desktop", false, func(s *Screen) { s.propose("report", nil) })
	}
}

// paper writes from y down to where the buttons begin. What does not fit is on
// the next page, and nothing is left out. It says whether this is the last one.
func (s *Screen) paper(c *canvas, y int, all []part) bool {
	type line struct {
		h    int
		draw func(y int)
		stay bool
	}
	wide, room := c.w-2*margin, end(c)-y
	var lines []line
	touch := false
	for _, p := range all {
		style, k := cmp.Or(p.style, "body"), p.k
		if k == (rgb{}) {
			k = white
		}
		h := map[string]int{"small": 64, "title": 110}[style]
		if h == 0 {
			h = 72
		}
		if p.do != nil {
			t := c.wrap(style, p.say, wide-140)
			high, gap := 78+h*len(t), 0
			if n := len(lines); n > 0 && !touch {
				gap = 34
			}
			touch = true
			lines = append(lines, line{h: high + 24 + gap, draw: func(y int) {
				y += gap
				r := rect{margin, y, wide, high}
				s.touchable(c, r, p.do)
				s.places[len(s.places)-1].say = p.say
				for _, l := range []rect{{r.x, r.y, r.w, 3}, {r.x, r.y + r.h - 3, r.w, 3}, {r.x, r.y, 3, r.h}, {r.x + r.w - 3, r.y, 3, r.h}} {
					c.fill(l, faint)
				}
				for i, l := range t {
					c.text(style, margin+36, y+h*i+85, white, l)
				}
				c.right("title", margin+wide-30, y+high/2+22, accent, "›")
			}})
			continue
		}
		touch = false
		all := c.wrap(style, p.say, wide)
		for i, t := range all {
			gap := 0
			if i == 0 && len(lines) > 0 {
				gap = pick(style == "small", 6, 22)
			}
			lines = append(lines, line{h + gap, func(y int) { c.text(style, margin, y+gap+h-24, k, t) }, p.stay && i == len(all)-1})
		}
	}
	pages := [][]line{nil}
	left := room
	for i, l := range lines {
		need := l.h
		if l.stay && i+1 < len(lines) {
			need += lines[i+1].h
		}
		if n := len(pages) - 1; need > left && len(pages[n]) > 0 {
			pages, left = append(pages, nil), room
		}
		n := len(pages) - 1
		pages[n], left = append(pages[n], l), left-l.h
	}
	v := s.at()
	// Turned, or with other words, the pages begin elsewhere. Whoever has seen the
	// first ones has then not seen everything, so it starts again.
	if now := [3]int{wide, room, len(lines)}; v.laid != now {
		if v.laid != ([3]int{}) {
			v.shift = 0
		}
		v.laid = now
	}
	v.shift = max(0, min(v.shift, len(pages)-1))
	y -= 50
	for _, l := range pages[v.shift] {
		l.draw(y)
		y += l.h
	}
	if n := len(pages); n > 1 {
		s.button(c, turn, fmt.Sprintf("%d of %d ›", v.shift+1, n), false, func(s *Screen) { v := s.at(); v.shift = (v.shift + 1) % n })
	}
	return v.shift == len(pages)-1
}

// wrap breaks s into lines without leaving anything out, not even the blanks at
// its beginning: before a yes a person must have seen all of it
func (c *canvas) wrap(style, s string, w int) (all []string) {
	s = plain.Replace(strings.ToValidUTF8(s, "?"))
	for c.width(style, s) > w {
		n, end, blank := 0, 0, 0
		for i, r := range s {
			if n += c.glyph(style, r)[6]; (n+63)/64 > w && end > 0 {
				break
			}
			end = i + len(string(r))
			if r == ' ' && strings.TrimSpace(s[:i]) != "" {
				blank = end
			}
		}
		if blank > 0 {
			end = blank
		}
		all, s = append(all, s[:end]), s[end:]
	}
	return append(all, s)
}
