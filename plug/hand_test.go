package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"bytesos/door"
)

// The phone may bring one job with one name, by hand, and only when BytesOS is on the disk
func TestHand(t *testing.T) {
	k := door.Public(ed25519.NewKeyFromSeed(append(make([]byte, 31), 7)))
	var began Job
	s := &workshop{dir: t.TempDir(), all: map[string]*work{}, free: func() int { return 4000 },
		begin: func(_ string, j Job, _ inside, _ io.Writer) (func() error, func(), error) {
			began = j
			return nil, nil, os.ErrInvalid
		}}
	os.MkdirAll(s.dir+"/parts", 0o755)
	there := false
	never := ""
	d := &doorway{root: "/", phone: k, bring: func() (*workshop, string) {
		if there {
			return s, ""
		}
		return nil, never
	}}
	h := d.handler(func() []byte { return []byte("{}") }, func() []byte { return nil }, nil)
	ask := func(hand, method, path, body string) int {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{PublicKey: k}}}
		if hand != "" {
			r.Header.Set(door.Hand, hand)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	x := sha256.Sum256([]byte("weights"))
	sum := hex.EncodeToString(x[:])
	for _, a := range []struct {
		there              bool
		hand, method, path string
		want               int
	}{
		{false, "yes", "GET", "/part?sum=" + sum, 425}, {false, "yes", "PUT", "/part?sum=" + sum, 425}, {false, "yes", "PUT", "/work?name=ai", 425}, {false, "", "GET", "/part?sum=" + sum, 403},
		{true, "", "GET", "/part?sum=" + sum, 403}, {true, "", "PUT", "/part?sum=" + sum, 403}, {true, "", "PUT", "/work?name=ai", 403}, {true, "", "GET", "/work", 403},
		{true, "yes", "GET", "/part?sum=" + sum, 404}, {true, "yes", "PUT", "/part?sum=" + sum, 200}, {true, "yes", "GET", "/part?sum=" + sum, 200},
		{true, "yes", "PUT", "/work?name=other", 403}, {true, "yes", "GET", "/work", 403}, {true, "yes", "DELETE", "/work?name=ai", 405}, {true, "yes", "GET", "/talk/ai/", 404},
	} {
		there = a.there
		if got := ask(a.hand, a.method, a.path, "weights"); got != a.want {
			t.Errorf("%v %q %s %s: %d, not %d", a.there, a.hand, a.method, a.path, got, a.want)
		}
	}
	there, never = false, "only after its next start"
	if got := ask("yes", "GET", "/part?sum="+sum, ""); got != 410 {
		t.Error("it has to give up at once: ", got)
	}
	if began.Run != nil {
		t.Error("something runs")
	}
}

func TestMayBring(t *testing.T) {
	for i, x := range []struct {
		byPhone, shop, noShop bool
		made, key, shelved    string
		ok                    bool
		never                 string
	}{
		{true, false, false, "new", "new", "", false, ""},                            // it was put there a moment ago
		{true, true, false, "new", "new", "", false, ""},                             // the first program has not seen it yet
		{true, true, false, "new", "new", "old", false, ""},                          // the same, on top of another one
		{true, true, false, "new", "new", "new", true, ""},                           //
		{true, true, false, "new", "old", "new", false, "only after its next start"}, // somebody else has the say
		{true, false, false, "new", "old", "", false, "only after its next start"},   //
		{true, false, true, "new", "new", "", false, "no program can run here"},      //
		{false, true, false, "new", "new", "new", false, ""},                         // it was not the phone
		{true, true, false, "", "", "", false, ""},                                   // there is none
		{true, true, false, "", "old", "", false, ""},                                //
	} {
		if ok, never := mayBring(x.byPhone, x.shop, x.noShop, x.made, x.key, x.shelved); ok != x.ok || never != x.never {
			t.Error(i, ok, never)
		}
	}
}
