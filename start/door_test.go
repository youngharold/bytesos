package main

import (
	"crypto/ed25519"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/door"
)

func TestWayHome(t *testing.T) {
	load := func(n string) ed25519.PrivateKey {
		k, err := door.Load(filepath.Join(t.TempDir(), n))
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	home, thief := load("home"), load("thief")
	if w, err := newWay(t.TempDir(), ""); w != nil || err != nil {
		t.Error("a door without a home")
	}
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "data/learned"), 0o755)
	w, err := newWay(root, door.Name(door.Public(home)))
	if err != nil {
		t.Fatal(err)
	}
	// a computer on the "cable"
	var asked []string
	computer := func(key ed25519.PrivateKey) (string, func()) {
		conf, _ := door.Config(key, door.Known(door.Name(door.Public(w.key))))
		l, err := net.Listen("tcp6", "[::1]:0")
		if err != nil {
			t.Skip("no IPv6 here")
		}
		s := &http.Server{TLSConfig: conf, Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/hello" {
				b, _ := io.ReadAll(r.Body)
				asked = append(asked, r.Method+" "+r.URL.String()+" "+string(b))
			}
			io.WriteString(rw, "BytesOS\n")
		})}
		go s.ServeTLS(l, "", "")
		return l.Addr().String(), func() { s.Close() }
	}
	one := load("computer")
	at, end := computer(one)
	if err := w.open("127.0.0.1:0", ""); err == nil {
		t.Fatal("open before anybody has seen a code")
	}
	if err := w.knock(at); err != nil {
		t.Fatal(err)
	}
	code, open := w.state()
	if open || code != door.Code(door.Public(one), door.Public(w.key)) {
		t.Errorf("code %q, open %v", code, open)
	}
	if err := w.open("127.0.0.1:0", code+"0"); err == nil {
		t.Error("open with the code of another computer")
	}
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	here := free.Addr().String()
	free.Close()
	if err := w.open(here, code); err != nil {
		t.Fatal(err)
	}
	ask := func(key ed25519.PrivateKey, method, what, body string) (int, string) {
		conf, _ := door.Config(key, door.Known(door.Name(door.Public(w.key))))
		c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: conf}}
		r, _ := http.NewRequest(method, "https://"+here+what, strings.NewReader(body))
		res, err := c.Do(r)
		if err != nil {
			return 0, err.Error()
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if c, b := ask(home, "GET", "/file?path=/proc/cpuinfo", ""); c != 200 || b != "BytesOS\n" {
		t.Errorf("home: %d %s", c, b)
	}
	if c, _ := ask(home, "PUT", "/system?kernel=1", "xyz"); c != 200 {
		t.Error("no new system: ", c)
	}
	if len(asked) != 2 || asked[0] != "GET /file?path=/proc/cpuinfo " || asked[1] != "PUT /system?kernel=1 xyz" {
		t.Errorf("%q", asked)
	}
	for _, no := range [][2]string{{"GET", "/"}, {"POST", "/file"}, {"GET", "/system"}, {"DELETE", "/report"}, {"GET", "/file/../x"}} {
		if c, _ := ask(home, no[0], no[1], ""); c == 200 {
			t.Errorf("%v went through", no)
		}
	}
	if c, b := ask(thief, "GET", "/report", ""); c != 0 {
		t.Errorf("a stranger came in: %d %s", c, b)
	}
	if n, err := tls.Dial("tcp4", here, &tls.Config{InsecureSkipVerify: true}); err == nil {
		n.SetDeadline(time.Now().Add(3 * time.Second))
		io.WriteString(n, "GET /report HTTP/1.0\r\n\r\n")
		if b, _ := io.ReadAll(n); len(b) > 0 {
			t.Errorf("somebody without a key hears %q", b)
		}
		n.Close()
	}
	if len(asked) != 2 {
		t.Errorf("reached the computer: %q", asked)
	}
	// The same computer again: the door stays open. Another one: it closes.
	if err := w.knock(at); err != nil {
		t.Error(err)
	}
	if _, open := w.state(); !open {
		t.Error("closed although it is the same computer")
	}
	end()
	at2, end2 := computer(load("another"))
	defer end2()
	if err := w.knock(at2); err != nil {
		t.Fatal(err)
	}
	if c2, open := w.state(); open || c2 == code {
		t.Error("the yes for one computer counts for the next: ", c2)
	}
	if c, _ := ask(home, "GET", "/report", ""); c != 0 {
		t.Error("the closed door answers")
	}
	w.forget()
	if c, open := w.state(); c != "" || open {
		t.Error("it did not forget")
	}
	b, _ := os.ReadFile(w.record)
	for _, want := range []string{"the door is open", "home read /proc/cpuinfo", "home started another BytesOS", "the door is closed"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%q is not in the record:\n%s", want, b)
		}
	}
}
