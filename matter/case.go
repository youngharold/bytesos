// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"errors"
	"net/netip"
)

// CASE is every later contact: both sides show a certificate of the same
// fabric and sign the two fresh keys of this conversation.

const (
	opSigma1 = 0x30
	opSigma2 = 0x31
	opSigma3 = 0x32

	nonceSigma2 = "NCASE_Sigma2N"
	nonceSigma3 = "NCASE_Sigma3N"
)

// signedKeys is what each side signs: its certificate and both fresh keys, its
// own first.
func signedKeys(node, middle, own, other []byte) []byte {
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.bytes(1, node)
	if middle != nil {
		w.bytes(2, middle)
	}
	w.bytes(3, own)
	w.bytes(4, other)
	w.close()
	return w.b
}

// sigmaKey makes the key for the hidden part of the second or third message. The
// salt is what only members know and what both sides have seen so far.
func sigmaKey(shared []byte, info string, salt ...[]byte) ([]byte, error) {
	return derive(shared, bytes.Join(salt, nil), info, keySize)
}

func (l *link) openCase(ctx context.Context, m *membership, to []netip.AddrPort, t timing, node uint64) (*session, error) {
	open := l.start(to, t)
	defer open.close()
	x := open.exchange()
	defer x.close()
	own := l.reserve()
	defer l.release(own)

	fresh, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	ownKey := fresh.PublicKey().Bytes()
	random := randomBytes(32)
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.bytes(1, random)
	w.uint(2, uint64(own))
	w.bytes(3, destination(m.groupKey, random, m.root.public, m.ID, node))
	w.bytes(4, ownKey)
	w.close()
	sigma1 := w.b
	reply, err := x.ask(ctx, protocolSecure, opSigma1, sigma1)
	if err != nil {
		return nil, err
	}
	e, err := expect(reply, opSigma2)
	if s, is := err.(statusError); is && s.code == codeNoRoot {
		return nil, because(ErrForgotten, err)
	}
	if err != nil {
		return nil, because(ErrTrust, err)
	}
	sigma2 := reply.payload
	peer, ok := e.get(2).uint(0xffff)
	theirKey, _ := e.get(3).bytes(65, 65)
	theirs, err := ecdh.P256().NewPublicKey(theirKey)
	if !ok || peer == 0 || err != nil {
		x.refuse(codeInvalid)
		return nil, because(ErrStrange, errMessage)
	}
	shared, err := fresh.ECDH(theirs)
	if err != nil {
		return nil, because(ErrStrange, err)
	}
	if err := m.checkSigma2(e, shared, sigma1, ownKey, node); err != nil {
		x.refuse(codeInvalid)
		return nil, because(ErrTrust, err)
	}
	l.mu.Lock()
	open.timing.read(e.get(5))
	l.mu.Unlock()

	hidden, err := m.sigma3(shared, sigma1, sigma2, ownKey, theirKey)
	if err != nil {
		return nil, err
	}
	w = tlvWriter{}
	w.open(noTag, kindStruct)
	w.bytes(1, hidden)
	w.close()
	if reply, err = x.ask(ctx, protocolSecure, opSigma3, w.b); err != nil {
		return nil, err
	}
	if err := finish(reply); err != nil {
		return nil, because(ErrTrust, err)
	}
	keys, err := derive(shared, append(bytes.Clone(m.groupKey), hashOf(sigma1, sigma2, w.b)...), "SessionKeys", 48)
	if err != nil {
		return nil, err
	}
	return open.secure(own, uint16(peer), keys, m.Node, node)
}

// checkSigma2 opens the hidden part of the answer and checks that it comes from
// the wanted node of our fabric.
func (m *membership) checkSigma2(e element, shared, sigma1, ownKey []byte, node uint64) error {
	random, ok1 := e.get(1).bytes(32, 32)
	theirKey, ok2 := e.get(3).bytes(65, 65)
	hidden, ok3 := e.get(4).bytes(tagSize, packetLimit)
	if !ok1 || !ok2 || !ok3 {
		return errMessage
	}
	key, err := sigmaKey(shared, "Sigma2", m.groupKey, random, theirKey, hashOf(sigma1))
	if err != nil {
		return err
	}
	box, err := newCCM(key, nonceSize, tagSize)
	if err != nil {
		return err
	}
	text, err := box.Open(nil, []byte(nonceSigma2), hidden, nil)
	if err != nil {
		return err
	}
	inner, err := readTLV(text)
	if err != nil {
		return err
	}
	cert, ok1 := inner.get(1).bytes(1, certLimit)
	signature, ok2 := inner.get(3).bytes(64, 64)
	if !ok1 || !ok2 {
		return errMessage
	}
	var middle []byte
	if k := inner.get(2); k.kind != kindNone {
		if middle, ok1 = k.bytes(1, certLimit); !ok1 {
			return errMessage
		}
	}
	c, err := checkChain(m.root, middle, cert, m.ID, node)
	if err != nil {
		return err
	}
	if !signedBy(c.public, signature, signedKeys(cert, middle, theirKey, ownKey)) {
		return errors.New("signature of the device does not fit")
	}
	return nil
}

// sigma3 makes the hidden part of the last message: who this controller is.
func (m *membership) sigma3(shared, sigma1, sigma2, ownKey, theirKey []byte) ([]byte, error) {
	signature, err := sign(m.key, signedKeys(m.NodeCert, nil, ownKey, theirKey))
	if err != nil {
		return nil, err
	}
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.bytes(1, m.NodeCert)
	w.bytes(3, signature)
	w.close()
	key, err := sigmaKey(shared, "Sigma3", m.groupKey, hashOf(sigma1, sigma2))
	if err != nil {
		return nil, err
	}
	box, err := newCCM(key, nonceSize, tagSize)
	if err != nil {
		return nil, err
	}
	return box.Seal(nil, []byte(nonceSigma3), w.b, nil), nil
}
