// SPDX-License-Identifier: GPL-2.0-only
package keep

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"unicode"

	"bytesos/programs"
)

// MostSent is how long a program can be on its way. Each letter of its text can need six there.
const MostSent = 6*programs.MostText + 16<<10

// Sent is a program on its way to another device: its text, the wish and who has written it.
// What it remembers belongs to whoever uses it here, and stays.
func (l Program) Sent() ([]byte, error) {
	l.State = nil
	return json.Marshal(l)
}

// Received reads one that another device has sent. Nothing in it is true only because it says
// so: whoever gets it tries it first, in a locked room, and it brings nothing to remember.
func Received(b []byte) (Program, error) {
	l := Program{}
	if err := json.Unmarshal(b, &l); err != nil || strings.TrimSpace(l.Text) == "" {
		return Program{}, errors.New("that is no program")
	}
	if len(l.Text) > programs.MostText {
		return Program{}, errors.New("this program is too long")
	}
	l.State = nil
	l.By, l.Wish = line(l.By, 60), line(l.Wish, 1000)
	if l.Name = line(l.Name, 60); l.Name != "" {
		l.Name = programs.Name("#"+l.Name, "")
	} else {
		l.Name = programs.Name(l.Text, l.Wish)
	}
	if l.Wish == "" { // a file from home
		l.Wish = l.Name
	}
	return l, nil
}

// line is what can stand on a page, on one line
func line(s string, most int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		} else if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))), " ")
	if r := []rune(s); len(r) > most {
		s = strings.TrimSpace(string(r[:most]))
	}
	return s
}

// Same finds the one that has this very text
func (p *Programs) Same(text string) (name string, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if i := slices.IndexFunc(p.all, func(l Program) bool { return l.Text == text }); i >= 0 {
		return p.all[i].Name, true
	}
	return "", false
}
