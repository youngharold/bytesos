// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bytesos/outside"
)

func withOutside(s *Screen) *Screen {
	s.conf.Outside, s.outgoing = &outside.Model{Company: "openrouter"}, make(chan string, 1)
	if err := s.conf.Outside.Ready(); err != nil {
		panic(err)
	}
	s.asked, s.answer, s.by = "What should I look at first?", "I do not know that.", "this device"
	s.open(visit{page: "ask"})
	return s
}

// Nothing leaves without a yes, and what leaves is what was on the screen.
func TestLetter(t *testing.T) {
	for _, turned := range []int{topLeft, upright} {
		s := withOutside(sample(true))
		c, _ := newCanvas(1440, 2560, turned)
		touch := func(say string) bool {
			s.draw(c)
			for _, p := range s.places {
				if p.say == say {
					s.hold(p.x+p.w/2, p.y+p.h/2)
					s.draw(c)
					s.release(p.x+p.w/2, p.y+p.h/2)
					return true
				}
			}
			return false
		}
		s.write()
		s.house = nil // the house changes in the meantime
		seen := map[string]bool{}
		for n := 0; !touch("Send it"); n++ {
			if len(s.outgoing) > 0 || n > 20 {
				t.Fatal("it cannot be sent, or was sent without a yes")
			}
			s.draw(c)
			turned := false
			for _, p := range s.places {
				if strings.HasSuffix(p.say, "›") {
					seen[p.say] = true
					p.do(s)
					turned = true
					break
				}
			}
			if !turned {
				t.Fatal("there is neither the last page nor another one")
			}
		}
		text := <-s.outgoing
		if text != s.letter.text() || !strings.Contains(text, s.asked) || !strings.Contains(text, "2 of 37 have a problem") {
			t.Error(text)
		}
		if s.at().page != "ask" || s.asking.IsZero() || !s.far {
			t.Error("it does not wait for the answer")
		}
	}
}

func TestLetterWithoutFacts(t *testing.T) {
	s := withOutside(sample(true))
	s.write()
	c, _ := newCanvas(1440, 2560, topLeft)
	s.draw(c)
	for _, p := range s.places {
		if p.say == "Only the question" {
			p.do(s)
		}
	}
	if text := s.letter.text(); strings.Contains(text, "37") || strings.Contains(text, "battery") || !strings.Contains(text, s.asked) {
		t.Error(text)
	}
	// Turning back does not send anything
	s.back()
	if len(s.outgoing) != 0 || s.at().page != "ask" {
		t.Error("sent")
	}
}

// A device without any model of its own shows the letter at once.
func TestOnlyOutside(t *testing.T) {
	s := withOutside(sample(false))
	s.conf.Agent = nil
	s.asked, s.answer = "", ""
	s.put("What happened lately?")
	if s.at().page != "send" || len(s.question) != 0 || len(s.outgoing) != 0 || s.letter.question != "What happened lately?" {
		t.Errorf("%+v", s.at())
	}
	c, _ := newCanvas(1440, 2560, topLeft)
	for range 3 {
		s.draw(c)
		s.back()
	}
}

func TestSend(t *testing.T) {
	var got string
	status := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Messages []struct{ Role, Content string }
		}
		json.NewDecoder(r.Body).Decode(&b)
		if len(b.Messages) == 1 {
			got = b.Messages[0].Content
		}
		w.WriteHeader(status)
		w.Write([]byte(`{"choices":[{"message":{"content":"Because."}}]}`))
	}))
	defer srv.Close()
	key := filepath.Join(t.TempDir(), "key")
	os.WriteFile(key, []byte("sk-test-0123456789"), 0o600)
	file := filepath.Join(t.TempDir(), "start.json")
	b, _ := json.Marshal(map[string]any{"outside": map[string]string{"url": srv.URL + "/v1", "model": "m", "name": "Far away", "key": key}})
	os.WriteFile(file, b, 0o600)
	c, err := readConfig(file)
	if err != nil || c.who() != "Far away" {
		t.Fatal(err)
	}
	if a := c.send("Why?"); a.text != "Because." || a.err != nil || a.by != "Far away" || got != "Why?" {
		t.Error(a, got)
	}
	status = 401
	if a := c.send("Why?"); a.err != outside.BadKey || a.text != "" {
		t.Error(a)
	}
	b, _ = json.Marshal(map[string]any{"outside": map[string]string{"url": "http://example.org/v1", "model": "m"}})
	os.WriteFile(file, b, 0o600)
	if _, err := readConfig(file); err == nil {
		t.Error("a line that everybody can read is accepted")
	}
}
