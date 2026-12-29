// Package link is the way two programs talk over the cable: the phone and the
// helper on the computer. It finds out that the right two have met, and nobody
// else can read along or change a word. See docs/helper.md.
package link

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"
)

const (
	Port       = 4243
	MaxMessage = 64 << 10 // no message is longer, in either direction
	hello      = "BytesOS helper 2"
	Quiet      = 15 * time.Second // so long without a word, and the other one is gone
	PersonTime = 5 * time.Minute  // for somebody to compare the digits
)

// The two ends of the cable have the same addresses on every phone. So the
// helper knows which of the computer's network cards is the phone, and the
// address says nothing about whose phone it is.
const (
	ComputerCard = "02:62:79:74:65:01"
	PhoneCard    = "02:62:79:74:65:02"
	PhoneAddress = "fe80::62:79ff:fe74:6502" // follows from PhoneCard

	PhoneAddress4 = "169.254.98.121" // for computers without IPv6
)

// Link is one talk between two programs, from the first word to the last.
type Link struct {
	Code string // six digits like "482 113", the same on both screens

	conn      net.Conn
	read      *bufio.Reader
	peek      chan bool // next is reading, until this is closed
	out, in   cipher.AEAD
	sending   sync.Mutex
	sent, got uint64
	open      bool
	quiet     time.Duration
}

// Meet makes a fresh key with whoever is on the other end. Two people at two
// screens then compare Code. This is the numeric comparison of Bluetooth: the
// phone first promises its number and shows it only when it has the other one,
// so that somebody in between has a single try with a chance of 1 in a million.
func Meet(conn net.Conn, phone bool) (*Link, error) {
	conn.SetDeadline(time.Now().Add(10 * time.Second))
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	own, number := key.PublicKey().Bytes(), make([]byte, 32)
	rand.Read(number)
	send := func(b ...[]byte) {
		for _, p := range b {
			if err == nil {
				_, err = conn.Write(p)
			}
		}
	}
	read := func(n int) []byte {
		b := make([]byte, n)
		if err == nil {
			_, err = io.ReadFull(conn, b)
		}
		return b
	}
	var computerKey, phoneKey, computerNumber, phoneNumber, other []byte
	if phone {
		word := read(len(hello))
		if err == nil && string(word) != hello {
			return nil, errors.New("that is not the helper, or another version of it")
		}
		other = read(32)
		computerKey, phoneKey, phoneNumber = other, own, number
		send([]byte(hello), own, promise(phoneKey, computerKey, phoneNumber))
		computerNumber = read(32)
		send(phoneNumber)
	} else {
		send([]byte(hello), own)
		word := read(len(hello))
		if err == nil && string(word) != hello {
			return nil, errors.New("that is not the phone, or another version of it")
		}
		other = read(32)
		computerKey, phoneKey, computerNumber = own, other, number
		promised := read(32)
		send(computerNumber)
		phoneNumber = read(32)
		if err == nil && subtle.ConstantTimeCompare(promised, promise(phoneKey, computerKey, phoneNumber)) != 1 {
			return nil, errors.New("somebody is in between")
		}
	}
	if err != nil {
		return nil, err
	}
	public, err := ecdh.X25519().NewPublicKey(other)
	if err != nil {
		return nil, err
	}
	secret, err := key.ECDH(public)
	if err != nil {
		return nil, err
	}
	all := sha256.New()
	for _, b := range [][]byte{[]byte("BytesOS digits"), computerKey, phoneKey, computerNumber, phoneNumber} {
		all.Write(b)
	}
	sum := all.Sum(nil)
	n := binary.BigEndian.Uint64(sum) % 1e6
	l := &Link{conn: conn, read: bufio.NewReader(conn), quiet: Quiet, Code: fmt.Sprintf("%03d %03d", n/1000, n%1000)}
	toPhone, err := direction(secret, sum, "to the phone")
	if err != nil {
		return nil, err
	}
	toComputer, err := direction(secret, sum, "to the computer")
	if err != nil {
		return nil, err
	}
	if l.out, l.in = toPhone, toComputer; phone {
		l.out, l.in = toComputer, toPhone
	}
	return l, nil
}

func promise(phoneKey, computerKey, number []byte) []byte {
	h := sha256.New()
	for _, b := range [][]byte{[]byte("BytesOS promise"), phoneKey, computerKey, number} {
		h.Write(b)
	}
	return h.Sum(nil)
}

func direction(secret, salt []byte, name string) (cipher.AEAD, error) {
	k, err := hkdf.Key(sha256.New, secret, salt, "BytesOS helper 2 "+name, 32)
	if err != nil {
		return nil, err
	}
	b, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(b)
}

type same struct {
	Same bool `json:"same"`
}

// Same waits until people on both ends have said that the digits are the same.
// ask gives the answer of the person on this end. Before that, Send and Receive
// refuse to work.
func (l *Link) Same(ask func() bool) error {
	l.conn.SetDeadline(time.Now().Add(PersonTime))
	heard := make(chan error, 1)
	go func() {
		var s same
		err := l.receive(&s)
		if err == nil && !s.Same {
			err = errors.New("the other side says the digits are not the same")
		}
		heard <- err
	}()
	said := make(chan bool, 1)
	go func() { said <- ask() }()
	late := time.After(PersonTime)
	var gone <-chan error
	var err error
	for waiting := 2; waiting > 0; {
		select {
		case <-late:
			err = errors.New("nobody has compared the digits")
		case err = <-gone:
			gone = nil
		case err = <-heard:
			waiting--
			if heard = nil; err == nil && said != nil {
				gone = l.next() // it has nothing more to say now, but its cable can be pulled
			}
		case yes := <-said:
			waiting--
			said = nil
			if err = l.send(same{yes}); err == nil && !yes {
				err = errors.New("the digits were not the same")
			}
		}
		if err != nil {
			l.conn.Close()
			return err
		}
	}
	l.open = true
	return nil
}

// next says when something more arrives, or that nothing more will
func (l *Link) next() <-chan error {
	c, seen := make(chan error, 1), make(chan bool)
	l.peek = seen
	go func() {
		_, err := l.read.Peek(1)
		close(seen)
		c <- err
	}()
	return c
}

var errNotYet = errors.New("nobody has compared the digits yet")

// Send sends one message.
func (l *Link) Send(v any) error {
	if !l.open {
		return errNotYet
	}
	return l.send(v)
}

func (l *Link) send(v any) error {
	var w bytes.Buffer
	e := json.NewEncoder(&w)
	e.SetEscapeHTML(false) // scripts are full of < and >
	if err := e.Encode(v); err != nil {
		return err
	}
	b := bytes.TrimSpace(w.Bytes())
	if len(b) > MaxMessage {
		return errors.New("this message is too long")
	}
	l.sending.Lock()
	defer l.sending.Unlock()
	head := make([]byte, 4, 4+len(b)+l.out.Overhead())
	binary.BigEndian.PutUint32(head, uint32(len(b)+l.out.Overhead()))
	packed := l.out.Seal(head, count(l.sent), b, head[:4])
	l.sent++
	if l.open {
		l.conn.SetWriteDeadline(time.Now().Add(l.quiet))
	}
	_, err := l.conn.Write(packed)
	return err
}

// Receive waits for the next message. A message that is too long, was changed
// on the way or does not have the form of v ends the talk.
func (l *Link) Receive(v any) error {
	if !l.open {
		return errNotYet
	}
	l.conn.SetReadDeadline(time.Now().Add(l.quiet))
	return l.receive(v)
}

func (l *Link) receive(v any) error {
	if l.peek != nil {
		<-l.peek
		l.peek = nil
	}
	head := make([]byte, 4)
	if _, err := io.ReadFull(l.read, head); err != nil {
		return err
	}
	n := binary.BigEndian.Uint32(head)
	if n < uint32(l.in.Overhead()) || n > uint32(MaxMessage+l.in.Overhead()) {
		return errors.New("a message of the wrong length")
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(l.read, b); err != nil {
		return err
	}
	b, err := l.in.Open(b[:0], count(l.got), b, head)
	if err != nil {
		return errors.New("a message that nobody with the key wrote")
	}
	l.got++
	return Read(b, v)
}

// Close ends the talk.
func (l *Link) Close() error { return l.conn.Close() }

// count numbers the messages, so that none can be left out, repeated or swapped
func count(n uint64) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint64(b[4:], n)
	return b
}
