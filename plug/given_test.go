package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/door"
	"bytesos/programs/keep"
)

func TestGiven(t *testing.T) {
	k, err := door.Load(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	conf, err := door.Config(k, nil)
	if err != nil {
		t.Fatal(err)
	}
	x, err := x509.ParseCertificate(conf.Certificates[0].Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	d := &doorway{root: t.TempDir(), key: k, phone: door.Public(k)}
	put := func(d *doorway, method, body string) (int, string) {
		w, r := httptest.NewRecorder(), httptest.NewRequest(method, "/program", strings.NewReader(body))
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{x}}
		d.handler(nil, nil, nil).ServeHTTP(w, r)
		return w.Code, strings.TrimSpace(w.Body.String())
	}
	if c, _ := put(d, "PUT", `{"text":"x"}`); c != 404 { // the phone says then that this one is too old
		t.Error("a computer without programs:", c)
	}
	var got []keep.Program
	var fails error
	d.receive = func(_ context.Context, l keep.Program, _ int) (string, error) {
		if got = append(got, l); fails != nil {
			return "", fails
		}
		return l.Name + " 2", nil
	}
	if c, s := put(d, "PUT", `{"text":"# Tea\n","wish":"tea","state":{"a":1}}`); c != 200 || s != "Tea 2" || len(got) != 1 || got[0].State != nil || got[0].Text != "# Tea\n" {
		t.Error(c, s, got)
	}
	for _, bad := range []string{"", "{}", strings.Repeat("x", keep.MostSent+1), `{"text":"` + strings.Repeat("x", 40<<10) + `"}`} {
		if c, _ := put(d, "PUT", bad); c != 400 || len(got) != 1 {
			t.Errorf("%.20q: %d", bad, c)
		}
	}
	for _, m := range []string{"GET", "POST", "DELETE"} { // nobody is told what is here
		if c, _ := put(d, m, ""); c != 405 {
			t.Error(m, c)
		}
	}
	fails = errors.New("line 3: a mistake")
	if c, s := put(d, "PUT", `{"text":"x"}`); c != 422 || s != "line 3: a mistake" {
		t.Error(c, s)
	}
	fails = keep.NotIts{Err: errors.New("there is no room for it here")}
	if c, _ := put(d, "PUT", `{"text":"x"}`); c != 503 {
		t.Error(c)
	}
	fails = errTrying
	if c, _ := put(d, "PUT", `{"text":"x"}`); c != 409 {
		t.Error("two at a time:", c)
	}
	wait := &doorway{root: t.TempDir(), key: k, phone: door.Public(k), waits: true, sent: map[string]bool{}, receive: d.receive}
	n := len(got)
	if c, _ := put(wait, "PUT", `{"text":"x"}`); c == 200 || len(got) != n {
		t.Error("before anybody there has said yes:", c)
	}
}

// A sender that stops in the middle keeps nobody else waiting
func TestGivenHalf(t *testing.T) {
	var got int
	d := &doorway{receive: func(ctx context.Context, l keep.Program, _ int) (string, error) { got++; return l.Name, ctx.Err() }}
	srv := httptest.NewServer(http.HandlerFunc(d.given))
	defer srv.Close()
	half, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer half.Close()
	io.WriteString(half, "PUT /program HTTP/1.1\r\nHost: x\r\nContent-Length: 100\r\n\r\n{\"text\":")
	time.Sleep(50 * time.Millisecond)
	r, _ := http.NewRequest("PUT", srv.URL+"/program", strings.NewReader(`{"text":"# Tea\n"}`))
	res, err := http.DefaultClient.Do(r)
	if err != nil || res.StatusCode != 200 || got != 1 {
		t.Fatal(res, err, got)
	}
	res.Body.Close()
}

// The phone cannot fill the list. Home and whoever sits here can always add one
func TestGivenRoom(t *testing.T) {
	_, f, _ := ed25519.GenerateKey(rand.Reader)
	_, other, _ := ed25519.GenerateKey(rand.Reader)
	var most []int
	d := &doorway{friend: door.Public(f), receive: func(_ context.Context, l keep.Program, n int) (string, error) {
		most = append(most, n)
		return l.Name, nil
	}}
	for _, k := range []ed25519.PrivateKey{f, other} {
		r := httptest.NewRequest("PUT", "/program", strings.NewReader(`{"name":"x","text":"def show(s): return []"}`))
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{PublicKey: door.Public(k)}}}
		d.given(httptest.NewRecorder(), r)
	}
	if len(most) != 2 || most[0] != keep.Most-10 || most[1] != keep.Most {
		t.Error(most)
	}
}
