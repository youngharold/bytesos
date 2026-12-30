// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"encoding/json"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/door"
)

func TestAskTheirs(t *testing.T) {
	c, err := newCanvas(1440, 2560, topLeft)
	if err != nil {
		t.Fatal(err)
	}
	answer := func(text string) string {
		b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": text}}}})
		return string(b)
	}
	for name, x := range map[string]struct {
		code int
		says string
		page string
		bad  bool
	}{
		"fine":         {200, answer("An office computer\x1b[31m of 2009 with **4 GB**."), "of 2009 with 4 GB.", false},
		"busy":         {429, "", "Somebody asks it already", true},
		"not ready":    {503, "it is not ready yet", "It is not ready yet. Please ask again in a minute", true},
		"no JSON":      {200, "<html>", "Its AI does not answer", true},
		"empty":        {200, answer(" "), "Its AI does not answer", true},
		"no end":       {200, `{"x":"` + strings.Repeat("y", 1<<20), "Its AI does not answer", true},
		"far too much": {200, answer(strings.Repeat("a word or two ", 5000)), "a word or two", false},
	} {
		t.Run(name, func(t *testing.T) {
			s, found := ourPhone(t)
			s.conf.Agent = &Agent{Name: "the other one"}
			s.question = make(chan string, 1)
			s.house = &House{Summary: "SECRET of the house"}
			asked := ""
			n, at := oneThat(t, door.Public(s.door.key), func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/report" {
					w.Write(bytes.Replace((&blank{}).report(), []byte("{"), []byte(`{"ai":true,`), 1))
					return
				}
				b, _ := io.ReadAll(r.Body)
				asked = r.Method + " " + r.URL.Path + " " + string(b)
				w.WriteHeader(x.code)
				io.WriteString(w, x.says)
			})
			s.remember(mine{Name: n, Label: "Kitchen laptop"})
			found[n] = []string{at}
			s.way = []visit{{page: "home"}, {page: "ours"}, {page: "our", check: n}}
			s.asked, s.answer, s.by = "an old question", "an old answer", "the other one"
			s.tendOurs()
			s.asksAll(t)
			if !strings.Contains(newWords(s, c), "Ask its AI") {
				t.Fatal("no button: ", newWords(s, c))
			}
			s.press(t, c, "Ask its AI")
			if p := newWords(s, c); !strings.Contains(p, "Ask Kitchen laptop") || !strings.Contains(p, "nothing about your home") || strings.Contains(p, "an old answer") {
				t.Fatal(p)
			}
			s.press(t, c, "row")
			if p := newWords(s, c); !strings.Contains(p, "Thinking") || len(s.question) > 0 {
				t.Fatal(p)
			}
			s.put("another one") // one at a time
			(<-s.later())(s)
			p := newWords(s, c)
			if dir := os.Getenv("PICTURES"); dir != "" && name == "fine" {
				save(t, c, filepath.Join(dir, "theirs-3.png"))
				s.again()
				s.draw(c)
				save(t, c, filepath.Join(dir, "theirs-2.png"))
				s.back()
				s.draw(c)
				save(t, c, filepath.Join(dir, "theirs-1.png"))
				return
			}
			if !strings.Contains(p, x.page) || s.badly != x.bad || !s.asking.IsZero() || !strings.Contains(p, theirQuestions[0]) || strings.Contains(p, "\x1b") {
				t.Error(s.badly, p)
			}
			if !x.bad && !strings.Contains(p, "answered by Kitchen laptop") {
				t.Error("who said that? ", p)
			}
			if name == "far too much" && len(s.answer) != 1500 {
				t.Error("so much of it: ", len(s.answer))
			}
			if !strings.HasPrefix(asked, "POST /ask ") || !strings.Contains(asked, theirQuestions[0]) || !strings.Contains(asked, "Processor") || strings.Contains(asked, "SECRET") {
				t.Error(asked)
			}
			// The page for the house begins anew, and asks the one at home
			s.way = []visit{{page: "home"}}
			s.open(visit{page: "ask"})
			if p := newWords(s, c); strings.Contains(p, "Kitchen") || s.asked != "" {
				t.Error(p)
			}
			if s.put("Is all well?"); len(s.question) != 1 || s.whom != "" {
				t.Error("home was not asked")
			}
		})
	}
}

// It can go off while somebody stands before its page, or never have had an AI
func TestAskTheirsGone(t *testing.T) {
	c, err := newCanvas(1440, 2560, 0)
	if err != nil {
		t.Fatal(err)
	}
	s, found := ourPhone(t)
	n, at := oneThat(t, door.Public(s.door.key), func(w http.ResponseWriter, r *http.Request) { w.Write((&blank{}).report()) })
	s.remember(mine{Name: n, Label: "Kitchen laptop"})
	found[n] = []string{at}
	s.way = []visit{{page: "home"}, {page: "our", check: n}}
	s.tendOurs()
	s.asksAll(t)
	if p := newWords(s, c); strings.Contains(p, "Ask its AI") || !strings.Contains(p, "Switch it off") {
		t.Error(p)
	}
	s.fleet.seen = nil
	s.open(visit{page: "ask", check: n})
	s.put("Hello?")
	if p := newWords(s, c); !strings.Contains(p, "Is it on?") || !s.asking.IsZero() {
		t.Error(p)
	}
	s.again()
	s.forgetMine(n)
	s.put("Hello?")
	if s.asked != "" || s.asking != (time.Time{}) {
		t.Error("it asks one that is gone")
	}
	newWords(s, c)
}

func save(t *testing.T, c *canvas, file string) {
	t.Helper()
	f, err := os.Create(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, c.picture())
}

// Whoever leaves the page while it thinks can ask home at once, and the late answer comes to nobody
func TestLeaveTheirs(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	s, found := ourPhone(t)
	s.conf.Agent = &Agent{Name: "the other one", Questions: []string{"How is it?"}}
	came, left := make(chan bool, 1), make(chan bool, 1)
	n, at := oneThat(t, door.Public(s.door.key), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/report" {
			w.Write(bytes.Replace((&blank{}).report(), []byte("{"), []byte(`{"ai":true,`), 1))
			return
		}
		io.ReadAll(r.Body)
		came <- true
		<-r.Context().Done()
		left <- true
	})
	s.remember(mine{Name: n, Label: "Kitchen laptop"})
	found[n] = []string{at}
	for name, leave := range map[string]func(){
		"back": func() { s.back() },
		"far":  func() { s.way = s.way[:1]; s.tendOurs() },
	} {
		s.way = []visit{{page: "home"}, {page: "ours"}, {page: "our", check: n}}
		s.fleet.asked = time.Time{}
		s.tendOurs()
		s.asksAll(t)
		s.press(t, c, "Ask its AI")
		s.press(t, c, "row")
		if s.asking.IsZero() {
			t.Fatal(name, ": it does not ask")
		}
		<-came
		s.tendOurs()
		if s.asking.IsZero() {
			t.Fatal(name, ": it ends while somebody waits")
		}
		if leave(); !s.asking.IsZero() || s.answer != "" || s.asked != "" {
			t.Error(name, ": home cannot be asked")
		}
		select {
		case <-left:
		case <-time.After(5 * time.Second):
			t.Error(name, ": the computer thinks on")
		}
		s.open(visit{page: "ask"})
		s.asked, s.answer, s.by = "a new question", "from home", "the other one"
		(<-s.later())(s)
		if s.answer != "from home" || s.whom != "" || s.badly {
			t.Error(name, ": the late answer stands there: ", s.answer)
		}
		s.back()
		if p := newWords(s, c); s.at().page == "home" && !strings.Contains(p, "has answered") {
			t.Error(name, p)
		}
	}
	// And the row on the first page says nothing about the answer of a computer
	s.way, s.whom, s.asked, s.answer = s.way[:1], n, "x", "an answer"
	if p := newWords(s, c); strings.Contains(p, "has answered") {
		t.Error(p)
	}
}
