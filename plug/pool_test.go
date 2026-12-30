// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bytesos/ai"
	"bytesos/door"
)

func keyOf(n byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(append(make([]byte, 31), n))
}

// house is one computer with a real door, whose programs only pretend. The part program says
// everything back in capital letters, to one after the other as the real one does.
type house struct {
	*workshop
	d    *doorway
	key  ed25519.PrivateKey
	at   string
	over atomic.Bool
	mu   sync.Mutex
	die  func() // ends the program that runs
}

func aHouse(t *testing.T, home, key ed25519.PrivateKey, program func(talk string, over <-chan bool)) *house {
	h := &house{key: key}
	h.workshop, _ = shopOf(t, func(name string, _ io.Writer) (func() error, func(), error) {
		over, ended, once := make(chan bool), make(chan bool), sync.Once{}
		end := func() { once.Do(func() { close(over) }) }
		h.mu.Lock()
		h.die = end
		h.mu.Unlock()
		go func() {
			defer close(ended)
			program(filepath.Join(h.dir, "rooms", name, "talk"), over)
		}()
		return func() error { <-ended; return nil }, end, nil
	})
	own := Own{Key: base64.RawURLEncoding.EncodeToString(key.Seed()), Home: door.Name(door.Public(home))}
	d, err := own.lasting(&doorway{root: "/", over: nil})
	if err != nil {
		t.Fatal(err)
	}
	d.work, d.over = h.workshop, h.over.Load
	h.pause = 50 * time.Millisecond
	h.d = d
	h.belongsTo(own.mark(), nil)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h.at = l.Addr().String()
	end := make(chan bool)
	go d.serveOn(l, d.handler(func() []byte { return []byte("{}") }, func() []byte { return nil }, func(io.Writer) error { return nil }), end)
	t.Cleanup(func() { close(end); h.close() })
	return h
}

func (h *house) kill() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.die()
}

func (h *house) name() string { return door.Name(door.Public(h.key)) }

func capitals(talk string, over <-chan bool) {
	l, err := net.Listen("unix", filepath.Join(talk, ai.PartSocket))
	if err != nil {
		return
	}
	var c net.Conn
	var mu sync.Mutex
	go func() {
		<-over
		mu.Lock()
		defer mu.Unlock()
		l.Close()
		if c != nil {
			c.Close()
		}
	}()
	for b := make([]byte, 9000); ; {
		x, err := l.Accept()
		if err != nil {
			return
		}
		mu.Lock()
		c = x
		mu.Unlock()
		select {
		case <-over: // it has not seen this one
			x.Close()
			return
		default:
		}
		for {
			n, err := x.Read(b)
			if _, bad := x.Write(bytes.ToUpper(b[:n])); err != nil || bad != nil {
				break
			}
		}
		x.Close()
	}
}

func (h *house) begins(t *testing.T, name string, members ...Member) {
	t.Helper()
	sum := strings.Repeat("a", 64)
	os.MkdirAll(filepath.Join(h.dir, "parts"), 0o755)
	os.WriteFile(filepath.Join(h.dir, "parts", sum), nil, 0o555)
	if err := h.start(name, Job{Files: map[string]string{"p": sum}, Run: []string{"p"}, MemoryMB: 10, Percent: 10, Again: true, Members: members}); err != nil {
		t.Fatal(err)
	}
}

// from asks at the door of this computer with a key
func (h *house) from(t *testing.T, key ed25519.PrivateKey, method, what string) (int, string) {
	t.Helper()
	conf, _ := door.Config(key, door.Known(h.name()))
	c := door.Straight(func(ctx context.Context) (net.Conn, error) {
		return (&tls.Dialer{Config: conf}).DialContext(ctx, "tcp", h.at)
	})
	defer c.CloseIdleConnections()
	q, _ := http.NewRequest(method, "https://plug"+what, nil)
	r, err := c.Do(q)
	if err != nil {
		return 0, err.Error()
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, string(b)
}

func (h *house) knock(key ed25519.PrivateKey) (net.Conn, error) {
	return knockAt(context.Background(), key, Member{Name: h.name(), At: h.at}, func(ctx context.Context, at string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", at)
	})
}

// speaks sends something there and wants it back in capital letters
func speaks(c net.Conn, what string) error {
	c.SetDeadline(time.Now().Add(5 * time.Second))
	go io.WriteString(c, what)
	b := make([]byte, len(what))
	if _, err := io.ReadFull(c, b); err != nil {
		return err
	}
	if string(b) != strings.ToUpper(what) {
		return errors.New("something else comes back")
	}
	c.SetDeadline(time.Time{})
	return nil
}

// isCut waits until the other side has closed this way
func isCut(t *testing.T, c net.Conn, what string) {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(5 * time.Second))
	var late net.Error
	if n, err := c.Read(make([]byte, 1)); n > 0 || errors.As(err, &late) && late.Timeout() {
		t.Error("the way stays open: ", what)
	}
	c.Close()
}

func TestCarry(t *testing.T) {
	defer func(d time.Duration) { mostLeaving = d }(mostLeaving)
	home, hub, other, thief := keyOf(1), keyOf(3), keyOf(4), keyOf(5)
	m := aHouse(t, home, keyOf(2), capitals)
	hubName := door.Name(door.Public(hub))
	if _, err := m.knock(home); err != errNoPart {
		t.Fatal("there is none yet: ", err)
	}
	m.begins(t, ai.Part)
	untilTrue(t, "it does not listen", func() bool {
		c, err := m.knock(home)
		if err == nil {
			c.Close()
		}
		return err == nil
	})
	for _, k := range []ed25519.PrivateKey{hub, thief} {
		if _, err := m.knock(k); err != errKeeps {
			t.Error("nobody has let it in: ", err)
		}
	}
	for _, bad := range []string{"", "x", hubName[1:], door.Name(door.Public(home)), m.name()} {
		if c, b := m.from(t, home, "PUT", "/pool?hub="+bad); c != 400 {
			t.Error(bad, c, b)
		}
	}
	if c, b := m.from(t, home, "PUT", "/pool?hub="+hubName); c != 200 || !strings.Contains(b, "only until") { // this one has no disk
		t.Fatal(c, b)
	}
	a, err := m.knock(hub)
	if err != nil {
		t.Fatal(err)
	}
	if err := speaks(a, strings.Repeat("many words ", 50_000)); err != nil {
		t.Fatal(err)
	}
	if _, b := m.from(t, home, "GET", "/work?name=part"); !strings.Contains(b, `"hub":"`+hubName+`","linked":true`) {
		t.Error("home does not see for whom it works: ", b)
	}
	// It has no other way
	for _, what := range []string{"GET /report", "GET /hello", "GET /work", "GET /work?name=part", "PUT /work?name=x", "DELETE /work?name=part", "PUT /part?sum=" + strings.Repeat("a", 64), "GET /file?path=/proc/cpuinfo",
		"PUT /pool?hub=" + door.Name(door.Public(thief)), "DELETE /pool", "POST " + carryPath, "GET " + carryPath + "/", "GET /carry/ai", "GET /talk/part/", "POST /ask", "PUT /off", "PUT /system", "GET /meet", "PUT /owner"} {
		method, path, _ := strings.Cut(what, " ")
		if c, b := m.from(t, hub, method, path); c != 403 {
			t.Error("the hub: ", what, c, b)
		}
		if c, _ := m.from(t, thief, method, path); c != 0 {
			t.Error("a stranger: ", what, c)
		}
	}
	// One at a time, and the next one when that has gone
	mostLeaving = 100 * time.Millisecond
	for _, k := range []ed25519.PrivateKey{hub, home} {
		if _, err := m.knock(k); err != errBusyOne {
			t.Error("two at once: ", err)
		}
	}
	if err := speaks(a, "still here"); err != nil {
		t.Error("the first one is disturbed: ", err)
	}
	mostLeaving = 3 * time.Second
	for range 5 {
		a.Close()
		if a, err = m.knock(hub); err != nil {
			t.Fatal("it comes back at once: ", err)
		}
		if err := speaks(a, "again"); err != nil {
			t.Fatal(err)
		}
	}
	// Taken back in the middle
	if c, _ := m.from(t, home, "DELETE", "/pool"); c != 502 { // no disk
		t.Error(c)
	}
	isCut(t, a, "taken back")
	if _, err := m.knock(hub); err != errKeeps {
		t.Error("taken back: ", err)
	}
	// Another one gets the right, and the one before loses it
	m.letHub(door.Name(door.Public(home)), hubName)
	if a, err = m.knock(hub); err != nil {
		t.Fatal(err)
	}
	m.letHub(door.Name(door.Public(home)), door.Name(door.Public(other)))
	isCut(t, a, "somebody else has the right")
	// The program dies, and begins again
	if a, err = m.knock(other); err != nil {
		t.Fatal(err)
	}
	m.kill()
	isCut(t, a, "the program is dead")
	if _, err := m.knock(other); err != errNotYet {
		t.Error("it is dead: ", err)
	}
	untilTrue(t, "it does not come back", func() bool { a, err = m.knock(other); return err == nil })
	// Home ends the job
	if c, b := m.from(t, home, "DELETE", "/work?name=part"); c != 200 {
		t.Error(c, b)
	}
	isCut(t, a, "the job has ended")
	if _, err := m.knock(other); err != errNoPart {
		t.Error("the job has ended: ", err)
	}
	// The computer gets a new owner
	m.begins(t, ai.Part)
	untilTrue(t, "it does not listen", func() bool { a, err = m.knock(other); return err == nil })
	m.over.Store(true)
	isCut(t, a, "another owner")
	if _, err := m.knock(other); err != errKeeps {
		t.Error("another owner: ", err)
	}
	if m.isHub(door.Public(thief), door.Public(other)) || !m.isHub(door.Public(home), door.Public(other)) {
		t.Error("the word of a home counts for another one")
	}
}

// Whatever stands at the door of a member, the hub does not wait for ever and believes nothing
func TestKnock(t *testing.T) {
	me := keyOf(7)
	answers := func(what string) error {
		conf, _ := door.Config(me, func(ed25519.PublicKey) bool { return true })
		l, err := tls.Listen("tcp", "127.0.0.1:0", conf)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		go func() {
			if c, err := l.Accept(); err == nil {
				c.Read(make([]byte, 1000))
				io.WriteString(c, what)
				c.Close()
			}
		}()
		c, err := (&house{key: me, at: l.Addr().String()}).knock(keyOf(3))
		if err == nil {
			c.Close()
		}
		return err
	}
	for what, want := range map[string]error{
		"": errKeeps, "nonsense\r\n\r\n": errKeeps, "HTTP/1.1 200 OK\r\n\r\n": errKeeps, "HTTP/1.1 404 No\r\n\r\n": errNoPart, "HTTP/1.1 503 \x1b[31m\r\n\r\n": errNotYet,
		"HTTP/1.1 101 Yes\r\nX: " + strings.Repeat("x", 20_000) + "\r\n\r\n": errKeeps, "HTTP/1.1 101 Yes\r\n\r\n": nil,
	} {
		if err := answers(what); err != want {
			t.Errorf("%.30q: %v", what, err)
		}
	}
	h := &house{key: keyOf(8), at: "127.0.0.1:1"}
	if _, err := h.knock(me); err != errGone {
		t.Error("nobody there: ", err)
	}
	m := aHouse(t, keyOf(1), keyOf(2), capitals)
	h.at = m.at // somebody else has its address
	if _, err := h.knock(keyOf(1)); err != errGone {
		t.Error("another one: ", err)
	}
	ctx, stop := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, stop)
	l, _ := net.Listen("tcp", "127.0.0.1:0") // it never says a word
	defer l.Close()
	began := time.Now()
	if _, err := knockAt(ctx, me, Member{Name: m.name(), At: l.Addr().String()}, func(ctx context.Context, at string) (net.Conn, error) { return net.Dial("tcp", at) }); err == nil || time.Since(began) > 5*time.Second {
		t.Error("it cannot be stopped: ", err)
	}
}

func TestMembers(t *testing.T) {
	good := Member{Name: door.Name(door.Public(keyOf(2))), At: "fe80::1", Called: "Kitchen\x1b laptop"}
	if err := checkedMembers([]Member{good}); err != nil || good.label() != "Kitchen laptop" || (Member{Name: good.Name}).label() != good.Name[:10] {
		t.Error(err, good.label())
	}
	for _, at := range []string{"", "fe80::1%eth0", "192.0.2.1", "::1", "2001:db8::1", "ff02::1", "::ffff:169.254.1.1", "169.254.1.1", "[fe80::1]:22", "name"} {
		bad := good
		if bad.At = at; checkedMembers([]Member{bad}) == nil {
			t.Error("it would call ", at)
		}
	}
	many := []Member{}
	for i := range ai.Members + 1 {
		many = append(many, Member{Name: door.Name(door.Public(keyOf(byte(i)))), At: "fe80::1"})
	}
	if checkedMembers(many) == nil || checkedMembers(many[1:]) != nil || checkedMembers([]Member{good, good}) == nil || checkedMembers([]Member{{Name: "x", At: "fe80::1"}}) == nil {
		t.Error("too many, one of them twice, or one without a name")
	}
}

// A hub and two members. Its program speaks to both of them all the time, or to nobody after the
// beginning, like the real one when nobody asks it anything
func TestPool(t *testing.T) {
	home := keyOf(1)
	one, two := aHouse(t, home, keyOf(2), capitals), aHouse(t, home, keyOf(3), capitals)
	var begun, spoke atomic.Int32
	hub := aHouse(t, home, keyOf(4), func(talk string, over <-chan bool) {
		begun.Add(1)
		for i := range 2 {
			for range 2 { // the real one also closes its first connections at once
				c, err := net.Dial("unix", filepath.Join(talk, ai.AtHub(i)))
				if err != nil || speaks(c, "a layer") != nil {
					return
				}
				if spoke.Add(1)%2 == 1 {
					c.Close()
				} else {
					defer c.Close()
				}
			}
		}
		<-over
	})
	at := map[string]string{"fe80::1": one.at, "fe80::2": two.at}
	hub.callsAs(hub.key, func(ctx context.Context, a string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", at[a])
	})
	is := func(what string, yes func(w Worker) bool) {
		t.Helper()
		var w Worker
		untilTrue(t, what, func() bool {
			_, b := hub.from(t, home, "GET", "/work?name=ai")
			w = Worker{}
			json.Unmarshal([]byte(b), &w)
			return yes(w)
		})
	}
	members := []Member{{Name: one.name(), At: "fe80::1", Called: "Kitchen"}, {Name: two.name(), At: "fe80::2", Called: "Attic"}}
	one.begins(t, ai.Part)
	one.letHub(door.Name(door.Public(home)), hub.name())
	hub.begins(t, aiName, members...)
	is("it does not say who is missing", func(w Worker) bool {
		return !w.Runs && w.Missing == "Attic does not let this computer in" && w.Starts == 0 && len(w.Members) == 2
	})
	if s := hub.waitsFor(); s != "Attic does not let this computer in" || hub.ails(aiName, false) != s {
		t.Error("the report: ", s)
	}
	two.letHub(door.Name(door.Public(home)), hub.name())
	is("no part", func(w Worker) bool { return w.Missing == "Attic has no part of the model" })
	if begun.Load() != 0 {
		t.Error("the program starts without its members")
	}
	two.begins(t, ai.Part)
	runs := func(w Worker) bool { return w.Runs && w.Missing == "" && spoke.Load() == 4*begun.Load() }
	is("it does not begin", runs)
	if hub.waitsFor() != "" || begun.Load() != 1 {
		t.Error("it runs: ", hub.waitsFor(), begun.Load())
	}
	// One member goes while nobody asks anything
	two.kill()
	is("it goes on without a member", func(w Worker) bool { return !w.Runs && strings.HasPrefix(w.Missing, "Attic is ") })
	is("it does not come back", func(w Worker) bool { return runs(w) && w.Starts == 2 })
	// The way is taken away
	one.letHub("", "")
	is("it goes on without a right", func(w Worker) bool { return !w.Runs && w.Missing == "Kitchen does not let this computer in" })
	one.letHub(door.Name(door.Public(home)), hub.name())
	is("it does not come back", func(w Worker) bool { return runs(w) && w.Starts == 3 })
	// The hub gives up. Its members are free then, and wait for it
	if err := hub.end(aiName); err != nil {
		t.Fatal(err)
	}
	for _, m := range []*house{one, two} {
		untilTrue(t, "a member is not free", func() bool { return !m.list(false)[0].Linked })
	}
	hub.begins(t, aiName, members...)
	is("the hub does not come back", func(w Worker) bool { return runs(w) && w.Starts == 1 })
	// Its program ends by itself: then nobody is missing
	hub.kill()
	is("it does not say how it ended", func(w Worker) bool { return w.Ended == "by itself" && w.Missing == "" })
}

// It is not started again and again while a member is away, and ending it does not take long
func TestPoolWaits(t *testing.T) {
	hub := aHouse(t, keyOf(1), keyOf(4), func(string, <-chan bool) { t.Error("it begins") })
	var asked atomic.Int32
	hub.callsAs(hub.key, func(ctx context.Context, _ string) (net.Conn, error) {
		if asked.Add(1) == 4 {
			<-ctx.Done() // a door that says nothing
		}
		return nil, errGone
	})
	began := time.Now()
	hub.begins(t, aiName, Member{Name: door.Name(door.Public(keyOf(2))), At: "fe80::1"})
	untilTrue(t, "it gives up", func() bool { return asked.Load() == 4 })
	if d := time.Since(began); d < 350*time.Millisecond { // 50, 100 and 200
		t.Error("it asks too often: ", d)
	}
	if err := hub.end(aiName); err != nil || time.Since(began) > 10*time.Second {
		t.Error(err, time.Since(began))
	}
}

// The right to come in lies on the disk of the member
func TestLetInLasts(t *testing.T) {
	const size = 2 << 30
	f, left := bigPaper(t, size), 1<<30
	home, hub := door.Public(keyOf(1)), door.Public(keyOf(3))
	next := func(mark string) *workshop { // the computer starts again
		s, _ := shopOf(t, func(string, io.Writer) (func() error, func(), error) { return runs() })
		onPaper(t, s, f, size, &left)
		s.belongsTo(mark, nil)
		return s
	}
	s := next("me")
	s.goOn("")
	if s.isHub(home, hub) || (*workshop)(nil).isHub(home, hub) {
		t.Fatal("nobody has been let in")
	}
	if err := s.letHub(door.Name(home), door.Name(hub)); err != nil || !s.isHub(home, hub) || s.isHub(hub, home) || s.isHub(home, home) {
		t.Fatal(err)
	}
	if s = next("me"); s.isHub(home, hub) {
		t.Error("before it has looked")
	}
	if s.goOn("it waits"); !s.isHub(home, hub) || s.isHub(door.Public(keyOf(9)), hub) {
		t.Error("it does not last, or counts for another home")
	}
	if s = next("another installation"); true {
		if s.goOn(""); s.isHub(home, hub) {
			t.Error("it counts for another installation")
		}
	}
	// What home says now comes before what lies there
	s = next("me")
	s.letHub("", "")
	if s.goOn(""); s.isHub(home, hub) {
		t.Error("the old word comes back")
	}
	s = next("me")
	if s.goOn(""); s.isHub(home, hub) {
		t.Error("taken back, and it is there after a start")
	}
	b := make([]byte, 2*place)
	if f.ReadAt(b, shelfTestKeep+10*place); bytes.Contains(b, []byte(door.Name(hub))) {
		t.Error("its name is still on the disk")
	}
	// A disk that takes nothing
	s.letHub(door.Name(home), door.Name(hub))
	left = 0
	if err := s.letHub("", ""); err == nil || s.isHub(home, hub) {
		t.Error("it is not taken back at once, or it does not say that the disk failed: ", err)
	}
}
