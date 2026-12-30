package main

import (
	"crypto/ed25519"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "data/settings"), 0o755)
	w, err := newWay(root, door.Name(door.Public(home)))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "data/settings/door.name")); string(b) != door.Name(door.Public(w.key))+"\n" {
		t.Errorf("home cannot find out who this is: %q", b)
	}
	me := door.Public(w.key)
	// a computer on the "cable"
	var mu sync.Mutex
	var asked []string
	var elsewhere atomic.Int32 // something in the house that nobody may reach from the cable
	house := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { elsewhere.Add(1) }))
	defer house.Close()
	answer := func(rw http.ResponseWriter, r *http.Request) bool { return false } // true when it has answered
	computer := func(key ed25519.PrivateKey) (string, func()) {
		conf, _ := door.Config(key, door.Known(door.Name(me)))
		l, err := net.Listen("tcp6", "[::1]:0")
		if err != nil {
			t.Skip("no IPv6 here")
		}
		own, code := "", ""
		s := &http.Server{TLSConfig: conf, Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			if answer(rw, r) {
				return
			}
			switch n := r.URL.Query().Get("number"); {
			case r.URL.Path == "/meet" && n == "":
				own = door.Random()
				io.WriteString(rw, door.Commit(door.Public(key), me, own))
				return
			case r.URL.Path == "/meet":
				code = door.Code(door.Public(key), me, own, n)
				io.WriteString(rw, own)
				return
			case r.URL.Path == "/its-code":
				io.WriteString(rw, code)
				return
			case r.URL.Path == "/report":
				io.WriteString(rw, `{"disks":[{"id":"7-x","name":"sda","model":"HGST","gb":250,"kind":"hard disk","contents":"Windows"}]}`)
				return
			case r.URL.Path != "/hello":
				b, _ := io.ReadAll(r.Body)
				mu.Lock()
				asked = append(asked, r.Method+" "+r.URL.String()+" "+string(b))
				if r.Header.Get(door.Hand) != "" {
					asked = append(asked, "HOME IS A PERSON AT THE PHONE")
				}
				if len(r.Header["X-Forwarded-For"]) > 0 {
					asked = append(asked, "WHERE HOME IS")
				}
				mu.Unlock()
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
	// It sends the phone elsewhere, in the house
	answer = func(rw http.ResponseWriter, r *http.Request) bool {
		http.Redirect(rw, r, house.URL+"/reboot", 302)
		return true
	}
	if err := w.knock(at); err == nil || elsewhere.Load() > 0 {
		t.Fatal("the phone goes where the computer sends it: ", err)
	}
	// It shows another number than it had promised, again and again
	answer = func(rw http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/meet" {
			io.WriteString(rw, door.Random())
		}
		return r.URL.Path == "/meet"
	}
	for range mostTalks {
		if err := w.knock(at); err == nil {
			t.Fatal("took a broken promise")
		}
	}
	answer = func(rw http.ResponseWriter, r *http.Request) bool { return false }
	if err := w.knock(at); err == nil || !w.tired() {
		t.Error("it can go on trying")
	}
	w.forget() // the cable is quiet for a while: that is no new beginning
	if err := w.knock(at); err == nil {
		t.Error("it can go on trying after a rest")
	}
	w.again()
	for i := range mostTalks + 3 { // a new key each time counts as well
		other, end := computer(load(fmt.Sprint("n", i)))
		if err := w.knock(other); (err == nil) != (i < mostTalks) {
			t.Errorf("talk %d: %v", i, err)
		}
		end()
	}
	w.again()
	if err := w.knock(at); err != nil {
		t.Fatal(err)
	}
	code, who, open := w.state()
	c, _ := w.to(func() string { return at }, door.Known(who))
	res, err := c.Get("https://plug/its-code")
	if err != nil {
		t.Fatal(err)
	}
	theirs, _ := io.ReadAll(res.Body)
	res.Body.Close()
	c.CloseIdleConnections()
	if open || len(code) != 7 || code != string(theirs) || who != door.Name(door.Public(one)) {
		t.Errorf("code %q, on the computer %q, open %v", code, theirs, open)
	}
	if err := w.open("127.0.0.1:0", who+"0"); err == nil {
		t.Error("open for another computer")
	}
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	here := free.Addr().String()
	free.Close()
	if err := w.open(here, who); err != nil {
		t.Fatal(err)
	}
	asks := func(key ed25519.PrivateKey, method, what, body string, header ...string) (int, string) {
		conf, _ := door.Config(key, door.Known(door.Name(me)))
		c := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: conf},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		r, _ := http.NewRequest(method, "https://"+here+what, strings.NewReader(body))
		r.Header.Set(door.Hand, "yes") // it can say so, and nobody believes it
		for i := 0; i+1 < len(header); i += 2 {
			r.Header.Set(header[i], header[i+1])
		}
		res, err := c.Do(r)
		if err != nil {
			return 0, err.Error()
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	if c, b := asks(home, "GET", "/file?path=/proc/cpuinfo", ""); c != 200 || b != "BytesOS\n" {
		t.Errorf("home: %d %s", c, b)
	}
	if c, _ := asks(home, "PUT", "/system?kernel=1", "xyz"); c != 200 {
		t.Error("no new system: ", c)
	}
	if len(asked) != 2 || asked[0] != "GET /file?path=/proc/cpuinfo " || asked[1] != "PUT /system?kernel=1 xyz" {
		t.Errorf("%q", asked)
	}
	for _, no := range [][2]string{{"GET", "/"}, {"POST", "/file"}, {"GET", "/system"}, {"DELETE", "/report"}, {"GET", "/file/../x"}, {"GET", "/meet"}} {
		if c, _ := asks(home, no[0], no[1], ""); c == 200 {
			t.Errorf("%v went through", no)
		}
	}
	if c, _ := asks(home, "GET", "/file?path=/proc/cpuinfo", "path=/proc/keys"); c != 403 {
		t.Error("something hidden in the body: ", c)
	}
	if c, _ := asks(home, "GET", "/hello", "", "Connection", "Upgrade", "Upgrade", "tunnel"); c != 403 {
		t.Error("a tunnel: ", c)
	}
	// It sends home elsewhere, or wants to talk about something else
	for _, k := range []int{101, 302} {
		answer = func(rw http.ResponseWriter, r *http.Request) bool {
			rw.Header().Set("Location", house.URL)
			rw.WriteHeader(k)
			return true
		}
		if c, _ := asks(home, "GET", "/report", ""); c != http.StatusBadGateway {
			t.Errorf("%d goes through as %d", k, c)
		}
	}
	answer = func(rw http.ResponseWriter, r *http.Request) bool { return false }
	if c, b := asks(thief, "GET", "/report", ""); c != 0 {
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
	// A disk: only after a yes, only that one, only once
	disk := func(name string, more ...string) string {
		h := door.Name(door.Public(home))
		if len(more) > 0 {
			h = more[0]
		}
		return "?" + url.Values{"disk": {name}, "id": {"7-x"}, "home": {h}}.Encode()
	}
	wish := func(yes bool) int {
		done := make(chan int)
		go func() { c, _ := asks(home, "POST", "/wish"+disk("sda"), ""); done <- c }()
		for w.asks() == nil {
			time.Sleep(time.Millisecond)
		}
		if q := w.asks(); q.Disk != "sda" || q.Is != "250 GB hard disk, HGST (sda)" || q.On != "Windows" {
			t.Errorf("the screen shows %+v", q)
		}
		if c, _ := asks(home, "PUT", "/disk"+disk("sda"), "x"); c != 403 {
			t.Error("before the answer: ", c)
		}
		if c, _ := asks(home, "POST", "/wish"+disk("sdb"), ""); c != 400 {
			t.Error("a disk that is not there: ", c)
		}
		if c, _ := asks(home, "POST", "/wish"+disk("sda"), ""); c != 409 {
			t.Error("a second question at the same time: ", c)
		}
		w.asks().say(yes)
		return <-done
	}
	before := len(asked)
	if c, _ := asks(home, "PUT", "/disk"+disk("sda"), "x"); c != 403 {
		t.Error("a disk without a yes: ", c)
	}
	if c := wish(false); c != 403 {
		t.Error("no means ", c)
	}
	for _, other := range []string{disk("sdb"), disk("sda", door.Name(door.Public(thief))), disk("sda") + "&disk=sdb"} {
		if c := wish(true); c != 200 {
			t.Error("yes means ", c)
		}
		if c, _ := asks(home, "PUT", "/disk"+other, "x"); (c == 200) != strings.HasSuffix(other, "&disk=sdb") {
			t.Errorf("%d for %s", c, other)
		}
	}
	if c, _ := asks(home, "PUT", "/disk"+disk("sda"), "x"); c != 403 {
		t.Error("one yes, two disks: ", c)
	}
	if c := wish(true); c != 200 {
		t.Error("yes means ", c)
	}
	if c, _ := asks(home, "PUT", "/system?kernel=1", "xyz"); c != 200 {
		t.Error("no new system: ", c)
	}
	if c, _ := asks(home, "PUT", "/disk"+disk("sda"), "x"); c != 403 {
		t.Error("the yes was for the system before: ", c)
	}
	if c, _ := asks(home, "GET", "/file?path="+strings.Repeat("x", 400), ""); c != 400 {
		t.Error("a long path fills the record: ", c)
	}
	if len(asked) != before+2 {
		t.Errorf("reached the computer: %q", asked[before:])
	}
	// The same computer again: the door stays open and the code is the same
	if err := w.knock(at); err != nil {
		t.Error(err)
	}
	if again, _, open := w.state(); !open || again != code {
		t.Error("closed, or another code, although it is the same computer")
	}
	// Many strangers who say nothing do not keep home out for long
	for range mostVisitors + 4 {
		if n, err := net.Dial("tcp4", here); err == nil {
			defer n.Close()
		}
	}
	for start := time.Now(); ; {
		if c, _ := asks(home, "GET", "/hello", ""); c == 200 {
			break
		}
		if time.Since(start) > 15*time.Second {
			t.Error("strangers keep home out")
			break
		}
	}
	w.shut() // and opened again: the same code, no new talk
	talks := w.talks
	if err := w.knock(at); err != nil {
		t.Error(err)
	}
	if again, _, open := w.state(); open || again != code || w.talks != talks {
		t.Error("closing the door forgets the computer")
	}
	if err := w.open(here, who); err != nil {
		t.Error(err)
	}
	end()
	at2, end2 := computer(load("another"))
	defer end2()
	if err := w.knock(at2); err != nil {
		t.Fatal(err)
	}
	if c2, _, open := w.state(); open || c2 == code {
		t.Error("the yes for one computer counts for the next: ", c2)
	}
	if c, _ := asks(home, "GET", "/report", ""); c != 0 {
		t.Error("the closed door answers")
	}
	// Without a record nothing goes through
	_, who, _ = w.state()
	if err := w.open(here, who); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(w.record)
	os.Remove(w.record)
	os.Mkdir(w.record, 0o755)
	if c, _ := asks(home, "GET", "/log", ""); c != 507 {
		t.Error("goes through although it cannot be written down: ", c)
	}
	w.forget()
	if c, _, open := w.state(); c != "" || open {
		t.Error("it did not forget")
	}
	for _, want := range []string{"the door is open", "home read /proc/cpuinfo", "home starts another BytesOS in its memory: 200", "the door is closed",
		"home asks for the disk 250 GB hard disk, HGST (sda), on it Windows", "nobody said yes", "a person said YES", "home puts BytesOS on its disk: 200"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%q is not in the record:\n%s", want, b)
		}
	}
	if elsewhere.Load() > 0 {
		t.Error("somebody in the house was reached")
	}
}

func TestRecord(t *testing.T) {
	w := &Way{record: filepath.Join(t.TempDir(), "record.txt")}
	full := strings.Repeat("x", fullRecord+1) + "\n"
	for i := range mostRecords {
		os.WriteFile(w.record, []byte(full), 0o644)
		var all sync.WaitGroup
		for range 16 {
			all.Go(func() {
				if err := w.note("a line"); err != nil {
					t.Error(err)
				}
			})
		}
		all.Wait()
		if b, _ := os.ReadFile(fmt.Sprintf("%s.%d", w.record, i+1)); string(b) != full {
			t.Fatal("something was lost in part ", i+1)
		}
		if b, _ := os.ReadFile(w.record); strings.Count(string(b), "a line") != 16 {
			t.Fatal("lines are missing")
		}
	}
	os.WriteFile(w.record, []byte(full), 0o644)
	if err := w.note("one more"); err == nil {
		t.Error("goes on although the record is full")
	}
}

// The door closes after a long visit, but it does not cut a copy of files
func TestLate(t *testing.T) {
	closed := 0
	w := &Way{stop: func() { closed++ }}
	w.copies.Add(1)
	if w.late() || closed != 0 {
		t.Error("it cuts a copy")
	}
	w.copies.Add(-1)
	if !w.late() || closed != 1 {
		t.Error("it stays open for ever:", closed)
	}
}
