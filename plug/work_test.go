package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// a workshop whose programs only pretend
func shopOf(t *testing.T, begin func(name string, says io.Writer) (func() error, func(), error)) (*workshop, *httptest.Server) {
	dir, err := os.MkdirTemp("/tmp", "work") // the way to a socket must be short
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	s := &workshop{dir: dir, all: map[string]*work{}, free: func() int { return 1000 },
		used: func(string) (int, float64) { return 7, 1.5 },
		dial: func(ctx context.Context, socket string) (net.Conn, error) {
			if i, err := os.Lstat(socket); err != nil || i.Mode().Type() != os.ModeSocket {
				return nil, errors.New("it does not listen yet")
			}
			return new(net.Dialer).DialContext(ctx, "unix", socket)
		}}
	s.begin = func(name string, _ Job, in inside, says io.Writer) (func() error, func(), error) {
		os.RemoveAll(filepath.Join(in.Dir, "talk"))
		os.MkdirAll(filepath.Join(in.Dir, "talk"), 0o700)
		if in.open != nil {
			if err := in.open(filepath.Join(in.Dir, "talk"), in.User); err != nil {
				return nil, nil, err
			}
		}
		return begin(name, says)
	}
	mux := http.NewServeMux()
	s.handle(mux, new(sync.Mutex))
	h := httptest.NewServer(mux)
	t.Cleanup(h.Close)
	return s, h
}

func send(t *testing.T, method, url, body string) (int, string) {
	t.Helper()
	q, _ := http.NewRequest(method, url, strings.NewReader(body))
	r, err := http.DefaultClient.Do(q)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func runs() (func() error, func(), error) {
	over, once := make(chan bool), sync.Once{}
	return func() error { <-over; return nil }, func() { once.Do(func() { close(over) }) }, nil
}

func TestWork(t *testing.T) {
	s, h := shopOf(t, func(_ string, says io.Writer) (func() error, func(), error) {
		fmt.Fprint(says, "hello\x1b[31m\n")
		return runs()
	})
	sum := func(x string) string { a := sha256.Sum256([]byte(x)); return hex.EncodeToString(a[:]) }
	p := sum("program")
	job := func(more string) string {
		return `{"files":{"prog":"` + p + `"},"run":["prog"],"memory_mb":100,"percent":50` + more + `}`
	}
	if c, b := send(t, "PUT", h.URL+"/work?name=a", job("")); c != 400 || !strings.Contains(b, "not here yet") {
		t.Fatal("a program without its file", c, b)
	}
	if c, b := send(t, "PUT", h.URL+"/part?sum="+p, "progrem"); c != 400 || !strings.Contains(b, "damaged") {
		t.Fatal("a damaged part", c, b)
	}
	if l, _ := os.ReadDir(filepath.Join(s.dir, "parts")); len(l) != 0 {
		t.Fatal("it is kept", l)
	}
	for _, bad := range []string{"", "../x", strings.ToUpper(p), p + "0"} {
		if c, _ := send(t, "PUT", h.URL+"/part?sum="+bad, "program"); c != 400 {
			t.Fatal("a sum that is none", bad)
		}
	}
	for range 2 {
		if c, b := send(t, "PUT", h.URL+"/part?sum="+p, "program"); c != 200 {
			t.Fatal(c, b)
		}
	}
	for name, body := range map[string]string{
		"a word more": job(`,"root":true`), "no program": `{"files":{"prog":"` + p + `"},"run":["sh"],"memory_mb":100,"percent":50}`,
		"a way out": `{"files":{"prog":"` + p + `","../../init":"` + p + `"},"run":["prog"],"memory_mb":100,"percent":50}`,
		"a dot":     `{"files":{"prog":"` + p + `","..":"` + p + `"},"run":["prog"],"memory_mb":100,"percent":50}`,
		"no limit":  `{"files":{"prog":"` + p + `"},"run":["prog"],"percent":50}`, "too much": strings.Replace(job(""), "100", "900", 1),
		"200 percent": strings.Replace(job(""), "50", "200", 1), "a zero": strings.Replace(job(""), `["prog"]`, `["prog","a\u0000b"]`, 1),
	} {
		if c, _ := send(t, "PUT", h.URL+"/work?name=a", body); c != 400 {
			t.Error("taken:", name)
		}
	}
	for _, bad := range []string{"", "..", "a/b", "A", "parts/x", strings.Repeat("a", 40)} {
		if c, _ := send(t, "PUT", h.URL+"/work?name="+bad, job("")); c != 400 {
			t.Error("a name that is none:", bad)
		}
	}
	if c, b := send(t, "PUT", h.URL+"/work?name=a", job("")); c != 200 {
		t.Fatal(c, b)
	}
	if c, b := send(t, "PUT", h.URL+"/work?name=a", job("")); c != 400 || !strings.Contains(b, "already") {
		t.Fatal("twice", c, b)
	}
	if n := s.names(); len(n) != 1 || n[0] != "a" {
		t.Fatal(n)
	}
	if _, b := send(t, "GET", h.URL+"/work?name=a", ""); !strings.Contains(b, `"runs":true,"ready":false`) || !strings.Contains(b, `"says":"hello[31m\n"`) || !strings.Contains(b, `"memory_mb":7`) {
		t.Fatal(b)
	}
	if c, b := send(t, "GET", h.URL+"/talk/a/x", ""); c != 502 || !strings.Contains(b, "does not listen") {
		t.Fatal(c, b)
	}
	// A link where its socket should be leads nowhere
	secret, err := net.Listen("unix", filepath.Join(s.dir, "s"))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := secret.Accept()
			if err != nil {
				return
			}
			q, err := http.ReadRequest(bufio.NewReader(c))
			if err == nil {
				status, _, _ := strings.Cut(q.URL.Path[1:], "/")
				if status != "099" && status != "999" {
					status = "200"
				}
				fmt.Fprintf(c, "HTTP/1.1 %s X\r\nConnection: close\r\n\r\nsecret %s", status, q.URL.Path)
			}
			c.Close()
		}
	}()
	d := filepath.Join(s.dir, "rooms", "a", "talk", "door.sock")
	os.Symlink(filepath.Join(s.dir, "s"), d)
	if c, b := send(t, "GET", h.URL+"/talk/a/x", ""); c != 502 {
		t.Fatal(c, b)
	}
	os.Remove(d)
	if err := os.Rename(filepath.Join(s.dir, "s"), d); err != nil {
		t.Fatal(err)
	}
	if c, b := send(t, "GET", h.URL+"/talk/a/x/y", ""); c != 200 || b != "secret /x/y" {
		t.Fatal(c, b)
	}
	if c, _ := send(t, "GET", h.URL+"/talk/b/x", ""); c != 404 {
		t.Fatal(c)
	}
	for _, x := range []string{"/099", "/999"} { // an answer that is none
		if c, _ := send(t, "GET", h.URL+"/talk/a"+x, ""); c != 502 {
			t.Fatal(x, c)
		}
	}
	// What was promised to this one cannot be promised again: 100 MB, it uses 7
	if c, b := send(t, "PUT", h.URL+"/work?name=b", strings.Replace(job(""), "100", "750", 1)); c != 400 || !strings.Contains(b, "there are 747 to give") {
		t.Fatal(c, b)
	}
	// The name of the store is only a name
	if c, b := send(t, "PUT", h.URL+"/work?name=parts", job("")); c != 200 {
		t.Fatal(c, b)
	}
	if c, b := send(t, "DELETE", h.URL+"/work?name=parts", ""); c != 200 || !s.has(p) {
		t.Fatal(c, b, "the parts are gone")
	}
	if c, b := send(t, "DELETE", h.URL+"/work?name=a", ""); c != 200 {
		t.Fatal(c, b)
	}
	if _, b := send(t, "GET", h.URL+"/work", ""); b != "[]\n" {
		t.Fatal(b)
	}
	if _, err := os.Stat(filepath.Join(s.dir, "rooms", "a")); err == nil {
		t.Fatal("its folder is still there")
	}
}

func TestWorkEndsAndBeginsAgain(t *testing.T) {
	var n atomic.Int32
	s, _ := shopOf(t, func(name string, _ io.Writer) (func() error, func(), error) {
		if name == "never" {
			return nil, nil, errors.New("no")
		}
		if n.Add(1) == 1 {
			return func() error { return errors.New("exit status 3") }, func() {}, nil
		}
		return runs()
	})
	sum := strings.Repeat("a", 64)
	os.MkdirAll(filepath.Join(s.dir, "parts"), 0o755)
	os.WriteFile(filepath.Join(s.dir, "parts", sum), nil, 0o555)
	j := Job{Files: map[string]string{"p": sum}, Run: []string{"p"}, MemoryMB: 10, Percent: 10, Again: true}
	if err := s.start("never", j); err == nil || len(s.list(false)) != 0 {
		t.Fatal(err, s.list(false))
	}
	if err := s.start("a", j); err != nil {
		t.Fatal(err)
	}
	for i := 0; ; i++ {
		if w := s.list(false)[0]; w.Runs && w.Starts == 2 {
			if w.Ended != "exit status 3" {
				t.Fatal(w)
			}
			break
		}
		if i > 300 {
			t.Fatal("it does not begin again")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// Whoever uses a part keeps it, the others go after an hour
	old := time.Now().Add(-2 * time.Hour)
	other := filepath.Join(s.dir, "parts", strings.Repeat("b", 64))
	os.WriteFile(other, nil, 0o555)
	os.Chtimes(other, old, old)
	os.Chtimes(filepath.Join(s.dir, "parts", sum), old, old)
	asked := strings.Repeat("c", 64) // home has just heard that it is here
	os.WriteFile(filepath.Join(s.dir, "parts", asked), nil, 0o555)
	os.Chtimes(filepath.Join(s.dir, "parts", asked), old, old)
	if !s.has(asked) || s.has(strings.Repeat("d", 64)) || s.has("../parts/"+asked) {
		t.Fatal("what is here?")
	}
	s.tidy()
	if l, _ := os.ReadDir(filepath.Join(s.dir, "parts")); len(l) != 2 || l[0].Name() != sum || l[1].Name() != asked {
		t.Fatal(l)
	}
	if err := s.end("a"); err != nil || s.end("a") == nil {
		t.Fatal(err)
	}
}

func TestTail(t *testing.T) {
	var x tail
	for i := range 5000 {
		fmt.Fprintf(&x, "%06d\n", i)
	}
	x.Write(bytes.Repeat([]byte("z"), 3*mostSays))
	x.Write([]byte("end"))
	if s := x.String(); len(s) != mostSays || !strings.HasSuffix(s, "zend") {
		t.Fatal(len(s))
	}
}

// Memory that somebody will still use cannot be given to another one
func TestPromisedOnce(t *testing.T) {
	s := &workshop{free: func() int { return 1000 }, used: func(string) (int, float64) { return 30, 0 }, all: map[string]*work{}}
	is := func(want int, what string) {
		t.Helper()
		if n := s.left(); n != want {
			t.Fatalf("%s: %d MB left, not %d", what, n, want)
		}
	}
	s.all["a"] = &work{job: Job{MemoryMB: 130}, w: Worker{Runs: true, Starts: 1}}
	is(900, "one that runs")
	s.all["a"].w.Runs = false
	is(1000, "one that has ended")
	s.all["a"].job.Again = true
	is(900, "one that begins again in a moment")
	s.all["b"] = &work{job: Job{MemoryMB: 230}}
	is(700, "one that is about to start")
	s.coming = 200 << 20
	is(500, "a part on its way")
}

// An installation may come over another one while the AI from the stick already runs.
func TestAnotherInstallation(t *testing.T) {
	s := &workshop{all: map[string]*work{}, dir: t.TempDir(), free: func() int { return 1000 }, used: func(string) (int, float64) { return 0, 0 }}
	room := t.TempDir()
	old, ai := &work{stop: make(chan bool), done: make(chan bool), in: inside{Dir: room}, w: Worker{Name: "old", Ended: "out of memory"}}, &work{stop: make(chan bool), w: Worker{Name: aiName, Runs: true}}
	s.all[aiName] = ai
	if !s.belongsTo("one", ai) || s.belongsTo("one", ai) || s.whose() != "one" {
		t.Fatal("whose it is")
	}
	s.all["old"], s.kept = old, map[string]string{"old": "it waits"}
	if s.ails("old", false) != "out of memory" || s.ails(aiName, true) != "" || (*workshop)(nil).ails(aiName, true) != "" {
		t.Error("why it does not run")
	}
	go func() {
		<-old.stop
		time.Sleep(50 * time.Millisecond)
		close(old.done)
	}()
	if !s.belongsTo("two", ai) || len(s.kept) != 0 {
		t.Fatal("the other one")
	}
	if _, err := os.Stat(room); s.all["old"] != nil || s.all[aiName] != ai || err == nil {
		t.Error("the new home sees the job of the old one, or its files are still there")
	}
	select {
	case <-old.stop:
	default:
		t.Error("the job of the one before goes on")
	}
	select {
	case <-ai.stop:
		t.Error("the AI from the stick has ended")
	default:
	}
	s.kept = map[string]string{"x": "a reason"}
	if s.ails("x", true) != "a reason" || s.ails("x", false) != "" {
		t.Error("one that only lies on the disk")
	}
	sum := strings.Repeat("a", 64)
	if err := s.fits(Job{MemoryMB: 400}, []piece{{Size: 600 << 20, Sum: sum}}); err == nil {
		t.Error("too much for this memory")
	}
	if err := s.fits(Job{MemoryMB: 100}, []piece{{Size: 100 << 20, Sum: sum}}); err != nil {
		t.Error(err)
	}
	os.MkdirAll(filepath.Join(s.dir, "parts"), 0o755)
	file := filepath.Join(s.dir, "parts", sum)
	os.WriteFile(file, nil, 0o644)
	ai.job.Files = map[string]string{"model": sum}
	if s.drop([]piece{{Sum: sum}}); !s.has(sum) {
		t.Error("a file that is used is gone")
	}
	ai.job.Files = nil
	if s.drop([]piece{{Sum: sum}}); s.has(sum) {
		t.Error("a file that nobody uses stays")
	}
}

// A person with the phone asks the AI of this computer
func TestAskOverTheDoor(t *testing.T) {
	const one = `{"messages":[{"role":"user","content":"1"}]}`
	s, h := shopOf(t, func(string, io.Writer) (func() error, func(), error) { return runs() })
	if c, b := send(t, "POST", h.URL+"/ask", one); c != 503 || !strings.Contains(b, "not ready") {
		t.Error("no AI: ", c, b)
	}
	if c, _ := send(t, "GET", h.URL+"/ask", ""); c != 405 {
		t.Error("GET: ", c)
	}
	dir := filepath.Join(s.dir, "ai")
	os.MkdirAll(filepath.Join(dir, "talk"), 0o700)
	l, err := net.Listen("unix", filepath.Join(dir, "talk", "door.sock"))
	if err != nil {
		t.Fatal(err)
	}
	came, goes := make(chan string, 9), make(chan string)
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		came <- r.Method + " " + r.URL.Path + " " + string(b)
		w.Header().Set("Content-Type", "text/html")
		w.Header().Set("Set-Cookie", "x=y")
		select {
		case a := <-goes:
			io.WriteString(w, a)
		case <-r.Context().Done():
			came <- "it was left alone"
		}
	})}
	go server.Serve(l)
	defer server.Close()
	s.mu.Lock()
	s.all[aiName] = &work{in: inside{Dir: dir}}
	s.mu.Unlock()
	done := make(chan string)
	go func() {
		c, b := send(t, "POST", h.URL+"/ask", `{"messages":[{"role":"user","content":"1","name":"x"}],"max_tokens":99999,"grammar":"root ::= x*","id_slot":1}`)
		done <- fmt.Sprint(c, " ", b)
	}()
	if got := <-came; got != `POST /v1/chat/completions {"chat_template_kwargs":{"enable_thinking":false},"max_tokens":160,"messages":[{"role":"user","content":"1"}],"model":"ai","temperature":0.2}` {
		t.Error(got)
	}
	if c, b := send(t, "POST", h.URL+"/ask", one); c != 429 || !strings.Contains(b, "another question") {
		t.Error("two at once: ", c, b)
	}
	if goes <- "<b>four</b>"; <-done != "200 <b>four</b>" {
		t.Error("the answer does not come")
	}
	if c, _ := send(t, "POST", h.URL+"/ask", strings.Repeat("x", mostQuestion+1)); c != 413 || len(came) > 0 {
		t.Error("too long: ", c, len(came))
	}
	for _, bad := range []string{"", "{}", `{"messages":[]}`, `{"messages":[{"role":"tool","content":"x"}]}`, `{"messages":[{"role":"user","content":{"x":1}}]}`, `{"prompt":"x"}`} {
		if c, _ := send(t, "POST", h.URL+"/ask", bad); c != 400 || len(came) > 0 {
			t.Error(bad, c)
		}
	}
	other := http.NewServeMux() // the same computer on its other network card
	s.handle(other, new(sync.Mutex))
	second := httptest.NewServer(other)
	defer second.Close()
	ctx, leave := context.WithCancel(context.Background()) // whoever asks may go away
	q, _ := http.NewRequestWithContext(ctx, "POST", h.URL+"/ask", strings.NewReader(one))
	go http.DefaultClient.Do(q)
	<-came
	if c, _ := send(t, "POST", second.URL+"/ask", one); c != 429 {
		t.Error("two at once, over two cards: ", c)
	}
	leave()
	select {
	case got := <-came:
		if got != "it was left alone" {
			t.Error(got)
		}
	case <-time.After(5 * time.Second):
		t.Error("the AI thinks on for nobody")
	}
	go func() { goes <- "{}" }()
	for i := 0; ; i++ {
		if c, _ := send(t, "POST", h.URL+"/ask", one); c == 200 {
			break
		} else if c != 429 || i > 50 {
			t.Fatal("the next question: ", c)
		}
		time.Sleep(20 * time.Millisecond)
	}
	r, _ := http.Post(h.URL+"/ask", "", strings.NewReader("{}"+strings.Repeat(" ", mostQuestion)))
	if r.Header.Get("Set-Cookie") != "" || strings.Contains(r.Header.Get("Content-Type"), "html") {
		t.Error(r.Header)
	}
}

// The program of the AI answers with 503 until it has read the model from the disk
func TestAskWhileItLoads(t *testing.T) {
	defer func(d time.Duration) { askAgain = d }(askAgain)
	askAgain = time.Millisecond
	s, h := shopOf(t, func(string, io.Writer) (func() error, func(), error) { return runs() })
	dir := filepath.Join(s.dir, "ai")
	os.MkdirAll(filepath.Join(dir, "talk"), 0o700)
	x := &work{in: inside{Dir: dir}}
	x.w.Runs = true
	s.mu.Lock()
	s.all[aiName] = x
	s.mu.Unlock()
	var asked atomic.Int32
	go func() {
		time.Sleep(20 * time.Millisecond) // and before that it does not listen
		l, err := net.Listen("unix", filepath.Join(dir, "talk", "door.sock"))
		if err != nil {
			t.Error(err)
			return
		}
		http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if b, _ := io.ReadAll(r.Body); !strings.Contains(string(b), "how much") {
				t.Errorf("%s", b)
			}
			if asked.Add(1) < 4 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			io.WriteString(w, "4 GB")
		}))
	}()
	const q = `{"messages":[{"role":"user","content":"how much"}]}`
	if c, b := send(t, "POST", h.URL+"/ask", q); c != 200 || b != "4 GB" || asked.Load() != 4 {
		t.Error(c, b, asked.Load())
	}
	asked.Store(-1 << 20) // now it never gets ready, and the program ends
	go func() {
		time.Sleep(50 * time.Millisecond)
		s.mu.Lock()
		x.w.Runs = false
		s.mu.Unlock()
	}()
	if c, _ := send(t, "POST", h.URL+"/ask", q); c != 503 {
		t.Error("it has ended: ", c)
	}
}
