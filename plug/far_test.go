package main

import (
	"bytes"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/outside"
)

func TestStrongOnDisk(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "disk"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Truncate(recordRoom)
	p, me := paper{f}, Own{Key: "me"}
	one, two := strong{Company: "openrouter", Key: "sk-one-0123456789"}, strong{URL: "http://192.168.1.20:1234/v1", Model: "large"}
	read := func(own Own) strong {
		s, err := getFar(p, 0, own)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	n := network{"net", strings.Repeat("5a", 32)}
	for _, err := range []error{putOwn(p, 0, me), putAir(p, 0, me, n)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if read(me) != (strong{}) {
		t.Fatal("there is none yet")
	}
	for _, s := range []strong{one, two, one} {
		if err := putFar(p, 0, me, s); err != nil || read(me) != s {
			t.Fatal(err, read(me))
		}
	}
	if err := putFar(p, 0, me, two); err != nil {
		t.Fatal(err)
	}
	all := func() []byte { b, _ := os.ReadFile(f.Name()); return b }
	if bytes.Contains(all(), []byte(one.Key)) {
		t.Error("the key of the one before is still there")
	}
	if read(Own{Key: "you"}) != (strong{}) {
		t.Error("another installation takes it over")
	}
	if own, err := getOwn(p, 0); err != nil || own != me {
		t.Error(own, err, "it is in the way of the others")
	}
	if a, err := getAir(p, 0, me); err != nil || a != n {
		t.Error(a, err, "it is in the way of the Wi-Fi")
	}
	if err := putFar(p, 0, me, strong{}); err != nil || read(me) != (strong{}) || bytes.Contains(all(), []byte("192.168.1.20")) {
		t.Error("forgotten, but it is still there", err)
	}
}

func TestStrongCheck(t *testing.T) {
	for _, s := range []strong{{Company: "openrouter", Key: "sk-0123456789"}, {Company: "openai", Model: "large", Key: "sk-0123456789"}, {URL: "http://10.0.2.2:80/v1", Model: "m"}} {
		if err := s.check(); err != nil || s.name() == "" {
			t.Error(s, err)
		}
	}
	for _, s := range []strong{{}, {Company: "openrouter"}, {Company: "nobody", Key: "sk-0123456789"}, {Company: "openai", Key: "sk-0123456789"}, {Company: "openrouter", Key: "two words"},
		{URL: "http://example.org/v1", Model: "m"}, {URL: "https://example.org/v1"}, {URL: "https://example.org/v1", Model: "a\nb"}} {
		if s.check() == nil {
			t.Error("it takes", s)
		}
	}
	for in, want := range map[string]string{"example.org/v1": "https://example.org/v1", " http://192.168.1.20:1234/v1 ": "http://192.168.1.20:1234/v1", "http://example.org/v1": "", "": "", "https://a@b/v1": ""} {
		if got, err := typedURL(in); got != want || err != nil != (want == "") {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	f := &far{}
	me := Own{Key: "me"}
	f.load(me, strong{Company: "xai"})
	f.load(me, strong{}) // an older look at the disk
	if _, yes := f.brought(); yes || f.now().Company != "xai" {
		t.Error("from the disk", f)
	}
	f.put("", strong{Company: "openai"}, true)
	f.load(Own{Key: "you"}, strong{})
	if s, yes := f.brought(); !yes || s.Company != "openai" {
		t.Error("chosen in this start", f)
	}
	if _, yes := (*far)(nil).brought(); yes {
		t.Error("none")
	}
}

func TestMayGo(t *testing.T) {
	m := outside.Model{Company: "openrouter"}
	m.Ready()
	c := talk{facts: "Processor: old\nMemory: 2 GB\n" + strings.Repeat("A disk: with a long name that goes on and on, and it is locked\n", 30), all: [][2]string{{"first", "nothing useful"}, {"second", "it said this"}, {"third", "and that"}}}
	answers := func(all ...string) (func(string) (string, bool), *[]string) {
		seen := []string{}
		return func(q string) (string, bool) {
			seen = append(seen, q)
			if len(all) == 0 {
				return "", true
			}
			a := all[0]
			all = all[1:]
			return a, false
		}, &seen
	}
	n := len(leaves(c.letter("What is wrong?", true)))
	if n < 3 {
		t.Fatal("too short for this test")
	}
	enter := make([]string, n-1)
	ask, seen := answers(append(enter, "yes")...)
	text := mayGo(ask, c, "What is wrong?", "OpenRouter", m)
	if text != c.letter("What is wrong?", true) || strings.Contains(text, "nothing useful") || !strings.Contains(text, "it said this") || !strings.HasSuffix(text, "The question: What is wrong?") {
		t.Fatal(text)
	}
	// What goes is what was on the screen, each word of it
	words := strings.Fields(strings.Join(*seen, " "))
	for _, w := range strings.Fields(text) {
		i := 0
		for i < len(words) && words[i] != w {
			i++
		}
		if i == len(words) {
			t.Fatal("it was not shown: ", w)
		}
		words = words[i+1:]
	}
	for _, p := range *seen {
		if strings.Count(p, "\n") > 21 { // of 24 with large letters
			t.Error("a page is too long", strings.Count(p, "\n"), p)
		}
	}
	short := len(leaves(c.letter("Why?", false)))
	ask, _ = answers(append(append(append([]string(nil), enter...), "short"), append(make([]string, short-1), "yes")...)...)
	if text := mayGo(ask, c, "Why?", "OpenRouter", m); text != c.letter("Why?", false) || strings.Contains(text, "2 GB") {
		t.Error("without the facts", text)
	}
	for _, all := range [][]string{{escape}, append(append([]string(nil), enter...), escape), append(append([]string(nil), enter...), "no"), append(append([]string(nil), enter...), ""), {"yes"}, {}} {
		if ask, _ := answers(all...); mayGo(ask, c, "What is wrong?", "OpenRouter", m) != "" {
			t.Errorf("it goes after %q", all)
		}
	}
	for range 2000 { // whatever is typed, the last word must be a yes on the last page
		last, page := "", ""
		text := mayGo(func(q string) (string, bool) {
			last, page = []string{"", "yes", "no", "short", escape, "yes "}[rand.IntN(6)], q
			return last, false
		}, c, "What is wrong?", "OpenRouter", m)
		if (text != "") != (isYes(last, "yes") && strings.Contains(page, "to send it to openrouter.ai")) {
			t.Fatalf("after %q on %s", last, page)
		}
	}
}

func TestTimeIsNotTurnedBack(t *testing.T) {
	now := time.Date(2028, 5, 1, 0, 0, 0, 0, time.UTC)
	if notBefore(now) != now {
		t.Error("a clock that is right can be turned back")
	}
	if old := time.Date(2009, 1, 1, 0, 0, 0, 0, time.UTC); notBefore(old) != born() || born().After(time.Now()) {
		t.Error("an empty battery", notBefore(old))
	}
}

// Whatever a disk or a BIOS calls itself, the page shows what is sent
func TestNothingHides(t *testing.T) {
	if got := clean("ACME \x1b[8mdisk\x07\n9"); got != "ACME [8mdisk 9" {
		t.Errorf("%q", got)
	}
	m := outside.Model{URL: "https://" + strings.Repeat("a.", 34) + "example.org/v1", Model: strings.Repeat("m", 80), Secret: "sk-0123456789"}
	if err := (strong{URL: m.URL, Model: m.Model, Key: m.Secret}).check(); err != nil {
		t.Fatal(err)
	}
	m.Ready()
	if (strong{URL: "https://" + strings.Repeat("a.", 45) + "example.org/v1", Model: "m"}).check() == nil {
		t.Error("too long for the page")
	}
	page := strings.Join(slices.Repeat([]string{strings.Repeat("w", wide)}, inPage), "\n")
	l := &line{text: maySend(shown(m.Name), shown(m.Host()), m, page, 3, 3, true)}
	if n := strings.Count(l.page(), "\n"); n > 25 {
		t.Error("the first line would leave the page", n, l.page())
	}
}

func TestAnswerIsPlain(t *testing.T) {
	if got := plainText("\x1b[2J\x1b]0;x\x07It\u2019s **fine** \u2013 r\u00e9ally\u2026 \u4f60\r\n1.\tdone\u202e"); got != "[2J]0;xIt's fine - r\u00e9ally... ?\n1. done" {
		t.Errorf("%q", got)
	}
	if got := plainText(strings.Repeat("a", 9000)); len(got) != mostSaid+3 {
		t.Error("too long", len(got))
	}
	for _, p := range leaves(strings.Repeat("word ", 2000)) {
		if strings.Count(p, "\n") >= inPage || strings.Count(theAnswer("OpenRouter", p, 1, 1), "\n") > 21 {
			t.Fatal("a page is too long")
		}
	}
}
