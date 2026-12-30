// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The model at home first, the own one only when that does not answer.
func TestLadder(t *testing.T) {
	var asked string
	own := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" {
			return
		}
		b := struct {
			Messages []struct{ Content string }
			Max      int             `json:"max_tokens"`
			Kwargs   map[string]bool `json:"chat_template_kwargs"`
		}{}
		json.NewDecoder(r.Body).Decode(&b)
		if v, ok := b.Kwargs["enable_thinking"]; !ok || v || b.Max > 200 || len(b.Messages) != 2 {
			t.Errorf("%+v", b)
			return
		}
		asked = b.Messages[1].Content
		fmt.Fprint(w, `{"choices":[{"message":{"content":"small"}}]}`)
	}))
	defer own.Close()
	works := true
	home := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !works {
			http.Error(w, "no", 503)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"large"}}]}`)
	}))
	defer home.Close()
	program := filepath.Join(t.TempDir(), "own-model")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &OwnModel{Agent: Agent{URL: own.URL + "/v1", Name: "this phone"}, Program: program}
	defer m.stop()
	c := &Config{Agent: &Agent{URL: home.URL + "/v1", Name: "the desk computer"}, Own: m}
	s := sample(true)
	if r := c.answer("Well?", s.house, s.own, nil, func(string, int) {}); r.text != "large" || r.by != "the desk computer" || r.err != nil || m.cmd != nil {
		t.Error(r, m.cmd)
	}
	works = false
	if r := c.answer("Well?", s.house, s.own, s.can(), func(string, int) {}); r.text != "small" || r.by != "this phone" || r.err != nil || r.can != nil || m.cmd == nil {
		t.Error(r, m.cmd)
	}
	if len(asked) > 1500 || !strings.Contains(asked, "The question: Well?") || !strings.Contains(asked, "things are checked") {
		t.Errorf("%d: %s", len(asked), asked)
	}
	m.stop()
	for i := 0; ; i++ {
		m.mu.Lock()
		gone := m.cmd == nil
		m.mu.Unlock()
		if gone {
			break
		}
		if i > 100 {
			t.Fatal("it goes on running")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := os.WriteFile(program, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	own.Close()
	if r := c.answer("Well?", nil, s.own, nil, func(string, int) {}); r.err == nil {
		t.Error("an answer from nobody")
	}
	if (&Config{Own: m}).asks() != &m.Agent || (&Config{}).asks() != nil {
		t.Error("wrong questions")
	}
}

// A question in the moment in which the five minutes end.
func TestAskedAgain(t *testing.T) {
	var answers atomic.Bool
	own := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !answers.Load() {
			w.WriteHeader(503)
		}
	}))
	defer own.Close()
	program := filepath.Join(t.TempDir(), "own-model")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nexec sleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := &OwnModel{Agent: Agent{URL: own.URL + "/v1"}, Program: program}
	defer m.stop()
	if err := m.start(); err != nil {
		t.Fatal(err)
	}
	first := m.cmd
	m.tired()
	time.Sleep(100 * time.Millisecond)
	m.mu.Lock()
	if m.cmd != first {
		t.Error("ended although somebody has just asked")
	}
	m.mu.Unlock()
	m.stop() // it is about to end, and the next question comes
	time.AfterFunc(900*time.Millisecond, func() { answers.Store(true) })
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	if err := m.wake(ctx); err != nil {
		t.Error(err)
	}
	m.mu.Lock()
	if m.cmd == nil || m.cmd == first {
		t.Error("not started again")
	}
	m.until = time.Now()
	m.mu.Unlock()
	m.tired()
	for i := 0; i < 100; i++ {
		m.mu.Lock()
		gone := m.cmd == nil
		m.mu.Unlock()
		if gone {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("it goes on running")
}

func TestWorstFirst(t *testing.T) {
	h := &House{Summary: "1 of 6 has a problem"}
	rows := []Row{{Name: "a", State: "new"}, {Name: "b", State: "slow"}, {Name: "c", State: "cert"}, {Name: "d", State: "slow"}, {Name: "e", State: "ok"}, {Name: "f", State: "down"}}
	h.Groups = []Group{{Name: "Websites", Rows: rows}}
	s := h.short()
	if !strings.Contains(s, "Not in order: f: down") || strings.Contains(s, "a: new") || strings.Contains(s, "d: slow") || !strings.Contains(s, "6 things") {
		t.Error(s)
	}
}
