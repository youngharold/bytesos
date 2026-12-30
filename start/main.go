// SPDX-License-Identifier: GPL-2.0-only

// start is the start screen of BytesOS: it shows what the house and this
// device are doing, and what a finger can do about it. It draws by itself,
// needs no other software, and sleeps when nothing changes.
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"
	_ "time/tzdata"

	"bytesos/door"
	"bytesos/outside"
	"bytesos/programs/keep"
	"bytesos/view"
)

type Config struct {
	Name  string `json:"name"`
	Zone  string `json:"zone"`
	Turn  string `json:"turn"`  // where the device's own top points: left, right, up, down
	Feel  string `json:"feel"`  // a program that says so whenever it changes, one word a line
	House string `json:"house"` // address of the watcher's status.json
	Rest  int    `json:"rest"`  // seconds without a finger until the screen rests
	Agent *Agent `json:"agent"`
	Door  string `json:"door"` // the key of home that may work on a computer on the cable, see home/

	Own *OwnModel `json:"own"` // the model on this device

	Listen *Ears `json:"listen"` // turns a sentence into text, on this device

	Programs string `json:"programs"` // the folder for small programs that an AI writes, see shelf.go

	Outside *outside.Model `json:"outside"` // the one of a company, for what the others do not know

	Screens []Far `json:"screens"` // of other computers, see view.go

	Updates bool `json:"updates"` // home may give this device new programs, see overair.go
}

// built says when, in the words that door.Built finds. tools/build-start.sh puts it in
var built string

func readConfig(file string) (Config, error) {
	c := Config{Name: "BytesOS", Zone: "UTC", Turn: "left", House: "http://127.0.0.1/status.json", Rest: 120}
	b, err := os.ReadFile(file)
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	if m := c.Own; m != nil {
		if m.Program == "" {
			return c, fmt.Errorf("the own model needs a program")
		}
		m.Name = cmp.Or(m.Name, "this device")
		m.Model = cmp.Or(m.Model, "own")
		m.URL = cmp.Or(m.URL, "http://127.0.0.1:8091/v1")
	}
	if m := c.Outside; m != nil {
		if err := m.Ready(); err != nil {
			return c, err
		}
	}
	if err := farReady(c.Screens); err != nil {
		return c, err
	}
	if a := c.asks(); a != nil {
		if a.URL == "" || a.Model == "" {
			return c, fmt.Errorf("the agent needs a url and a model")
		}
		if a.Name == "" {
			a.Name = "another computer"
		}
		if len(a.Questions) == 0 {
			a.Questions = questions
		}
		a.Questions = a.Questions[:min(4, len(a.Questions))]
	}
	return c, nil
}

func turnOf(s string) int {
	return map[string]int{"left": topLeft, "right": topRight, "down": topDown}[s]
}

func main() {
	log.SetFlags(0)
	if os.Getenv("GOMEMLIMIT") == "" { // pictures of other computers come and go quickly
		debug.SetMemoryLimit(300 << 20)
	}
	inRoom()
	file := flag.String("config", "", "configuration file")
	dev := flag.String("panel", "/dev/fb0", "the screen")
	tty := flag.String("tty", "/dev/tty1", "text screen to keep quiet")
	computer := flag.Bool("computer", false, "this is an ordinary computer, see pc.go")
	turned := flag.Int("turned", 0, "how many quarters clockwise the kernel turns the letters on its screen")
	when := flag.Bool("built", false, "say when this program was built, in seconds since 1970")
	flag.Parse()
	if *when {
		if door.When(built) == 0 {
			log.Fatal("nobody has written down when I was built")
		}
		fmt.Println(door.When(built))
		return
	}
	if *computer {
		log.Fatal(pcMain(*turned))
	}
	log.SetOutput(quietLog{os.Stderr, "/"})
	conf, err := readConfig(*file)
	if err != nil {
		log.Fatal("configuration: ", err)
	}
	zone, err := time.LoadLocation(conf.Zone)
	if err != nil {
		log.Fatal(err)
	}
	time.Local = zone
	p, err := openPanel(*dev, *tty)
	if err != nil {
		log.Fatal(err)
	}
	defer p.close()
	c, err := newCanvas(p.w, p.h, turnOf(conf.Turn))
	if err != nil {
		log.Fatal(err)
	}
	touches := make(chan finger, 64)
	if f, r, err := openTouch(p.w, p.h); err != nil {
		log.Print(err)
	} else {
		go func() {
			b := make([]byte, 64*eventSize)
			for {
				n, err := f.Read(b)
				if err != nil {
					log.Print("touch: ", err)
					return
				}
				for _, t := range r.read(b[:n]) {
					touches <- t
				}
			}
		}()
	}
	log.Printf("screen %dx%d, turned %s", p.w, p.h, conf.Turn)
	outliveLog()
	turns := make(chan string, 1)
	if conf.Feel != "" {
		go feel(conf.Feel, turns)
	}
	power := make(chan bool, 16)
	if f, err := openPower(); err != nil {
		log.Print(err)
	} else {
		go func() {
			b := make([]byte, 16*eventSize)
			for {
				n, err := f.Read(b)
				if err != nil {
					log.Print("button: ", err)
					return
				}
				for _, down := range presses(b[:n]) {
					power <- down
				}
			}
		}()
	}
	run(newScreen("/", conf), p, c, touches, turns, power)
}

// outliveLog keeps this going when the program that writes the log down has ended first. That
// happens when the device is switched off, and then there is still something to save.
func outliveLog() { signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) }

// feel passes on what the program for the motion sensor says. If that program
// ends, the picture stays as it is, and it gets another chance later.
func feel(program string, turns chan<- string) {
	for pause := time.Minute; ; pause = min(2*pause, time.Hour) {
		from := time.Now()
		err := lines(program, func(s string) {
			switch s {
			case "up", "left", "down", "right":
				turns <- s
			}
		})
		if time.Since(from) > time.Hour {
			pause = time.Minute // it ran well for long, so this is a new problem
		}
		log.Printf("%s: %v, next try in %s", program, err, pause)
		time.Sleep(pause)
	}
}

type news struct {
	house *House
	err   error
}

type reply struct {
	text, by string
	err      error
	can      []act  // what the model could name, when it was told
	spent    string // what the own model has taken for it, in words
}

func newScreen(root string, conf Config) *Screen {
	return &Screen{conf: conf, root: root, now: time.Now(), way: []visit{{page: "home"}}, question: make(chan string, 1), outgoing: make(chan string, 1)}
}

// They are shorter in tests
var (
	often   = 15 * time.Second // between two rounds of the regular work
	filmFor = 30 * time.Minute // as long as nobody touches it
	barFor  = 12 * time.Second // the buttons over a picture
)

// run is all that happens. It ends only in tests, when no more touches can come.
func run(s *Screen, p *panel, c *canvas, touches <-chan finger, turns <-chan string, power <-chan bool) {
	conf, root := s.conf, s.root
	s.own = readOwn(root)
	s.readCable(root)
	var err error
	door.WaitForChance() // before the first key
	if s.door, err = newWay(root, conf.Door); err != nil {
		log.Print("no door: ", err)
	}
	s.air = newOverAir(root, conf, s.door, os.Getenv(fromHome))
	why, tried := "", time.Now()
	programs := func() {
		if conf.Programs == "" || s.shelf != nil {
			return
		}
		tried = time.Now()
		if s.shelf, err = newShelf(conf.Programs, newRooms()); err != nil && err.Error() != why {
			why = err.Error()
			log.Print("no programs: ", why)
		}
	}
	programs()
	s.recall()
	if s.isCareful() {
		s.way = append(s.way[:1], visit{page: "careful"})
	}
	s.nears = make(chan []view.Near, 1)
	house, answers := make(chan news, 1), make(chan reply, 1)
	found, finding, missed := make(chan *Computer, 1), false, 0
	var sameWhy syscall.Errno // only the one that looks for a computer has this, and there is only one at a time
	asking := false
	look := func() {
		if !asking {
			asking = true
			go func() { h, err := askHouse(conf.House); house <- news{h, err} }()
		}
	}
	show := func() {
		s.tendEars()
		s.tendWindow()
		s.tendNear()
		s.tendOnce()
		s.tendOurs()
		s.tendLights()
		s.tendTVs()
		s.now = time.Now()
		from := time.Now()
		s.draw(c)
		drawn := time.Now()
		if err := p.show(c); err != nil {
			log.Fatal("screen: ", err)
		}
		s.drawnNow()
		if d := time.Since(from); d > 300*time.Millisecond {
			log.Printf("slow picture: %d ms to draw, %d ms to send", drawn.Sub(from).Milliseconds(), time.Since(drawn).Milliseconds())
		}
	}
	last := time.Now()                         // when somebody was last here
	worked, touched, woken := last, last, last // the regular work, a finger, a program that has opened by itself
	var g gesture
	skip := false // the touch that wakes the screen does nothing else
	late := false // a finger has moved the picture of another computer, and it is not drawn yet
	var side button
	look()
	show()
	for {
		now := time.Now()
		if s.tendAir(now, touched) {
			return
		}
		// Wake up on the full minute for the clock, more often while somebody
		// is here, and every second only while the agent thinks
		rest := time.Duration(conf.Rest) * time.Second
		due, ticks := s.due()
		if touched.After(woken) && s.moves(now, rest) { // a timer stays on the screen for longer, when somebody looks at it
			rest = max(rest, 30*time.Minute)
		}
		if s.plug.Card != "" || s.helper.Card != "" || s.copy.done { // somebody is walking to a computer and back
			rest = max(rest, 10*time.Minute)
		}
		if s.atKept() { // a display goes dark when nothing happens there
			rest = max(rest, displayFor)
		}
		alone := s.lock != nil && !s.locked && !s.resting && s.atKept() // it may never rest
		usual := time.Minute                                            // between two rounds of the regular work
		if !s.resting {
			usual = often
		}
		if s.tvs.join != nil { // somebody looks for the remote control of the TV
			rest = max(rest, 2*sayYes)
		}
		if s.looksAt("tvyes") {
			usual = 2 * time.Second
		} else if s.looksAt("lights") || s.looksAt("tvs") || s.looksAt("tv") {
			usual = askLamps
		} else if s.lamps.tries() {
			usual = min(usual, triesEach)
		}
		if s.plug.Card != "" || s.helper.Card != "" || s.plug.Off && !s.resting || time.Since(s.switching) < 8*time.Second {
			usual = 2 * time.Second
		}
		// These are points in time, and not waits: a film from another computer comes in between
		// all the time, and must not push them away.
		next := worked.Truncate(time.Minute).Add(time.Minute + 20*time.Millisecond)
		sooner := func(t time.Time) {
			if t.Before(next) {
				next = t
			}
		}
		sooner(worked.Add(usual))
		if !s.resting && s.asking.IsZero() {
			sooner(last.Add(rest))
		}
		if g := s.window; !s.resting && g.seen() && g.drawn && !g.stays {
			sooner(g.bar)
		}
		if t := s.touched.Add(knocks); s.locked && !s.resting && s.at().page == "view" && t.After(s.now) { // the picture comes back when nobody types
			sooner(t)
		}
		if alone {
			sooner(touched.Add(rest))
		}
		if !s.asking.IsZero() || s.once.busy() || s.at().page == "making" && !s.resting && s.making.busy() {
			sooner(worked.Add(time.Second))
		}
		if ticks {
			sooner(due)
		}
		select {
		case t, ok := <-touches:
			if !ok {
				return
			}
			x, y := c.seen(t.x, t.y)
			last = time.Now()
			touched = last
			if t.kind == "down" {
				skip = s.resting
				if skip {
					s.resting, s.dark = false, false
					s.own = readOwn(root)
					worked = last // that was the regular work
					look()
					show()
				}
			}
			if s.locked && !s.resting && !s.shut() && s.at().page == "view" { // a locked display: the first touch asks for the number
				if t.kind == "down" && !skip {
					g, skip = gesture{off: true}, true
					s.touched, s.now, s.pad = last, last, pad{}
					show()
				}
				continue
			}
			if s.at().page == "view" && s.window.seen() && !skip && !s.shut() {
				if t.kind == "down" {
					s.window.mine = s.under(x, y).do == nil
				}
				if s.window.mine {
					g = gesture{off: true}
					late = s.window.finger(t, x, y, last) || late
					if late && len(touches) == 0 { // not for each step of a fast finger
						late = false
						show()
					}
					continue
				}
			}
			what := g.take(t.kind, x, y)
			if t.two && (!s.mayTwo() || what == "back") {
				what, g.off = "let go", true
			}
			if skip {
				continue
			}
			switch what {
			case "press":
				if s.held = (place{}); last.After(s.calm) {
					s.hold(x, y)
				}
			case "let go":
				s.held, s.pressed = place{}, nil
			case "back":
				if s.pressed = nil; !s.shut() {
					s.back()
				}
			case "click":
				s.release(g.x0, g.y0)
				look()
			default:
				continue
			}
			select {
			case q := <-s.question:
				h := s.house
				if s.trouble != "" { // old news would be taken for the state of now
					h = nil
				}
				go func(h *House, o Own, can []act, tell tells) {
					answers <- conf.answer(q, h, o, can, tell)
				}(h, s.own, s.can(), s.listens(tellEvery))
			case t := <-s.outgoing:
				go func() { answers <- conf.send(t) }()
			default:
			}
			show()
		case down := <-power:
			last = time.Now()
			touched = last
			s.held, s.pressed, g, skip = place{}, nil, gesture{off: true}, true
			s.window.lost(last)
			if side.take(s, down, last); !s.resting {
				s.own = readOwn(root)
				look()
			}
			show()
		case <-s.air.rings(): // the work is above
		case e := <-s.window.news():
			now = time.Now()
			was := s.resting
			all, alive := s.glimpsed(e, now, touched)
			if alive {
				last = now
			}
			g := s.window
			after := g.far.dial != nil  // the one on the cable has to know what is really drawn, see view.Here
			if e.err == nil && !after { // the next one can come while this one is drawn. After an error nobody waits for that
				g.shown(s.resting)
			}
			switch {
			case s.resting || s.shut() && !was:
			case all || was:
				show()
			default:
				g.paint(c, e.where)
				if err := p.send(c, c.straight()); err != nil {
					log.Fatal("screen: ", err)
				}
			}
			if e.err == nil && after {
				g.shown(s.resting)
			}
		case <-s.window.hold():
			s.window.isHeld()
			show()
		case <-side.long(now):
			last = time.Now()
			side.held(s)
			show()
		case t := <-turns:
			if turnOf(t) == c.turn {
				continue
			}
			log.Printf("turned %s", t)
			// Somebody holds it. A finger that is still down belongs to the
			// old picture.
			last = time.Now()
			s.window.lost(last)
			c.face(turnOf(t))
			s.resting, s.pressed, g, skip = false, nil, gesture{}, true
			show()
		case n := <-house:
			asking = false
			if n.err != nil {
				s.trouble = "No news from the watcher"
				log.Print(n.err)
			} else {
				s.house, s.trouble = n.house, ""
			}
			show()
		case all := <-s.nears:
			if s.nearby(all) {
				show()
			}
		case h := <-s.ear():
			last = time.Now()
			s.hears(h)
			show()
		case r := <-s.shelf.results():
			s.now = time.Now()
			opened, ended := s.arrived(&r)
			if opened || ended {
				last, s.resting = s.now, false
			}
			if opened {
				woken = last
			}
			show()
		case f := <-s.shelf.news():
			if f(s) {
				last, s.resting = time.Now(), false
			}
			show()
		case a := <-answers:
			s.asking = time.Time{}
			text, do := named(a.text, a.can)
			s.answer, s.badly, s.by, s.offers, s.spent = onlyWords(text), a.err != nil, a.by, do, a.spent
			if s.badly && s.far {
				s.answer = a.err.Error()
			} else if s.badly {
				s.answer = "No model answers"
			}
			last = time.Now()
			show()
		case <-alarm(next):
			if t, ok := s.due(); ok && !time.Now().Before(t) {
				s.now = time.Now()
				s.little.next = s.now.Add(10 * time.Second) // if no answer comes
				s.step(keep.Deed{Do: "time"})
				if time.Since(last) < rest && time.Since(worked) < usual { // nothing else has to be done
					continue
				}
			}
			worked = time.Now()
			if worked.Sub(tried) >= time.Minute {
				programs()
				s.recall()
			}
			if !s.resting && time.Since(last) >= rest && s.asking.IsZero() {
				s.sleep()
			} else if alone && time.Since(touched) >= rest { // what moves there is nobody who is here
				s.window.lost(worked)
				s.lockNow()
			}
			s.tendTimes(worked)
			s.own = readOwn(root)
			if q := s.door.asks(); q != nil && q != s.told {
				last, s.resting, s.told = time.Now(), false, q
				s.way = []visit{{page: "home"}, {page: "plug"}}
			}
			before, card := s.plug, s.helper.Card
			if s.readCable(root); s.plug.Card != before.Card || s.plug.Off != before.Off || s.helper.Card != card {
				s.switching = time.Time{}
			}
			s.tendHowFar()
			s.tend()
			s.loose = s.plug.Off && (s.loose || !s.plug.Power)
			s.tendCopy(s.plug.Card == "")
			if s.plug.Card == "" {
				s.computer = nil
				os.Remove(onCable) // a late answer may have written it again
				if before.Card != "" {
					s.door.forget()
				}
			} else if !s.gone.IsZero() && time.Since(s.gone) > 2*time.Minute { // not the change to another BytesOS
				s.gone = time.Time{}
				s.door.shut()
			} else if !finding {
				finding = true
				go func(card string) {
					c, err := findComputer(card)
					// While no computer is there, the card has no address, and this comes every two seconds
					var why syscall.Errno
					if errors.As(err, &why); err != nil && !errors.Is(err, os.ErrDeadlineExceeded) && (why == 0 || why != sameWhy) {
						log.Print("cable: ", err)
					}
					sameWhy = why
					found <- c
				}(s.plug.Card)
			}
			look()
			show()
		case f := <-s.help.later:
			if f(s); s.help.wake {
				s.help.wake, s.resting, last = false, false, time.Now()
			}
			show()
		case o := <-found:
			finding = false
			if s.readCable(root); s.plug.Card == "" { // an answer from before it was stopped
				continue
			}
			if o == nil {
				if missed++; missed < 4 || s.computer == nil {
					continue
				}
				log.Print("the computer is gone")
				if time.Since(s.howFar.anew) > 15*time.Second { // else it has begun again already
					s.farAnew()
				}
				s.gone = time.Now()
				os.Remove(onCable)
			} else {
				missed, s.gone = 0, time.Time{}
				if s.computer == nil {
					log.Print("a computer runs BytesOS")
					s.learn(o)
					last, s.resting = time.Now(), false
					s.way = []visit{{page: "home"}, {page: "plug"}}
				}
				s.meet(o)
				if err := o.tell(onCable); err != nil {
					log.Print(err)
				}
			}
			s.computer = o
			show()
		}
	}
}

// alarm rings at this time. When that has passed already it rings at once, so that it has the same
// chance as everything else that is waiting. It never waits longer than a minute: a clock that was years
// ahead and has been put right would let it wait for that time.
func alarm(at time.Time) <-chan time.Time {
	if d := time.Until(at); d > 0 {
		return time.After(min(d, time.Minute))
	}
	now := make(chan time.Time, 1)
	now <- at
	return now
}
