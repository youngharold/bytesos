// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"errors"
	"fmt"
	"image/png"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/phone"
	"bytesos/phone/link"
)

// stage is the start screen with a finger, and a cable that is a port of this machine
type stage struct {
	t   *testing.T
	s   *Screen
	c   *canvas
	mu  sync.Mutex
	at  string // where it listens, "" when it does not
	ran []string
}

func newStage(t *testing.T, turn int) *stage {
	g := &stage{t: t, s: sample(false)}
	g.c, _ = newCanvas(1440, 2560, turn)
	g.s.root = t.TempDir()
	g.s.helper.Ready = true
	oldCommand, oldListen := command, listenOn
	command = func(name string, arg ...string) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.ran = append(g.ran, name+" "+strings.Join(arg, " "))
	}
	listenOn = func(card string) (net.Listener, error) {
		if card != "help0" {
			t.Error("it listens on", card)
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		g.mu.Lock()
		defer g.mu.Unlock()
		g.at = l.Addr().String()
		return &closing{l, func() { g.mu.Lock(); g.at = ""; g.mu.Unlock() }}, nil
	}
	t.Cleanup(func() {
		g.s.helper.Card = ""
		g.s.tend()
		command, listenOn = oldCommand, oldListen
		for range 200 { // the records are packed on the way
			if left, _ := filepath.Glob(filepath.Join(g.s.root, "data/helper/*[!z]")); len(left) == 0 {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		packing.Wait()
	})
	return g
}

type closing struct {
	net.Listener
	closed func()
}

func (l *closing) Close() error { l.closed(); return l.Listener.Close() }

func (g *stage) address() string { g.mu.Lock(); defer g.mu.Unlock(); return g.at }

// until lets everything happen that the screen is told, until ok
func (g *stage) until(what string, ok func() bool) {
	g.t.Helper()
	late := time.After(20 * time.Second)
	for g.s.draw(g.c); !ok(); g.s.draw(g.c) {
		select {
		case f := <-g.s.help.later:
			f(g.s)
		case <-time.After(5 * time.Millisecond):
		case <-late:
			g.t.Fatalf("it never happens: %s. On the screen: %v %v", what, *g.s.at(), g.says())
		}
	}
}

func (g *stage) says() (all []string) {
	for _, p := range g.s.places {
		all = append(all, p.say)
	}
	return
}

func (g *stage) find(say string) *place {
	g.s.draw(g.c)
	for i := range g.s.places {
		if p := &g.s.places[i]; strings.HasPrefix(p.say, say) {
			return p
		}
	}
	return nil
}

func (g *stage) tap(say string) {
	g.t.Helper()
	p := g.find(say)
	if p == nil {
		g.t.Fatalf("there is no %q on %v, only %q", say, *g.s.at(), g.says())
	}
	x, y := p.x+p.w/2, p.y+p.h/2
	g.s.hold(x, y)
	g.s.release(x, y)
	g.s.draw(g.c)
}

// wait lets the first second go by in which a yes does not count
func (g *stage) wait() {
	if c := g.s.help.call; c != nil {
		c.codeAt = c.codeAt.Add(-2 * time.Second)
		if c.work != nil && !c.work.yesAt.IsZero() {
			c.work.yesAt = c.work.yesAt.Add(-2 * time.Second)
		}
	}
}

// caller is a computer with a helper that knows only what a test needs
type caller struct {
	l     *link.Link
	mu    sync.Mutex
	asked []string
	hold  chan bool // a repair waits for this
	long  bool      // its plan needs several pages
	ended chan bool
}

func (g *stage) calls(yes bool) *caller {
	g.t.Helper()
	g.until("it listens", func() bool { return g.address() != "" })
	conn, err := net.Dial("tcp", g.address())
	if err != nil {
		g.t.Fatal(err)
	}
	var l *link.Link
	met := make(chan error, 1)
	go func() { var err error; l, err = link.Meet(conn, false); met <- err }()
	g.until("it answers", func() bool {
		select {
		case err := <-met:
			if err != nil {
				g.t.Fatal(err)
			}
			return true
		default:
			return false
		}
	})
	o := &caller{l: l, hold: make(chan bool, 9), ended: make(chan bool)}
	go func() {
		defer close(o.ended)
		defer l.Close()
		if l.Same(func() bool { return yes }) == nil {
			o.serve()
		}
	}()
	return o
}

func (o *caller) serve() {
	go func() {
		for {
			select {
			case <-o.ended:
				return
			case <-time.After(time.Second):
				o.l.Send(link.Answer{Kind: "still there"})
			}
		}
	}()
	record := 0
	for {
		var q link.Ask
		if o.l.Receive(&q) != nil || q.Do == "end" {
			return
		}
		if q.Do == "still there" {
			continue
		}
		o.mu.Lock()
		o.asked = append(o.asked, strings.TrimSpace(q.Do+" "+q.Name))
		o.mu.Unlock()
		a := link.Answer{N: q.N, Kind: "answer"}
		switch q.Do {
		case "list":
			a.Actions = link.Known
		case "look":
			a.Found = &link.Found{What: q.Name, State: link.Good, Lines: []string{"Everything is as it should be."}}
			switch q.Name {
			case "virus":
				a.Found.State, a.Found.Fix = link.Bad, []string{"scan"}
			case "print":
				a.Found.State, a.Found.Fix = link.Careful, []string{"print"}
			case "battery":
				a.Found, a.Why = nil, "Windows did not answer in time"
			case "autostart":
				a.Found.Items = []link.Item{{ID: "11", Text: "Updater (updater.exe)"}, {ID: "22", Text: "Old helper, switched off", Off: true}}
			}
		case "plan":
			a.Plan = &link.Plan{ID: fmt.Sprint("p", q.N), Name: q.Name, Lines: []string{"One job leaves the queue."}, Screen: []string{"letter.docx"}, Back: "the job can be put back", Minutes: 1}
			if o.long {
				for i := range 30 {
					a.Plan.Lines = append(a.Plan.Lines, fmt.Sprintf("Line %d of a plan that is so long that nobody can see all of it at once on this screen.", i))
				}
			}
		case "yes":
			for i := range 3 {
				o.l.Send(link.Answer{N: q.N, Kind: "step", Percent: 30 * i, Line: "The service stops"})
			}
			<-o.hold
			record++
			a.Done = &link.Done{Record: record, Name: "print", State: link.Good, Lines: []string{"The service runs again."}, Undo: record == 1, Back: "the job can be put back",
				Check: &link.Found{What: "print", State: link.Good, Lines: []string{"No job waits."}}}
			if record == 2 {
				a.Done.Name = "undo"
			}
		case "stop":
			continue
		}
		o.l.Send(a)
	}
}

func (o *caller) heard() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.Join(o.asked, ",")
}

// From the first tap to the report
func TestHelpWhole(t *testing.T) {
	for _, turn := range []int{topLeft, upright} {
		g := newStage(t, turn)
		s := g.s
		s.open(visit{page: "help"})
		if g.address() != "" {
			t.Fatal("it listens before anybody wants it")
		}
		g.tap("Be the helper")
		if g.find("Be the helper") != nil {
			t.Error("the button is still there while it changes")
		}
		s.switching, s.helper.Card = time.Time{}, "help0"
		s.tend()
		o := g.calls(true)
		g.until("the digits", func() bool { return g.find("Yes, the same") != nil })
		if s.help.call.v.Code != o.l.Code || len(o.l.Code) != 7 || !s.help.wake {
			t.Error("other digits, or a dark screen", s.help.call.v.Code, o.l.Code)
		}
		if g.address() != "" {
			t.Error("it listens while somebody is here")
		}
		g.tap("Yes, the same")
		if s.help.call.said {
			t.Error("a yes in the first second counts")
		}
		g.wait()
		g.tap("Yes, the same")
		g.until("the list", func() bool { return s.help.call.met })
		if g.tap("Look at everything"); g.find("Stop looking") == nil {
			t.Error("nothing to stop it with")
		}
		c := s.help.call
		g.until("all looks", func() bool { return len(c.looks) == 13 && c.now == "" })
		if c.looks["virus"].State != link.Bad || c.looks["battery"].why == "" || strings.Count(o.heard(), "look") != 13 {
			t.Error(c.looks, o.heard())
		}
		// Each look opens, and only the repairs that fit are there
		for name := range c.looks {
			s.way = []visit{{page: "home"}, {page: "help"}, {page: "help-look", check: name}}
			has := []string{}
			for _, w := range []string{"Search for viruses", "Search everything", "Restart printing", "Switch off: Updater", "Switch on again: Old helper", "Repair Windows"} {
				if g.find(w) != nil {
					has = append(has, w)
				}
			}
			want := map[string]string{"virus": "Search for viruses,Search everything", "print": "Restart printing", "autostart": "Switch off: Updater,Switch on again: Old helper"}[name]
			if strings.Join(has, ",") != want {
				t.Errorf("%s: %q", name, has)
			}
		}
		s.way = []visit{{page: "home"}, {page: "help"}, {page: "help-look", check: "print"}}
		// A no
		g.tap("Restart printing")
		g.until("the plan", func() bool { return g.find("Yes, do it") != nil })
		g.tap("No, leave it")
		if s.at().page != "help-look" || strings.Contains(o.heard(), "yes") {
			t.Error("a no does something else", *s.at(), o.heard())
		}
		// A yes, not in the first second, and only once
		g.tap("Restart printing")
		g.until("the plan", func() bool { return g.find("Yes, do it") != nil })
		g.tap("Yes, do it")
		if c.work.agreed {
			t.Error("a yes in the first second counts")
		}
		g.wait()
		p := *g.find("Yes, do it")
		g.tap("Yes, do it")
		for range 2 {
			s.hold(p.x+9, p.y+9)
			s.release(p.x+9, p.y+9)
		}
		g.until("progress", func() bool { return c.work.line != "" })
		if n := c.running; n != 1 {
			t.Error(n, "questions are open")
		} else if s.agree(); c.running != n {
			t.Error("one plan takes two yeses")
		}
		if s.at().page != "help-work" || g.find("Stop it") != nil {
			t.Error("a repair that must not be stopped has a button for it", *s.at())
		}
		s.back()
		s.back()
		if g.find("Back to the work") == nil {
			t.Error("no way back to the work")
		}
		o.hold <- true
		g.until("the result", func() bool { return s.at().page == "help-done" && g.find("Take it back") != nil })
		if strings.Count(o.heard(), "yes") != 1 || c.looks["print"].State != link.Good {
			t.Error(o.heard(), c.looks["print"])
		}
		// It is taken back, also when the page with the result is long gone
		if g.find("Take it back") == nil {
			t.Error("the result offers no way back")
		}
		g.tap("Back to the list")
		g.tap("What was done")
		g.tap("Take back number 1")
		g.until("the way back", func() bool { return g.find("Yes, do it") != nil })
		if s.way[len(s.way)-2].page == "help-done" {
			t.Error("behind this page stands an old result")
		}
		g.wait()
		g.tap("Yes, do it")
		o.hold <- true
		g.until("the second result", func() bool { return s.at().page == "help-done" })
		if g.find("Take it back") != nil {
			t.Error("what was taken back can be taken back")
		}
		g.tap("Back to the list")
		if g.tap("What was done"); g.find("Take back number") != nil || len(c.did) != 2 {
			t.Error("the list still offers it", g.says(), c.did)
		}
		g.tap("Back to the list")
		g.tap("Report and goodbye")
		if g.find("Leave it on its desktop") == nil {
			t.Error("no way to leave the report there")
		}
		g.tap("Say goodbye")
		g.until("the end", func() bool { return s.help.call == nil })
		<-o.ended
		if !strings.Contains(s.help.report, "The service runs again.") || !s.help.quiet || g.find("Show the report") == nil || g.address() != "" {
			t.Error(s.help, g.says())
		}
		g.tap("Show the report")
		s.back()
		g.tap("Stop being the helper")
		// Not home before it was taken off
		s.switching, s.helper.Card, s.helper.Off = time.Time{}, "", true
		s.plug = Plug{Off: true, Power: true}
		if s.draw(g.c); len(s.places) != 1 {
			t.Error("it offers to go home before it was taken off")
		}
		s.loose = true
		g.tap("Yes, you are")
		time.Sleep(20 * time.Millisecond) // the commands start by themselves
		g.mu.Lock()
		slices.Sort(g.ran)
		if got := strings.Join(g.ran, ","); got != "helper home,helper off,helper on" {
			t.Error(got)
		}
		g.mu.Unlock()
		// All of it is written down and packed
		var all []string
		for range 100 {
			f, _ := filepath.Glob(filepath.Join(s.root, "data/helper/*.gz"))
			if len(f) == 1 {
				all, _ = phone.ReadRecord(f[0])
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if book := strings.Join(all, "\n"); strings.Count(book, `"what":"yes"`) != 2 || strings.Count(book, `"what":"no"`) != 1 || strings.Contains(book, "letter.docx") || !strings.Contains(book, `"what":"end"`) {
			t.Error("the record:", book)
		}
	}
}

// Who calls again and again gets few codes, and only a finger gives new ones
func TestHelpTalks(t *testing.T) {
	g := newStage(t, topLeft)
	s := g.s
	s.open(visit{page: "help"})
	s.helper.Card = "help0"
	s.tend()
	codes := map[string]bool{}
	for i := range mostTalks {
		if i%2 == 0 { // it sees the code and hangs up
			o := g.calls(true)
			codes[o.l.Code] = true
			g.until("the digits", func() bool { return s.help.call != nil && s.help.call.v != nil })
			o.l.Close()
		} else { // it says nothing that makes sense
			g.until("it listens", func() bool { return g.address() != "" })
			c, err := net.Dial("tcp", g.address())
			if err != nil {
				t.Fatal(err)
			}
			c.Write([]byte("GET / HTTP/1.1\r\nHost: somebody\r\n\r\n"))
			c.Close()
			g.until("a talk", func() bool { return s.help.talks == i+1 })
		}
		g.until("its end", func() bool { return s.help.call == nil })
	}
	for range 50 {
		s.tend()
		s.draw(g.c)
		time.Sleep(2 * time.Millisecond)
	}
	if g.address() != "" || s.help.talks != mostTalks || len(codes) != mostTalks/2 {
		t.Error("it still listens", g.address(), s.help.talks, codes)
	}
	s.way = s.way[:1] // looking around changes nothing
	s.open(visit{page: "help"})
	s.tend()
	if g.address() != "" {
		t.Error("another page gives new codes")
	}
	g.tap("Again")
	o := g.calls(true)
	g.until("the digits", func() bool { return s.help.call != nil && s.help.call.v != nil })
	if s.help.talks != 1 {
		t.Error(s.help.talks)
	}
	// A no ends it, until somebody taps
	g.wait()
	g.tap("No")
	g.until("the end", func() bool { return s.help.call == nil })
	<-o.ended
	if s.tend(); g.address() != "" || !strings.Contains(s.help.note, "not the same") || g.find("Again") == nil {
		t.Error("after a no it listens again", s.help.note)
	}
}

// It listens only as long as this device is the helper
func TestHelpStopsListening(t *testing.T) {
	g := newStage(t, topLeft)
	s := g.s
	s.open(visit{page: "help"})
	s.tend()
	time.Sleep(20 * time.Millisecond)
	if g.address() != "" {
		t.Fatal("it listens and is no helper")
	}
	s.helper.Card = "help0"
	s.tend()
	g.until("it listens", func() bool { return g.address() != "" })
	at := g.address()
	s.helper.Card = ""
	s.tend()
	g.until("it stops", func() bool { return g.address() == "" })
	if c, err := net.Dial("tcp", at); err == nil {
		c.Close()
		t.Error("the port is still open")
	}
	// And a visit ends with it
	s.helper.Card = "help0"
	s.tend()
	o := g.calls(true)
	g.until("the digits", func() bool { return s.help.call != nil && s.help.call.v != nil })
	g.wait()
	g.tap("Yes, the same")
	g.until("the list", func() bool { return s.help.call.met })
	s.helper.Card = ""
	s.tend()
	g.until("the end", func() bool { return s.help.call == nil })
	<-o.ended
	if g.address() != "" {
		t.Error("it listens again")
	}
}

// The cable is pulled in the middle of a repair
func TestHelpPulled(t *testing.T) {
	g := newStage(t, upright)
	s := g.s
	s.open(visit{page: "help"})
	s.helper.Card = "help0"
	s.tend()
	o := g.calls(true)
	g.until("the digits", func() bool { return s.help.call != nil && s.help.call.v != nil })
	g.wait()
	g.tap("Yes, the same")
	g.until("the list", func() bool { return s.help.call.met })
	s.lookAt("print")
	g.until("a look", func() bool { return s.help.call.looks["print"] != nil })
	s.open(visit{page: "help-look", check: "print"})
	g.tap("Restart printing")
	g.until("the plan", func() bool { return g.find("Yes, do it") != nil })
	g.wait()
	g.tap("Yes, do it")
	g.until("progress", func() bool { return s.help.call.work.line != "" })
	o.l.Close()
	g.until("the end", func() bool { return s.help.call == nil })
	o.hold <- true
	if !strings.Contains(s.help.note, "in the middle") || !strings.Contains(s.help.report, "do not know how it ended") || s.at().page != "help" {
		t.Error(s.help.note, s.help.report, *s.at())
	}
	g.until("it listens again", func() bool { return g.address() != "" })
}

// Without a record nothing is done
func TestHelpNoRecord(t *testing.T) {
	g := newStage(t, topLeft)
	g.s.root = filepath.Join(g.s.root, "file")
	os.WriteFile(g.s.root, nil, 0o600)
	g.s.open(visit{page: "help"})
	g.s.helper.Card = "help0"
	g.s.tend()
	g.until("it listens", func() bool { return g.address() != "" })
	conn, err := net.Dial("tcp", g.address())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	g.until("it stops", func() bool { return g.s.help.quiet && g.s.help.call == nil })
	if !strings.Contains(g.s.help.note, "cannot write down") {
		t.Error(g.s.help.note)
	}
}

var longScript = "Get-Service -Name Spooler\n" + strings.Repeat("Write-Output 'another line that belongs to it'\n", 40) + "Write-Output '" + strings.Repeat("x", 170) + "'"

// pagesOfHelp are all pages in all their states, without a computer
func pagesOfHelp() map[string]func() *Screen {
	base := func(change func(s *Screen, c *call)) func() *Screen {
		return func() *Screen {
			s := sample(false)
			s.helper = Helper{Ready: true, Card: "help0", Heard: true}
			c := &call{v: &phone.Visit{Code: "482 113", Actions: link.Known}, met: true, codeAt: time.Now(), looks: map[string]*seen{}, same: make(chan bool, 1)}
			for i, n := range []string{"system", "space", "disks", "errors", "updates", "changes", "devices", "autostart", "virus", "network", "load", "battery", "print"} {
				c.looks[n] = &seen{Found: link.Found{What: n, State: []string{link.Good, link.Good, link.Bad, link.Careful, link.Good, link.Unknown}[i%6], Lines: []string{"Everything is as it should be."}}}
			}
			c.looks["disks"].Lines = []string{"The disk inside, 500 GB, says that it is failing. It has replaced 214 places.", "Save what matters before anything else."}
			c.looks["virus"].Found = link.Found{What: "virus", State: link.Bad, Lines: []string{"Microsoft Defender is on.", "Its list of viruses is 41 days old.", "It found something 3 days ago and could not remove it."}, Fix: []string{"scan"},
				Screen: []string{`Trojan:Win32/Example in C:\Users\Somebody\Downloads\a-very-long-name-of-a-file-that-goes-on-and-on-without-any-blank-in-it-until-the-line-is-over-and-then-some-more.exe`}}
			f := &c.looks["autostart"].Found
			f.Lines = []string{"9 programs start with Windows, 1 more is switched off."}
			for i := range 10 {
				f.Items = append(f.Items, link.Item{ID: fmt.Sprint(i), Text: fmt.Sprintf("Example program %d (example-%d.exe)", i, i)})
			}
			f.Items[9].Text, f.Items[9].Off = f.Items[9].Text+switchedOff, true
			s.open(visit{page: "help"})
			s.help.call = c
			change(s, c)
			return s
		}
	}
	plan := link.Plan{ID: "x", Name: "print", Lines: []string{"The print service is stopped and started again.", "2 waiting jobs leave the queue. They are kept until the helper ends."}, Screen: []string{"Tax return 2025.pdf", "Letter to the landlord.docx"}, Back: "the jobs can be put back until the helper ends", Minutes: 1}
	all := map[string]func() *Screen{
		"help-row":   base(func(s *Screen, c *call) { s.way = s.way[:1] }),
		"help-rows":  base(func(s *Screen, c *call) { s.way, s.helper.Card, s.plug.Ready, s.help.call = s.way[:1], "", true, nil }),
		"help-begin": base(func(s *Screen, c *call) { s.helper.Card, s.help.call = "", nil }),
		"help-wrong": base(func(s *Screen, c *call) {
			s.helper = Helper{Ready: true, Why: "USB did not work. Try again."}
			s.help.call = nil
		}),
		"help-moving": base(func(s *Screen, c *call) { s.helper.Card, s.help.call, s.switching = "", nil, s.now }),
		"help-wait":   base(func(s *Screen, c *call) { s.help.call = nil }),
		"help-wait-2": base(func(s *Screen, c *call) {
			s.help.call = nil
			s.help.note = "The computer is gone."
			s.help.report = "x"
		}),
		"help-digits": base(func(s *Screen, c *call) { c.met = false }),
		"help-said":   base(func(s *Screen, c *call) { c.met, c.said = false, true }),
		"help-tired":  base(func(s *Screen, c *call) { s.help.call, s.help.talks = nil, mostTalks }),
		"help-no": base(func(s *Screen, c *call) {
			s.help.call, s.help.quiet, s.help.note = nil, true, "The digits were not the same."
		}),
		"help-connect":  base(func(s *Screen, c *call) { clear(c.looks) }),
		"help-list":     base(func(s *Screen, c *call) {}),
		"help-list-did": base(func(s *Screen, c *call) { c.did = make([]link.Done, 1) }),
		"help-did": base(func(s *Screen, c *call) {
			for i, n := range []string{"temp", "print", "undo", "files", "autostart", "script", "report"} {
				c.did = append(c.did, link.Done{Record: i + 1, Name: n, State: []string{link.Good, link.Careful, link.Bad}[i%3], Undo: i > 3, Back: "There is none: deleted temporary files do not come back."})
			}
			s.open(visit{page: "help-did"})
		}),
		"help-looking": base(func(s *Screen, c *call) { delete(c.looks, "print"); delete(c.looks, "battery"); c.now = "battery" }),
		"help-bye":     base(func(s *Screen, c *call) { c.bye = true }),
		"help-fine": base(func(s *Screen, c *call) {
			s.help.call, s.help.quiet, s.help.note, s.help.report, s.help.again = nil, true, "I have said goodbye. The program there ends by itself and clears up.", "x", true
		}),
		"help-leave": base(func(s *Screen, c *call) {
			s.help.call, s.helper.Card, s.helper.Off, s.plug.Off, s.plug.Power = nil, "", true, true, true
		}),
		"help-home": base(func(s *Screen, c *call) {
			s.help.call, s.helper.Card, s.helper.Off, s.plug.Off, s.loose = nil, "", true, true, true
		}),
		"help-ask": base(func(s *Screen, c *call) { c.work = &work{title: "Restart printing"}; s.open(visit{page: "help-plan"}) }),
		"help-cannot": base(func(s *Screen, c *call) {
			c.work = &work{title: "Restart printing", why: "no job waits, so there is nothing to do"}
			s.open(visit{page: "help-plan"})
		}),
		"help-plan": base(func(s *Screen, c *call) {
			c.work = &work{title: "Restart printing", plan: &phone.Plan{Plan: plan}}
			s.open(visit{page: "help-plan"})
		}),
		"help-steps": base(func(s *Screen, c *call) {
			long := link.Plan{Name: "steps", Steps: []link.Plan{plan, {Name: "print", Look: true, Lines: []string{"Look whether it helped."}}, plan, plan}, Minutes: 12, Back: "Each step has its own."}
			c.work = &work{title: "Several steps", plan: &phone.Plan{Plan: long, Why: []string{"the queue is stuck", "", "again", "and again"}}}
			s.open(visit{page: "help-plan"})
		}),
		"help-script": base(func(s *Screen, c *call) {
			p := link.Plan{Name: "script", Lines: []string{"This is a script and none of my own repairs."}, Script: &link.Script{Text: longScript, Undo: "Write-Output 'back'"}, Minutes: 5, Back: "Its writer has written another script."}
			c.work = &work{title: "A script", plan: &phone.Plan{Plan: p, Why: []string{"no known step can do it"}}}
			s.open(visit{page: "help-plan"})
		}),
		"help-work": base(func(s *Screen, c *call) {
			c.work = &work{name: "files", title: "Repair Windows", agreed: true, percent: 42, line: "DISM compares the files of Windows with Microsoft's", plan: &phone.Plan{Plan: plan}}
			s.open(visit{page: "help-work"})
		}),
		"help-scan": base(func(s *Screen, c *call) {
			c.work = &work{name: "scan", title: "Search for viruses", agreed: true, percent: 7, plan: &phone.Plan{Plan: plan}}
			s.open(visit{page: "help-work"})
		}),
		"help-done": base(func(s *Screen, c *call) {
			c.work = &work{title: "Restart printing", agreed: true, done: &link.Done{Record: 1, State: link.Good, Undo: true, Restart: true, Lines: []string{"The service runs again.", "2 jobs were taken out of the queue."}, Back: plan.Back, Check: &link.Found{What: "print", State: link.Good}}}
			s.open(visit{page: "help-done"})
		}),
		"help-lost": base(func(s *Screen, c *call) {
			c.work = &work{title: "Restart printing", agreed: true, why: "the computer is gone"}
			s.open(visit{page: "help-done"})
		}),
		"help-report": base(func(s *Screen, c *call) { s.open(visit{page: "help-report"}) }),
		"help-report-2": base(func(s *Screen, c *call) {
			s.help.call = nil
			s.help.report = link.Report(s.now, []link.Found{{What: "disks", State: link.Bad, Lines: []string{"The disk is failing."}}}, []link.Done{{Record: 1, Name: "print", State: link.Good, Lines: []string{"The service runs again."}, Back: plan.Back}})
			s.open(visit{page: "help-report"})
		}),
	}
	for _, n := range []string{"virus", "autostart", "disks", "print"} {
		all["help-look-"+n] = base(func(s *Screen, c *call) { s.open(visit{page: "help-look", check: n}) })
	}
	return all
}

func (r rect) meets(o rect) bool {
	return r.x < o.x+o.w && o.x < r.x+r.w && r.y < o.y+o.h && o.y < r.y+r.h
}

// Every page stays inside the screen. Its places do not lie on each other, and
// where a yes that counts can be, nothing else ever is.
func TestHelpPages(t *testing.T) {
	for name, make := range pagesOfHelp() {
		for _, turned := range []int{topLeft, topRight, upright, topDown} {
			c, err := newCanvas(1440, 2560, turned)
			if err != nil {
				t.Fatal(err)
			}
			s := make()
			for page, more := 0, true; more; page++ {
				s.draw(c)
				for y := range c.h {
					for x := range c.w {
						if (x < 40 || y < 40 || x >= c.w-40 || y >= c.h-40) && c.pix[c.base+x*c.sx+y*c.sy]&0xffffff != 0 {
							t.Fatalf("%s, turn %d: something is drawn at the edge, at %d, %d", name, turned, x, y)
						}
					}
				}
				var next func(*Screen)
				for i, p := range s.places {
					if p.h < 92 || p.w < 92 || p.y+p.h > c.h || p.x+p.w > c.w {
						t.Errorf("%s, turn %d: %q is no place for a finger: %v", name, turned, p.say, p.rect)
					}
					if p.rect == slot(c, turn) && strings.Contains(p.say, " of ") {
						next = p.do
					}
					if s.at().page == "home" {
						continue
					}
					if counts := p.say == "Yes, do it" || p.say == "Yes, the same"; counts && p.rect != slot(c, yes) || !counts && p.meets(slot(c, yes)) {
						t.Errorf("%s, turn %d: %q is at the wrong place for a yes", name, turned, p.say)
					}
					for _, o := range s.places[:i] {
						if p.meets(o.rect) {
							t.Errorf("%s, turn %d: %q and %q lie on each other", name, turned, p.say, o.say)
						}
					}
				}
				if dir := os.Getenv("PICTURES"); dir != "" && (turned == topLeft || turned == upright) && page < 3 {
					f, err := os.Create(filepath.Join(dir, fmt.Sprintf("%s-%d-%d.png", name, turned, page)))
					if err != nil {
						t.Fatal(err)
					}
					png.Encode(f, c.picture())
					f.Close()
				}
				if more = next != nil; more {
					before := s.at().shift
					next(s)
					more = s.at().shift > before
				}
			}
		}
	}
}

// Before a yes a person has seen everything
func TestHelpAllOfIt(t *testing.T) {
	for _, turned := range []int{topLeft, upright} {
		s := pagesOfHelp()["help-script"]()
		c, _ := newCanvas(1440, 2560, turned)
		pages := 0
		for {
			s.draw(c)
			has, more := false, false
			for _, p := range s.places {
				has = has || p.say == "Yes, do it"
				if strings.Contains(p.say, " of ") {
					more = !strings.HasPrefix(p.say, strings.TrimSuffix(p.say[strings.Index(p.say, "of ")+3:], " ›")+" ")
				}
			}
			if pages++; has == more || pages > 20 {
				t.Fatalf("turn %d, page %d: yes %v, more pages %v", turned, pages, has, more)
			}
			if has {
				break
			}
			if !s.help.call.work.yesAt.IsZero() {
				t.Error("the second runs before the yes is there")
			}
			s.agree()
			s.at().shift++
		}
		if pages < 3 || s.help.call.work.agreed {
			t.Error(pages, "pages, agreed", s.help.call.work.agreed)
		}
		wide := c.w - 2*margin
		for _, style := range []string{"small", "body"} {
			for _, text := range append(strings.Split(longScript, "\n"), "    four blanks", "", " ", strings.Repeat("word ", 70)) {
				l := c.wrap(style, text, wide)
				if strings.Join(l, "") != text {
					t.Errorf("something is missing: %q", l)
				}
				for _, l := range l {
					if c.width(style, strings.TrimRight(l, " ")) > wide {
						t.Errorf("too wide: %q", l)
					}
				}
			}
		}
	}
}

// A repair that was not begun is not called one whose end nobody knows
func TestHelpNotBegun(t *testing.T) {
	for _, err := range []error{phone.NotBegun{Why: errors.New("full")}, errors.New("gone")} {
		var w work
		w.failed(err)
		never := err.Error() == "full"
		if state, say := w.noResult(); (state == "not begun") != never || strings.Contains(say, "nothing was changed") != never || !strings.Contains(say, err.Error()) {
			t.Error(err, state, say)
		}
	}
}

// Turned, the pages begin elsewhere. Whoever has seen the first ones of the other
// kind has not seen everything.
func TestHelpTurned(t *testing.T) {
	s := pagesOfHelp()["help-script"]()
	wide, _ := newCanvas(1440, 2560, topLeft)
	high, _ := newCanvas(1440, 2560, upright)
	offers := func(c *canvas) bool {
		s.draw(c)
		return slices.ContainsFunc(s.places, func(p place) bool { return p.say == "Yes, do it" })
	}
	for _, c := range []*canvas{wide, high, wide} {
		if offers(c) || s.at().shift != 0 {
			t.Fatal("a yes before the last page, or not the first page:", s.at().shift)
		}
		for n := 0; !offers(c); n++ {
			if s.at().shift++; n > 20 {
				t.Fatal("no last page")
			}
		}
	}
}

// What the phone's package says that a person must see is on the page
func TestHelpPlanned(t *testing.T) {
	step := link.Plan{Name: "print", Lines: []string{"line 1"}, Screen: []string{"name 1"}, Back: "back 1"}
	all := ""
	for _, p := range planned(&phone.Plan{Why: []string{"why 1", "why 2"}, Plan: link.Plan{Lines: []string{"line 2"}, Screen: []string{"name 2"}, Back: "back 2", Minutes: 7,
		Steps: []link.Plan{step}, Script: &link.Script{Text: "text 1\ntext 2", Undo: "undo 1"}}}) {
		all += p.say + "\n"
	}
	for _, w := range []string{"line 1", "name 1", "back 1", "why 1", "why 2", "line 2", "name 2", "back 2", "7 minutes", "text 1", "text 2", "undo 1", "Restart printing"} {
		if !strings.Contains(all, w) {
			t.Errorf("%q is not on the page:\n%s", w, all)
		}
	}
}

// A touch belongs to the page it began on, also when that page changes by itself
func TestHelpTouchThatOutlivesItsPage(t *testing.T) {
	old := command
	defer func() { command = old }()
	command = func(name string, arg ...string) { t.Error("a tap that nobody made:", name, arg) }
	all := pagesOfHelp()
	for _, turned := range []int{topLeft, upright} {
		for from := range all {
			for to := range all {
				if from == to {
					continue
				}
				a, b := all[from](), all[to]()
				c, _ := newCanvas(1440, 2560, turned)
				b.draw(c)
				goals := slices.Clone(b.places)
				for _, p := range goals {
					if !strings.HasPrefix(p.say, "Yes") && !strings.HasPrefix(p.say, "Stop being") && !strings.HasPrefix(p.say, "Be the") {
						continue
					}
					x, y := p.x+p.w/2, p.y+p.h/2
					*b = *all[to]()
					a.draw(c)
					a.hold(x, y)
					if a.held.say == p.say && *a.at() == *b.at() {
						continue // the same button on both
					}
					b.draw(c)
					b.held, b.heldOn = a.held, a.heldOn
					b.release(x, y)
					if l := b.help.call; l != nil && (l.said && to != "help-said" || l.work != nil && l.work.agreed && l.work.plan != nil && b.at().page == "help-plan") {
						t.Errorf("from %s to %s a finger says %q", from, to, p.say)
					}
				}
			}
		}
	}
}

func TestReadHelper(t *testing.T) {
	root := t.TempDir()
	put := func(name, what string) {
		f := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(what), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := &Screen{}
	if s.readCable(root); s.helper != (Helper{}) {
		t.Error(s.helper)
	}
	put("data/plug/helper.img", "x")
	put("tmp/plug-off", "helper\n")
	put("tmp/helper-on", "help0\n")
	put("sys/class/udc/one/state", "configured\n")
	if s.readCable(root); s.helper != (Helper{Ready: true, Card: "help0", Heard: true}) || s.plug.Off || s.plug.Card != "" {
		t.Error(s.helper, s.plug)
	}
	os.Remove(filepath.Join(root, "tmp/helper-on")) // also when it ends badly
	put("tmp/helper-why", "USB did not work.\n")
	if s.readCable(root); s.helper != (Helper{Ready: true, Off: true, Why: "USB did not work."}) || !s.plug.Off {
		t.Error(s.helper, s.plug)
	}
	put("tmp/plug-off", "") // that was the plug
	if s.readCable(root); s.helper.Off || !s.plug.Off {
		t.Error(s.helper, s.plug)
	}
}

// Every action has a name of its own here
func TestHelpNames(t *testing.T) {
	have := map[string]string{}
	for _, a := range link.Known {
		n := title(a.Name, a.Fix)
		if n == a.Name || n == "fix "+a.Name {
			t.Error("no name for", a.Name, a.Fix)
		}
		if o := have[n]; o != "" && a.Name != "autostart" {
			t.Errorf("%s and %s are both called %q", o, a.Name, n)
		}
		have[n] = a.Name
	}
}

// The pages with the real helper on a pretended computer: every look, every
// repair, all of it taken back. PRETEND is the program, see helper/build.sh.
func TestHelpPretended(t *testing.T) {
	program := os.Getenv("PRETEND")
	if program == "" {
		t.Skip("PRETEND is not set")
	}
	for _, computer := range []string{"sick", "healthy"} {
		g := newStage(t, upright)
		s := g.s
		s.open(visit{page: "help"})
		s.helper.Card = "help0"
		s.tend()
		g.until("it listens", func() bool { return g.address() != "" })
		p := exec.Command(program, "-pretend", "../helper/testdata/"+computer+".json", "-phone", g.address())
		in, _ := p.StdinPipe()
		var window strings.Builder
		p.Stdout, p.Stderr = &window, &window
		if err := p.Start(); err != nil {
			t.Fatal(err)
		}
		defer p.Process.Kill()
		g.until("the digits", func() bool { return s.help.call != nil && s.help.call.v != nil })
		code := s.help.call.v.Code
		fmt.Fprintln(in, "y")
		g.wait()
		g.tap("Yes, the same")
		g.until("the list", func() bool { return s.help.call.met })
		c := s.help.call
		g.tap("Look at everything")
		g.until("all looks", func() bool { return len(c.looks) == 13 && c.now == "" })
		did := 0
		do := func(name string, with map[string]string) {
			s.way = []visit{{page: "home"}, {page: "help"}}
			s.propose(name, with)
			g.until("a plan for "+name, func() bool { return c.work.plan != nil || c.work.why != "" })
			if c.work.why != "" {
				t.Logf("%s: %s: %s", computer, name, c.work.why)
				return
			}
			for range 30 {
				if g.find("Yes, do it") != nil {
					break
				}
				s.at().shift++
			}
			g.wait()
			g.tap("Yes, do it")
			g.until("a result of "+name, func() bool { return s.at().page == "help-done" })
			if c.work.done == nil {
				t.Errorf("%s: %s: %s", computer, name, c.work.why)
				return
			}
			did++
			t.Logf("%s: %s: %s", computer, name, c.work.done.State)
			if n := c.work.done.Record; c.work.done.Undo && name != "undo" {
				g.tap("Take it back")
				g.until("the way back of "+name, func() bool { return c.work.plan != nil || c.work.why != "" })
				if g.find("Yes, do it") == nil {
					t.Errorf("%s: number %d cannot be taken back: %s", computer, n, c.work.why)
					return
				}
				g.wait()
				g.tap("Yes, do it")
				g.until("it is taken back", func() bool { return s.at().page == "help-done" })
			}
		}
		for _, n := range []string{"temp", "print", "network", "files", "point", "report"} {
			do(n, nil)
		}
		do("scan", map[string]string{"how": "quick"})
		if i := c.looks["autostart"].Items; len(i) > 0 {
			do("autostart", map[string]string{"entry": i[0].ID, "switch": "off"})
		}
		if i := c.looks["updates"].Items; len(i) > 0 {
			do("update", map[string]string{"update": i[0].ID})
		}
		if did < 5 {
			t.Error(computer, "only", did, "repairs")
		}
		s.way = []visit{{page: "home"}, {page: "help"}, {page: "help-report"}}
		g.tap("Say goodbye")
		g.until("the end", func() bool { return s.help.call == nil })
		if err := p.Wait(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Error(err)
		}
		if !strings.Contains(window.String(), code) || !strings.Contains(window.String(), "Finished") {
			t.Error(window.String())
		}
	}
}
