package main

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Keys on the screen, for a question on the page of text when somebody has only a finger.
// They are made of the letters of the console, so this program needs nothing else for them.
// A page shows only the keys that it speaks of. The word that erases a disk has to be typed
// with a finger, too.

type board int

const (
	noBoard board = iota // only a way to it
	lowerCase
	upperCase
	signs
)

// key is as wide as so many tenths of the screen. Without a name it is a gap.
type key struct {
	name string
	wide int
}

func ones(names string) (all []key) {
	for _, n := range strings.Split(names, " ") {
		all = append(all, key{n, 1})
	}
	return
}

// says looks for words on the page, also where a line ends between them
func (l *line) says(words string) bool {
	return strings.Contains(strings.Join(strings.Fields(l.text), " ")+" ", words)
}

// keys are the rows of them for this question
func (l *line) keys(b board) [][]key {
	if !l.taps || l.done == nil {
		return nil
	}
	types := l.says("Type ") || l.says("type ")
	if !types {
		b = noBoard
	}
	if b == noBoard {
		row := []key{{"", 3}, {"Esc", 3}, {"Enter", 4}}
		if types {
			row[0].name = "Keys"
		}
		if !l.says("Esc ") {
			row[1].name = ""
		}
		if !l.says("Enter") {
			row[2].name = ""
		}
		return [][]key{row}
	}
	last := []key{{"#+=", 2}, {"Space", 3}, {"Hide", 1}, {"Esc", 2}, {"Enter", 2}}
	switch b {
	case upperCase:
		return [][]key{ones("1 2 3 4 5 6 7 8 9 0"), ones("Q W E R T Y U I O P"), ones("A S D F G H J K L -"), ones("abc Z X C V B N M . Del"), last}
	case signs:
		last[0].name = "abc"
		return [][]key{ones("! @ # $ % ^ & * ( )"), ones(`- _ = + [ ] { } \ |`), ones(`; : ' " , . < > / ?`), {{"`", 1}, {"~", 1}, {"", 7}, {"Del", 1}}, last}
	}
	return [][]key{ones("1 2 3 4 5 6 7 8 9 0"), ones("q w e r t y u i o p"), ones("a s d f g h j k l -"), ones("ABC z x c v b n m . Del"), last}
}

// spot is a place that a finger can press, in letters and lines from the upper left corner
type spot struct {
	name       string
	entry      bool // a line of a list, and its name is the number of it
	x, y, w, h int
}

const lowest = 2 // lines for a row of keys

// lay puts the keys at the lower end of the screen, below so many lines of text
func lay(rows [][]key, lines, columns, high int) (all []spot) {
	if len(rows) == 0 {
		return nil
	}
	h := min((high-lines)/len(rows), max(lowest, high/10))
	one := (columns - 1) / 10
	if h < 1 || one < 5 {
		return nil
	}
	for i, r := range rows {
		x, y := (columns-10*one+1)/2, high-(len(rows)-i)*h
		for _, k := range r {
			if k.name != "" {
				all = append(all, spot{name: k.name, x: x, y: y, w: k.wide*one - 1, h: h})
			}
			x += k.wide * one
		}
	}
	return
}

var ofList = regexp.MustCompile(`^ {2,3}(\d{1,2})   \S`)

// entries are the lines of a list from which somebody shall choose
func entries(page string, columns int) (all []spot) {
	page, _, _ = strings.Cut(page, "\n  > ")
	if !strings.Contains(page, "Type its number") && !strings.Contains(page, "Type a number") {
		return nil
	}
	for y, l := range strings.Split(page, "\n") {
		if m := ofList.FindStringSubmatch(l); m != nil {
			all = append(all, spot{name: m[1], entry: true, y: y, w: columns, h: 1})
		} else if n := len(all) - 1; n >= 0 && strings.HasPrefix(l, "      ") && all[n].y+all[n].h == y {
			all[n].h++
		}
	}
	return
}

// hit says what lies there
func hit(all []spot, x, y int) (spot, bool) {
	for _, s := range all {
		if x >= s.x && x <= s.x+s.w && y >= s.y && y < s.y+s.h { // the gap behind a key belongs to it
			return s, true
		}
	}
	return spot{}, false
}

// draw makes the keys out of letters. The one that is pressed, and Enter, have our purple.
func draw(all []spot, down spot) string {
	var b strings.Builder
	for _, s := range all {
		if s.entry {
			continue
		}
		c := 4
		if s == down || s.name == "Enter" {
			c = 5
		}
		for i := range s.h {
			fmt.Fprintf(&b, "\x1b[%d;%dH", s.y+i+1, s.x+1)
			if i > 0 && i == s.h-1 { // half a line stays free below it
				fmt.Fprintf(&b, "\x1b[0;%dm%s", 30+c, strings.Repeat("▀", s.w))
				continue
			}
			in := ""
			if i == (s.h-1)/2 {
				in = s.name
			}
			left := (s.w - utf8.RuneCountInString(in)) / 2
			fmt.Fprintf(&b, "\x1b[1;37;%dm%*s%-*s", 40+c, left, "", s.w-left, in)
		}
	}
	if b.Len() > 0 {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// tight is the same page without its empty lines, so that the letters can stay large
func tight(page string) string {
	_, page, _ = strings.Cut(page, "\n\n") // our name
	title, rest, ok := strings.Cut(page, "\n\n")
	if !ok {
		return page
	}
	for strings.Contains(rest, "\n\n") {
		rest = strings.ReplaceAll(rest, "\n\n", "\n")
	}
	return title + "\n\n" + rest
}

// turned is for a tablet whose picture lies on its side: the kernel turns its console
// then, by so many quarters clockwise, and the finger has to follow.
func turned(t touch, points [2]int, quarters string) (touch, [2]int) {
	x, y, side := t.X, t.Y, [2]int{points[1], points[0]}
	switch quarters {
	case "1":
		t.X, t.Y, points = y, 65535-x, side
	case "2":
		t.X, t.Y = 65535-x, 65535-y
	case "3":
		t.X, t.Y, points = 65535-y, x, side
	}
	return t, points
}

// cell says which letter lies under a finger. at is in parts of 65536 of the whole screen,
// which has so many points and letters. What is left over at its end has no letters.
func cell(at touch, points, letters [2]int) (x, y int) {
	w, h := points[0], points[1]
	if letters[0] < 1 || letters[1] < 1 {
		return -1, -1
	}
	if w < letters[0] || h < letters[1] {
		return at.X * letters[0] >> 16, at.Y * letters[1] >> 16
	}
	one, line := w/letters[0], h/letters[1]
	if h/(2*one) == letters[1] { // almost all letters are twice as high as wide
		line = 2 * one
	}
	return (at.X * w >> 16) / one, (at.Y * h >> 16) / line
}
