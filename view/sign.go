// SPDX-License-Identifier: GPL-2.0-only
package view

import (
	"bytes"
	"crypto/aes"
	"crypto/des"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math/big"
	"math/bits"
	"net"
)

// The ways of signing in that this knows. Only one of them hides the picture on its way through
// the house, so nobody uses the others over the internet.
const (
	free     = 1
	password = 2
	secret   = 19 // VeNCrypt: everything is encrypted, and then comes one of the three below
	withName = 30 // name and password, as on a Mac

	secretFree     = 260
	secretPassword = 261
	secretWithName = 262
)

// Other is what Open says when the seal is not the one that it was told. Seal is the one that is
// there now, or nothing when that computer does not encrypt any more.
type Other struct{ Seal string }

func (o *Other) Error() string {
	if o.Seal == "" {
		return "it has always encrypted its picture, and now it does not"
	}
	return "it shows another certificate than the last time"
}

// errOpen comes from a server that encrypts only without saying who it is. Perhaps it also takes
// people without any of that.
var errOpen = errors.New("it does not say who it is")

// hide encrypts the connection. Such a server has mostly made its certificate itself, so nobody
// can say that it is a good one. But it has to be the same as the last time.
func (v *View) hide(who, word, seal string) (way int, err error) {
	b, err := v.take(2)
	if err != nil {
		return 0, err
	}
	if b[0] == 0 && b[1] < 2 {
		return 0, No("it wants people to sign in in a way that I do not know")
	}
	if _, err := v.conn.Write([]byte{0, 2}); err != nil {
		return 0, err
	}
	if b, err = v.take(2); err != nil {
		return 0, err
	}
	if b[0] != 0 {
		return 0, errStrange
	}
	if b, err = v.take(4 * int(b[1])); err != nil {
		return 0, err
	}
	kinds := map[uint32]bool{}
	for ; len(b) > 0; b = b[4:] {
		kinds[binary.BigEndian.Uint32(b)] = true
	}
	kind := uint32(0)
	switch {
	case who != "" && kinds[secretWithName]:
		kind, way = secretWithName, withName
	case word != "" && kinds[secretPassword]:
		kind, way = secretPassword, password
	case kinds[secretFree]:
		kind, way = secretFree, free
	case kinds[secretPassword]:
		return 0, No("it wants a password")
	case kinds[secretWithName]:
		return 0, No("it wants a name and a password")
	case seal != "":
		return 0, &Other{}
	default:
		return 0, errOpen
	}
	if _, err := v.conn.Write(binary.BigEndian.AppendUint32(nil, kind)); err != nil {
		return 0, err
	}
	if b, err = v.take(1); err != nil {
		return 0, err
	}
	if b[0] != 1 || v.r.Buffered() > 0 { // nothing may come before it is encrypted
		return 0, errStrange
	}
	c := tls.Client(v.conn, &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true, VerifyConnection: func(s tls.ConnectionState) error {
		sum := sha256.Sum256(s.PeerCertificates[0].Raw)
		if v.Seal = hex.EncodeToString(sum[:]); seal != "" && v.Seal != seal {
			return &Other{v.Seal}
		}
		return nil
	}})
	if err := c.Handshake(); err != nil {
		if o := (*Other)(nil); errors.As(err, &o) {
			return 0, o
		}
		if e := net.Error(nil); errors.As(err, &e) && e.Timeout() {
			return 0, err
		}
		return 0, errors.New("it cannot agree with me on how to encrypt")
	}
	v.conn = c
	v.r.Reset(c)
	return way, nil
}

// plainly is a name and a password as they are, which only an encrypted line may carry
func (v *View) plainly(who, word string) error {
	b := binary.BigEndian.AppendUint32(nil, uint32(len(who)))
	b = binary.BigEndian.AppendUint32(b, uint32(len(word)))
	_, err := v.conn.Write(append(append(b, who...), word...))
	return err
}

func (v *View) signIn(who, word, seal string) error {
	b, err := v.take(12)
	if err != nil {
		return err
	}
	var major, minor int
	if n, _ := fmt.Sscanf(string(b), "RFB %03d.%03d\n", &major, &minor); n != 2 || major < 3 {
		return No("something else than a screen answers there")
	}
	switch { // a Mac says 3.889, and others have said 4 and 5
	case major > 3 || minor >= 8:
		minor = 8
	case minor != 7:
		minor = 3
	}
	if _, err := fmt.Fprintf(v.conn, "RFB 003.%03d\n", minor); err != nil {
		return err
	}
	way := 0
	if minor == 3 {
		if b, err = v.take(4); err != nil {
			return err
		}
		way = int(binary.BigEndian.Uint32(b))
	} else {
		n, err := v.r.ReadByte()
		if err != nil {
			return err
		}
		if b, err = v.take(int(n)); err != nil {
			return err
		}
		has := func(k byte) bool { return bytes.IndexByte(b, k) >= 0 }
		switch {
		case n == 0:
		case has(secret) && (seal != "" || !v.open):
			way = secret
		case seal != "":
			return &Other{}
		case who != "" && has(withName):
			way = withName
		case word != "" && has(password):
			way = password
		case has(free):
			way = free
		case has(password):
			return No("it wants a password")
		case has(withName):
			return No("it wants a name and a password")
		default:
			return No("it wants people to sign in in a way that I do not know")
		}
		if way != 0 {
			if _, err := v.conn.Write([]byte{byte(way)}); err != nil {
				return err
			}
		}
	}
	if way == 0 {
		return v.refusal()
	}
	if seal != "" && way != secret { // a very old one, which cannot have been that computer
		return &Other{}
	}
	if way == secret {
		if way, err = v.hide(who, word, seal); err != nil {
			return err
		}
	}
	switch way {
	case free:
		if minor < 8 {
			return nil
		}
	case password:
		if word == "" {
			return No("it wants a password")
		}
		b, err := v.take(16)
		if err != nil {
			return err
		}
		if _, err := v.conn.Write(answer(b, word)); err != nil {
			return err
		}
	case withName:
		sign := v.nameAndWord
		if v.Seal != "" {
			sign = v.plainly
		}
		if err := sign(who, word); err != nil {
			return err
		}
	default:
		return errStrange
	}
	if b, err = v.take(4); err != nil {
		return err
	}
	if binary.BigEndian.Uint32(b) == 0 {
		return nil
	}
	if minor == 8 {
		if err := v.refusal(); err != nil && way == free {
			return err
		}
	}
	return No("it does not take this password")
}

// refusal is why it does not want us, in its own words
func (v *View) refusal() error {
	b, err := v.take(4)
	if err != nil {
		return err
	}
	why, err := v.text(min(binary.BigEndian.Uint32(b), mostText))
	if err != nil {
		return err
	}
	return fmt.Errorf("it refuses: %.200s", why)
}

// answer encrypts what the server has thrown. The password is the key, with the bits of each
// letter the other way round, and only its first eight letters count. That is how it is.
func answer(thrown []byte, word string) []byte {
	key := make([]byte, 8)
	for i := range copy(key, word) {
		key[i] = bits.Reverse8(key[i])
	}
	c, _ := des.NewCipher(key)
	out := make([]byte, 16)
	c.Encrypt(out, thrown[:8])
	c.Encrypt(out[8:], thrown[8:16])
	return out
}

func (v *View) nameAndWord(who, word string) error {
	b, err := v.take(4)
	if err != nil {
		return err
	}
	g, size := int64(binary.BigEndian.Uint16(b)), int(binary.BigEndian.Uint16(b[2:]))
	if size < 16 || size > 1024 {
		return errStrange
	}
	if b, err = v.take(2 * size); err != nil {
		return err
	}
	p, theirs := new(big.Int).SetBytes(b[:size]), new(big.Int).SetBytes(b[size:])
	if p.Bit(0) == 0 || p.BitLen() < 100 || len(who) > 63 || len(word) > 63 {
		return errStrange
	}
	mine, err := rand.Int(rand.Reader, p)
	if err != nil {
		return err
	}
	key := md5.Sum(new(big.Int).Exp(theirs, mine, p).FillBytes(make([]byte, size)))
	text := make([]byte, 128)
	io.ReadFull(rand.Reader, text)
	copy(text, who+"\x00")
	copy(text[64:], word+"\x00")
	c, err := aes.NewCipher(key[:])
	if err != nil {
		return err
	}
	for i := 0; i < len(text); i += 16 {
		c.Encrypt(text[i:], text[i:])
	}
	_, err = v.conn.Write(append(text, new(big.Int).Exp(big.NewInt(g), mine, p).FillBytes(make([]byte, size))...))
	return err
}
