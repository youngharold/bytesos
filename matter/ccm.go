// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/subtle"
	"encoding/binary"
	"errors"
)

// ccm is AES in CCM mode (RFC 3610, NIST SP 800-38C), which Matter uses for all
// messages and which the standard library does not have. AES comes from there.
type ccm struct {
	block cipher.Block
	nonce int
	tag   int
}

const (
	keySize   = 16
	nonceSize = 13
	tagSize   = 16
)

var errSeal = errors.New("message is not genuine")

func newCCM(key []byte, nonce, tag int) (cipher.AEAD, error) {
	if len(key) != keySize || nonce < 7 || nonce > 13 || tag < 4 || tag > 16 || tag%2 != 0 {
		return nil, errors.New("ccm: wrong size")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return &ccm{block, nonce, tag}, nil
}

func (c *ccm) NonceSize() int { return c.nonce }
func (c *ccm) Overhead() int  { return c.tag }

// fits says whether these lengths can be written in the first block at all.
func (c *ccm) fits(nonce, text, aad int) bool {
	return nonce == c.nonce && aad < 0xff00 && uint64(text) < 1<<min(62, 8*(15-c.nonce))
}

// counter is the block that numbers the key stream. Number 0 hides the tag.
func (c *ccm) counter(nonce []byte, n byte) []byte {
	b := make([]byte, 16)
	b[0] = byte(14 - c.nonce)
	copy(b[1:], nonce)
	b[15] = n
	return b
}

// mac is the CBC-MAC over lengths, open part and text, already hidden with the
// key stream.
func (c *ccm) mac(nonce, text, aad []byte) []byte {
	var x [16]byte
	binary.BigEndian.PutUint64(x[8:], uint64(len(text)))
	copy(x[1:], nonce)
	x[0] = byte(14-c.nonce) | byte((c.tag-2)/2)<<3
	if len(aad) > 0 {
		x[0] |= 0x40
	}
	c.block.Encrypt(x[:], x[:])
	if len(aad) > 0 {
		head := binary.BigEndian.AppendUint16(nil, uint16(len(aad)))
		c.mix(&x, append(head, aad...))
	}
	c.mix(&x, text)
	var hide [16]byte
	c.block.Encrypt(hide[:], c.counter(nonce, 0))
	subtle.XORBytes(x[:], x[:], hide[:])
	return x[:c.tag]
}

func (c *ccm) mix(x *[16]byte, b []byte) {
	for len(b) > 0 {
		n := subtle.XORBytes(x[:], x[:], b)
		c.block.Encrypt(x[:], x[:])
		b = b[n:]
	}
}

func (c *ccm) stream(nonce, text []byte) []byte {
	out := make([]byte, len(text), len(text)+c.tag)
	cipher.NewCTR(c.block, c.counter(nonce, 1)).XORKeyStream(out, text)
	return out
}

func (c *ccm) Seal(dst, nonce, text, aad []byte) []byte {
	if !c.fits(len(nonce), len(text), len(aad)) {
		panic("ccm: wrong length") // a mistake in this program, never from outside
	}
	return append(dst, append(c.stream(nonce, text), c.mac(nonce, text, aad)...)...)
}

func (c *ccm) Open(dst, nonce, sealed, aad []byte) ([]byte, error) {
	if len(sealed) < c.tag || !c.fits(len(nonce), len(sealed)-c.tag, len(aad)) {
		return nil, errSeal
	}
	cut := len(sealed) - c.tag
	text := c.stream(nonce, sealed[:cut])
	if subtle.ConstantTimeCompare(c.mac(nonce, text, aad), sealed[cut:]) != 1 {
		return nil, errSeal
	}
	return append(dst, text...), nil
}
