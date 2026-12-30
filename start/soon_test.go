// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/door"

	"bytesos/outside"
)

// piece is one word as llama.cpp sends it
func piece(word string) string {
	b, _ := json.Marshal(map[string]any{"object": "chat.completion.chunk", "choices": []any{map[string]any{"index": 0, "finish_reason": nil, "delta": map[string]any{"content": word}}}})
	return "data: " + string(b) + "\n\n"
}

const (
	reads40 = `data: {"choices":[{"finish_reason":null,"index":0,"delta":{"role":"assistant","content":null}}],"prompt_progress":{"total":300,"cache":100,"processed":180,"time_ms":900}}` + "\n\n"
	atEnd   = `data: {"choices":[{"finish_reason":"stop","index":0,"delta":{}}],"timings":{"predicted_n":4}}` + "\n\ndata: [DONE]\n\n"
)

func TestWordByWord(t *testing.T) {
	for name, x := range map[string]struct{ says, want, told, bad string }{
		"fine":        {reads40 + piece("It is") + piece(" old.") + atEnd, "It is old.", "40|It is|It is old.", ""},
		"no DONE":     {piece("Yes") + strings.Split(atEnd, "\n")[0] + "\n\n", "Yes", "Yes", ""},
		"comments":    {": keep\n\nevent: x\n" + piece("Yes") + atEnd, "Yes", "Yes", ""},
		"in one":      {`{"choices":[{"message":{"content":" All at once. "}}]}`, "All at once.", "", ""},
		"broken off":  {piece("It is") + piece(" o"), "It is o… (the answer broke off)", "It is|It is o", ""},
		"nothing":     {reads40 + atEnd, "", "40", "the answer is empty"},
		"not a word":  {"", "", "", "EOF"},
		"an error":    {piece("It") + `data: {"error":{"code":500,"message":"SECRET"}}` + "\n\n", "", "It", "the model could not go on"},
		"nonsense":    {"data: {{{\n\n", "", "", "invalid character"},
		"no numbers":  {`data: {"choices":[],"prompt_progress":{"total":0,"cache":0,"processed":7}}` + "\n\n" + piece("Yes") + atEnd, "Yes", "Yes", ""},
		"too much":    {`data: {"choices":[],"prompt_progress":{"total":9,"cache":0,"processed":700}}` + "\n\n" + piece("Yes") + atEnd, "Yes", "100|Yes", ""},
		"a long line": {"data: " + strings.Repeat("x", mostLine+1), "", "", "token too long"},
	} {
		var told []string
		got, err := answerIn(200, strings.NewReader(x.says), func(said string, read int) {
			if said == "" {
				b, _ := json.Marshal(read)
				said = string(b)
			}
			told = append(told, said)
		})
		if got != x.want || (err == nil) != (x.bad == "") || err != nil && !strings.Contains(err.Error(), x.bad) || strings.Join(told, "|") != x.told {
			t.Errorf("%s: %q %v, told %q", name, got, err, told)
		}
	}
	n := 0
	tell := nowAndThen(time.Hour, func(string, int) { n++ })
	for range 5 {
		tell("x", 1)
	}
	if n != 1 {
		t.Error("it is told each time: ", n)
	}
}

// The words of an old computer stand on the phone while the next ones are still being found
func TestAskTheirsSoon(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	s, found := ourPhone(t)
	goes, asked := make(chan string), make(chan string, 1)
	n, at := oneThat(t, door.Public(s.door.key), func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/report" {
			w.Write(bytes.Replace((&blank{}).report(), []byte("{"), []byte(`{"ai":true,`), 1))
			return
		}
		b, _ := io.ReadAll(r.Body)
		asked <- string(b)
		for a := range goes {
			io.WriteString(w, a)
			w.(http.Flusher).Flush()
		}
	})
	s.remember(mine{Name: n, Label: "Kitchen laptop"})
	found[n] = []string{at}
	s.way = []visit{{page: "home"}, {page: "our", check: n}}
	s.tendOurs()
	s.asksAll(t)
	s.open(visit{page: "ask", check: n})
	s.now = time.Now()
	s.put("How old is it?")
	if b := <-asked; !strings.Contains(b, `"stream":true`) {
		t.Error(b)
	}
	picture := func(name string) {
		if dir := os.Getenv("PICTURES"); dir != "" {
			s.draw(c)
			save(t, c, filepath.Join(dir, name+".png"))
		}
	}
	goes <- reads40
	(<-s.later())(s)
	if p := newWords(s, c); !strings.Contains(p, "Reading, 40 %… ") {
		t.Error(p)
	}
	picture("soon-1")
	time.Sleep(tellEvery + 50*time.Millisecond)
	goes <- piece("**An** office\x1b[31m computer")
	(<-s.later())(s)
	if p := newWords(s, c); !strings.Contains(p, "An office") || !strings.Contains(p, "computer …") || strings.Contains(p, "Reading") || strings.Contains(p, "*") || strings.Contains(p, "\x1b") || strings.Contains(p, "answered by") {
		t.Error(p)
	}
	picture("soon-2")
	goes <- piece(" of 2009.") + atEnd // too soon after the last one to be drawn by itself
	close(goes)
	for !s.asking.IsZero() {
		(<-s.later())(s)
	}
	if p := newWords(s, c); !strings.Contains(p, "computer of 2009.") || strings.Contains(p, "…") || !strings.Contains(p, "answered by Kitchen laptop") || !s.asking.IsZero() {
		t.Error(p)
	}
	// What comes late belongs to nobody
	s.asked, s.asking = "How old is it?", time.Now()
	late := s.listens(0)
	late("the first words", 100)
	(<-s.later())(s)
	if said, _ := s.soFar(); said != "the first words …" {
		t.Error(said)
	}
	s.asking = time.Time{}
	late("late words", 100)
	(<-s.later())(s)
	s.asking = time.Now().Add(time.Second) // the same question once more, or to another computer
	late("late words", 100)
	(<-s.later())(s)
	if said, _ := s.soFar(); said != "" {
		t.Error(said)
	}
	for range 200 { // and nobody waits for a screen that does not come
		late("x", 1)
	}
}

// The phone's own model does the same
func TestOwnModelSoon(t *testing.T) {
	var body string
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		io.WriteString(w, reads40+piece("All")+piece(" is well.")+atEnd)
	}))
	defer h.Close()
	a := &Agent{URL: h.URL, Model: "small"}
	n := 0
	got, err := a.say(context.Background(), map[string]any{}, func(string, int) { n++ }, "role", "text")
	if err != nil || got != "All is well." || n != 3 || !strings.Contains(body, `"stream":true`) || !strings.Contains(body, `"return_progress":true`) {
		t.Error(got, err, n, body)
	}
	if _, err := a.say(context.Background(), map[string]any{}, nil, "role", "text"); err == nil || strings.Contains(body, "stream") {
		t.Error("nobody listens, and it comes in pieces: ", err, body)
	}
	if errors.Is(err, errBroken) {
		t.Error(err)
	}
}

// Upright there is room for all that a model may say, also when it is much
func TestLongAnswerFits(t *testing.T) {
	long := strings.TrimSpace(strings.Repeat("memory ", 59)) + " last."
	for _, way := range []struct {
		name string
		turn int
	}{{"upright", upright}, {"flat", topLeft}} {
		s, _ := ourPhone(t)
		c, err := newCanvas(1440, 2560, way.turn)
		if err != nil {
			t.Fatal(err)
		}
		s.way = []visit{{page: "home"}, {page: "ask"}}
		s.asked, s.answer, s.by = "What is in it?", long, "the model at home"
		s.conf.Outside = &outside.Model{Name: "Some company"}
		if p := newWords(s, c); !strings.Contains(p, "last.") {
			t.Error(way.name, ": it is cut: ", p)
		}
	}
}

func TestCutInsideALine(t *testing.T) {
	got, err := wordByWord(strings.NewReader(piece("It has")+piece(" two disks")+`data: {"choices":[{"del`), func(string, int) {})
	if err != nil || !strings.HasPrefix(got, "It has two disks…") {
		t.Error(got, err)
	}
	if got, err := wordByWord(strings.NewReader(`data: {"choices":[{"del`), func(string, int) {}); err == nil {
		t.Error("that is no answer: ", got)
	}
}

// Whoever brings an answer can go as soon as nobody wants more of it, also when it would never end
func TestAnswerForNobody(t *testing.T) {
	was := waitsFor
	waitsFor = 300 * time.Millisecond
	defer func() { waitsFor = was }()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	answers := make(chan *http.Response, 1)
	go serve(l, make(chan told), make(chan Order), answers)
	bring := func() (func(string), chan time.Duration) {
		from, to := io.Pipe()
		t.Cleanup(func() { to.Close() })
		ended, began := make(chan time.Duration, 1), time.Now()
		go func() {
			r, _ := http.NewRequest("PUT", "http://"+l.Addr().String()+"/answer?status=200", from)
			if a, err := http.DefaultClient.Do(r); err == nil {
				a.Body.Close()
			}
			ended <- time.Since(began)
		}()
		return func(s string) { io.WriteString(to, s) }, ended
	}
	soonGone := func(what string, ended chan time.Duration) {
		t.Helper()
		select {
		case <-ended:
		case <-time.After(5 * time.Second):
			t.Error(what)
		}
	}
	_, ended := bring()
	soonGone("nobody reads it, and it stays", ended)
	<-answers
	say, ended := bring()
	a := <-answers
	go say(piece("All is well.") + atEnd)
	if got, err := wordByWord(a.Body, func(string, int) {}); got != "All is well." || err != nil {
		t.Error(got, err)
	}
	a.Body.Close() // the last word was there, the rest never ends
	soonGone("the answer was complete, and it stays", ended)
}
