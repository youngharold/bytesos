// SPDX-License-Identifier: GPL-2.0-only
package tv

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A TV with Google TV or Android TV knows a remote control by its certificate. The first time it shows a
// code: whoever types it here has proven to both sides that nobody stands between them. After that the
// TV sends by itself whether it is on.

type google struct {
	s *Set
	c *googleLine
}

// googleKeys are numbers from Android's KeyEvent
var googleKeys = map[string]string{"up": "19", "down": "20", "left": "21", "right": "22", "ok": "23", "back": "4", "home": "3",
	"louder": "24", "quieter": "25", "mute": "164", "play": "85", "source": "178"}

const (
	powerKey = 26
	// what this end can do: answer calls, press keys, hear about power and volume, and open links
	ourFeatures = 1 | 2 | 32 | 64 | 512
	callsEach   = 16 * time.Second // the TV calls every five seconds
)

// ourCertificate is made for one TV, so that two of them cannot tell that it is the same device
func ourCertificate() (cert, key string, err error) {
	k, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return
	}
	// A device without a network can think that it is 1970, so these are not counted from now
	is := &x509.Certificate{SerialNumber: big.NewInt(1000), Subject: pkix.Name{CommonName: ourName}, NotBefore: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter: time.Date(2049, 12, 31, 0, 0, 0, 0, time.UTC), IsCA: true, BasicConstraintsValid: true, MaxPathLenZero: true, DNSNames: []string{"bytesos"}}
	b, err := x509.CreateCertificate(rand.Reader, is, is, k.Public(), k)
	if err != nil {
		return
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: b})),
		string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})), nil
}

func (s Set) own() (*tls.Certificate, error) {
	c, err := tls.X509KeyPair([]byte(s.Cert), []byte(s.Key))
	if err != nil {
		return nil, ErrKey
	}
	return &c, nil
}

func whoGoogle(ctx context.Context, address, name string) (Set, error) {
	s, print := Set{Kind: "google", Address: address, Name: readable(name)}, ""
	c, err := secure(ctx, s.at(6467), "", nil, &print)
	if c != nil {
		c.Close()
	}
	if print == "" { // it hangs up on a stranger, but not before it has shown who it is
		return s, err
	}
	if s.ID = "google " + print[:32]; s.Name == "" {
		s.Name = "Google TV"
	}
	return s, nil
}

// Pairing is a TV that shows a code now
type Pairing struct {
	s   Set
	own *tls.Certificate
	c   *tls.Conn
	mu  sync.Mutex
}

func polo(field int, b packet) packet { return packet(nil).num(1, 2).num(2, 200).part(field, b) }

// polos are the steps until the code is on the screen: what we say, and what the TV has to answer
var polos = []struct {
	field int
	say   packet
	then  int
}{
	{10, packet(nil).part(1, []byte("atvremote")).part(2, []byte(ourName)), 11},
	{20, packet(nil).part(1, packet(nil).num(1, 3).num(2, 6)).num(3, 1), 20}, // six signs, 0 to 9 and A to F, typed here
	{30, packet(nil).part(1, packet(nil).num(1, 3).num(2, 6)).num(2, 1), 31},
}

// Begin lets the TV show its code. Until Finish or Close the connection stays open
func Begin(ctx context.Context, s Set) (*Pairing, error) {
	if s.Kind != "google" || !Good(s.Address) {
		return nil, ErrUnknown
	}
	var err error
	s.Print = ""
	if s.Cert, s.Key, err = ourCertificate(); err != nil {
		return nil, ErrBusy
	}
	p := &Pairing{s: s}
	if p.own, err = s.own(); err != nil {
		return nil, err
	}
	var print string
	if p.c, err = secure(ctx, s.at(6467), "", p.own, &print); err != nil {
		return nil, err
	}
	if "google "+print[:32] != s.ID {
		p.Close()
		return nil, ErrOther
	}
	for _, x := range polos {
		if err := p.step(ctx, x.field, x.say, x.then); err != nil {
			p.Close()
			return nil, err
		}
	}
	return p, nil
}

// step says one thing, and reads until the answer to it is there
func (p *Pairing) step(ctx context.Context, field int, say packet, then int) error {
	stop := context.AfterFunc(ctx, p.Close)
	defer stop()
	if err := sendPacket(p.c, polo(field, say)); err != nil {
		return err
	}
	p.c.SetReadDeadline(time.Now().Add(3 * patience))
	for range 10 {
		b, err := readPacket(p.c)
		if err != nil {
			return err
		}
		nums, parts, ok := b.open()
		switch {
		case !ok:
			return ErrOdd
		case nums[2] == 402:
			return ErrCode
		case nums[2] != 200:
			return ErrNo
		}
		if _, ok := parts[then]; ok {
			return nil
		}
	}
	return ErrOdd
}

func (p *Pairing) Close() { p.c.Close() }

// Finish is the code that somebody has read from the TV. After ErrCode there can be another try, as long
// as the TV still shows it
func (p *Pairing) Finish(ctx context.Context, code string) (Set, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	b, err := hex.DecodeString(strings.Map(func(r rune) rune {
		if strings.ContainsRune(" -.:", r) {
			return -1
		}
		return r
	}, code))
	if err != nil || len(b) != 3 {
		return p.s, ErrCode
	}
	all := p.c.ConnectionState().PeerCertificates
	theirs, ok := all[0].PublicKey.(*rsa.PublicKey)
	if !ok {
		return p.s, ErrOdd
	}
	ours := p.own.PrivateKey.(*rsa.PrivateKey).PublicKey
	h := sha256.New()
	for _, k := range []*rsa.PublicKey{&ours, theirs} {
		h.Write(k.N.Bytes())
		h.Write(big.NewInt(int64(k.E)).Bytes())
	}
	h.Write(b[1:])
	sum := h.Sum(nil)
	if sum[0] != b[0] { // a wrong sign, or somebody stands between the TV and us
		return p.s, ErrCode
	}
	if err := p.step(ctx, 40, packet(nil).part(1, sum), 41); err != nil {
		return p.s, err
	}
	p.Close()
	// The door for the keys can have a certificate of its own. This is the moment to remember it
	var print string
	c, err := secure(ctx, p.s.at(6466), "", p.own, &print)
	if err != nil {
		return p.s, err
	}
	c.Close()
	s := p.s
	s.Print = print
	return s, nil
}

// googleLine is an open connection. The TV talks on it by itself
type googleLine struct {
	c     *tls.Conn
	mu    sync.Mutex
	on    bool
	why   error
	ready chan struct{} // it has said whether it is on
	dead  chan struct{}
}

func (l *googleLine) alive() bool {
	if l == nil {
		return false
	}
	select {
	case <-l.dead:
		return false
	default:
		return true
	}
}

func (l *googleLine) send(field int, b packet) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return sendPacket(l.c, packet(nil).part(field, b))
}

func (l *googleLine) reads() {
	defer close(l.dead)
	defer l.c.Close()
	said, can := false, uint64(ourFeatures) // what both of us can do
	for {
		l.c.SetReadDeadline(time.Now().Add(callsEach))
		b, err := readPacket(l.c)
		if err != nil {
			l.mu.Lock()
			l.why = err
			l.mu.Unlock()
			return
		}
		_, parts, ok := b.open()
		if !ok {
			continue
		}
		if p, ok := parts[1]; ok { // what it can do, and we say the same about us
			nums, _, _ := p.open()
			us := packet(nil).num(3, 1).part(4, []byte("1")).part(5, []byte("atvremote")).part(6, []byte("1.0.0"))
			can &= nums[1]
			err = l.send(1, packet(nil).num(1, can).part(2, us))
		} else if _, ok := parts[2]; ok {
			err = l.send(2, packet(nil).num(1, can))
		} else if p, ok := parts[8]; ok { // are you still there
			nums, _, _ := p.open()
			err = l.send(9, packet(nil).num(1, nums[1]))
		} else if p, ok := parts[40]; ok {
			nums, _, ok := p.open()
			if !ok {
				continue
			}
			l.mu.Lock()
			l.on = nums[1] != 0
			l.mu.Unlock()
			if !said {
				said = true
				close(l.ready)
			}
		}
		if err != nil {
			return
		}
	}
}

func (g *google) open(ctx context.Context) error {
	if g.c.alive() {
		return nil
	}
	g.rest()
	own, err := g.s.own()
	if err != nil {
		return err
	}
	c, err := secure(ctx, g.s.at(6466), g.s.Print, own, nil)
	if err != nil {
		return err
	}
	l := &googleLine{c: c, ready: make(chan struct{}), dead: make(chan struct{})}
	go l.reads()
	ctx, end := context.WithTimeout(ctx, 2*patience)
	defer end()
	select {
	case <-l.ready:
		g.c = l
		return nil
	case <-l.dead:
		l.mu.Lock()
		defer l.mu.Unlock()
		if errors.Is(l.why, ErrKey) {
			return ErrKey
		}
		return ErrAway
	case <-ctx.Done():
		c.Close()
		return ErrAway
	}
}

func (g *google) look(ctx context.Context) (State, error) {
	if err := g.open(ctx); err != nil {
		return State{}, err
	}
	g.c.mu.Lock()
	defer g.c.mu.Unlock()
	return State{Known: true, On: g.c.on}, nil
}

func (g *google) key(ctx context.Context, code int) error {
	if err := g.open(ctx); err != nil {
		return err
	}
	const short = 3 // down and up again
	return g.c.send(10, packet(nil).num(1, uint64(code)).num(2, short))
}

func (g *google) press(ctx context.Context, key string) error {
	n, _ := strconv.Atoi(googleKeys[key])
	return g.key(ctx, n)
}

// power has only one key for both. So it looks right before it presses that
func (g *google) power(ctx context.Context, on bool) (told bool, err error) {
	is, err := g.look(ctx)
	if err != nil || is.On == on {
		return false, err
	}
	err = g.key(ctx, powerKey)
	return err == nil, err
}

// It does not say which apps it has
func (g *google) choices(context.Context) ([]Choice, error) { return nil, nil }
func (g *google) choose(context.Context, Choice) error      { return ErrCannot }

func (g *google) rest() {
	if g.c != nil {
		g.c.c.Close()
	}
	g.c = nil
}
