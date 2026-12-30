// SPDX-License-Identifier: GPL-2.0-only

// Package door is how the devices of a house talk to each other when more than
// a report is at stake. Every device has a key of its own and no other proof.
// Two that know each other's keys can talk, nobody else can, and nobody on the
// way can listen.
package door

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Port is where a door is, on the cable and at home
const Port = 4244

// Load reads the key of this device from a file. The first time it makes one.
func Load(file string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(file)
	if err == nil {
		seed, err := base64.RawURLEncoding.DecodeString(string(bytes.TrimSpace(b)))
		if err != nil || len(seed) != ed25519.SeedSize {
			return nil, errors.New(file + " is no key")
		}
		return ed25519.NewKeyFromSeed(seed), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return nil, err
	}
	// In one step: half a key would lock this device out for good
	f, err := os.OpenFile(file+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	_, err = fmt.Fprintln(f, base64.RawURLEncoding.EncodeToString(key.Seed()))
	if err := errors.Join(err, f.Sync(), f.Close()); err != nil {
		return nil, err
	}
	return key, os.Rename(file+".new", file)
}

// Name is what others know a device by: its public key.
func Name(key ed25519.PublicKey) string { return base64.RawURLEncoding.EncodeToString(key) }

// Public is the half of a key that everybody may know.
func Public(key ed25519.PrivateKey) ed25519.PublicKey { return key.Public().(ed25519.PublicKey) }

// Known accepts the one device with this name.
func Known(name string) func(ed25519.PublicKey) bool {
	return func(k ed25519.PublicKey) bool { return name != "" && Name(k) == name }
}

// Two devices that do not know each other yet show a person the same code. With
// the keys alone, somebody in between could try keys of their own until the code
// fits, which takes a tenth of a second. So the computer first commits itself to
// a random number, then the phone says one of its own, and only then the
// computer shows what it had. Whoever is in between has one chance in a million
// each time, and cannot try in secret.

// Random is what each side adds to the code.
func Random() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func digest(what string, computer, phone ed25519.PublicKey, more ...string) []byte {
	h := sha256.New()
	fmt.Fprintf(h, "BytesOS %s\n%s\n%s\n", what, Name(computer), Name(phone))
	for _, m := range more {
		fmt.Fprintf(h, "%d %s\n", len(m), m)
	}
	return h.Sum(nil)
}

// Commit is what the computer says before it knows the phone's number.
func Commit(computer, phone ed25519.PublicKey, own string) string {
	return base64.RawURLEncoding.EncodeToString(digest("commitment", computer, phone, own))
}

// Code is what both sides show: six digits.
func Code(computer, phone ed25519.PublicKey, own, other string) string {
	n := binary.BigEndian.Uint64(digest("code", computer, phone, own, other)) % 1e6
	return fmt.Sprintf("%03d %03d", n/1000, n%1000)
}

// Question is what home asks on its own network to find the computers that
// belong to it. Others do not answer it.
func Question(home ed25519.PublicKey) string { return "BytesOS? " + Name(home) }

// Straight is a client that goes to the device at the other end and nowhere
// else, whatever that one answers.
func Straight(dial func(ctx context.Context) (net.Conn, error)) *http.Client {
	return &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("it sends us elsewhere") },
		Transport:     telling{Transport(dial)},
	}
}

// Clock is the header in which home says what time it is where home is. An old computer
// often knows neither the time nor the place.
const Clock = "Clock"

type telling struct{ *http.Transport }

func (t telling) RoundTrip(r *http.Request) (*http.Response, error) {
	if now := time.Now(); r.Header.Get(Clock) == "" && now.Year() >= 2026 { // the phone passes on what home has said
		r = r.Clone(r.Context())
		r.Header.Set(Clock, now.Format(time.RFC3339))
	}
	return t.Transport.RoundTrip(r)
}

// Hand is the header that a phone puts on what the person who holds it wants to know or to do.
// What comes from home through the phone never has it.
const Hand = "Hand"

// Obeys is in the answer of an installed computer when it obeys the one that asks, and does not
// only let it do a few things
const Obeys = "Obeys"

// Good says whether that can be the name of a device
func Good(name string) bool {
	b, err := base64.RawURLEncoding.DecodeString(name)
	return err == nil && len(b) == ed25519.PublicKeySize && len(name) == base64.RawURLEncoding.EncodedLen(ed25519.PublicKeySize)
}

// Transport is the way to that one device
func Transport(dial func(ctx context.Context) (net.Conn, error)) *http.Transport {
	return &http.Transport{
		Proxy: nil, DisableCompression: true, IdleConnTimeout: 20 * time.Second, MaxResponseHeaderBytes: 8 << 10,
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("only through the door")
		},
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
	}
}

// Config is for both ends. may is asked about the key of the other one, before
// a single byte goes through. It must only compare: at that moment the other one
// has not yet proved that the key belongs to it.
func Config(key ed25519.PrivateKey, may func(ed25519.PublicKey) bool) (*tls.Config, error) {
	// Nobody looks at the dates: an old computer often does not know the year
	t := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "BytesOS"},
		NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)}
	c, err := x509.CreateCertificate(rand.Reader, t, t, key.Public(), key)
	if err != nil {
		return nil, err
	}
	return &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{c}, PrivateKey: key}},
		MinVersion:   tls.VersionTLS13,
		ClientAuth:   tls.RequireAnyClientCert,
		// No authority stands behind these keys. They are compared one by one below.
		InsecureSkipVerify:     true,
		SessionTicketsDisabled: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			if k := Other(&s); k != nil && may(k) {
				return nil
			}
			return errors.New("we do not know each other")
		},
	}, nil
}

// Other is the key of the one at the other end, or nothing.
func Other(s *tls.ConnectionState) ed25519.PublicKey {
	if s == nil || len(s.PeerCertificates) != 1 {
		return nil
	}
	k, _ := s.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	return k
}
