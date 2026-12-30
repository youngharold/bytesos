// SPDX-License-Identifier: GPL-2.0-only
package tv

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"syscall"
)

// The door of each kind. With a port of its own in the address the others lie beside it just as usual
var doors = map[string]int{"roku": 8060, "lg": 3001, "samsung": 8002, "google": 6466}

func (s Set) at(port int) string {
	host, p, err := net.SplitHostPort(s.Address)
	if err != nil {
		return net.JoinHostPort(s.Address, strconv.Itoa(port))
	}
	n, _ := strconv.Atoi(p)
	return net.JoinHostPort(host, strconv.Itoa(n+port-doors[s.Kind]))
}

func dial(ctx context.Context, at string) (net.Conn, error) {
	if !Good(at) {
		return nil, ErrOutside
	}
	c, err := (&net.Dialer{Timeout: patience}).DialContext(ctx, "tcp", at)
	if errors.Is(err, syscall.ENETUNREACH) || errors.Is(err, syscall.ENETDOWN) { // so nobody can say that the TV is off
		return nil, ErrNet
	}
	if err != nil {
		return nil, ErrAway // the mistake itself has the address in it
	}
	return c, nil
}

// guard is for a TV: its certificate is signed by nobody that a computer knows. So we keep the print of
// the one that it has while somebody says yes at the TV, and talk to no other one later. Without a print
// any will do, and saw is it.
func guard(print string, own *tls.Certificate, saw *string) *tls.Config {
	t := &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12, CipherSuites: oldToo, VerifyConnection: func(s tls.ConnectionState) error {
		if len(s.PeerCertificates) == 0 {
			return ErrOther
		}
		is := printOf(s.PeerCertificates[0])
		if saw != nil {
			*saw = is
		}
		if print != "" && is != print {
			return ErrOther
		}
		return nil
	}}
	if own != nil { // also when the TV names others whose certificates it would like better
		t.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return own, nil }
	}
	return t
}

// oldToo are the usual ones, and four without fresh keys that a TV of some years can need
var oldToo = func() (all []uint16) {
	for _, c := range tls.CipherSuites() {
		all = append(all, c.ID)
	}
	return append(all, tls.TLS_RSA_WITH_AES_128_GCM_SHA256, tls.TLS_RSA_WITH_AES_256_GCM_SHA384, tls.TLS_RSA_WITH_AES_128_CBC_SHA, tls.TLS_RSA_WITH_AES_256_CBC_SHA)
}()

func printOf(c *x509.Certificate) string {
	s := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return hex.EncodeToString(s[:])
}

// secure is a connection to the TV with this print
func secure(ctx context.Context, at, print string, own *tls.Certificate, saw *string) (*tls.Conn, error) {
	c, err := dial(ctx, at)
	if err != nil {
		return nil, err
	}
	ctx, end := context.WithTimeout(ctx, patience)
	defer end()
	t := tls.Client(c, guard(print, own, saw))
	if err := t.HandshakeContext(ctx); err != nil {
		c.Close()
		return nil, whyNot(err)
	}
	return t, nil
}

// whyNot says it in our words. The mistakes themselves can have the address and the key in them
func whyNot(err error) error {
	var o *net.OpError
	switch {
	case errors.Is(err, ErrOther):
		return ErrOther
	case errors.Is(err, ErrNet):
		return ErrNet
	case errors.As(err, &o) && o.Op == "remote error": // it does not like our certificate
		return ErrKey
	}
	return ErrAway
}

// sent is what went wrong after the TV had got the question
type sent struct{ error }

func (s sent) Unwrap() error { return s.error }

// web asks something over HTTP. A TV that sends us to another place is not followed. This is not
// Go's own client, because that one writes whatever else comes from a TV into the log.
func web(ctx context.Context, method, at, path string, t *tls.Config) (int, []byte, error) {
	ctx, end := context.WithTimeout(ctx, patience)
	defer end()
	door, err := dial(ctx, at)
	if err != nil {
		return 0, nil, err
	}
	defer door.Close()
	defer context.AfterFunc(ctx, func() { door.Close() })()
	c := door
	if t != nil {
		c = tls.Client(c, t)
	}
	r, err := http.NewRequest(method, "http://"+at+path, nil)
	if err != nil {
		return 0, nil, ErrOdd
	}
	r.Close = true
	r.Header.Set("User-Agent", "bytesos")
	if err := r.Write(c); err != nil {
		return 0, nil, whyNot(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(io.LimitReader(c, mostAnswer)), r)
	if err != nil {
		return 0, nil, sent{whyNot(err)}
	}
	b, err := io.ReadAll(res.Body)
	if err != nil {
		return 0, nil, sent{whyNot(err)}
	}
	return res.StatusCode, b, nil
}

// text reads something that should be a string there, and can be anything
func text(m map[string]json.RawMessage, name string) string {
	var s string
	if json.Unmarshal(m[name], &s) == nil {
		return s
	}
	var n json.Number
	if json.Unmarshal(m[name], &n) == nil {
		return n.String()
	}
	return ""
}
