package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"bytesos/door"
	"bytesos/view"
)

func cablePhone(t *testing.T) (*Screen, *Way, *cabled) {
	home, _ := door.Load(filepath.Join(t.TempDir(), "home"))
	w, err := newWay(t.TempDir(), door.Name(door.Public(home)))
	if w == nil {
		t.Fatal(err)
	}
	o := newCabled(t, door.Public(w.key))
	w.at, w.computer = o.at, door.Name(door.Public(o.key))
	s := lockable(t)
	s.door, s.computer = w, &Computer{Locked: true, Rows: [][2]string{{"a", "b"}}}
	return s, w, o
}

func nextFrom(t *testing.T, s *Screen) glimpse {
	t.Helper()
	select {
	case e := <-s.window.news():
		s.glimpsed(e, time.Now(), time.Now())
		return e
	case <-time.After(6 * time.Second):
		t.Fatal("nothing comes")
	}
	return glimpse{}
}

// When the phone knows that the computer is gone, nothing on the page is of it any more
func TestCableGone(t *testing.T) {
	s, w, o := cablePhone(t)
	s.do("cable")
	s.tendWindow()
	nextFrom(t, s)
	s.window.shown(false)
	nextFrom(t, s)
	c, _ := newCanvas(2560, 1440, topLeft)
	s.computer, s.gone = nil, time.Now() // as in run, case o == nil
	w.forget()                           // as in run, when the plug ends
	s.tendWindow()
	s.draw(c)
	if s.window != nil {
		t.Error("there is still a connection to a computer that is gone")
	}
	select {
	case k := <-o.keys:
		t.Errorf("a key still goes there: %c", k)
	case <-time.After(100 * time.Millisecond):
	}
	w.at, w.computer = o.at, door.Name(door.Public(o.key)) // and it comes back
	s.computer = &Computer{Locked: true, Rows: [][2]string{{"a", "b"}}}
	s.tendWindow()
	defer func() { s.window.end() }()
	if e := nextFrom(t, s); e.err != nil {
		t.Error(e.err)
	}
}

// An answer whose first lines never end
func TestCableEndless(t *testing.T) {
	home, _ := door.Load(filepath.Join(t.TempDir(), "home"))
	w, _ := newWay(t.TempDir(), door.Name(door.Public(home)))
	k, _ := door.Load(filepath.Join(t.TempDir(), "k"))
	conf, _ := door.Config(k, door.Known(door.Name(door.Public(w.key))))
	l, err := tls.Listen("tcp6", "[::1]:0", conf)
	if err != nil {
		t.Skip(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		http.ReadRequest(bufio.NewReader(c))
		io.WriteString(c, "HTTP/1.1 101 Switching Protocols\r\nX: ")
		b := []byte(strings.Repeat("a", 64<<10))
		for range 25 * 16 * 3 { // 75 MB, what a USB 2 cable carries in about two seconds
			if _, err := c.Write(b); err != nil {
				return
			}
		}
		time.Sleep(2 * time.Second)
		c.Close()
	}()
	w.at, w.computer = l.Addr().String(), door.Name(door.Public(k))
	done := make(chan error)
	go func() { _, err := w.screen(context.Background()); done <- err }()
	most := uint64(0)
	for {
		select {
		case err := <-done:
			if err == nil || most > 50<<20 {
				t.Errorf("a computer on the cable fills the memory of the phone: %d MB, %.80v", most>>20, err)
			}
			return
		case <-time.After(20 * time.Millisecond):
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			most = max(most, m.HeapInuse)
		}
	}
}

// A strange computer says that it encrypts inside of the cable's own door. Then an honest one comes.
func TestCableSeals(t *testing.T) {
	s, _, _ := cablePhone(t)
	os.MkdirAll(filepath.Dir(filepath.Join(s.root, seals)), 0o755)
	ck, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &ck.PublicKey, ck)
	strange := func(context.Context) (net.Conn, error) {
		a, b := net.Pipe()
		go func() {
			io.WriteString(a, "RFB 003.008\n")
			io.ReadFull(a, make([]byte, 12))
			a.Write([]byte{1, 19})
			io.ReadFull(a, make([]byte, 1))
			a.Write([]byte{0, 2})
			io.ReadFull(a, make([]byte, 2))
			a.Write([]byte{0, 1, 0, 0, 1, 4}) // 260
			io.ReadFull(a, make([]byte, 4))
			a.Write([]byte{1})
			c := tls.Server(a, &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: ck}}})
			c.Write([]byte{0, 0, 0, 0})
			io.ReadFull(c, make([]byte, 1))
			c.Write(append([]byte{0, 64, 0, 64, 32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0, 0, 0, 0}, 0, 0, 0, 0))
			io.Copy(io.Discard, c)
		}()
		return b, nil
	}
	known, _ := s.readSeals()
	s.open(visit{page: "view", check: theCable})
	s.window = newWindow(&Far{Name: theCable, dial: strange}, known[""])
	if e := nextFrom(t, s); e.err != nil {
		t.Fatal(e.err)
	}
	s.window.end()
	s.window = nil
	s.tendWindow() // the honest one
	defer func() { s.window.end() }()
	if e := nextFrom(t, s); e.err != nil {
		t.Errorf("the honest computer is refused: %v, for good: %v", e.err, errors.As(e.err, new(*view.Other)))
	}
}

func TestYesHasItsOwnPlace(t *testing.T) {
	s, w, _ := cablePhone(t)
	c, _ := newCanvas(1440, 2560, upright)
	s.open(visit{page: "plug"})
	find := func(say string) (r rect) {
		for _, p := range s.places {
			if p.say == say {
				r = p.rect
			}
		}
		return
	}
	s.draw(c)
	its := find("Its screen")
	q := &Wish{Is: "x", On: "y", answer: make(chan bool, 1)}
	w.wish, s.reading, s.readAt = q, q, time.Now()
	s.draw(c)
	yes := find("Yes, erase it")
	if its.w == 0 || yes.w == 0 || its.y < yes.y+yes.h && yes.y < its.y+its.h {
		t.Error("they lie in the same place")
	}
}

// Another screen stays on, somebody looks at the computer on the cable and goes away
func TestLockOverAnotherScreen(t *testing.T) {
	s, _, _ := cablePhone(t)
	s.conf.Screens = []Far{{Name: "Office", Address: "192.0.2.1"}}
	s.keep = visit{page: "view", check: "Office"}
	s.lock = &lock{Salt: []byte{1}, Hash: make([]byte, 32)}
	s.do("cable")
	s.tendWindow()
	defer func() { s.window.end() }()
	nextFrom(t, s)
	s.window.shown(false)
	nextFrom(t, s)
	s.now = time.Now()
	s.lockNow()
	c, _ := newCanvas(2560, 1440, topLeft)
	s.draw(c)
	if !s.shut() {
		t.Error("it is locked, and the screen of the computer on the cable is still shown")
	}
}
