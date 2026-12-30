// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"bytes"
	"context"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"fmt"
	"maps"
	"math/big"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/matter/mdns"
)

// A pretended lamp. It plays the side of the device over UDP inside this
// computer: pairing, membership, lights, and all the ways in which a real
// network and real devices go wrong. It was written from the same reading of the
// standard as the controller, so it cannot find a mistake in that reading. The
// published values in the other tests are there for that.
type lamp struct {
	t        testing.TB
	conn     *net.UDPConn
	passcode uint32
	hint     uint16 // discriminator
	salt     []byte
	w0       *big.Int
	l        point // the only thing about w1 that a device knows

	makerKey  *ecdsa.PrivateKey
	makerCert []byte

	mu       sync.Mutex
	sharing  bool
	sessions map[uint16]*lampSession
	pairings map[uint64]*pairing // by the number of the other side
	members  []*lampMember
	failSafe bool
	root     *certificate // came with AddTrustedRootCertificate
	nextKey  *ecdsa.PrivateKey
	added    *lampMember // since the fail-safe began
	parts    []*lampLight
	done     []string // what it was told, in order
	acked    map[lampPacket]bool

	// How it misbehaves.
	in, out   int
	lossy     bool              // loses every third packet it gets and every fourth it sends
	twice     bool              // sends everything twice
	silentAt  string            // from this command on it says nothing any more
	muteAt    string            // the same, but it still does this command
	at        map[string]func() // what else happens at a command
	idle      int               // how often it listens, in ms
	noAnswer  map[string]bool   // commands that it does, but does not answer, once
	noCase    bool              // it does not answer to CASE
	busy      bool
	full      bool
	pieces    bool // sends reports in small pieces
	impostor  *lampMember
	wrongSign bool
	silent    bool

	last []byte // the newest encrypted packet that it sent
	cuts int    // how often it was without power
}

type lampPacket struct {
	session uint16
	counter uint32
}

type lampLight struct {
	endpoint uint16
	name     string // empty: not behind a bridge
	kind     uint64
	on       bool
	level    byte
	lost     bool
}

type lampMember struct {
	index  uint64
	root   *certificate
	key    *ecdsa.PrivateKey
	cert   []byte
	fabric uint64
	node   uint64
	group  []byte // operational group key
	admin  uint64
	name   string
}

type lampSession struct {
	own, peer uint16
	in, out   cipher.AEAD
	node      uint64
	peerNode  uint64
	challenge []byte
	member    *lampMember
	counter   uint32
	seen      map[uint32]bool
	report    [][]byte // pieces that still have to go out
}

type pairing struct {
	seen     map[uint32]bool
	counter  uint32
	request  []byte
	response []byte
	own      uint16
	peer     uint16
	y        *big.Int
	share    point
	wanted   []byte
	keys     []byte
	member   *lampMember
	sigma1   []byte
	sigma2   []byte
	theirKey []byte
	ownKey   []byte
	shared   []byte
}

const lampCode = "34970112332" // passcode 20202021, hint 3840

func newLamp(t testing.TB, parts ...*lampLight) *lamp {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	if parts == nil {
		parts = []*lampLight{{endpoint: 1, kind: 0x0101, level: 254}}
	}
	d := &lamp{t: t, conn: conn, passcode: 20202021, hint: 3840, salt: randomBytes(32), parts: parts, sharing: true,
		sessions: map[uint16]*lampSession{}, pairings: map[uint64]*pairing{}, acked: map[lampPacket]bool{}, noAnswer: map[string]bool{}, idle: 40}
	// It is already at home in another app.
	d.members = []*lampMember{{index: 1, name: "first app"}}
	w0, w1, err := passcodeNumbers(d.passcode, d.salt, 1000)
	if err != nil {
		t.Fatal(err)
	}
	d.w0, d.l = w0, baseTimes(w1)
	if d.makerKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		t.Fatal(err)
	}
	form := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "Test Lamp 0001"}, NotAfter: time.Now().Add(time.Hour)}
	if d.makerCert, err = x509.CreateCertificate(rand.Reader, form, form, &d.makerKey.PublicKey, d.makerKey); err != nil {
		t.Fatal(err)
	}
	go d.listen()
	t.Cleanup(func() { conn.Close() })
	return d
}

// change does something to the lamp while nobody else looks at it.
func (d *lamp) change(f func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f()
}

func (d *lamp) count(what string) (n int) {
	d.change(func() {
		for _, s := range d.done {
			if s == what {
				n++
			}
		}
	})
	return n
}

func (d *lamp) listen() {
	b := make([]byte, 2000)
	for {
		n, from, err := d.conn.ReadFromUDPAddrPort(b)
		if err != nil {
			return
		}
		d.mu.Lock()
		d.in++
		if !d.silent && !(d.lossy && d.in%3 == 0) {
			d.receive(bytes.Clone(b[:n]), from)
		}
		d.mu.Unlock()
	}
}

// push sends a packet; one that must arrive goes out again until it is
// acknowledged.
func (d *lamp) push(id lampPacket, packet []byte, reliable bool, to netip.AddrPort) {
	send := func() {
		times := 1
		if d.twice {
			times = 2
		}
		for range times {
			if d.out++; !d.silent && !(d.lossy && d.out%4 == 0) {
				d.conn.WriteToUDPAddrPort(packet, to)
			}
		}
	}
	send()
	if !reliable {
		return
	}
	life := d.cuts
	go func() {
		for range 8 {
			time.Sleep(40 * time.Millisecond)
			d.mu.Lock()
			if d.acked[id] || d.cuts != life {
				d.mu.Unlock()
				return
			}
			send()
			d.mu.Unlock()
		}
	}()
}

func (d *lamp) receive(b []byte, from netip.AddrPort) {
	h, size, err := readHeader(b)
	if err != nil {
		d.t.Error("lamp: header:", err)
		return
	}
	if h.session == 0 {
		d.open(h, b[size:], from)
		return
	}
	s := d.sessions[h.session]
	if s == nil {
		return // as after a power cut
	}
	text, err := s.in.Open(nil, nonce(h.security, h.counter, s.peerNode), b[size:], b[:size])
	if err != nil {
		d.t.Error("lamp: a packet does not open")
		return
	}
	m, err := readMessage(text)
	if err != nil {
		d.t.Error("lamp:", err)
		return
	}
	if m.acks {
		d.acked[lampPacket{s.own, m.ack}] = true
	}
	send := func(answer message) {
		answer.exchange, answer.acks, answer.ack = m.exchange, true, h.counter
		s.counter++
		head := header{session: s.peer, counter: s.counter}.bytes()
		packet := s.out.Seal(head, nonce(0, s.counter, s.node), answer.bytes(), head)
		d.last = packet
		d.push(lampPacket{s.own, s.counter}, packet, answer.reliable, from)
	}
	if s.seen[h.counter] {
		if m.reliable {
			send(message{op: opAck})
		}
		return
	}
	s.seen[h.counter] = true
	switch {
	case m.protocol == protocolSecure && m.op == opStatus:
		if st, _ := readStatus(m.payload); st.code == codeClose {
			delete(d.sessions, s.own)
		}
	case m.protocol == protocolInteraction:
		if answer := d.interact(s, m); answer != nil {
			send(*answer)
		} else if m.reliable && !d.silent {
			send(message{op: opAck})
		}
	}
}

// open handles the messages that make a session.
func (d *lamp) open(h header, text []byte, from netip.AddrPort) {
	m, err := readMessage(text)
	if err != nil || !h.hasSource || !m.starter {
		d.t.Error("lamp: message without session:", err)
		return
	}
	p := d.pairings[h.source]
	if p == nil {
		p = &pairing{seen: map[uint32]bool{}, counter: 1000 * uint32(len(d.pairings)+1)}
		d.pairings[h.source] = p
	}
	if m.acks {
		d.acked[lampPacket{0, m.ack}] = true
	}
	send := func(answer message) {
		answer.exchange, answer.acks, answer.ack = m.exchange, true, h.counter
		p.counter++
		head := header{counter: p.counter, hasDest: true, dest: h.source}.bytes()
		d.push(lampPacket{0, p.counter}, append(head, answer.bytes()...), answer.reliable, from)
	}
	if p.seen[h.counter] {
		if m.reliable {
			send(message{op: opAck})
		}
		return
	}
	p.seen[h.counter] = true
	if m.op == opAck || m.op == opStatus {
		return
	}
	if op, payload := d.pair(p, m); op != 0 {
		send(message{op: op, payload: payload, reliable: true})
	}
}

func structure(fill func(w *tlvWriter)) []byte {
	var w tlvWriter
	w.open(noTag, kindStruct)
	fill(&w)
	w.close()
	return w.b
}

func (d *lamp) pair(p *pairing, m message) (byte, []byte) {
	e, err := readTLV(m.payload)
	if err != nil {
		d.t.Error("lamp:", err)
		return 0, nil
	}
	no := status{generalFailure, protocolSecure, codeInvalid}.bytes()
	switch m.op {
	case opParamRequest:
		if d.busy {
			return opStatus, append(status{generalBusy, protocolSecure, codeBusy}.bytes(), 0x10, 0x27)
		}
		if !d.sharing {
			return opStatus, no
		}
		peer, _ := e.get(2).uint(0xffff)
		p.peer, p.own, p.request = uint16(peer), d.freeID(), m.payload
		p.response = structure(func(w *tlvWriter) {
			w.bytes(1, e.get(1).data)
			w.bytes(2, randomBytes(32))
			w.uint(3, uint64(p.own))
			w.open(4, kindStruct)
			w.uint(1, 1000)
			w.bytes(2, d.salt)
			w.close()
		})
		return opParamResponse, p.response
	case opPake1:
		x, err := readPoint(e.get(1).data)
		if err != nil || p.request == nil {
			return opStatus, no
		}
		if p.y, err = randomNumber(); err != nil {
			d.t.Error(err)
		}
		seen := hashOf([]byte(paseContext), p.request, p.response)
		share, shared, wanted, proof := lampSpake(d.t, seen, p.y, d.w0, d.l, x)
		p.share, p.wanted = share, wanted
		if p.keys, err = derive(shared, nil, "SessionKeys", 48); err != nil {
			d.t.Error(err)
		}
		return opPake2, structure(func(w *tlvWriter) { w.bytes(1, share.bytes()); w.bytes(2, proof) })
	case opPake3:
		if p.wanted == nil || !hmac.Equal(p.wanted, e.get(1).data) {
			return opStatus, no
		}
		d.session(p.own, p.peer, p.keys, nil, 0)
		return opStatus, status{}.bytes()
	case opSigma1:
		return d.sigma2(p, e, m.payload)
	case opSigma3:
		return d.sigma3(p, e, m.payload)
	}
	d.t.Errorf("lamp: opcode %#x", m.op)
	return 0, nil
}

// lampSpake is the side of SPAKE2+ that knows only w0 and L.
func lampSpake(t testing.TB, seen []byte, y, w0 *big.Int, l, x point) (share point, shared, wanted, proof []byte) {
	share = baseTimes(y).plus(spakeN.times(w0))
	z := x.plus(spakeM.times(w0).minus()).times(y)
	hash := spakeHash(seen, "", "", x, share, z, l.times(y), w0)
	shared, wanted, proof, err := spakeKeys(hash, x, share)
	if err != nil {
		t.Error(err)
	}
	return share, shared, wanted, proof
}

func (d *lamp) freeID() uint16 {
	for {
		if id := binary.LittleEndian.Uint16(randomBytes(2)); id != 0 && d.sessions[id] == nil {
			return id
		}
	}
}

func (d *lamp) session(own, peer uint16, keys []byte, member *lampMember, peerNode uint64) {
	in, err1 := newCCM(keys[:16], nonceSize, tagSize)
	out, err2 := newCCM(keys[16:32], nonceSize, tagSize)
	if err1 != nil || err2 != nil {
		d.t.Error(err1, err2)
	}
	s := &lampSession{own: own, peer: peer, in: in, out: out, peerNode: peerNode, challenge: keys[32:48], member: member, counter: 77, seen: map[uint32]bool{}}
	if member != nil {
		s.node = member.node
	}
	d.sessions[own] = s
}

func (d *lamp) sigma2(p *pairing, e element, message []byte) (byte, []byte) {
	if d.noCase {
		return 0, nil
	}
	if d.busy {
		return opStatus, append(status{generalBusy, protocolSecure, codeBusy}.bytes(), 0x10, 0x27)
	}
	for _, m := range d.members {
		if m.root != nil && bytes.Equal(e.get(3).data, destination(m.group, e.get(1).data, m.root.public, m.fabric, m.node)) {
			p.member = m
		}
	}
	if p.member == nil {
		return opStatus, status{generalFailure, protocolSecure, codeNoRoot}.bytes()
	}
	who := p.member
	if d.impostor != nil {
		who = d.impostor
	}
	peer, _ := e.get(2).uint(0xffff)
	p.peer, p.own, p.sigma1, p.theirKey = uint16(peer), d.freeID(), message, e.get(4).data
	fresh, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		d.t.Error(err)
	}
	theirs, err := ecdh.P256().NewPublicKey(p.theirKey)
	if err != nil {
		d.t.Error("lamp:", err)
		return 0, nil
	}
	if p.shared, err = fresh.ECDH(theirs); err != nil {
		d.t.Error(err)
	}
	p.ownKey = fresh.PublicKey().Bytes()
	signature, err := sign(who.key, signedKeys(who.cert, nil, p.ownKey, p.theirKey))
	if err != nil {
		d.t.Error(err)
	}
	if d.wrongSign {
		signature[10] ^= 1
	}
	random := randomBytes(32)
	hidden := d.box(p, "Sigma2", p.member.group, random, p.ownKey, hashOf(message)).Seal(nil, []byte(nonceSigma2), structure(func(w *tlvWriter) {
		w.bytes(1, who.cert)
		w.bytes(3, signature)
		w.bytes(4, randomBytes(16)) // a number for later, which the controller does not use
	}), nil)
	p.sigma2 = structure(func(w *tlvWriter) {
		w.bytes(1, random)
		w.uint(2, uint64(p.own))
		w.bytes(3, p.ownKey)
		w.bytes(4, hidden)
		w.open(5, kindStruct)
		w.uint(1, uint64(d.idle))
		w.uint(2, 40)
		w.close()
	})
	return opSigma2, p.sigma2
}

func (d *lamp) box(p *pairing, info string, salt ...[]byte) cipher.AEAD {
	key, err := sigmaKey(p.shared, info, salt...)
	if err != nil {
		d.t.Error(err)
	}
	box, err := newCCM(key, nonceSize, tagSize)
	if err != nil {
		d.t.Error(err)
	}
	return box
}

func (d *lamp) sigma3(p *pairing, e element, message []byte) (byte, []byte) {
	if p.member == nil {
		return opStatus, status{generalFailure, protocolSecure, codeInvalid}.bytes()
	}
	text, err := d.box(p, "Sigma3", p.member.group, hashOf(p.sigma1, p.sigma2)).Open(nil, []byte(nonceSigma3), e.get(1).data, nil)
	if err != nil {
		d.t.Error("lamp: sigma 3 does not open")
		return 0, nil
	}
	inner, err := readTLV(text)
	if err != nil {
		d.t.Error("lamp:", err)
		return 0, nil
	}
	c, err := checkChain(p.member.root, nil, inner.get(1).data, p.member.fabric, p.member.admin)
	if err != nil || !signedBy(c.public, inner.get(3).data, signedKeys(inner.get(1).data, nil, p.theirKey, p.ownKey)) {
		d.t.Error("lamp: the controller cannot prove who it is:", err)
		return opStatus, status{generalFailure, protocolSecure, codeInvalid}.bytes()
	}
	keys, err := derive(p.shared, append(bytes.Clone(p.member.group), hashOf(p.sigma1, p.sigma2, message)...), "SessionKeys", 48)
	if err != nil {
		d.t.Error(err)
	}
	d.session(p.own, p.peer, keys, p.member, p.member.admin)
	return opStatus, status{}.bytes()
}

// interact answers questions and commands.
func (d *lamp) interact(s *lampSession, m message) *message {
	e, err := readTLV(m.payload)
	if err != nil {
		d.t.Error("lamp:", err)
		return nil
	}
	if n, ok := e.get(revisionTag).uint(255); !ok || n == 0 {
		d.t.Error("lamp: message without revision")
	}
	switch m.op {
	case opStatusResponse:
		if len(s.report) == 0 {
			return nil
		}
		next := s.report[0]
		s.report = s.report[1:]
		return &message{op: opReport, protocol: protocolInteraction, payload: next, reliable: true}
	case opRead:
		s.report = d.reports(d.attributes(s, e.get(3).isTrue()), e.get(0))
		next := s.report[0]
		s.report = s.report[1:]
		return &message{op: opReport, protocol: protocolInteraction, payload: next, reliable: true}
	case opInvoke:
		call := e.get(2).kids[0]
		at := call.get(0)
		endpoint, _ := at.get(0).uint(0xffff)
		cluster, _ := at.get(1).uint(1 << 32)
		command, _ := at.get(2).uint(1 << 32)
		name := fmt.Sprintf("%x/%x", cluster, command)
		if name == d.silentAt {
			d.silent = true
			return nil
		}
		d.done = append(d.done, name)
		answer, fields, code := d.command(s, uint16(endpoint), name, call.get(1))
		if f := d.at[name]; f != nil {
			f()
		}
		if name == d.muteAt {
			d.silent = true
			return nil
		}
		if d.noAnswer[name] {
			delete(d.noAnswer, name)
			return nil
		}
		path := func(w *tlvWriter, command uint64) {
			w.open(0, kindList)
			w.uint(0, endpoint)
			w.uint(1, cluster)
			w.uint(2, command)
			w.close()
		}
		return &message{op: opInvokeResponse, protocol: protocolInteraction, reliable: true, payload: structure(func(w *tlvWriter) {
			w.bool(0, false)
			w.open(1, kindArray)
			w.open(noTag, kindStruct)
			if fields != nil {
				w.open(0, kindStruct)
				path(w, answer)
				w.open(1, kindStruct)
				fields(w)
			} else {
				w.open(1, kindStruct)
				path(w, command)
				w.open(1, kindStruct)
				w.uint(0, code)
			}
			w.close()
			w.close()
			w.close()
			w.close()
			w.uint(revisionTag, 11)
		})}
	}
	d.t.Errorf("lamp: opcode %#x", m.op)
	return nil
}

func result(code uint64) func(*tlvWriter) { return func(w *tlvWriter) { w.uint(0, code) } }

// command does what it is told. It returns the number of the answering command
// and its fields, or a bare status.
func (d *lamp) command(s *lampSession, endpoint uint16, name string, e element) (uint64, func(*tlvWriter), uint64) {
	switch name {
	case "30/0": // arm the fail-safe
		if seconds, _ := e.get(0).uint(0xffff); seconds == 0 {
			d.goBack()
		} else {
			d.failSafe = true
		}
		return 1, result(0), 0
	case "30/4": // complete
		if !d.failSafe {
			return 5, result(codeNoFailSafe), 0
		}
		if s.member == nil || s.member != d.added {
			return 5, result(2), 0
		}
		d.failSafe, d.added, d.root, d.sharing = false, nil, nil, false
		d.end(nil) // the session with the code has done its work
		return 5, result(0), 0
	case "3e/2": // certificate of the maker
		return 3, func(w *tlvWriter) { w.bytes(0, d.makerCert) }, 0
	case "3e/4": // key for a new fabric
		var err error
		if d.nextKey, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
			d.t.Error(err)
		}
		request, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{Organization: []string{"CSR"}}}, d.nextKey)
		if err != nil {
			d.t.Error(err)
		}
		content := structure(func(w *tlvWriter) { w.bytes(1, request); w.bytes(2, e.get(0).data) })
		signature, err := sign(d.makerKey, content, s.challenge)
		if err != nil {
			d.t.Error(err)
		}
		return 5, func(w *tlvWriter) { w.bytes(0, content); w.bytes(1, signature) }, 0
	case "3e/b": // root
		root, err := parseCert(e.get(0).data)
		if err != nil || !d.failSafe || !root.isIssuerOf(root) {
			return 0, nil, 0x87
		}
		d.root = root
		return 0, nil, 0
	case "3e/6":
		return 8, result(d.addNode(e)), 0
	case "3e/a": // leave
		index, _ := e.get(0).uint(255)
		before := len(d.members)
		d.members = slices.DeleteFunc(d.members, func(m *lampMember) bool { return m.index == index })
		if len(d.members) == before {
			return 8, result(11), 0
		}
		d.end(s.member)
		return 8, result(0), 0
	}
	if s.member == nil {
		return 0, nil, 0x7e // only members may switch
	}
	for _, l := range d.parts {
		if l.endpoint != endpoint {
			continue
		}
		if l.lost {
			return 0, nil, 1
		}
		switch name {
		case "6/0":
			l.on = false
		case "6/1":
			l.on = true
		case "6/2":
			l.on = !l.on
		case "8/4":
			level, ok := e.get(0).uint(254)
			_, whole := e.get(3).uint(255)
			if !ok || !whole {
				return 0, nil, 0x85
			}
			l.level, l.on = byte(level), level > 1
		default:
			return 0, nil, 0x81
		}
		return 0, nil, 0
	}
	return 0, nil, 0x7f
}

// end forgets all sessions of a member, or with nil those made with a code.
func (d *lamp) end(m *lampMember) {
	maps.DeleteFunc(d.sessions, func(_ uint16, s *lampSession) bool { return s.member == m })
}

// goBack is what a real device does when the fail-safe ends too early.
func (d *lamp) goBack() {
	d.members = slices.DeleteFunc(d.members, func(m *lampMember) bool { return m == d.added })
	d.failSafe, d.added, d.root = false, nil, nil
}

func (d *lamp) addNode(e element) uint64 {
	if d.full {
		return 5
	}
	c, err := parseCert(e.get(0).data)
	if err != nil || d.root == nil || d.nextKey == nil || !d.root.isIssuerOf(c) {
		return 3
	}
	public, err := d.nextKey.PublicKey.Bytes()
	if err != nil || !bytes.Equal(public, c.public) {
		return 1
	}
	fabric, _ := one(c.subject, nameFabric)
	node, _ := one(c.subject, nameNode)
	for _, m := range d.members {
		if m.root != nil && m.fabric == fabric && bytes.Equal(m.root.public, d.root.public) {
			return 9
		}
	}
	compact, err := compactID(d.root.public, fabric)
	if err != nil {
		d.t.Error(err)
	}
	group, err := groupKey(e.get(2).data, compact)
	if err != nil {
		d.t.Error(err)
	}
	admin, _ := e.get(3).uint(1<<64 - 1)
	if vendor, ok := e.get(4).uint(0xfff4); !ok || vendor == 0 {
		return 6
	}
	d.added = &lampMember{index: uint64(len(d.members)) + 1, root: d.root, key: d.nextKey, cert: bytes.Clone(e.get(0).data),
		fabric: fabric, node: node, group: group, admin: admin, name: memberName(compact, node)}
	d.members = append(d.members, d.added)
	return 0
}

type lampAttribute struct {
	path
	write func(w *tlvWriter, tag int)
	list  []func(w *tlvWriter, tag int)
}

// attributes is everything that can be read. If it is filtered, a list per
// fabric holds only the part of who asks.
func (d *lamp) attributes(s *lampSession, filtered bool) (all []lampAttribute) {
	add := func(endpoint int, cluster, attribute uint32, write func(*tlvWriter, int)) {
		all = append(all, lampAttribute{path: path{endpoint, cluster, attribute}, write: write})
	}
	text := func(s string) func(*tlvWriter, int) { return func(w *tlvWriter, tag int) { w.text(tag, s) } }
	num := func(n uint64) func(*tlvWriter, int) { return func(w *tlvWriter, tag int) { w.uint(tag, n) } }
	flag := func(b bool) func(*tlvWriter, int) { return func(w *tlvWriter, tag int) { w.bool(tag, b) } }
	list := func(endpoint int, attribute uint32, members ...func(*tlvWriter, int)) {
		all = append(all, lampAttribute{path: path{endpoint, clusterDescriptor, attribute}, list: members})
	}
	kind := func(n uint64) func(*tlvWriter, int) {
		return func(w *tlvWriter, tag int) { w.open(tag, kindStruct); w.uint(0, n); w.uint(1, 1); w.close() }
	}
	add(0, clusterBasic, attrMaker, text("Lamp Works"))
	add(0, clusterBasic, attrMakerID, num(0xfff2))
	add(0, clusterBasic, attrProduct, text("Glow\u202e\x07 One"))
	add(0, clusterBasic, attrProductID, num(0x8001))
	add(0, clusterBasic, attrLabel, text(""))
	index := uint64(0)
	if s.member != nil {
		index = s.member.index
	}
	add(0, clusterCredential, attrFabricIndex, num(index))
	var fabrics []func(*tlvWriter, int)
	for _, m := range d.members {
		if filtered && m != s.member {
			continue
		}
		public := make([]byte, 65)
		if m.root != nil {
			public = m.root.public
		}
		fabrics = append(fabrics, func(w *tlvWriter, tag int) {
			w.open(tag, kindStruct)
			w.bytes(1, public)
			w.uint(2, vendorTest)
			w.uint(3, m.fabric)
			w.uint(4, m.node)
			w.text(5, "")
			w.uint(254, m.index)
			w.close()
		})
	}
	all = append(all, lampAttribute{path: path{0, clusterCredential, 0x01}, list: fabrics})
	bridge := len(d.parts) > 0 && d.parts[0].name != ""
	var parts []func(*tlvWriter, int)
	for _, l := range d.parts {
		parts = append(parts, num(uint64(l.endpoint)))
	}
	list(0, attrTypes, kind(0x16))
	list(0, attrParts, append([]func(*tlvWriter, int){num(1)}, parts...)...)
	if bridge {
		list(1, attrTypes, kind(0x0e))
		list(1, attrParts, parts...)
	}
	for _, l := range d.parts {
		at := int(l.endpoint)
		if bridge {
			list(at, attrTypes, kind(0x13), kind(l.kind))
			add(at, clusterBridged, attrLabel, text(l.name))
			add(at, clusterBridged, attrReachable, flag(!l.lost))
		} else {
			list(at, attrTypes, kind(l.kind))
		}
		list(at, attrParts)
		add(at, clusterOnOff, attrOnOff, flag(l.on))
		if l.kind == 0x0101 {
			add(at, clusterLevel, attrLevel, num(uint64(l.level)))
			add(at, clusterLevel, attrMinLevel, num(1))
			add(at, clusterLevel, attrMaxLevel, num(254))
		}
	}
	return all
}

// reports answers a question, in one message or in many small ones. Then a list
// comes member by member, as large lists do.
func (d *lamp) reports(all []lampAttribute, wanted element) (out [][]byte) {
	var items [][]byte
	item := func(p path, member bool, write func(*tlvWriter, int)) {
		var w tlvWriter
		w.open(noTag, kindStruct)
		w.open(1, kindStruct)
		w.uint(0, 5)
		w.open(1, kindList)
		w.uint(2, uint64(p.endpoint))
		w.uint(3, uint64(p.cluster))
		w.uint(4, uint64(p.attribute))
		if member {
			w.null(5)
		}
		w.close()
		write(&w, 2)
		w.close()
		w.close()
		items = append(items, w.b)
	}
	array := func(members []func(*tlvWriter, int)) func(*tlvWriter, int) {
		return func(w *tlvWriter, tag int) {
			w.open(tag, kindArray)
			for _, m := range members {
				m(w, noTag)
			}
			w.close()
		}
	}
	if len(wanted.kids) > 9 {
		d.t.Error("lamp: more paths than every device must understand")
	}
	for _, k := range wanted.kids {
		cluster, _ := k.get(3).uint(1 << 32)
		attribute, _ := k.get(4).uint(1 << 32)
		endpoint, one := k.get(2).uint(0xffff)
		for _, a := range all {
			if a.cluster != uint32(cluster) || a.attribute != uint32(attribute) || one && a.endpoint != int(endpoint) {
				continue
			}
			switch {
			case a.write != nil:
				item(a.path, false, a.write)
			case d.pieces:
				item(a.path, false, array(nil))
				for _, m := range a.list {
					item(a.path, true, m)
				}
			default:
				item(a.path, false, array(a.list))
			}
		}
	}
	size := len(items)
	if d.pieces {
		size = 3
	}
	for first := true; first || len(items) > 0; first = false {
		n := min(size, len(items))
		out = append(out, structure(func(w *tlvWriter) {
			w.open(1, kindArray)
			w.b = append(w.b, bytes.Join(items[:n], nil)...)
			w.close()
			if len(items) > n {
				w.bool(3, true)
			} else if !d.pieces {
				w.bool(4, true)
			}
			w.uint(revisionTag, 11)
		}))
		items = items[n:]
	}
	return out
}

// announce answers the questions of the search in the network.
func announce(devices ...*lamp) mdns.Asker {
	return func(ctx context.Context, questions <-chan []byte, heard func([]byte, string)) error {
		for {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case q := <-questions:
				for _, d := range devices {
					d.mu.Lock()
					packets := d.announcements(q)
					d.mu.Unlock()
					for _, p := range packets {
						heard(p, "lo")
					}
				}
			}
		}
	}
}

func (d *lamp) announcements(q []byte) (out [][]byte) {
	port := d.conn.LocalAddr().(*net.UDPAddr).Port
	shared := fmt.Sprintf("_S%d._sub._matterc._udp", d.hint>>8)
	if asks(q, shared) && d.sharing {
		out = append(out, announcement(shared, fmt.Sprintf("AB%d", port), "_matterc._udp", port, fmt.Sprintf("D=%d", d.hint), "CM=2", fmt.Sprintf("SII=%d", d.idle), "SAI=40"))
	}
	for _, m := range d.members {
		if m.name != "" && asks(q, m.name+"._matter._tcp") {
			out = append(out, announcement("", m.name, "_matter._tcp", port, fmt.Sprintf("SII=%d", d.idle), "SAI=40", "T=0"))
		}
	}
	return out
}

func labels(name string) (b []byte) {
	for _, l := range strings.Split(name+".local", ".") {
		b = append(append(b, byte(len(l))), l...)
	}
	return append(b, 0)
}

func asks(q []byte, name string) bool { return bytes.Contains(q, labels(name)) }

func announcement(asked, name, service string, port int, texts ...string) []byte {
	b := []byte{0, 0, 0x84, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	add := func(name string, kind byte, body []byte) {
		b[7]++
		b = append(b, labels(name)...)
		b = append(b, 0, kind, 0, 1, 0, 0, 0, 120, 0, byte(len(body)))
		b = append(b, body...)
	}
	if asked != "" {
		add(asked, 12, labels(name+"."+service))
	}
	add(name+"."+service, 33, append([]byte{0, 0, 0, 0, byte(port >> 8), byte(port)}, labels("lamp")...))
	var text []byte
	for _, s := range texts {
		text = append(append(text, byte(len(s))), s...)
	}
	add(name+"."+service, 16, text)
	add("lamp", 1, []byte{127, 0, 0, 1})
	add("lamp", 28, net.IPv6loopback) // where nobody is; the other address must do
	return b
}
