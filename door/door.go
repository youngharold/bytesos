// SPDX-License-Identifier: GPL-2.0-only

// Package door is how the devices of a house talk to each other when more than
// a report is at stake. Every device has a key of its own and no other proof.
// Two that know each other's keys can talk, nobody else can, and nobody on the
// way can listen. Two that do not know each other yet show a person the same
// code.
package door

import (
	"bytes"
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
	if err := os.WriteFile(file+".new", []byte(base64.RawURLEncoding.EncodeToString(key.Seed())+"\n"), 0o600); err != nil {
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

// Code is what both sides show a person who should say whether these two mean
// each other.
func Code(one, other ed25519.PublicKey) string {
	if bytes.Compare(one, other) > 0 {
		one, other = other, one
	}
	h := sha256.New()
	h.Write([]byte("BytesOS code\n"))
	h.Write(one)
	h.Write(other)
	return fmt.Sprintf("%04d", binary.BigEndian.Uint64(h.Sum(nil))%10000)
}

// Config is for both ends. may is asked about the key of the other one, before
// a single byte goes through.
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
