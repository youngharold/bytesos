package link

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"regexp"
	"strings"
	"testing"
	"time"
)

func pair(t testing.TB) (computer, phone net.Conn) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	computer, err = net.Dial("tcp", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	phone, err = l.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { computer.Close(); phone.Close() })
	return
}

type met struct {
	l   *Link
	err error
}

func meet(c net.Conn, phone bool) chan met {
	r := make(chan met, 1)
	go func() { l, err := Meet(c, phone); r <- met{l, err} }()
	return r
}

func linked(t testing.TB) (computer, phone *Link, wire net.Conn) {
	a, b := pair(t)
	x, y := meet(a, false), meet(b, true)
	c, p := <-x, <-y
	if c.err != nil || p.err != nil {
		t.Fatal(c.err, p.err)
	}
	if c.l.Code != p.l.Code || !regexp.MustCompile(`^\d{3} \d{3}$`).MatchString(c.l.Code) {
		t.Fatalf("digits %q and %q", c.l.Code, p.l.Code)
	}
	e := make(chan error, 1)
	go func() { e <- c.l.Same(func() bool { return true }) }()
	if err := p.l.Same(func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	if err := <-e; err != nil {
		t.Fatal(err)
	}
	return c.l, p.l, a
}

func TestTalk(t *testing.T) {
	c, p, _ := linked(t)
	for i := range 3 {
		if err := p.Send(Ask{N: i, Do: "look", Name: "space"}); err != nil {
			t.Fatal(err)
		}
		var a Ask
		if err := c.Receive(&a); err != nil || a.N != i || a.Name != "space" {
			t.Fatal(a, err)
		}
		if err := c.Send(Answer{N: i, Kind: "answer", Found: &Found{What: "space"}}); err != nil {
			t.Fatal(err)
		}
		var b Answer
		if err := p.Receive(&b); err != nil || b.Found.What != "space" {
			t.Fatal(b, err)
		}
	}
	if err := c.Send(Answer{Line: strings.Repeat("x", MaxMessage)}); err == nil {
		t.Error("a message that is too long was sent")
	}
}

func TestNothingBeforeTheDigits(t *testing.T) {
	a, b := pair(t)
	x, y := meet(a, false), meet(b, true)
	c, p := (<-x).l, (<-y).l
	if p.Send(Ask{Do: "list"}) != errNotYet || c.Receive(&Ask{}) != errNotYet {
		t.Error("they talk before anybody has compared the digits")
	}
	// One person says no: neither side goes on
	e := make(chan error, 1)
	go func() { e <- c.Same(func() bool { return true }) }()
	if p.Same(func() bool { return false }) == nil {
		t.Error("the phone goes on after a no")
	}
	if <-e == nil {
		t.Error("the computer goes on after a no")
	}
	if p.Send(Ask{Do: "list"}) == nil || c.Send(Ask{Do: "list"}) == nil {
		t.Error("the way is open after a no")
	}
}

// Somebody in between has to make a key with each side, and the digits differ
func TestInBetween(t *testing.T) {
	same := 0
	for range 40 {
		a, b := pair(t)
		c, d := pair(t)
		x, y := meet(a, false), meet(b, true) // computer to the one in between
		v, w := meet(c, false), meet(d, true) // the one in between to the phone
		computer, _, _, phone := <-x, <-y, <-v, <-w
		if computer.l.Code == phone.l.Code {
			same++
		}
	}
	if same > 1 {
		t.Errorf("%d of 40 times the same digits", same)
	}
}

// Whoever changes the promised number is found out
func TestBrokenPromise(t *testing.T) {
	a, b := pair(t)
	x := meet(a, false)
	go func() {
		io.ReadFull(b, make([]byte, len(hello)+32))
		b.Write([]byte(hello))
		b.Write(bytes.Repeat([]byte{9}, 32+32)) // a key and a promise
		io.ReadFull(b, make([]byte, 32))
		b.Write(bytes.Repeat([]byte{7}, 32)) // another number than promised
	}()
	if r := <-x; r.err == nil || !strings.Contains(r.err.Error(), "in between") {
		t.Error(r.err)
	}
}

func TestStranger(t *testing.T) {
	a, b := pair(t)
	x := meet(b, true)
	a.Write([]byte("GET / HTTP/1.1\r\nHost: phone\r\n\r\n"))
	if r := <-x; r.err == nil {
		t.Error("the phone talks to anybody")
	}
}

func TestChangedOnTheWay(t *testing.T) {
	for name, spoil := range map[string]func([]byte) []byte{
		"one bit":  func(b []byte) []byte { b[len(b)-1] ^= 1; return b },
		"too long": func(b []byte) []byte { binary.BigEndian.PutUint32(b, 1<<30); return b },
		"empty":    func(b []byte) []byte { return []byte{0, 0, 0, 0} },
		"twice":    func(b []byte) []byte { return append(bytes.Clone(b), b...) },
	} {
		c, p, _ := linked(t)
		mine, theirs := net.Pipe()
		real := c.conn
		c.conn = mine
		go c.Send(Answer{Kind: "answer"})
		b := make([]byte, 4096)
		n, _ := theirs.Read(b)
		real.Write(spoil(b[:n]))
		var a Answer
		err := p.Receive(&a)
		if name == "twice" && err == nil {
			err = p.Receive(&a)
		}
		if err == nil {
			t.Errorf("%s: nobody noticed", name)
		}
	}
}

func TestSilence(t *testing.T) {
	c, _, _ := linked(t)
	if c.quiet != Quiet {
		t.Error(c.quiet)
	}
	c.quiet = 50 * time.Millisecond
	began := time.Now()
	if err := c.Receive(&Ask{}); err == nil || time.Since(began) < c.quiet || time.Since(began) > 2*time.Second {
		t.Error("it does not notice that nobody is there", err, time.Since(began))
	}
}

// The cable is pulled out while one side still looks at the digits
func TestGoneBeforeTheYes(t *testing.T) {
	for _, first := range []bool{true, false} { // the other side has said yes before, or not
		a, b := pair(t)
		x, y := meet(a, false), meet(b, true)
		c, p := (<-x).l, (<-y).l
		thinking := make(chan bool)
		e := make(chan error, 1)
		go func() { e <- c.Same(func() bool { return <-thinking }) }()
		if first {
			go p.Same(func() bool { return true })
			time.Sleep(50 * time.Millisecond)
		}
		b.Close()
		select {
		case err := <-e:
			if err == nil {
				t.Error("it goes on alone")
			}
		case <-time.After(3 * time.Second):
			t.Error("it waits for ever", first)
		}
		close(thinking)
	}
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"a\x1b[31mred\x07\n b":     "a [31mred b",
		"x\u202egnp.exe":           "x gnp.exe", // turns the direction of the letters
		"ä\xffb":                   "äb",
		strings.Repeat("ä", 30):    strings.Repeat("ä", 8) + "…",
		"  many \t\r\n   blanks  ": "many blanks",
	} {
		if got := Clean(in, 20); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestRead(t *testing.T) {
	for _, s := range []string{``, `[]`, `{"n":1,"run":"format c:"}`, `{"n":1}{"n":2}`, `{"n":"1"}`, `{"n":1`, `{"with":{"a":{}}}`} {
		if Read([]byte(s), &Ask{}) == nil {
			t.Errorf("%s was read", s)
		}
	}
}

func FuzzAsk(f *testing.F) {
	f.Add([]byte(`{"n":1,"do":"plan","name":"autostart","with":{"entry":"ab","switch":"off"}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		var a Ask
		if Read(b, &a) == nil && len(b) <= MaxMessage {
			if _, err := json.Marshal(a); err != nil {
				t.Error(err)
			}
		}
	})
}

func FuzzAnswer(f *testing.F) {
	f.Add([]byte(`{"n":1,"kind":"answer","found":{"what":"space","state":"bad","lines":["a"],"items":[{"id":"1","text":"b"}],"screen":["c"]}}`))
	f.Add([]byte(`{"n":1,"kind":"answer","done":{"record":1,"name":"temp","state":"good","lines":[null],"check":{"what":"x","state":"y","lines":null},"undo":true,"back":""}}`))
	f.Fuzz(func(t *testing.T, b []byte) {
		var a Answer
		if Read(b, &a) != nil {
			return
		}
		a.Clean()
		if a.Found != nil && (len(a.Found.Lines) > MaxLines || len(a.Found.Items) > MaxItems) {
			t.Error("more than fits")
		}
		if a.Found != nil {
			for _, l := range append(a.Found.Lines, a.Found.Screen...) {
				if len(l) > MaxLine || strings.ContainsAny(l, "\x1b\n\x00") {
					t.Errorf("%q", l)
				}
			}
		}
	})
}

// Whatever comes over the cable, Receive ends with an error and takes no more memory than one message
func FuzzWire(f *testing.F) {
	f.Add([]byte{0, 0, 0, 20, 1, 2, 3})
	f.Fuzz(func(t *testing.T, b []byte) {
		k, _ := direction(make([]byte, 32), nil, "test")
		c := memory{bytes.NewReader(b)}
		l := &Link{conn: c, read: bufio.NewReader(c), in: k, open: true, quiet: Quiet}
		if l.Receive(&Ask{}) == nil {
			t.Error("a message without the key was taken")
		}
	})
}

type memory struct{ io.Reader }

func (memory) Write(b []byte) (int, error)      { return len(b), nil }
func (memory) Close() error                     { return nil }
func (memory) LocalAddr() net.Addr              { return nil }
func (memory) RemoteAddr() net.Addr             { return nil }
func (memory) SetDeadline(time.Time) error      { return nil }
func (memory) SetReadDeadline(time.Time) error  { return nil }
func (memory) SetWriteDeadline(time.Time) error { return nil }
