// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"context"
	"crypto/hmac"
	"errors"
	"fmt"
	"net/netip"
)

// PASE is the first contact: both sides know the passcode and get keys from it.

const (
	opParamRequest  = 0x20
	opParamResponse = 0x21
	opPake1         = 0x22
	opPake2         = 0x23
	opPake3         = 0x24

	paseContext = "CHIP PAKE V1 Commissioning"
)

var errMessage = errors.New("message of a kind or form that was not expected")

// expect returns the content of the wanted message. A status report instead of
// it says why the device refuses.
func expect(m message, op byte) (element, error) {
	if m.protocol == protocolSecure && m.op == opStatus {
		st, err := readStatus(m.payload)
		if err != nil {
			return element{}, because(ErrStrange, err)
		}
		if st.general == generalBusy || st.protocol == protocolSecure && st.code == codeBusy {
			return element{}, because(ErrBusy, errors.New("status report: busy"))
		}
		return element{}, statusError(st)
	}
	if m.protocol != protocolSecure || m.op != op {
		return element{}, because(ErrStrange, errMessage)
	}
	e, err := readTLV(m.payload)
	if err != nil || e.kind != kindStruct {
		return element{}, because(ErrStrange, errMessage)
	}
	return e, nil
}

type statusError status

func (s statusError) Error() string {
	return fmt.Sprintf("status report %d/%d/%d", s.general, s.protocol, s.code)
}

// finish waits for the status report that ends the making of a session.
func finish(m message) error {
	if m.protocol != protocolSecure || m.op != opStatus {
		return because(ErrStrange, errMessage)
	}
	if st, err := readStatus(m.payload); err != nil || st != (status{}) {
		_, err := expect(m, opStatus)
		return err
	}
	return nil
}

// refuse tells the device that this side gives up. Nobody waits for an answer.
func (x *exchange) refuse(code uint16) {
	x.s.link.mu.Lock()
	report := message{starter: true, op: opStatus, exchange: x.id, payload: status{generalFailure, protocolSecure, code}.bytes()}
	if x.owes {
		report.acks, report.ack, x.owes = true, x.owed, false
		x.timer.Stop()
	}
	packet, _, err := x.s.pack(report)
	x.s.link.mu.Unlock()
	if err == nil {
		x.s.transmit(packet)
	}
}

func (l *link) pase(ctx context.Context, to []netip.AddrPort, t timing, passcode uint32) (*session, error) {
	open := l.start(to, t)
	defer open.close()
	x := open.exchange()
	defer x.close()
	own := l.reserve()
	defer l.release(own)

	// Ask for the salt and the number of rounds.
	random := randomBytes(32)
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.bytes(1, random)
	w.uint(2, uint64(own))
	w.uint(3, 0) // the usual passcode
	w.bool(4, false)
	w.close()
	request := w.b
	m, err := x.ask(ctx, protocolSecure, opParamRequest, request)
	if err != nil {
		return nil, err
	}
	e, err := expect(m, opParamResponse)
	if err != nil {
		return nil, because(ErrNotFound, err) // it does not share itself any more
	}
	response := m.payload
	echo, ok1 := e.get(1).bytes(32, 32)
	_, ok2 := e.get(2).bytes(32, 32)
	peer, ok3 := e.get(3).uint(0xffff)
	rounds, ok4 := e.get(4).get(1).uint(100000) // the most that the standard allows
	salt, ok5 := e.get(4).get(2).bytes(16, 32)
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || peer == 0 || rounds < 1000 || !hmac.Equal(echo, random) {
		x.refuse(codeInvalid)
		return nil, because(ErrStrange, errMessage)
	}
	l.mu.Lock()
	open.timing.read(e.get(5))
	l.mu.Unlock()

	// Exchange the two shares.
	w0, w1, err := passcodeNumbers(passcode, salt, int(rounds))
	if err != nil {
		return nil, err
	}
	secret, err := randomNumber()
	if err != nil {
		return nil, err
	}
	share := spakeShare(secret, w0)
	if e, err = x.step(ctx, opPake1, opPake2, share.bytes()); err != nil {
		return nil, err
	}
	theirs, _ := e.get(1).bytes(65, 65)
	theirProof, _ := e.get(2).bytes(32, 32)
	answer, err := readPoint(theirs)
	if err != nil {
		x.refuse(codeInvalid)
		return nil, because(ErrStrange, err)
	}
	z, v, err := spakeProver(secret, w0, w1, answer)
	if err != nil {
		x.refuse(codeInvalid)
		return nil, because(ErrStrange, err)
	}
	seen := hashOf([]byte(paseContext), request, response)
	shared, ownProof, wanted, err := spakeKeys(spakeHash(seen, "", "", share, answer, z, v, w0), share, answer)
	if err != nil {
		return nil, err
	}
	if !hmac.Equal(wanted, theirProof) {
		x.refuse(codeInvalid)
		return nil, because(ErrCode, errors.New("the device has another passcode"))
	}

	// Prove that this side knows the passcode too.
	w = tlvWriter{}
	w.open(noTag, kindStruct)
	w.bytes(1, ownProof)
	w.close()
	if m, err = x.ask(ctx, protocolSecure, opPake3, w.b); err != nil {
		return nil, err
	}
	if err := finish(m); err != nil {
		return nil, because(ErrCode, err)
	}
	keys, err := derive(shared, nil, "SessionKeys", 48)
	if err != nil {
		return nil, err
	}
	return open.secure(own, uint16(peer), keys, 0, 0)
}

// step sends one byte string and returns the message that must follow.
func (x *exchange) step(ctx context.Context, op, next byte, b []byte) (element, error) {
	var w tlvWriter
	w.open(noTag, kindStruct)
	w.bytes(1, b)
	w.close()
	m, err := x.ask(ctx, protocolSecure, op, w.b)
	if err != nil {
		return element{}, err
	}
	e, err := expect(m, next)
	if err != nil {
		return element{}, because(ErrRefused, err)
	}
	return e, nil
}
