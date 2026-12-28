// SPDX-License-Identifier: GPL-2.0-only
package door

import (
	"crypto/ed25519"
	"crypto/tls"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func key(t *testing.T, name string) ed25519.PrivateKey {
	k, err := Load(filepath.Join(t.TempDir(), "deep", name))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestKey(t *testing.T) {
	f := filepath.Join(t.TempDir(), "a", "key")
	one, err := Load(f)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := Load(f); err != nil || !again.Equal(one) {
		t.Error("another key the second time: ", err)
	}
	if i, _ := os.Stat(f); i.Mode().Perm() != 0o600 {
		t.Error("others can read the key: ", i.Mode())
	}
	os.WriteFile(f, []byte("AAAA\n"), 0o600)
	if _, err := Load(f); err == nil {
		t.Error("took a damaged key")
	}
	a, b := Public(one), Public(key(t, "b"))
	n, m := Random(), Random()
	c := Code(a, b, n, m)
	if len(c) != 7 || c != Code(a, b, n, m) || len(n) != 43 || n == m {
		t.Error("the code: ", c)
	}
	same := 0
	for range 200 { // whatever changes, the code is another one
		if c == Code(a, b, n, Random()) || c == Code(a, b, Random(), m) || c == Code(b, a, n, m) {
			same++
		}
	}
	if same > 1 || Commit(a, b, n) == Commit(a, b, m) || Commit(a, b, n) == Commit(b, a, n) {
		t.Error("too often the same: ", same)
	}
}

// talk lets a client with key c, who expects the device named wants, ask a
// server with key s that lets in only the device named lets.
func talk(t *testing.T, s, c ed25519.PrivateKey, lets, wants string, change func(*tls.Config)) error {
	sc, err := Config(s, Known(lets))
	if err != nil {
		t.Fatal(err)
	}
	l, err := tls.Listen("tcp", "127.0.0.1:0", sc)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got := make(chan string, 1)
	go func() {
		n, err := l.Accept()
		if err != nil {
			got <- ""
			return
		}
		defer n.Close()
		b := make([]byte, 5)
		if _, err := io.ReadFull(n, b); err == nil {
			n.Write([]byte("yes"))
		}
		got <- string(b)
	}()
	cc, err := Config(c, Known(wants))
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(cc)
	}
	n, err := tls.Dial("tcp", l.Addr().String(), cc)
	if err != nil {
		return err
	}
	defer n.Close()
	if _, err := n.Write([]byte("hello")); err != nil {
		return err
	}
	b := make([]byte, 3)
	if _, err := io.ReadFull(n, b); err != nil {
		if g := <-got; g == "hello" {
			t.Error("the server heard somebody it does not know")
		}
		return err
	}
	return nil
}

func TestDoor(t *testing.T) {
	home, phone, thief := key(t, "home"), key(t, "phone"), key(t, "thief")
	h, p := Name(Public(home)), Name(Public(phone))
	if err := talk(t, phone, home, h, p, nil); err != nil {
		t.Error("two that know each other: ", err)
	}
	if talk(t, phone, thief, h, p, nil) == nil {
		t.Error("the phone let a stranger in")
	}
	if talk(t, thief, home, h, p, nil) == nil {
		t.Error("home told a stranger")
	}
	if talk(t, phone, home, "", p, nil) == nil {
		t.Error("nobody is known, and still somebody came in")
	}
	if talk(t, phone, home, h, p, func(c *tls.Config) { c.Certificates = nil }) == nil {
		t.Error("came in without a key")
	}
	if talk(t, phone, home, h, p, func(c *tls.Config) { c.MinVersion, c.MaxVersion = tls.VersionTLS12, tls.VersionTLS12 }) == nil {
		t.Error("spoke the old language")
	}
	// A stolen certificate is of no use without its key
	if talk(t, phone, thief, h, p, func(c *tls.Config) {
		real, _ := Config(home, Known(p))
		c.Certificates = []tls.Certificate{{Certificate: real.Certificates[0].Certificate, PrivateKey: thief}}
	}) == nil {
		t.Error("came in with a copied certificate")
	}
}
