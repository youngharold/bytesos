package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPutWork(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "prog"), []byte("program"), 0o755)
	os.WriteFile(filepath.Join(dir, "big"), []byte("weights"), 0o644)
	job := []byte(`{"files":{"p":"prog","m":"` + filepath.Join(dir, "big") + `"},"run":["p","-x"],"memory_mb":9,"percent":5}`)
	sum := func(s string) string { a := sha256.Sum256([]byte(s)); return hex.EncodeToString(a[:]) }
	var sent []string
	var got map[string]any
	ask := func(method, what string, body io.Reader, size int64, w io.Writer) error {
		switch {
		case method == "GET" && what == "/part?sum="+sum("weights"):
			return nil // it has this one
		case method == "GET":
			return errors.New("not here")
		case strings.HasPrefix(what, "/part"):
			b, _ := io.ReadAll(body)
			if what != "/part?sum="+sum(string(b)) || int(size) != len(b) {
				t.Error(what, size, len(b))
			}
			sent = append(sent, string(b))
		case what == "/work?name=n+a%26b":
			return json.NewDecoder(body).Decode(&got)
		default:
			t.Error(method, what)
		}
		return nil
	}
	if err := putWork(ask, "n a&b", job, dir, io.Discard); err != nil {
		t.Fatal(err)
	}
	if f := got["files"].(map[string]any); fmt.Sprint(sent) != "[program]" || f["p"] != sum("program") || f["m"] != sum("weights") {
		t.Fatal(sent, got)
	}
	if putWork(ask, "x", []byte(`{"files":{"p":"prog"},"run":["p"],"memory_mb":9,"percent":5,"user":"root"}`), dir, io.Discard) == nil {
		t.Fatal("a word that nobody knows")
	}
}

type through func(*http.Request) (*http.Response, error)

func (f through) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOpenWork(t *testing.T) {
	for _, bad := range []string{"0.0.0.0:0", "192.0.2.1:80", ":8091", "name:80", "127.0.0.1"} {
		if openWork(nil, "a", bad, io.Discard) == nil {
			t.Fatal("open to others:", bad)
		}
	}
	r, w := io.Pipe()
	go openWork(through(func(q *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(q.Body)
		if q.Header.Get("Cookie") != "" {
			t.Error("it gets the cookies of others")
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Set-Cookie": {"a=b"}}, Body: io.NopCloser(strings.NewReader(q.URL.String() + " " + string(b)))}, nil
	}), "a", "127.0.0.1:0", w)
	var at string
	b := make([]byte, 200)
	n, _ := r.Read(b)
	fmt.Sscanf(string(b[:n]), "a answers at %s", &at)
	page := ""
	ask := func(host, origin string) (int, string) {
		q, _ := http.NewRequest("POST", at+"/v1/x?y=1", strings.NewReader("hi"))
		if host != "" {
			q.Host = host
		}
		if origin != "" {
			q.Header.Set("Origin", origin)
		}
		if page != "" {
			q.Header.Set("Sec-Fetch-Site", page)
		}
		q.Header.Set("Cookie", "secret=1")
		c := http.Client{Timeout: 5 * time.Second}
		p, err := c.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Body.Close()
		b, _ := io.ReadAll(p.Body)
		return p.StatusCode, string(b)
	}
	if c, b := ask("", ""); c != 200 || b != "https://plug/talk/a/v1/x?y=1 hi" {
		t.Fatal(c, b)
	}
	for _, bad := range [][2]string{{"evil.example", ""}, {"evil.example:80", ""}, {"", "http://evil.example"}, {"", "null"}} {
		if c, _ := ask(bad[0], bad[1]); c != 403 {
			t.Error("a web page got in", bad)
		}
	}
	mine := "a.localhost" + at[strings.LastIndex(at, ":"):]
	for how, want := range map[string]int{"none": 200, "same-origin": 200, "cross-site": 403, "same-site": 403} {
		page = how // a picture or a link on another page has no Origin
		if c, _ := ask(mine, ""); c != want {
			t.Error(how, c)
		}
		if c, _ := ask("", ""); c != 403 {
			t.Error("a page of 127.0.0.1 can read the cookies of others there", how, c)
		}
	}
	page = "same-origin"
	if c, _ := ask(mine, "http://"+mine); c != 200 {
		t.Error("the program's own page cannot ask it", c)
	}
	if c, _ := ask(strings.Replace(mine, "a.", "b.", 1), ""); c != 403 {
		t.Error("the name of another program", c)
	}
}
