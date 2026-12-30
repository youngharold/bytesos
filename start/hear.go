// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bufio"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
	"unicode"
)

// Ears is the program that turns one sentence into text, on this device itself. It
// gets the microphone only for that sentence, and only after a finger asked for it.
type Ears struct {
	Program string `json:"program"`
}

// hearing is one time of listening. Its news come through a channel of its own, so
// late ones of the time before cannot disturb.
type hearing struct {
	news chan heard
	stop func()
	sign string // what it does right now, in its own words
}

type heard struct {
	sign, text string
	over       bool
	err        error
}

const nobodySpoke = 3 // its exit code

const (
	noSpeech = "I heard nobody. Tap and try again"
	noSound  = "The microphone does not work"
)

func (e *Ears) listen() (*hearing, error) {
	signs, in, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(e.Program)
	cmd.ExtraFiles = []*os.File{in} // its descriptor 3
	cmd.Stderr = os.Stderr
	group(cmd)
	out, err := cmd.StdoutPipe()
	if err != nil {
		signs.Close()
		in.Close()
		return nil, err
	}
	h := &hearing{news: make(chan heard, 16), stop: func() { endGroup(cmd) }}
	started := make(chan error)
	go func() {
		runtime.LockOSThread() // the tie to this program holds as long as this thread
		err := cmd.Start()
		in.Close()
		started <- err
		if err != nil {
			out.Close()
			signs.Close()
			return
		}
		go func() {
			defer signs.Close()
			for l := bufio.NewScanner(io.LimitReader(signs, 1<<12)); l.Scan(); {
				if len(h.news) < cap(h.news)-1 { // the last place is for the end
					h.news <- heard{sign: l.Text()}
				}
			}
		}()
		// The text comes before the program ends: switching the sound off takes a while
		text, _ := bufio.NewReader(io.LimitReader(out, 1<<12)).ReadString('\n')
		if text = strings.TrimSpace(text); text != "" {
			h.news <- heard{text: text, over: true}
		}
		io.Copy(io.Discard, io.LimitReader(out, 1<<16))
		err = cmd.Wait()
		if text == "" {
			h.news <- heard{over: true, err: err}
		}
	}()
	return h, <-started
}

// canHear says whether there is a button to speak
func (s *Screen) canHear() bool { return s.conf.Listen != nil && s.pc == nil && !s.writesPlain() }

// speak starts to listen, or ends it
func (s *Screen) speak() {
	s.deaf = ""
	if s.ears != nil {
		s.quiet()
		return
	}
	h, err := s.conf.Listen.listen()
	if err != nil {
		log.Print("microphone: ", err)
		s.deaf = noSound
		return
	}
	s.ears = h
}

// quiet takes the microphone away again
func (s *Screen) quiet() {
	if s.ears != nil {
		s.ears.stop()
		s.ears = nil
	}
}

// ear is where the news come from, and nothing while nobody listens
func (s *Screen) ear() <-chan heard {
	if s.ears == nil {
		return nil
	}
	return s.ears.news
}

// hears takes the news. The words go where typed ones go: somebody reads them, may
// change them, and asks.
func (s *Screen) hears(h heard) {
	if s.ears == nil {
		return
	}
	if !h.over {
		s.ears.sign = h.sign
		return
	}
	s.ears = nil
	// A finger that is down, or comes down right now, means the page of before: it must
	// not send words that nobody has read, and not switch the microphone on again
	s.held, s.pressed = place{}, nil
	s.calm = time.Now().Add(700 * time.Millisecond)
	var ended *exec.ExitError
	switch {
	case h.text != "":
		text := []rune(strings.Map(func(r rune) rune {
			if unicode.IsPrint(r) {
				return r
			}
			return -1
		}, h.text))
		if old := strings.TrimSpace(s.typed); old != "" {
			text = append([]rune(old+" "), text...)
		}
		for len(string(text)) > mostTyped {
			text = text[:len(text)-1]
		}
		if s.names() {
			text = text[:min(len(text), mostName)]
		}
		s.typed, s.big = string(text), false
	case h.err == nil || errors.As(h.err, &ended) && ended.ExitCode() == nobodySpoke:
		s.deaf = noSpeech
	default:
		log.Print("microphone: ", h.err)
		s.deaf = noSound
	}
}

// earsSay is what stands there while it listens, or why it did not
func (s *Screen) earsSay() (string, rgb) {
	if s.ears == nil {
		return s.deaf, paint["slow"]
	}
	switch s.ears.sign {
	case "ready":
		return "Speak now", accent
	case "speech":
		return "I hear you", accent
	case "thinking", "rest":
		return "One moment", accent
	}
	return "The microphone wakes up", grey
}

// earSign stands beside the button. When there are words already, they stay where they
// are, and the news stand here.
func (s *Screen) earSign() (string, rgb) {
	say, ink := s.earsSay()
	switch {
	case s.typed == "" && s.ears != nil:
		return "Stop", grey
	case s.typed == "" || say == "":
		return "Speak", grey
	case s.deaf == noSpeech:
		return "I heard nobody", ink
	case s.deaf == noSound:
		return "No sound", ink
	case s.ears != nil && s.ears.sign == "":
		return "It wakes up", ink
	}
	return say, ink
}

// earButton is the microphone in the corner. It is purple for as long as it is on.
func (s *Screen) earButton(c *canvas) {
	r := rect{c.w - 330, 20, 330, 200}
	s.touchable(c, r, func(s *Screen) { s.speak() })
	x, y := c.w-margin-60, 118
	in := keyGrey
	if s.ears != nil {
		in = accent
	}
	sign, ink := s.earSign()
	c.dot(x, y, 64, in)
	// a microphone: its head, the cup around it, the foot
	c.dot(x, y-24, 14, white)
	c.fill(rect{x - 14, y - 24, 28, 26}, white)
	c.dot(x, y+2, 14, white)
	c.fill(rect{x - 28, y - 6, 6, 18}, white)
	c.fill(rect{x + 22, y - 6, 6, 18}, white)
	c.fill(rect{x - 28, y + 12, 12, 6}, white)
	c.fill(rect{x + 16, y + 12, 12, 6}, white)
	c.fill(rect{x - 18, y + 18, 36, 6}, white)
	c.fill(rect{x - 3, y + 24, 6, 12}, white)
	c.fill(rect{x - 16, y + 34, 32, 6}, white)
	c.right("body", x-88, y+20, ink, sign)
}

// tendEars takes the microphone away when its page is not there any more
func (s *Screen) tendEars() {
	if s.at().page != "words" || s.resting {
		s.quiet()
		s.deaf = ""
	}
}
