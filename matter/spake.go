// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math/big"
)

// SPAKE2+ (RFC 9383) on P-256: both sides prove that they know the passcode
// without giving a listener anything to guess with. Matter uses an early draft,
// which differs from the RFC only in how the last keys are made from the hash.
//
// crypto/elliptic calls these functions deprecated, yet it is the only place in
// the standard library that can add two points. The multiplications under it
// take the same time for every number.

var (
	p256   = elliptic.P256()
	order  = p256.Params().N
	spakeM = mustPoint("02886e2f97ace46e55ba9dd7242579f2993b64e16ef3dcab95afd497333d8fa12f")
	spakeN = mustPoint("03d8bbd6c639c62937b04d997f38c3770719c629d7014d49a24b4f98baa1292b49")
)

type point struct{ x, y *big.Int }

func mustPoint(compressed string) point {
	b, _ := hex.DecodeString(compressed)
	x, y := elliptic.UnmarshalCompressed(p256, b)
	if x == nil {
		panic("spake: constant is not a point")
	}
	return point{x, y}
}

// readPoint takes 65 bytes from the network and refuses everything that is not
// a point of the curve.
func readPoint(b []byte) (point, error) {
	x, y := elliptic.Unmarshal(p256, b)
	if x == nil {
		return point{}, errors.New("not a point of the curve")
	}
	return point{x, y}, nil
}

func (p point) bytes() []byte      { return elliptic.Marshal(p256, p.x, p.y) }
func (p point) nothing() bool      { return p.x.Sign() == 0 && p.y.Sign() == 0 }
func (p point) minus() point       { return point{p.x, new(big.Int).Sub(p256.Params().P, p.y)} }
func (p point) plus(q point) point { x, y := p256.Add(p.x, p.y, q.x, q.y); return point{x, y} }

func (p point) times(n *big.Int) point {
	x, y := p256.ScalarMult(p.x, p.y, n.FillBytes(make([]byte, 32)))
	return point{x, y}
}

func baseTimes(n *big.Int) point {
	x, y := p256.ScalarBaseMult(n.FillBytes(make([]byte, 32)))
	return point{x, y}
}

// passcodeNumbers makes w0 and w1 from the passcode as the device did when it
// was built or shared.
func passcodeNumbers(passcode uint32, salt []byte, rounds int) (w0, w1 *big.Int, err error) {
	secret := binary.LittleEndian.AppendUint32(nil, passcode)
	ws, err := pbkdf2.Key(sha256.New, string(secret), salt, rounds, 80)
	if err != nil {
		return nil, nil, err
	}
	number := func(b []byte) *big.Int { n := new(big.Int).SetBytes(b); return n.Mod(n, order) }
	return number(ws[:40]), number(ws[40:]), nil
}

func randomNumber() (*big.Int, error) {
	n, err := rand.Int(rand.Reader, new(big.Int).Sub(order, big.NewInt(1)))
	if err != nil {
		return nil, err
	}
	return n.Add(n, big.NewInt(1)), nil
}

// spakeShare is the first message of the side that knows the passcode.
func spakeShare(x, w0 *big.Int) point { return baseTimes(x).plus(spakeM.times(w0)) }

// spakeProver calculates the two secrets Z and V from the answer of the device.
func spakeProver(x, w0, w1 *big.Int, answer point) (z, v point, err error) {
	bare := answer.plus(spakeN.times(w0).minus())
	if bare.nothing() {
		return z, v, errors.New("answer of the device holds nothing")
	}
	return bare.times(x), bare.times(w1), nil
}

// spakeHash is the hash over everything both sides have seen and know.
func spakeHash(context []byte, prover, verifier string, x, y, z, v point, w0 *big.Int) []byte {
	h := sha256.New()
	add := func(b []byte) {
		h.Write(binary.LittleEndian.AppendUint64(nil, uint64(len(b))))
		h.Write(b)
	}
	add(context)
	add([]byte(prover))
	add([]byte(verifier))
	for _, p := range []point{spakeM, spakeN, x, y, z, v} {
		add(p.bytes())
	}
	add(w0.FillBytes(make([]byte, 32)))
	return h.Sum(nil)
}

// spakeKeys makes the shared key and the two proofs that Matter exchanges. The
// first half of the hash is for the proofs, the second is the shared key.
func spakeKeys(hash []byte, x, y point) (shared, proverProof, verifierProof []byte, err error) {
	k, err := derive(hash[:16], nil, "ConfirmationKeys", 32)
	if err != nil {
		return nil, nil, nil, err
	}
	return hash[16:], proof(k[:16], y.bytes()), proof(k[16:], x.bytes()), nil
}

func proof(key, over []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(over)
	return m.Sum(nil)
}

func derive(secret, salt []byte, info string, size int) ([]byte, error) {
	return hkdf.Key(sha256.New, secret, salt, info, size)
}

func hashOf(parts ...[]byte) []byte {
	h := sha256.New()
	for _, p := range parts {
		h.Write(p)
	}
	return h.Sum(nil)
}
