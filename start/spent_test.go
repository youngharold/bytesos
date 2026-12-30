package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/energy"
)

// The phone counts what its own model takes, and only that
func TestSpentByOwn(t *testing.T) {
	was := energy.Every
	energy.Every = 20 * time.Millisecond
	defer func() { energy.Every = was }()
	root := t.TempDir()
	put := func(name, v string) {
		f := filepath.Join(root, "sys/class/power_supply", name)
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f+"~", []byte(v+"\n"), 0o644)
		os.Rename(f+"~", f)
	}
	put("battery/type", "Battery")
	put("battery/voltage_now", "4000000")
	put("battery/current_now", "-400000")
	put("charger/online", "0")
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" { // is it awake?
			return
		}
		for i := range 20 {
			put("battery/current_now", fmt.Sprint(-9_000_000-i*1000)) // about 36 watts
			time.Sleep(20 * time.Millisecond)
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"All is well."}}]}`)
	}))
	defer model.Close()
	program := filepath.Join(t.TempDir(), "model")
	os.WriteFile(program, []byte("#!/bin/sh\nexec sleep 20\n"), 0o755)
	own := &OwnModel{Agent: Agent{Name: "my small AI", URL: model.URL + "/v1"}, Program: program}
	defer own.stop()
	ask := func(c *Config) reply {
		return c.answer("Is everything all right?", nil, readOwn(root), nil, nil)
	}
	r := ask(&Config{Own: own})
	if r.err != nil || !strings.HasPrefix(r.spent, "This device took about 1") || !strings.Contains(r.spent, " joules for it") {
		t.Errorf("%+v", r)
	}
	if r := ask(&Config{Agent: &Agent{Name: "home", URL: model.URL}}); r.err != nil || r.spent != "" {
		t.Errorf("the one at home: %+v", r)
	}
	put("charger/online", "1") // the cable supplies it as well
	if r := ask(&Config{Own: own}); r.err != nil || r.spent != "" {
		t.Errorf("with the cable: %+v", r)
	}
}

func TestSpentPage(t *testing.T) {
	c, _ := newCanvas(1440, 2560, topLeft)
	tall, _ := newCanvas(1440, 2560, upright)
	line := "This device took about 210 joules for it, as much as a 10-watt lamp in 21 seconds."
	for _, words := range []string{"Everything is all right.", strings.Repeat("Everything is all right in this house. ", 90)} {
		s := sample(false)
		s.way = []visit{{page: "home"}, {page: "ask"}}
		s.asked, s.answer, s.by, s.spent = "Is everything all right?", words, "my small AI", line
		for i, cv := range []*canvas{c, tall} {
			lines, answer, last := 0, 0, 0
			cv.heard = func(t string, _, y int) {
				switch {
				case strings.Contains(t, "joules") || strings.Contains(t, "seconds."):
					if lines++; y <= last || y > cv.h-200 {
						panic("in the way: " + t)
					}
				case strings.Contains(t, "Everything is"):
					answer, last = answer+1, y
				}
			}
			s.draw(cv)
			cv.heard = nil
			if long := len(words) > 100; answer == 0 || lines != pick(i == 1 && !long, 2, 1) {
				t.Errorf("%d letters, canvas %d: %d lines of the answer, %d of this", len(words), i, answer, lines)
			}
		}
		if len(words) < 100 {
			picture(t, s, c, "spent")
		} else {
			picture(t, s, c, "spent-long")
		}
		s.spent = ""
		if strings.Contains(newWords(s, c), "joules") {
			t.Error("it is not known, and stands there")
		}
		s.spent, s.badly = line, true
		if strings.Contains(newWords(s, c), "joules") {
			t.Error("there was no answer")
		}
	}
}

// On a computer the first program has counted it, and says so a moment after the answer
func TestSpentOnComputer(t *testing.T) {
	s := pcScreen("ask")
	c, _ := newCanvas(2560, 1440, upright)
	s.asked, s.answer, s.by = "Is everything all right?", "Yes.", "this computer"
	if strings.Contains(newWords(s, c), "joules") {
		t.Error("nobody has said it yet")
	}
	if err := json.Unmarshal([]byte(`{"spent":"The processor took about 900 joules for it, as much as a 10-watt lamp in 1.5 minutes."}`), &s.pc.look); err != nil {
		t.Fatal(err)
	}
	if w := newWords(s, c); !strings.Contains(w, "The processor took about 900 joules for it, as much as a 10-watt lamp in 1.5 minutes.") {
		t.Error(w)
	}
	s.asking = s.now
	if strings.Contains(newWords(s, c), "joules") {
		t.Error("the next question is not answered yet")
	}
}
