// SPDX-License-Identifier: GPL-2.0-only

// Package wifi joins a WPA2 network and stays joined. It is a small station for a
// computer that has no other programs: WPA2-Personal with AES-CCMP only. It refuses
// anything weaker, and networks that insist on WPA3.
//
// This file is the part that strangers can talk to over the air: which network
// fits, and the exchange of keys. It knows nothing about the kernel, so it can be
// tested everywhere.
package wifi

import (
	"bytes"
	"crypto/aes"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha1"
	"encoding/binary"
	"errors"
	"time"
)

// Near is a network that can be heard here. Its name comes from strangers.
type Near struct {
	Name []byte `json:"name"`
	Fits bool   `json:"fits"` // we could join it
	DBm  int    `json:"dbm"`
}

// Key makes the master key of a network from its password. Only this key travels
// and is kept, never the password itself.
func Key(password, network string) ([]byte, error) {
	if len(password) < 8 || len(password) > 63 {
		return nil, errors.New("a Wi-Fi password has 8 to 63 characters")
	}
	if len(network) < 1 || len(network) > 32 {
		return nil, errors.New("the name of a network has 1 to 32 letters")
	}
	return pbkdf2.Key(sha1.New, password, []byte(network), 4096, 32)
}

func mac(key, data []byte) []byte {
	h := hmac.New(sha1.New, key)
	h.Write(data)
	return h.Sum(nil)
}

// prf is the pseudo-random function of IEEE 802.11
func prf(key []byte, label string, data []byte, n int) (out []byte) {
	b := append(append([]byte(label), 0), data...)
	for i := byte(0); len(out) < n; i++ {
		out = append(out, mac(key, append(b[:len(b):len(b)], i))...)
	}
	return out[:n]
}

// unwrap takes an AES key wrap apart, RFC 3394. nil means that it was changed.
func unwrap(kek, in []byte) []byte {
	n := len(in)/8 - 1
	if len(in)%8 != 0 || n < 2 {
		return nil
	}
	c, err := aes.NewCipher(kek)
	if err != nil {
		return nil
	}
	b, out := make([]byte, 16), bytes.Clone(in[8:])
	a := binary.BigEndian.Uint64(in)
	for j := 5; j >= 0; j-- {
		for i := n; i > 0; i-- {
			binary.BigEndian.PutUint64(b, a^uint64(n*j+i))
			copy(b[8:], out[(i-1)*8:i*8])
			c.Decrypt(b, b)
			a = binary.BigEndian.Uint64(b)
			copy(out[(i-1)*8:], b[8:])
		}
	}
	if a != 0xa6a6a6a6a6a6a6a6 {
		return nil
	}
	return out
}

// element finds one piece of what an access point says about itself
func element(p []byte, id byte) []byte {
	for len(p) >= 2 && int(p[1])+2 <= len(p) {
		if p[0] == id {
			return p[2 : 2+int(p[1])]
		}
		p = p[2+int(p[1]):]
	}
	return nil
}

// WrongPassword is part of what a station says when the network does not take its key
const WrongPassword = "the password may be wrong"

const rsnID = 0x30 // the element about security

var (
	ccmp = []byte{0, 0x0f, 0xac, 4}
	psk  = []byte{0, 0x0f, 0xac, 2}
	// What we ask for: AES for everything, WPA2-Personal
	ours = []byte{rsnID, 20, 1, 0, 0, 0x0f, 0xac, 4, 1, 0, 0, 0x0f, 0xac, 4, 1, 0, 0, 0x0f, 0xac, 2, 0, 0}
)

// fits: does this security allow WPA2-Personal with AES, and nothing weaker for all?
func fits(p []byte) bool {
	if len(p) < 6 || p[0] != 1 || p[1] != 0 || !bytes.Equal(p[2:6], ccmp) {
		return false
	}
	p = p[6:]
	has := func(want []byte) (found, ok bool) {
		if len(p) < 2 {
			return false, false
		}
		n := int(binary.LittleEndian.Uint16(p))
		if p = p[2:]; len(p) < 4*n {
			return false, false
		}
		for ; n > 0; n-- {
			found = found || bytes.Equal(p[:4], want)
			p = p[4:]
		}
		return found, true
	}
	if found, ok := has(ccmp); !found || !ok {
		return false
	}
	if found, ok := has(psk); !found || !ok {
		return false
	}
	return len(p) < 2 || p[0]&0x40 == 0 // the network insists on protected management frames
}

// setter gives keys to the network card
type setter interface {
	pair(key []byte) error                  // for this station alone
	group(index int, key, seq []byte) error // for what everybody hears
	open() error                            // from now on data may flow
}

const (
	infoPair    = 0x0008
	infoInstall = 0x0040
	infoAck     = 0x0080
	infoMIC     = 0x0100
	infoSecure  = 0x0200
	infoError   = 0x0400
	infoRequest = 0x0800
	infoCrypt   = 0x1000

	header = 99 // of a message, before its data
)

// exchange is the talk about keys with one access point
type exchange struct {
	ap, me [6]byte
	pmk    []byte
	rsn    []byte // the security in its announcement
	card   setter
	send   func([]byte) error
	now    func() time.Time

	snonce, ptk, replay []byte
	gtk                 [4][]byte
	second              int64 // limit on answers to message 1
	answers             int
}

var (
	errOther = errors.New("the network's security does not match its announcement")
	errGroup = errors.New("the network did not say its group key")
)

func (x *exchange) reply(info int, replay, nonce, kck, data []byte) error {
	b := make([]byte, header, header+len(data))
	b[0], b[1], b[4] = 1, 3, 2
	binary.BigEndian.PutUint16(b[2:], uint16(header-4+len(data)))
	binary.BigEndian.PutUint16(b[5:], uint16(info|2|infoMIC))
	copy(b[9:17], replay)
	copy(b[17:49], nonce)
	binary.BigEndian.PutUint16(b[97:], uint16(len(data)))
	b = append(b, data...)
	copy(b[81:97], mac(kck, b))
	return x.send(b)
}

func (x *exchange) pairKey(anonce []byte) []byte {
	low := func(a, b []byte) []byte {
		if bytes.Compare(a, b) > 0 {
			a, b = b, a
		}
		return append(bytes.Clone(a), b...)
	}
	return prf(x.pmk, "Pairwise key expansion", append(low(x.ap[:], x.me[:]), low(anonce, x.snonce)...), 48)
}

// on reads one message. up says that the link is ready to use. An error means that
// this access point must be left. Whatever does not fit is ignored: anybody can
// send anything here.
func (x *exchange) on(from [6]byte, b []byte) (up bool, err error) {
	if len(b) < header || b[1] != 3 || b[4] != 2 || from != x.ap {
		return
	}
	size := int(binary.BigEndian.Uint16(b[2:])) + 4
	n := int(binary.BigEndian.Uint16(b[97:]))
	if size > len(b) || size < header || n > size-header {
		return
	}
	b = bytes.Clone(b[:size])
	info, replay, nonce, seq, data := int(binary.BigEndian.Uint16(b[5:])), b[9:17], b[17:49], b[65:73], b[header:header+n]
	if info&7 != 2 || info&infoAck == 0 || info&(infoError|infoRequest) != 0 {
		return
	}
	// Every message carries a number higher than any genuine one before it
	if x.replay != nil && bytes.Compare(replay, x.replay) <= 0 {
		return
	}
	if info&infoPair != 0 && info&infoMIC == 0 {
		// Message 1. Anybody can forge it, so it changes nothing but our own random
		// number, and that only once in an exchange. There is a limit, but one that is
		// hard to use up, or the genuine message would get no answer
		if s := x.now().Unix(); s != x.second {
			x.second, x.answers = s, 0
		}
		if x.answers++; x.answers > 200 {
			return
		}
		if x.snonce == nil {
			x.snonce = make([]byte, 32)
			rand.Read(x.snonce)
		}
		return false, x.reply(infoPair, replay, x.snonce, x.pairKey(nonce)[:16], ours)
	}
	// Everything else must carry a checksum that only the network can make
	if info&infoMIC == 0 {
		return
	}
	got := bytes.Clone(b[81:97])
	clear(b[81:97])
	genuine := func(key []byte) bool { return key != nil && hmac.Equal(mac(key[:16], b)[:16], got) }
	var key, fresh []byte
	if info&infoPair != 0 && x.snonce != nil {
		if fresh = x.pairKey(nonce); genuine(fresh) {
			key = fresh
		}
	}
	if key == nil && genuine(x.ptk) {
		key = x.ptk
	}
	if key == nil {
		return
	}
	x.replay = bytes.Clone(replay)
	if info&infoCrypt == 0 {
		return
	}
	plain := unwrap(key[16:32], data)
	if plain == nil {
		return
	}
	if info&infoPair == 0 { // a new group key
		if err := x.groupKey(plain, seq); err != nil {
			return false, err
		}
		return false, x.reply(infoSecure, replay, nil, key, nil)
	}
	if info&infoInstall == 0 {
		return
	}
	// Message 3. The network must offer the same security as in its announcement
	if r := element(plain, rsnID); r == nil || !bytes.Equal(r, x.rsn) {
		return false, errOther
	}
	if err := x.reply(infoPair|infoSecure, replay, nil, key, nil); err != nil {
		return false, err
	}
	// A repeated message 3 gets its answer, but the key is not set again: that would
	// reset its counter, and the same numbers would protect two different packets
	if x.ptk != nil && hmac.Equal(x.ptk, key) {
		return true, nil
	}
	if err := x.card.pair(key[32:48]); err != nil {
		return false, err
	}
	x.ptk, x.snonce = key, nil // the next exchange gets a new random number
	if err := x.groupKey(plain, seq); err != nil {
		return false, err
	}
	return true, x.card.open()
}

// groupKey takes the key for everybody out of the data and sets it
func (x *exchange) groupKey(p, seq []byte) error {
	for len(p) >= 2 && int(p[1])+2 <= len(p) {
		e := p[2 : 2+int(p[1])]
		if p[0] == 0xdd && len(e) == 22 && bytes.Equal(e[:4], []byte{0, 0x0f, 0xac, 1}) {
			i, key := int(e[4]&3), e[6:]
			if i == 0 {
				return errGroup
			}
			for _, old := range x.gtk { // never the same key again, see above
				if old != nil && hmac.Equal(old, key) {
					return nil
				}
			}
			if err := x.card.group(i, key, seq[:6]); err != nil {
				return err
			}
			x.gtk[i] = bytes.Clone(key)
			return nil
		}
		p = p[2+int(p[1]):]
	}
	return errGroup
}
