// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"os"
	"path/filepath"
	"time"
)

// keying is what we know about our keyboard at a computer that somebody switches on. A BIOS that
// looks only at our drive never takes a key. What is taken later says nothing about it: then its
// old system listens, or ours.
type keying struct {
	maker, key string
	at         time.Time // since when it is pressed
	ended      bool      // by a person, or because the computer starts from us
	deaf       bool      // the BIOS does not take it
	own        string    // so somebody has to press this one on its own keyboard
	took       string    // the key that it has taken
	running    bool      // it was on when somebody tapped: then its old system takes the keys
	dark       int       // so often in a row nobody was there
	gone       int       // and so often nothing was on the cable
	tries      int       // how often the key was pressed when we last looked
	first      int64     // which start of the cable it was when it came on, see follower.port
	firstAt    time.Time // a BIOS may need two at once
	choose     bool      // somebody wants to see the makers again
}

// One after the other, in the order of the taps: an Enter that overtakes a Down starts the wrong system.
var keyWork = make(chan []string, 32)

func init() {
	go func() {
		for a := range keyWork {
			command("keys", a...)
		}
	}()
}

func sendKeys(a ...string) {
	select {
	case keyWork <- a:
	default: // nobody taps that fast
	}
}

// pressKey lets our keyboard press the key for the start menu of a computer that is switched on now.
func (s *Screen) pressKey(maker, key string) {
	s.keys = keying{maker: maker, key: key, at: s.now, running: s.plug.Heard}
	s.forgetKeys()
	sendKeys("start", key, "30")
}

// pressAgain is for the same computer. What it listens with has not changed.
func (s *Screen) pressAgain(key string) {
	was := s.keys
	s.pressKey(s.keys.maker, key)
	s.keys.running, s.keys.first = was.running, was.first // firstAt is long ago: that does not move any more
}

func (s *Screen) forgetKeys() {
	s.plug.Taken, s.plug.Waits = 0, 0
	os.Remove(filepath.Join(s.root, "tmp/keys-heard")) // whoever still presses makes it again
}

// otherMaker shows the makers again.
func (s *Screen) otherMaker() {
	s.keys.choose, s.keys.ended = true, true
	sendKeys("stop")
}

// presses: the key goes on by itself. It needs a moment to begin.
func (s *Screen) presses() bool {
	since := s.now.Sub(s.keys.at) // less than nothing when the clock was set
	return !s.keys.ended && (s.plug.Pressing || s.keys.key != "" && since >= 0 && since < 3*time.Second)
}

// takesKeys: the BIOS takes our keys, so its menu may be there. One alone can also be a leftover that
// was thrown away when the computer took us anew.
func (s *Screen) takesKeys() bool { return s.plug.Taken >= 2 && !s.keys.deaf && !s.keys.choose }

// mindKeys looks after our keyboard each time the state of the cable is read.
func (s *Screen) mindKeys() {
	k := &s.keys
	if k.gone++; s.plug.Power || s.plug.Heard {
		k.gone = 0
	}
	switch {
	case s.plug.Card == "" || s.plug.Alone || !s.plug.Power && !s.plug.Heard: // nobody there, or the next one
		k.deaf, k.took, k.choose, k.running, k.first = false, "", false, false, 0
		s.forgetKeys()
	case s.howFar.stage >= farMenu || s.computer != nil:
		// What waits in the queue was meant for its menu and would now choose something in ours
		for len(keyWork) > 0 {
			select {
			case <-keyWork:
			default:
			}
		}
		if s.plug.Pressing || s.presses() {
			sendKeys("stop")
		}
		k.ended = true
		s.forgetKeys()
	default:
		if k.key == "" { // we have begun anew ourselves
			k.key = s.plug.Key
		}
		if k.dark++; !s.plug.Dark {
			k.dark = 0
		}
		if k.dark >= 2 { // switched off and on: it begins anew. A system that starts is quicker
			k.deaf, k.took, k.running, k.first = false, "", false, 0
		}
		// With its reset button nobody sees it go. But it begins to talk to us anew. Only then can
		// anybody say whether its BIOS hears us: what runs there now is something else
		if k.running && s.plug.Tries < k.tries {
			k.running = false
		}
		k.tries = s.plug.Tries
		var port int64
		if s.follower != nil {
			port = s.follower.port.Load()
		}
		if since := s.now.Sub(k.firstAt); s.plug.Dark || k.deaf {
			// It was gone for a moment, as when another system takes over, or has had its time
		} else if k.first == 0 {
			k.first, k.firstAt = port, s.now
		} else if since >= 0 && since < 4*time.Second {
			k.first = port
		}
		if s.plug.Taken < 2 && s.plug.Waits >= 3 && !k.running {
			k.deaf, k.own, k.took = true, k.key, ""
		}
		if k.deaf && s.plug.Taken >= 2 && port > 0 && port == k.first { // nothing else has started since it came on: this BIOS is only slow
			k.deaf, k.own = false, ""
		}
		if s.plug.Taken >= 2 && !k.deaf && !k.running {
			k.took, k.own = s.plug.Key, "" // it was not heard before, perhaps, but now it is
		}
	}
}
