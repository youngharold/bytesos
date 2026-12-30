// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"bytesos/programs/keep"
)

// This plays the device for a virtual computer that has started from its drive: it puts BytesOS
// on its disk with nobody's help, see ../tools/setup-test.sh. DRIVE is what goes there, and HOME
// says whom the computer shall obey.
func TestRealCopy(t *testing.T) {
	card := os.Getenv("CARD")
	if card == "" || os.Getenv("DRIVE") == "" {
		t.Skip("only with a computer")
	}
	defer func(old func(string, string, []string) int) { shout = old }(shout)
	shout = realShout
	s := &Screen{root: t.TempDir(), own: Own{Battery: -1}, now: time.Now(), way: []visit{{page: "home"}, {page: "plug"}}}
	os.MkdirAll(s.root+"/data/settings", 0o755)
	os.MkdirAll(s.root+"/data/plug", 0o755)
	if err := os.Symlink(os.Getenv("DRIVE"), s.drive()); err != nil {
		t.Fatal(err)
	}
	if n := os.Getenv("WIFI"); n != "" {
		os.WriteFile(s.root+"/data/settings/wifi.key", []byte(n), 0o600)
	}
	if m := os.Getenv("MIND"); m != "" { // a folder with the model and the programs
		if err := os.Symlink(m, s.root+"/data/model"); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	if s.door, err = newWay(s.root, os.Getenv("OBEYS")); err != nil {
		t.Fatal(err)
	}
	said := make(chan string, 9)
	command = func(n string, a ...string) { said <- n + " " + strings.Join(a, " ") }
	next := func(most time.Duration) {
		select {
		case f := <-s.later():
			f(s)
		case <-time.After(most):
			t.Fatal("nothing comes")
		}
	}
	for range 90 {
		if s.computer, err = findComputer(card); err == nil {
			s.now = time.Now()
			s.meet(s.computer)
			if s.copies() {
				break
			}
		}
		time.Sleep(time.Second)
	}
	if err != nil || !s.copies() {
		t.Fatal("no computer that BytesOS can go on: ", err)
	}
	s.beginCopy()
	next(time.Minute)
	for _, d := range s.copy.disks {
		fmt.Println("DISK", d.which(), d.is(), "|", d.on(), "|", d.ails())
	}
	page, err := newCanvas(2560, 1440, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		what, rest, _ := strings.Cut(lines.Text(), " ")
		switch what {
		case "copy":
			from := time.Now()
			for _, d := range s.copy.disks {
				if d.Name == rest {
					if s.copy.radio {
						s.copy.air = wifiYes
					}
					s.copyNow(d)
				}
			}
			if !s.copy.busy {
				t.Fatal("no such disk")
			}
			for s.copy.busy {
				next(8 * time.Minute)
			}
			if !s.copy.done {
				t.Fatal(s.copy.say)
			}
			all, _ := s.readMine()
			s.plug.Card, s.computer = "", nil
			fmt.Println("COPIED", all[0].Name, "after", time.Since(from).Round(time.Second), "then", <-said)
		case "minded":
			fmt.Println("AI", s.copy.job != nil, s.copy.minded)
		case "joined":
			fmt.Println("WI-FI", s.copy.joined)
		case "look": // is it there in the house?
			s.now, s.fleet.asked = time.Now(), time.Time{}
			s.tendOurs()
			next(time.Minute)
			s.now = time.Now()
			m := s.ours()[0]
			say, _ := s.how(m)
			rows, proof := 0, "not-yet"
			if v, on := s.fleet.seen[m.Name]; on {
				rows = len(v.is.Rows)
			}
			if strings.Contains(newWords(s, page), "needs me no more") {
				proof = "proof"
			}
			fmt.Println("IT", strings.ReplaceAll(say, " ", "-"), rows, s.copy.done, strings.Join(m.Cards, ","), proof)
		case "ask": // its AI, over the network of the house
			from := time.Now()
			s.way = []visit{{page: "our", check: s.ours()[0].Name}, {page: "ask", check: s.ours()[0].Name}}
			s.again()
			if s.put(rest); s.asking.IsZero() {
				t.Fatal(s.answer)
			}
			// How often it says how far it is with reading, when the first word comes, and how often there are more
			reads, words, first, was := 0, 0, time.Duration(0), ""
			for !s.asking.IsZero() {
				next(mostWaiting + time.Minute)
				switch said, read := s.soFar(); {
				case said != "" && said != was:
					if words++; words == 1 {
						first = time.Since(from)
					}
					was = said
				case said == "" && read > 0:
					reads++
				}
			}
			fmt.Println("ITS-AI", s.fleet.seen[s.ours()[0].Name].is.AI, !s.badly, reads, words, first.Round(time.Second), time.Since(from).Round(time.Second), s.answer)
			s.back() // it looks for its computers only on their pages
		case "give": // one of the ready programs, over the network of the house
			if s.shelf == nil {
				s.shelf = &shelf{all: keep.New(noRoom{}, func([]keep.Program) error { return nil }, t.Logf), tells: make(chan func(*Screen) bool, 8)}
				b, err := os.ReadFile("/w/programs/ready/" + rest)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := s.shelf.all.Add(context.Background(), keep.Program{Name: "From the phone", Text: string(b), Wish: "a test", By: "a test"}, "", s.now); err != nil {
					t.Fatal(err)
				}
			}
			s.giveMine("From the phone", s.ours()[0])
			(<-s.shelf.tells)(s)
			fmt.Println("GIVEN", !s.giving.bad, s.giving.say)
		case "home": // this one gets it
			s.door.home = rest
			s.giveHome(s.ours()[0].Name)
			next(time.Minute)
			w := s.fleet.says(s.ours()[0].Name)
			fmt.Println("GAVE", w.good, w.say)
		case "mine":
			fmt.Println("MINE", s.fleet.seen[s.ours()[0].Name].mine)
		case "off":
			s.way = []visit{{page: "ours"}, {page: "our", check: s.ours()[0].Name}}
			s.switchOurs(s.ours()[0].Name, rest)
			next(time.Minute)
			fmt.Println("SAYS", s.ours()[0].Off, s.fleet.sure, s.fleet.says(s.ours()[0].Name).say)
		case "call":
			s.callOurs(s.ours()[0].Name)
			fmt.Println("CALLED")
		case "record":
			b, _ := os.ReadFile(s.door.record)
			fmt.Println(string(b) + "THAT")
		}
	}
}
