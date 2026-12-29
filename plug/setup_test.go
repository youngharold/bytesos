package main

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"bytesos/wifi"
)

func TestSheets(t *testing.T) {
	all := []Disk{{ID: "1-a", Name: "sda", Model: "Samsung HD161HJ", GB: 160, Kind: "hard disk", Contents: "Windows", Health: "failing", Why: "12 places cannot be read"},
		{ID: "2-a", Name: "sdb", GB: 0, Kind: "SSD"}, {Name: "sdd", GB: 40}, {ID: "3-a", Name: "sdc", GB: 32, Kind: "SSD"}, {ID: "4-a", Name: "sde", GB: 8, Kind: "SSD"}}
	fits := fitting(all, func(n string) bool { return n != "sde" })
	if len(fits) != 2 || fits[0].Name != "sda" || fits[1].Name != "sdc" {
		t.Fatal(fits)
	}
	for _, p := range []string{comeIn("THERE IS NO CABLE IN ITS NETWORK CARD, or nothing at the other end.", true), isItYours("482 113"), whichDisk(fits), maySheet(fits[0], true), sheet("x", strings.Repeat("long ", 60), strings.Repeat("y", 200))} {
		for _, l := range strings.Split(p, "\n") {
			for _, code := range []string{"\x1b[1;35m", "\x1b[1m", "\x1b[0m"} {
				l = strings.ReplaceAll(l, code, "")
			}
			if utf8.RuneCountInString(l) > wide+4 || strings.Contains(l, "\x1b") {
				t.Errorf("%q", l)
			}
		}
	}
	if p := maySheet(fits[0], false); !strings.Contains(p, "Samsung HD161HJ\n  with Windows, sda\n  IT IS FAILING") || !strings.Contains(p, "word erase") {
		t.Error(p)
	}
	twins := []Disk{{Name: "sda", Model: "WD", GB: 1000, Kind: "hard disk", End: "4711"}, {Name: "sdb", Model: "WD", GB: 1000, Kind: "hard disk", End: "4712"}}
	if p := whichDisk(twins); !strings.Contains(p, "sda, its number ends with 4711\n  2   1000 GB") || !strings.Contains(p, "\n      nothing known is on it, sdb, its number ends with 4712") {
		t.Error(p)
	}
	for in, want := range map[string]int{"1": 0, " 2 ": 1, "3": -1, "0": -1, "": -1, escape: -1, "erase": -1, "-1": -1} {
		if n, ok := chosen(in, 2); ok != (want >= 0) || ok && n != want {
			t.Error(in, n, ok)
		}
	}
	names := []wifi.Near{{Name: []byte("weak"), Fits: true, DBm: -80}, {Name: []byte("open"), DBm: -20}, {Name: []byte("home \u202e\u00e9"), Fits: true, DBm: -40}, {Name: []byte("a\x1b[2J"), Fits: true, DBm: -10}, {Name: []byte("\xff"), Fits: true, DBm: -10}}
	list, others := sorted(names)
	if len(list) != 2 || list[0] != "home \u202e\u00e9" || list[1] != "weak" || others != 3 {
		t.Error(list, others)
	}
	if p := whichWifi(list, others) + whichPassword(list[0], "Too short."); !strings.Contains(p, " 1   home ?\u00e9\n") || strings.Contains(p, "\u202e") || !strings.Contains(p, "3 other ones") {
		t.Error(p)
	}
	if isYes("", "erase") || isYes("yes", "erase") || isYes(escape, "yes") || !isYes(" Erase", "erase") {
		t.Error("the word")
	}
}

func TestLine(t *testing.T) {
	for in, want := range map[string]string{"erase\r": "erase", "erb\x7fase\n": "erase", "\b\bé !\r": "é !", "a|\x1b": escape, "a|\x1b[A|b\r": "ab", strings.Repeat("x", 400) + "\r": strings.Repeat("x", mostAsked)} {
		l := &line{text: "?", done: make(chan string, 1), open: true}
		for _, k := range strings.Split(in, "|") {
			l.typed([]byte(k))
		}
		select {
		case got := <-l.done:
			if got != want {
				t.Errorf("%q: %q", in, got)
			}
		default:
			t.Errorf("%q has no answer", in)
		}
		l.typed([]byte("\r\r\r")) // nobody waits any more, and this must not either
	}
	l := &line{text: "?", done: make(chan string, 1)}
	if l.typed([]byte("erase\r")); len(l.done) != 0 {
		t.Error("an answer while another program has the screen")
	}
	(&line{text: "one moment", open: true}).typed([]byte("x\r"))
	l = &line{text: "?", in: []rune(strings.Repeat("k", 164)), done: make(chan string, 1)} // a long key
	if p := l.page(); strings.Count(p, "k") != 164 || slices.ContainsFunc(strings.Split(p, "\n"), func(s string) bool { return strings.Count(s, "k") > wide }) {
		t.Errorf("a long line: %q", p)
	}
	for in, want := range map[string]string{"no disk": "No disk.", "Is it in?": "Is it in?", "It is.": "It is.", "": ""} {
		if got := sentence(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}
