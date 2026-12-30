// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Whoever starts a computer sees whether it takes our keys, and what to do then.
func TestKeysHeard(t *testing.T) {
	root := t.TempDir()
	write := func(name, say string) {
		f := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(say), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	did := make(chan string, 9)
	defer func(old func(string, ...string)) { command = old }(command)
	var slow chan bool // the first one waits for it
	command = func(n string, a ...string) {
		if a[0] == "wait for the test" {
			<-slow
		}
		if slices.Contains(a, "Down") { // takes longer, and still nothing may overtake it
			time.Sleep(30 * time.Millisecond)
		}
		did <- n + " " + strings.Join(a, " ")
	}
	done := func(want ...string) {
		t.Helper()
		for _, w := range want {
			select {
			case got := <-did:
				if got != w {
					t.Errorf("%q instead of %q", got, w)
				}
			case <-time.After(5 * time.Second):
				t.Error("nothing happens instead of ", w)
			}
		}
		if len(did) > 0 {
			t.Error("and then ", <-did)
		}
	}
	write("data/plug/plug.img", "x")
	write("tmp/plug-on", "plug0\n")
	there, away := func() { write("sys/class/udc/usb/state", "configured\n") }, func() { write("sys/class/udc/usb/state", "not attached\n") }
	pid := filepath.Join(root, "tmp/keys.pid")
	for _, turn := range []int{topLeft, upright} {
		s := sample(false)
		s.now, s.root, s.way = time.Now(), root, []visit{{page: "home"}, {page: "plug"}}
		c, err := newCanvas(1440, 2560, turn)
		if err != nil {
			t.Fatal(err)
		}
		all := func(yes bool, words ...string) {
			t.Helper()
			page := newWords(s, c)
			for _, w := range words {
				if strings.Contains(page, w) != yes {
					t.Errorf("%q: %v, in %q", w, !yes, page)
				}
			}
		}
		says, not := func(w ...string) { t.Helper(); all(true, w...) }, func(w ...string) { t.Helper(); all(false, w...) }
		heard := func(line string) { write("tmp/keys-heard", line+"\n"); s.readCable(root) }
		start := func(maker, key string) { // it is switched on, and the program that presses has begun
			t.Helper()
			s.now = time.Now()
			s.press(t, c, maker)
			done("keys start " + key + " 30")
			says("I press its key", "Dell")
			write("tmp/keys.pid", "7\n")
			s.now = s.now.Add(9 * time.Second)
			s.readCable(root)
			says("I press its key")
			heard(key + " 0 0 0") // it is off for a moment
			heard(key + " 0 0 0")
		}
		os.Remove(pid)
		away()
		heard("F12 1 0 9") // from somebody long ago
		says("nobody on the cable", "Dell")
		not("does not hear", "I press its key")
		if _, err := os.Stat(root + "/tmp/keys-heard"); err == nil {
			t.Error("the old result stays")
		}

		// It is there and takes nothing, like a BIOS that only looks at our drive
		there()
		start("ASUS", "Esc")
		heard("Esc 1 0 2")
		not("does not hear")
		heard("Esc 1 0 3")
		says("does not hear my keyboard", "Press Esc on its own keyboard", "Esc again", "Its maker", "I go on pressing")
		not("I press its key", "Enter", "ASUS", "A menu shows")
		os.Remove(pid)
		s.now = s.now.Add(time.Minute) // still, when we press no more
		heard("Esc 1 0 11")
		says("does not hear my keyboard")
		// Then its old system starts and takes every key. That is no menu
		s.howFar = howFar{stage: farLooked, at: s.now}
		heard("Esc 5 4 0")
		says("does not hear my keyboard")
		not("It takes my keys", "Enter")
		if s.keys.took != "" {
			t.Error("the BIOS has not taken ", s.keys.took)
		}
		// Somebody switches it off, reads what to do, and it is the same on the next page
		away()
		s.readCable(root)
		says("Switch it on and press Esc on its own keyboard at once")
		not("does not hear")
		there()
		// This BIOS is only slow, and somebody sees its menu
		heard("Esc 1 0 4")
		says("does not hear")
		heard("Esc 3 2 0")
		s.press(t, c, "A menu shows")
		s.readCable(root)
		if says("It takes my keys", "Enter"); s.keys.took != "Esc" {
			t.Error("not kept in mind: ", s.keys.took)
		}
		// Nothing has taken the cable anew since it was switched on, so that is still the BIOS
		s.follower = &follower{end: make(chan struct{})}
		for _, one := range []struct {
			port, later int64
			slow        bool
		}{{1, 0, true}, {10, 0, true}, {20, 1, false}, {30, 0, true}, {0, 0, false}} {
			s.follower.port.Store(one.port)
			if one.port != 30 { // this one still gives power when it is off
				away()
				s.readCable(root)
				there()
			}
			if one.port != 10 { // and this one is on again before anybody looks
				heard("Esc 0 0 0")
				heard("Esc 0 0 0")
			}
			s.keys.key = "Esc"
			if one.port > 0 {
				s.follower.port.Add(1)
			}
			heard("Esc 1 0 0")
			if one.port > 0 {
				s.follower.port.Add(1) // some take us twice in the first second
			}
			s.now = s.now.Add(time.Second)
			heard("Esc 1 0 1")
			s.now = s.now.Add(3 * time.Second)
			heard("Esc 1 0 4")
			says("does not hear")
			s.follower.port.Add(one.later)
			heard("Esc 3 2 0")
			if one.slow {
				says("It takes my keys", "Enter")
				not("does not hear")
			} else {
				says("does not hear", "A menu shows")
			}
		}
		// It did not hear us, was switched off and on, and now it does. Its own keyboard is not needed any more
		s.follower.port.Store(40)
		away()
		s.readCable(root)
		there()
		s.keys.key = "Esc"
		heard("Esc 1 0 0")
		heard("Esc 1 0 4")
		says("does not hear")
		heard("Esc 0 0 0")
		heard("Esc 0 0 0")
		says("on its own keyboard at once")
		s.follower.port.Add(1)
		heard("Esc 1 1 0")
		if s.keys.own != "Esc" || s.keys.took != "" {
			t.Error("one key that was thrown away has counted")
		}
		heard("Esc 5 4 0")
		says("It takes my keys")
		if s.keys.own != "" {
			t.Errorf("somebody still has to press %s on its own keyboard", s.keys.own)
		}
		// Its old system takes over: gone for one look, or in the very second in which we call the BIOS deaf
		for _, gone := range []bool{true, false} {
			s.follower.port.Store(50)
			away()
			s.readCable(root)
			there()
			s.keys.key = "Esc"
			heard("Esc 1 0 0")
			s.now = s.now.Add(3 * time.Second)
			heard("Esc 3 1 3") // one can be a mistake, see reads in the program that presses
			says("does not hear")
			s.follower.port.Add(1)
			if gone {
				heard("Esc 0 0 0")
			}
			s.now = s.now.Add(500 * time.Millisecond)
			heard("Esc 1 0 0")
			heard("Esc 5 4 0")
			says("does not hear", "A menu shows")
			// It is still that one when somebody lets us press again
			s.press(t, c, "Esc again")
			done("keys start Esc 30")
			heard("Esc 1 0 0")
			heard("Esc 1 0 4")
			heard("Esc 5 4 0")
			says("does not hear")
		}
		s.follower = nil
		// Once more, and nothing of the last time is left
		s.howFar = howFar{}
		s.press(t, c, "Its maker")
		done("keys stop")
		start("ASUS", "Esc")
		not("does not hear", "on its own keyboard")

		// This one takes them, although it began late
		heard("Esc 3 1 0")
		not("It takes my keys")
		heard("Esc 4 2 0")
		says("It takes my keys", "Up", "Down", "Enter", "Esc again", "Its maker", "I still press Esc")
		not("does not hear", "Dell")
		os.Remove(pid) // Esc is pressed a few times only
		s.readCable(root)
		says("It takes my keys")
		not("I still press")
		// Nobody waits between two taps, and their order counts
		var order []string
		for _, k := range []string{"Down", "Down", "Enter", "Up", "Esc"} {
			s.press(t, c, k)
			order = append(order, "keys press "+k)
		}
		done(order...)
		write("tmp/keys.pid", "7\n")
		s.readCable(root)
		s.press(t, c, "Its maker")
		done("keys stop")
		says("Dell")
		not("It takes my keys", "does not hear", "I press its key")
		start("Dell", "F12")
		heard("F12 4 2 0")
		if says("F12 again"); s.keys.took != "F12" {
			t.Error("not kept in mind: ", s.keys.took)
		}
		s.press(t, c, "F12 again")
		done("keys start F12 30")
		if s.keys.took != "" || s.keys.maker != "Dell" {
			t.Error(s.keys)
		}
		heard("F12 4 2 0")

		// It starts from us: our system would take every key
		s.howFar.stage = farMenu
		heard("F12 9 6 0")
		done("keys stop")
		os.Remove(pid)
		s.readCable(root)
		if done(); s.keys.took != "F12" || s.plug.Taken != 0 {
			t.Error(s.keys, s.plug)
		}
		// It stands still and starts anew. What our system has taken does not count
		s.howFar.stage = 0
		s.readCable(root)
		not("It takes my keys", "I press its key")

		// The next computer: nothing of this one is left
		away()
		if s.readCable(root); s.keys.took != "" || s.keys.deaf {
			t.Error(s.keys)
		}
		// This screen has begun anew and finds a key that is still pressed
		there()
		s.keys = keying{}
		write("tmp/keys.pid", "7\n")
		heard("F12 2 0 4")
		says("does not hear my keyboard", "Press F12 on")
		s.howFar.stage = farLoads
		s.readCable(root)
		done("keys stop")
		os.Remove(pid)
		s.howFar.stage = 0

		// Somebody taps while it is on, and uses its reset button. What stands still there hears nobody, and
		// that says nothing about its BIOS
		for _, deaf := range []bool{false, true} {
			s.keys = keying{}
			heard("Esc 0 0 0")
			s.press(t, c, "ASUS")
			done("keys start Esc 30")
			heard("Esc 3 0 2")
			heard("Esc 5 0 4")
			not("does not hear")
			heard("Esc 1 0 0") // it begins to talk to us anew
			not("does not hear")
			if deaf {
				heard("Esc 3 0 3")
				says("does not hear my keyboard")
				continue
			}
			heard("Esc 2 2 0")
			if says("It takes my keys", "Enter"); s.keys.took != "Esc" {
				t.Error("not kept in mind: ", s.keys.took)
			}
		}
		// Its old system still runs and takes keys. Then it starts anew, and its BIOS is deaf
		s.keys = keying{}
		heard("F12 0 0 0")
		s.press(t, c, "Dell")
		done("keys start F12 30")
		heard("F12 4 4 0")
		if s.keys.took != "" {
			t.Error("an old system is no BIOS: ", s.keys.took)
		}
		heard("F12 0 0 0")
		heard("F12 0 0 0")
		heard("F12 3 2 0")
		if s.keys.took != "F12" {
			t.Error("after it was off, it is one")
		}
		heard("F12 1 0 3")
		if s.keys.took != "" || !s.keys.deaf {
			t.Error(s.keys)
		}

		// Somebody has tapped more than it takes. The rest does not reach our own menu
		s.howFar.stage = 0
		s.keys = keying{}
		heard("F12 4 2 0")
		wait := make(chan bool)
		slow = wait
		sendKeys("wait for the test")
		for len(keyWork) > 0 {
			time.Sleep(time.Millisecond)
		}
		for range 3 {
			s.press(t, c, "Down")
		}
		write("tmp/keys.pid", "7\n")
		s.howFar.stage = farMenu
		s.readCable(root)
		close(wait)
		done("keys wait for the test", "keys stop")
		os.Remove(pid)
		s.howFar.stage = 0
	}
	write("tmp/plug-alone", "") // no keyboard then
	write("tmp/keys-heard", "F12 2 2 0\n")
	if p := readPlug(root); p.Taken != 0 || p.Key != "" {
		t.Error(p)
	}
	write("tmp/keys-heard", "\x00rubbish")
	os.Remove(root + "/tmp/plug-alone")
	if p := readPlug(root); p.Taken != 0 || p.Waits != 0 {
		t.Error(p)
	}
}

// Somebody walks to the computer after the tap, or it is still on
func TestWhenToSwitchOn(t *testing.T) {
	c, err := newCanvas(1440, 2560, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	for _, one := range []struct {
		name string
		plug Plug
		run  bool
		says string
		not  string
	}{
		{"it is off", Plug{Dark: true}, false, "Switch it on now", "It hears me"},
		{"it is off and gives power", Plug{Power: true, Heard: true, Dark: true}, false, "Switch it on now", "It hears me"},
		{"it begins", Plug{Power: true, Heard: true, Tries: 1}, false, "It hears me", "Switch it on now"},
		{"it was on", Plug{Power: true, Heard: true, Tries: 1}, true, "Restart it", "Switch it on now"},
		{"it was on, and takes keys", Plug{Power: true, Heard: true, Tries: 5, Taken: 4}, true, "If its old system runs there, restart it", "Your first key ends that"},
		{"its menu", Plug{Power: true, Heard: true, Tries: 5, Taken: 4}, false, "Your first key ends that", "old system"},
		{"its menu, and the time is over", Plug{Power: true, Heard: true, Tries: 9, Taken: 8, Waits: 5, Quiet: true}, false, "restart it: I press F12 again", "I still press"},
		{"it took one, and the time is over", Plug{Power: true, Heard: true, Tries: 9, Taken: 1, Waits: 30, Quiet: true}, false, "restart it: I press its key again", "I press its key now"},
		{"it takes none", Plug{Power: true, Heard: true, Tries: 3, Waits: 4}, false, "I go on pressing it", "restart it"},
		{"it takes none, and the time is over", Plug{Power: true, Heard: true, Tries: 9, Waits: 40, Quiet: true}, false, "Press F12 on its own keyboard", "I go on pressing it"},
	} {
		s := sample(false)
		s.now, s.root, s.way, s.computer = time.Now(), t.TempDir(), []visit{{page: "home"}, {page: "plug"}}, nil
		s.plug = one.plug
		s.plug.Ready, s.plug.Card, s.plug.Key, s.plug.Pressing = true, "plug0", "F12", true
		s.keys, s.howFar = keying{maker: "Dell", key: "F12", at: s.now.Add(-4 * time.Minute), running: one.run, deaf: one.plug.Waits >= 3 && one.plug.Taken == 0}, howFar{}
		if page := newWords(s, c); !strings.Contains(page, one.says) || strings.Contains(page, one.not) {
			t.Errorf("%s: %s", one.name, page)
		}
		picture(t, s, c, "switch-"+strings.ReplaceAll(strings.ReplaceAll(one.name, ",", ""), " ", "-"))
	}
}

// The cable comes out while the computer loads, and somebody begins once more: they are told at
// once, and the key is pressed again without another question
func TestCableOut(t *testing.T) {
	did := make(chan string, 9)
	defer func(old func(string, ...string)) { command = old }(command)
	command = func(n string, a ...string) { did <- n + " " + strings.Join(a, " ") }
	c, err := newCanvas(1440, 2560, upright)
	if err != nil {
		t.Fatal(err)
	}
	lit := func(s *Screen, say string) bool {
		s.draw(c)
		i := slices.IndexFunc(s.places, func(p place) bool { return p.say == say })
		return i >= 0 && c.pix[c.base+(s.places[i].x+30)*c.sx+(s.places[i].y+30)*c.sy]&0xffffff != 0
	}
	for _, one := range []struct {
		name  string
		keys  keying
		stage int
		want  string // what is pressed
		says  string
	}{
		{"it took our keys", keying{maker: "ASUS", key: "Esc", ended: true}, farLoads, "keys start Esc 30", "I press its key"},
		{"in our menu", keying{maker: "Dell", key: "F12", ended: true}, farMenu, "keys start F12 30", "I press its key"},
		{"it takes none", keying{maker: "ASUS", key: "Esc", own: "Esc", ended: true, deaf: true}, farLoads, "", "press Esc on its own keyboard"},
		{"nobody chose a maker", keying{}, farLoads, "", "Tap its maker"},
	} {
		s := sample(false)
		s.now, s.root, s.way, s.computer, s.keys = time.Now(), t.TempDir(), []visit{{page: "home"}, {page: "plug"}}, nil, one.keys
		look := func(heard, power bool, want string) {
			t.Helper()
			s.plug = Plug{Ready: true, Card: "plug0", Heard: heard, Power: power}
			s.mindKeys()
			page := newWords(s, c)
			if out := strings.Contains(page, "The cable is out"); out != (want == "out") || out != strings.Contains(page, "Once more") || out != strings.Contains(page, "nobody on the cable") || out != lit(s, "Once more") || out == lit(s, "Stop being the plug") {
				t.Errorf("%s: heard %v, power %v: %s", one.name, heard, power, page)
			}
		}
		s.howFar = howFar{stage: one.stage, percent: 39, at: s.now}
		look(true, true, "well")
		for range 3 { // a computer that begins to talk to us anew, and a port without power
			look(false, true, "well")
		}
		for range 3 {
			look(true, false, "well")
		}
		look(false, false, "well") // only for a moment
		look(true, true, "well")
		look(false, false, "well")
		look(false, false, "out")
		picture(t, s, c, "far-cable")
		s.press(t, c, "Once more")
		s.mindKeys()
		if page := newWords(s, c); strings.Contains(page, "The cable is out") || !strings.Contains(page, one.says) || strings.Contains(page, "I press its key") != (one.want != "") {
			t.Error(one.name, "and once more:", page)
		}
		pressed := func() string {
			select {
			case got := <-did:
				return got
			case <-time.After(200 * time.Millisecond):
				return ""
			}
		}
		if got := pressed(); got != one.want {
			t.Errorf("%s: %q is pressed and not %q", one.name, got, one.want)
		}
		s.farAnew() // nobody has tapped: it only answers no more
		if got := pressed(); got != "" {
			t.Errorf("%s: %q is pressed, and nobody wanted that", one.name, got)
		}
		// Whoever has everything needs no cable any more
		for _, stage := range []int{farLoaded, farRuns} {
			s.howFar, s.keys.gone = howFar{stage: stage, percent: 100, at: s.now, heard: s.now, loaded: s.now}, 9
			if page := newWords(s, c); strings.Contains(page, "The cable is out") {
				t.Error(one.name, stage, page)
			}
		}
	}
}

func TestKeysForReal(t *testing.T) {
	root := os.Getenv("KEYS")
	if root == "" {
		t.Skip("no KEYS")
	}
	s := sample(false)
	s.root, s.way, s.computer = root, []visit{{page: "home"}, {page: "plug"}}, nil
	c, err := newCanvas(1440, 2560, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	taps := make(chan string)
	go func() {
		for l := bufio.NewScanner(os.Stdin); l.Scan(); {
			taps <- l.Text()
		}
	}()
	f, began, was, port := follow(root, time.Second), time.Now(), "", int64(0)
	s.follower = f
	for {
		if s.howFar = (howFar{}); f.far.Load() != nil {
			s.howFar = *f.far.Load()
		}
		s.now = time.Now()
		if n := f.port.Load(); n != port { // for the rehearsal, see second-shift/tools/virtual-pc.py
			port = n
			os.WriteFile(filepath.Join(root, "tmp/port-count"), []byte(fmt.Sprint(n)), 0o600)
		}
		s.readCable(root)
		if now := newWords(s, c); now != was {
			fmt.Printf("%.1f s: %s\n", time.Since(began).Seconds(), now)
			was = now
		}
		select {
		case l := <-taps:
			for _, b := range strings.Fields(l) {
				b = strings.ReplaceAll(b, "_", " ")
				if !slices.ContainsFunc(s.places, func(p place) bool { return p.say == b }) {
					fmt.Println("there is no button", b)
					break
				}
				s.press(t, c, b)
			}
		case <-time.After(200 * time.Millisecond):
		}
	}
}
