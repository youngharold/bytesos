// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func dial(s *Screen, digits string) {
	for _, d := range digits {
		s.padKey(string(d))
	}
	s.padKey("OK")
}

func lockable(t *testing.T) *Screen {
	s := withOffers(t)
	s.root = t.TempDir()
	os.MkdirAll(s.root+"/data/settings", 0o755)
	return s
}

func offered(s *Screen, what string) bool {
	for _, p := range s.places {
		if p.say == what {
			return true
		}
	}
	return false
}

func TestLock(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	s := lockable(t)
	s.sleep()
	if s.resting = false; s.shut() {
		t.Fatal("it is locked without a number")
	}
	s.way = []visit{{page: "home"}, {page: "device"}, {page: "lock"}}
	s.draw(c)
	picture(t, s, c, "lock-none")
	tapOn(t, s, c, "Set a number")
	dial(s, "123")
	if s.lock != nil || s.pad.say != "At least four digits." {
		t.Errorf("%+v", s.pad)
	}
	dial(s, "2580")
	dial(s, "2581")
	if s.lock != nil || s.pad.why != "new" || !strings.Contains(s.pad.say, "different") {
		t.Errorf("%+v", s.pad)
	}
	s.draw(c)
	picture(t, s, c, "lock-different")
	dial(s, "2580")
	dial(s, "2580")
	if s.lock == nil || s.locked || s.at().group != "" || s.pad != (pad{}) {
		t.Fatalf("%+v %+v", s.lock, s.pad)
	}
	s.draw(c)
	picture(t, s, c, "lock-set")
	f := filepath.Join(s.root, lockFile)
	if i, err := os.Stat(f); err != nil || i.Mode().Perm() != 0o600 {
		t.Error(i, err)
	}
	if b, _ := os.ReadFile(f); strings.Contains(string(b), "2580") {
		t.Error("the number is in the file")
	}

	s.sleep()
	s.resting = false
	s.draw(c)
	picture(t, s, c, "lock-shut")
	if len(s.places) != 12 || !offered(s, "OK") {
		t.Fatal("something else can be touched", len(s.places))
	}
	dial(s, "0000")
	if s.draw(c); !s.locked || !s.shut() || s.lock.Wrong != 1 {
		t.Error("it opens with a wrong one")
	}
	picture(t, s, c, "lock-wrong")
	dial(s, "2580")
	if s.draw(c); s.locked || s.lock.Wrong != 0 || len(s.places) == 12 {
		t.Error("it does not open")
	}

	// said instead of pressed
	if m := inWords(s.can()); m["lock"] == "" || m["number"] == "" {
		t.Error(m)
	}
	s.do("number")
	if s.at().page != "lock" || s.locked {
		t.Error("another number: ", s.at().page)
	}
	s.do("lock")
	if !s.locked || !s.resting {
		t.Error("it does not lock itself")
	}

	// many wrong ones take time, and a restart is no way around it
	s.sleep()
	s.resting = false
	for range mostTimes + 1 {
		dial(s, "1111")
	}
	if !strings.Contains(s.pad.say, "Wait") || time.Until(s.lock.until) < 25*time.Second {
		t.Errorf("%+v", s.pad)
	}
	s.draw(c)
	picture(t, s, c, "lock-wait")
	if dial(s, "2580"); !s.locked {
		t.Error("the right one opens it while nobody may try")
	}
	n := lockable(t)
	n.root = s.root
	n.recall()
	if !n.locked || n.lock.Wrong != mostTimes+1 || time.Until(n.lock.until) < 25*time.Second {
		t.Errorf("after a restart: %v %+v", n.locked, n.lock)
	}
	n.lock.until = time.Time{}
	if dial(n, "2580"); n.locked || n.lock.Wrong != 0 {
		t.Errorf("%+v", n.pad)
	}

	// another one, and none
	n.way = []visit{{page: "home"}, {page: "lock"}}
	n.draw(c)
	tapOn(t, n, c, "Change it")
	dial(n, "2580")
	dial(n, "77777")
	dial(n, "77777")
	n.sleep()
	n.resting = false
	if dial(n, "2580"); !n.locked {
		t.Error("the old one opens it")
	}
	if dial(n, "77777"); n.locked {
		t.Error("the new one does not open it")
	}
	n.way = []visit{{page: "home"}, {page: "lock"}}
	n.draw(c)
	tapOn(t, n, c, "Take it away")
	dial(n, "1111")
	if n.lock == nil {
		t.Fatal("anybody can take it away")
	}
	dial(n, "77777")
	if _, err := os.Stat(filepath.Join(n.root, lockFile)); n.lock != nil || err == nil {
		t.Error("it is still there")
	}
	n.sleep()
	if n.resting = false; n.shut() {
		t.Error("it is locked without a number")
	}
}

// Something that somebody chooses in the first moment does not leave it open
func TestLockLate(t *testing.T) {
	s := lockable(t)
	os.WriteFile(filepath.Join(s.root, lockFile), []byte(`{"salt":"YQ==","hash":"`+strings.Repeat("A", 43)+`="}`), 0o600)
	s.leaveOn(visit{page: "view", check: "Desk"})
	if s.recall(); !s.locked || len(s.lock.Hash) != 32 {
		t.Error("it stays open: ", s.lock)
	}
	s.locked = false
	if s.recall(); s.locked {
		t.Error("it locks again every minute")
	}
}

// A damaged file must not open it
func TestLockBroken(t *testing.T) {
	for _, b := range []string{"", "{", "{}", `{"salt":"AAAA","hash":"AAAA"}`, `{"salt":"","hash":""}`} {
		s := lockable(t)
		os.WriteFile(filepath.Join(s.root, lockFile), []byte(b), 0o600)
		s.recall()
		for _, d := range []string{"0", "0000", "1234"} {
			s.lock.until = time.Time{}
			dial(s, d)
		}
		if !s.locked || !s.shut() {
			t.Errorf("%q opens it", b)
		}
	}
}

func TestWaiting(t *testing.T) {
	for d, want := range map[time.Duration]string{1: "Wait 2 seconds.", 29500 * time.Millisecond: "Wait 30 seconds.", time.Minute: "Wait a minute.", 61 * time.Second: "Wait 2 minutes.", 5 * time.Minute: "Wait 5 minutes."} {
		if got := waiting(d); got != want {
			t.Errorf("%v: %s", d, got)
		}
	}
}

func TestPause(t *testing.T) {
	for wrong, want := range map[int]time.Duration{0: 0, 4: 0, 5: 30 * time.Second, 6: time.Minute, 8: 4 * time.Minute, 9: 5 * time.Minute, 1000: 5 * time.Minute} {
		if d := pause(wrong); d != want {
			t.Errorf("%d: %v", wrong, d)
		}
	}
}

// What stays reachable without the number: switching off, and nothing behind it
func TestLockOff(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	s := lockable(t)
	s.lock = &lock{Salt: []byte("a"), Hash: hashOf("2580", []byte("a"))}
	s.sleep()
	b := button{since: time.Now()}
	b.held(s)
	s.draw(c)
	if s.shut() || !offered(s, "Switch off") {
		t.Fatal("it cannot be switched off")
	}
	tapOn(t, s, c, "Stay on")
	if !s.shut() || len(s.places) != 12 {
		t.Error("that is a way around the number")
	}
	s.plug.Card = "x"
	b.held(s)
	tapOn(t, s, c, "Show it")
	if !s.shut() || len(s.places) != 12 {
		t.Error("that is a way around the number, too")
	}
	for _, p := range []string{"plug", "ask", "words", "views", "far", "device", "lock", "log", "programs", "view", "send"} {
		s.way = []visit{{page: "home"}, {page: p}}
		if s.draw(c); !s.shut() || len(s.places) != 12 || !s.mayTwo() {
			t.Error("the page can be used: ", p)
		}
	}
}

// The file is good, but it cannot be read just now.
func TestLockReadLater(t *testing.T) {
	s := lockable(t)
	f := filepath.Join(s.root, lockFile)
	l := &lock{Salt: []byte("0123456789abcdef")}
	l.Hash = hashOf("2580", l.Salt)
	s.writeLock(l)
	before, _ := os.ReadFile(f)
	os.Rename(f, f+".away")
	os.Mkdir(f, 0o700) // reading that is an error, also for root
	s.recall()
	dial(s, "2580")
	if !s.locked {
		t.Fatal("it is open")
	}
	os.Remove(f)
	os.Rename(f+".away", f)
	if after, _ := os.ReadFile(f); !bytes.Equal(before, after) {
		t.Errorf("another file: %s", after)
	}
	s.recall()
	if dial(s, "2580"); s.locked {
		t.Error("the right number does not open it later")
	}
}

// The storage comes while somebody chooses a number.
func TestLockComesLate(t *testing.T) {
	s := lockable(t)
	os.RemoveAll(s.root + "/data")
	s.recall()
	s.pad = pad{why: "again", first: "1111", digits: "111"}
	s.open(visit{page: "lock", group: "keys"})
	os.MkdirAll(s.root+"/data/settings", 0o755)
	l := &lock{Salt: []byte("0123456789abcdef")}
	l.Hash = hashOf("258036", l.Salt)
	s.writeLock(l)
	if s.recall(); !s.locked || s.pad != (pad{}) {
		t.Fatalf("locked %v, still typed: %+v", s.locked, s.pad)
	}
	for _, why := range []string{"", "new", "again", "old"} {
		s.pad = pad{why: why, first: "1111", then: "away"}
		if dial(s, "1111"); !s.locked || !bytes.Equal(s.lock.Hash, l.Hash) {
			t.Fatal("somebody has taken it over with ", why)
		}
	}
	s.lock.until = time.Time{}
	if dial(s, "258036"); s.locked {
		t.Error("the number of the owner does not open it")
	}
}

func BenchmarkHash(b *testing.B) {
	for b.Loop() {
		hashOf("123456", []byte("0123456789abcdef"))
	}
}
