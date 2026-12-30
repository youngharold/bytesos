// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Each word of an answer goes on at once, over the door and to the screen of this computer
func TestAskWordByWord(t *testing.T) {
	s, h := shopOf(t, func(string, io.Writer) (func() error, func(), error) { return runs() })
	dir := filepath.Join(s.dir, "ai")
	os.MkdirAll(filepath.Join(dir, "talk"), 0o700)
	l, err := net.Listen("unix", filepath.Join(dir, "talk", "door.sock"))
	if err != nil {
		t.Fatal(err)
	}
	goes, came, left := make(chan string), make(chan string, 9), make(chan bool, 9)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		came <- string(b)
		for {
			select {
			case a := <-goes:
				if a == "" {
					return
				}
				io.WriteString(w, a)
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				left <- true
				return
			}
		}
	})}
	go server.Serve(l)
	defer server.Close()
	s.mu.Lock()
	s.all[aiName] = &work{in: inside{Dir: dir}}
	s.mu.Unlock()
	const q = `{"stream":true,"messages":[{"role":"user","content":"1"}]}`
	read := func(r io.Reader, want string) {
		t.Helper()
		b := make([]byte, 99)
		if n, err := io.ReadAtLeast(r, b, len(want)); string(b[:n]) != want {
			t.Errorf("%q %v", b[:n], err)
		}
	}
	go func() { goes <- "one " }()
	a, err := http.Post(h.URL+"/ask", "", strings.NewReader(q))
	if err != nil {
		t.Fatal(err)
	}
	if b := <-came; !strings.Contains(b, `"stream":true`) || !strings.Contains(b, `"return_progress":true`) {
		t.Error(b)
	}
	read(a.Body, "one ")
	goes <- "two"
	read(a.Body, "two")
	a.Body.Close() // nobody listens any more, so the model stops too
	select {
	case <-left:
	case <-time.After(5 * time.Second):
		t.Error("it goes on for nobody")
	}

	// The same for the start screen, which asks again as soon as it has heard the end
	d, err := os.MkdirTemp("/tmp", "say")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(d)
	sl, err := net.Listen("unix", d+"/s")
	if err != nil {
		t.Fatal(err)
	}
	orders, heard := make(chan string, 9), make(chan string, 9)
	first := make(chan bool, 9)
	go http.Serve(sl, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/order" {
			select {
			case o := <-orders:
				io.WriteString(w, o)
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
			return
		}
		b := make([]byte, 99)
		n, _ := io.ReadAtLeast(r.Body, b, 1)
		first <- true
		rest, _ := io.ReadAll(r.Body)
		heard <- r.URL.RawQuery + " " + string(b[:n]) + string(rest)
	}))
	f := new(face)
	f.shop.Store(s)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go f.orders(ctx, &http.Client{Transport: &http.Transport{DialContext: func(context.Context, string, string) (net.Conn, error) { return net.Dial("unix", d+"/s") }}}, nil)
	order, _ := json.Marshal(map[string]any{"do": "ask", "body": []byte(q)})
	for range 5 {
		orders <- string(order)
		<-came
		goes <- "one "
		<-first // it has this word while the model looks for the next one
		goes <- "two"
		goes <- ""
		if got := <-heard; got != "status=200 one two" {
			t.Error(got)
		}
	}
}
