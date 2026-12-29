package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"bytesos/door"
)

func TestInvitation(t *testing.T) {
	key := func() (ed25519.PublicKey, ed25519.PrivateKey) {
		a, b, _ := ed25519.GenerateKey(rand.Reader)
		return a, b
	}
	home, _ := key()
	thief, _ := key()
	_, own := key()
	w := invitation(own, true)
	h := w.handler(func() []byte { return []byte("SECRET") }, func() []byte { return []byte("SECRET") }, func(o io.Writer) error { o.Write([]byte("SECRET")); return nil })
	ask := func(k ed25519.PublicKey, method, what string) (int, string) {
		r := httptest.NewRequest(method, "https://plug"+what, nil)
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{PublicKey: k}}}
		a := httptest.NewRecorder()
		h.ServeHTTP(a, r)
		return a.Code, a.Body.String()
	}
	if w.answer(door.Question(home)) == "" || w.answer("BytesOS? x") != "" || w.answer("BytesOS?") != "" || w.answer(door.Question(home)+"A") != "" {
		t.Error("whom it answers")
	}
	digits := func(k ed25519.PublicKey) string {
		number := door.Random()
		ask(k, "GET", "/meet")
		if n, s := ask(k, "GET", "/meet?number="+number); n != http.StatusOK || len(s) != 43 {
			t.Fatal(n, s)
		}
		return w.code()
	}
	bad := digits(thief)
	for _, x := range [][2]string{{"GET", "/report"}, {"GET", "/log"}, {"GET", "/file?path=/proc/version"}, {"GET", "/machine"}, {"PUT", "/disk"}, {"PUT", "/system"}, {"GET", "/work"}, {"PUT", "/wifi"}, {"GET", "/"}} {
		if n, s := ask(thief, x[0], x[1]); n != http.StatusTooEarly || strings.Contains(s, "SECRET") {
			t.Error(x, n, s)
		}
	}
	if bad == "" || w.code() != bad || w.isIn() {
		t.Error("asking for something counts as a yes")
	}
	if n, _ := ask(home, "GET", "/hello"); n != http.StatusForbidden || w.answer(door.Question(home)) != "" {
		t.Error("two at once")
	}
	w.noTo(bad)
	if n, _ := ask(thief, "GET", "/hello"); n != http.StatusForbidden || w.lets(thief) {
		t.Error("the one that was sent away is back")
	}
	if w.answer(door.Question(home)) == "" {
		t.Error("the next one hears nothing")
	}
	good := digits(home)
	if _, ok := w.yesTo(bad); ok || good == "" {
		t.Error("a yes to other digits counts")
	}
	if who, ok := w.yesTo(good); !ok || !who.Equal(home) {
		t.Error("the yes does not count")
	}
	if _, ok := w.yesTo(good); ok {
		t.Error("it counts twice")
	}
	d := &doorway{}
	if d.welcome(home) != nil || !d.isIn() || d.lets(thief) || d.welcome(thief) == nil {
		t.Error("whom the other door lets in")
	}
	o := Own{Key: strings.Repeat("A", 43)}
	if _, err := o.unowned(); err != nil {
		t.Error(err)
	}
	o.Home = door.Name(home)
	if _, err := o.unowned(); err == nil {
		t.Error("it can be taken from its home")
	}
}

// Whoever comes to the window and shows no digits must not take the place, and the
// right home may break off and begin again.
func TestWindowGoesOn(t *testing.T) {
	key := func() ed25519.PublicKey { k, _, _ := ed25519.GenerateKey(rand.Reader); return k }
	_, own, _ := ed25519.GenerateKey(rand.Reader)
	home, silent := key(), key()
	w := invitation(own, true)
	digits := func(k ed25519.PublicKey) string {
		if _, err := w.meet(k, ""); err != nil {
			t.Fatal(err)
		}
		if _, err := w.meet(k, door.Random()); err != nil {
			t.Fatal(err)
		}
		return w.code()
	}
	promise, _ := w.meet(home, "")
	for range 200 { // all of them ask, and nobody shows a number
		k := key()
		if p, err := w.meet(k, ""); !w.first(k) || err != nil || p == promise {
			t.Fatal(err)
		}
	}
	w.meet(silent, "")
	if p, _ := w.meet(home, ""); p != promise {
		t.Error("the crowd has changed what was promised to home")
	}
	if w.code() != "" || w.answer(door.Question(home)) == "" || !w.lets(home) || !w.first(home) {
		t.Fatal("the window is blocked")
	}
	one := digits(home)
	if w.lets(silent) || w.first(silent) || w.answer(door.Question(silent)) != "" {
		t.Error("the digits are there, and another one gets in between")
	}
	if _, err := w.meet(silent, door.Random()); err == nil || w.code() != one {
		t.Error("another one has changed the digits")
	}
	if w.answer(door.Question(home)) == "" {
		t.Error("the same home cannot begin again")
	}
	if two := digits(home); two == one || two == "" {
		t.Error("the same digits for another beginning")
	}
	was := w.own
	if own, err := w.meet(home, door.Random()); err != nil || own == was { // it would see through it: that is not what was promised
		t.Error("two numbers for one promise", err)
	}
	for range 2 {
		digits(home)
	}
	w.meet(home, "")
	if _, err := w.meet(home, door.Random()); err == nil || !strings.Contains(err.Error(), "Esc") {
		t.Error("as often as one likes", err)
	}
	w.noTo(w.code())
	if _, err := w.meet(home, ""); err == nil || !w.sentAway() || w.answer(door.Question(home)) != "" {
		t.Error("it was sent away")
	}
	if digits(silent) == "" {
		t.Error("the next one has no tries left")
	}
	if who, ok := w.yesTo(w.code()); !ok || !who.Equal(silent) {
		t.Error("the yes does not count")
	}
	if _, err := w.meet(silent, ""); err == nil || w.lets(home) {
		t.Error("something changes after the yes")
	}
}

func TestGuestGoesAlong(t *testing.T) {
	if s := nextLine("quiet plug.carried", "memory", "CCCC"); !strings.Contains(s, "plug.home=CCCC") || !strings.Contains(s, carried) {
		t.Error(s)
	}
	if s := nextLine("quiet plug.carried", "1", "CCCC"); strings.Contains(s, "plug.home") {
		t.Error(s)
	}
}

// Whoever just stands around at the window goes when others come.
func TestCrowd(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := &crowd{Listener: l}
	var out, in []net.Conn
	for range mostGuests + 5 {
		o, err := net.Dial("tcp", l.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		i, err := c.Accept()
		if err != nil {
			t.Fatal(err)
		}
		out, in = append(out, o), append(in, i)
	}
	gone := func(n int) bool {
		out[n].SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		_, err := out[n].Read(make([]byte, 1))
		return errors.Is(err, io.EOF)
	}
	if len(c.all) != mostGuests || !gone(0) || !gone(4) || gone(5) || gone(mostGuests+4) {
		t.Error("the wrong ones have gone", len(c.all))
	}
	for _, i := range in {
		i.Close()
	}
	if len(c.all) != 0 {
		t.Error("it counts some that have left", len(c.all))
	}
	for _, o := range out {
		o.Close()
	}
}
