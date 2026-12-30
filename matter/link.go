// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"context"
	"crypto/cipher"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"sync"
	"time"
)

// UDP loses and repeats packets. Matter's answer is MRP: whoever wants to be
// sure asks for an acknowledgement and repeats the same packet until it comes.

const (
	maxTries  = 5
	replyTime = 20 * time.Second       // for the work after the acknowledgement
	ackTime   = 200 * time.Millisecond // an answer within it carries the acknowledgement

	// doubtTime is how long a session from before may stay silent. A device that
	// was without power has forgotten it and does not say so; then a new session
	// is the faster way. It is enough for two or three tries.
	doubtTime = 2500 * time.Millisecond

	// slowest is the longest pause to begin with, also for a device that says it
	// listens less often. All tries together reach over more than 10 seconds, so
	// it still hears one of them, and nobody waits longer than needed for a lamp
	// that is awake.
	slowest = 1500 * time.Millisecond
)

var (
	errUnheard = errors.New("message was never acknowledged")
	errUnsent  = errors.New("message could not be sent")
	errLate    = errors.New("message arrived, but no reply came")
	errGone    = errors.New("session was closed")
)

// timing is how fast a device listens. Sleepy ones ask for more patience.
type timing struct{ idle, active, awake time.Duration }

func defaultTiming() timing {
	return timing{500 * time.Millisecond, 300 * time.Millisecond, 4 * time.Second}
}

// set takes a wish of the device, within limits, so that nobody can make this
// side wait for hours or send without pause.
func (t *timing) set(which int, milliseconds uint64) {
	d := min(time.Duration(min(milliseconds, 1e6))*time.Millisecond, 10*time.Second)
	switch which {
	case 1:
		t.idle = min(max(d, 20*time.Millisecond), slowest)
	case 2:
		t.active = min(max(d, 20*time.Millisecond), slowest)
	case 3:
		t.awake = d
	}
}

// read takes the wishes from a message that makes a session.
func (t *timing) read(e element) {
	for which := 1; which <= 3; which++ {
		if n, ok := e.get(which).uint(1 << 32); ok {
			t.set(which, n)
		}
	}
}

// link is the one UDP socket of the controller with all sessions on it.
type link struct {
	conn     *net.UDPConn
	reply    time.Duration // how long to wait for the work of a device
	mu       sync.Mutex    // guards everything below, and in the sessions
	sessions map[uint16]*session
	starting map[uint64]*session // not encrypted yet, by our number for this once
}

func openLink(address string) (*link, error) {
	where, err := net.ResolveUDPAddr("udp", address)
	if err != nil {
		return nil, because(ErrNetwork, err)
	}
	conn, err := net.ListenUDP("udp", where)
	if err != nil {
		return nil, because(ErrNetwork, err)
	}
	l := &link{conn: conn, reply: replyTime, sessions: map[uint16]*session{}, starting: map[uint64]*session{}}
	go l.listen()
	return l, nil
}

func (l *link) listen() {
	b := make([]byte, packetLimit+1)
	for {
		n, from, err := l.conn.ReadFromUDPAddrPort(b)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(10 * time.Millisecond) // an error that stays must not use up the processor
			continue
		}
		l.receive(append([]byte(nil), b[:n]...), netip.AddrPortFrom(from.Addr().Unmap(), from.Port()))
	}
}

// session is a line to one device: at first open, then encrypted.
type session struct {
	link      *link
	to        []netip.AddrPort // all that may be the device, until one answers
	peer      uint16           // its number for this session, 0 = not encrypted
	own       uint16
	node      uint64 // of this side; for an open session a number for this once
	peerNode  uint64
	seal      cipher.AEAD
	unseal    cipher.AEAD
	challenge []byte
	counter   uint32
	window    window
	timing    timing
	heard     time.Time
	unsure    bool // it is from before, and the device has not spoken since
	exchanges map[uint16]*exchange
	gone      chan struct{}
	closed    bool
}

func (l *link) newSession(to []netip.AddrPort, t timing) *session {
	return &session{
		link: l, to: to, timing: t, window: newWindow(),
		counter:   rand2().Uint32()>>4 + 1,
		exchanges: map[uint16]*exchange{},
		gone:      make(chan struct{}),
	}
}

// rand2 is seeded from crypto/rand.
func rand2() *rand.Rand { return rand.New(rand.NewChaCha8([32]byte(randomBytes(32)))) }

// start opens a session without encryption, for the first messages.
func (l *link) start(to []netip.AddrPort, t timing) *session {
	s := l.newSession(to, t)
	s.node = randomID()
	l.mu.Lock()
	defer l.mu.Unlock()
	l.starting[s.node] = s
	return s
}

// reserve picks a free number for a session that is being made.
func (l *link) reserve() uint16 {
	l.mu.Lock()
	defer l.mu.Unlock()
	for {
		id := binary.LittleEndian.Uint16(randomBytes(2))
		if _, taken := l.sessions[id]; id != 0 && !taken {
			l.sessions[id] = nil
			return id
		}
	}
}

func (l *link) release(own uint16) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.sessions[own] == nil {
		delete(l.sessions, own)
	}
}

// secure makes the encrypted session after open has agreed on keys: 16 bytes
// for each direction and 16 as a challenge that only this session knows.
func (open *session) secure(own, peer uint16, keys []byte, node, peerNode uint64) (*session, error) {
	l := open.link
	l.mu.Lock()
	defer l.mu.Unlock()
	s := l.newSession(open.to, open.timing)
	s.own, s.peer, s.node, s.peerNode = own, peer, node, peerNode
	s.heard = open.heard
	s.challenge = keys[32:48]
	var err error
	if s.seal, err = newCCM(keys[:16], nonceSize, tagSize); err != nil {
		return nil, err
	}
	if s.unseal, err = newCCM(keys[16:32], nonceSize, tagSize); err != nil {
		return nil, err
	}
	l.sessions[own] = s
	return s, nil
}

// close ends a session. The other side is told, so that it can use the memory
// for somebody else.
func (s *session) close() {
	s.link.mu.Lock()
	if s.closed {
		s.link.mu.Unlock()
		return
	}
	var bye []byte
	if s.peer != 0 {
		last := message{starter: true, op: opStatus, exchange: uint16(randomID()), payload: status{code: codeClose}.bytes()}
		bye, _, _ = s.pack(last)
	}
	s.drop()
	s.link.mu.Unlock()
	if bye != nil {
		s.transmit(bye)
	}
}

// drop forgets the session; the lock is held.
func (s *session) drop() {
	if s.closed {
		return
	}
	s.closed = true
	close(s.gone)
	if s.peer == 0 {
		delete(s.link.starting, s.node)
	} else {
		delete(s.link.sessions, s.own)
	}
}

// pack gives the message a counter and encrypts it; the lock is held.
func (s *session) pack(m message) (packet []byte, counter uint32, err error) {
	if s.closed || s.counter == 1<<32-1 {
		return nil, 0, errGone
	}
	s.counter++
	h := header{session: s.peer, counter: s.counter}
	if s.peer == 0 {
		h.hasSource, h.source = true, s.node
		return append(h.bytes(), m.bytes()...), s.counter, nil
	}
	open := h.bytes()
	return s.seal.Seal(open, nonce(h.security, h.counter, s.node), m.bytes(), open), s.counter, nil
}

// place is where the device was heard last.
func (s *session) place() place {
	s.link.mu.Lock()
	defer s.link.mu.Unlock()
	return place{s.to, s.timing}
}

// reuse says whether the session is still open, and notes that the device may
// have forgotten it.
func (s *session) reuse() bool {
	s.link.mu.Lock()
	defer s.link.mu.Unlock()
	s.unsure = true
	return !s.closed
}

func (s *session) doubtful() bool {
	s.link.mu.Lock()
	defer s.link.mu.Unlock()
	return s.unsure
}

func (s *session) transmit(packet []byte) (err error) {
	s.link.mu.Lock()
	to := s.to
	s.link.mu.Unlock()
	sent := false
	for _, a := range to {
		if _, e := s.link.conn.WriteToUDPAddrPort(packet, a); e != nil {
			err = e
		} else {
			sent = true
		}
	}
	if sent {
		return nil
	}
	return err
}

// receive finds the session of a packet, opens it and hands the message on.
func (l *link) receive(packet []byte, from netip.AddrPort) {
	h, size, err := readHeader(packet)
	if err != nil {
		return
	}
	l.mu.Lock()
	s := l.sessions[h.session]
	if h.session == 0 && h.hasDest {
		s = l.starting[h.dest]
	}
	l.mu.Unlock()
	if s == nil {
		return
	}
	text := packet[size:]
	if s.peer != 0 {
		if text, err = s.unseal.Open(nil, nonce(h.security, h.counter, s.peerNode), text, packet[:size]); err != nil {
			return
		}
	}
	m, err := readMessage(text)
	if err != nil {
		return
	}
	if ack := s.deliver(h.counter, m, from); ack != nil {
		s.transmit(ack)
	}
}

// deliver gives a genuine message to its exchange. It returns an acknowledgement
// if one must go out at once.
func (s *session) deliver(counter uint32, m message, from netip.AddrPort) (ack []byte) {
	s.link.mu.Lock()
	defer s.link.mu.Unlock()
	if s.closed {
		return nil
	}
	isNew := s.window.isNew(counter)
	if isNew { // an old packet can come again from anybody, and from anywhere
		s.heard, s.unsure = time.Now(), false
		s.to = []netip.AddrPort{from}
	}
	var x *exchange
	if !m.starter {
		x = s.exchanges[m.exchange]
	}
	if x != nil && m.acks && x.acked != nil && x.waits == m.ack {
		close(x.acked)
		x.acked = nil
	}
	if m.protocol == protocolSecure && m.op == opAck {
		return nil
	}
	if x == nil || !isNew {
		if x == nil && isNew && s.peer != 0 && m.protocol == protocolSecure && m.op == opStatus {
			if st, err := readStatus(m.payload); err == nil && st.code == codeClose {
				s.drop()
				return nil
			}
		}
		// The sender repeats itself until it hears something.
		if m.reliable {
			ack, _, _ = s.pack(message{starter: !m.starter, op: opAck, exchange: m.exchange, acks: true, ack: counter})
		}
		return ack
	}
	select {
	case x.inbox <- m:
	default:
		return nil // more than anybody asked for
	}
	if m.reliable {
		if x.owes {
			ack = x.standalone()
		}
		x.owes, x.owed = true, counter
		x.timer = time.AfterFunc(ackTime, x.flush)
	}
	return ack
}

// exchange is one question with its answers.
type exchange struct {
	s     *session
	id    uint16
	inbox chan message
	waits uint32        // the counter of our packet that is not acknowledged yet
	acked chan struct{} // closed when it is
	owes  bool          // the device waits for an acknowledgement of owed
	owed  uint32
	timer *time.Timer
}

func (s *session) exchange() *exchange {
	s.link.mu.Lock()
	defer s.link.mu.Unlock()
	x := &exchange{s: s, inbox: make(chan message, 4)}
	for {
		x.id = binary.LittleEndian.Uint16(randomBytes(2))
		if s.exchanges[x.id] == nil {
			s.exchanges[x.id] = x
			return x
		}
	}
}

func (x *exchange) close() {
	x.flush()
	x.s.link.mu.Lock()
	defer x.s.link.mu.Unlock()
	delete(x.s.exchanges, x.id)
}

// standalone packs the acknowledgement that is owed; the lock is held.
func (x *exchange) standalone() []byte {
	x.owes = false
	x.timer.Stop()
	packet, _, _ := x.s.pack(message{starter: true, op: opAck, exchange: x.id, acks: true, ack: x.owed})
	return packet
}

func (x *exchange) flush() {
	x.s.link.mu.Lock()
	var packet []byte
	if x.owes {
		packet = x.standalone()
	}
	x.s.link.mu.Unlock()
	if packet != nil {
		x.s.transmit(packet)
	}
}

// ask sends a message until it is acknowledged and waits for the answer.
func (x *exchange) ask(ctx context.Context, protocol uint16, op byte, payload []byte) (message, error) {
	m, err := x.post(ctx, protocol, op, payload)
	if err != nil || m != nil {
		return deref(m), err
	}
	late := time.NewTimer(x.s.link.reply)
	defer late.Stop()
	select {
	case m := <-x.inbox:
		return m, nil
	case <-late.C:
		return message{}, because(ErrNoAnswer, errLate)
	case <-x.s.gone:
		return message{}, because(ErrNoAnswer, errGone)
	case <-ctx.Done():
		return message{}, because(ErrStopped, ctx.Err())
	}
}

func deref(m *message) message {
	if m == nil {
		return message{}
	}
	return *m
}

// post sends a message until it is acknowledged. The answer itself can come
// first and counts as acknowledgement; then it is returned. After an error with
// errUnheard or errUnsent the session is of no more use, see lost.
func (x *exchange) post(ctx context.Context, protocol uint16, op byte, payload []byte) (*message, error) {
	s := x.s
	acked := make(chan struct{})
	m := message{starter: true, op: op, exchange: x.id, protocol: protocol, reliable: true, payload: payload}
	s.link.mu.Lock()
	if x.owes {
		m.acks, m.ack, x.owes = true, x.owed, false
		x.timer.Stop()
	}
	packet, counter, err := s.pack(m)
	x.waits, x.acked = counter, acked
	s.link.mu.Unlock()
	if err != nil {
		return nil, because(ErrNoAnswer, err)
	}
	doubt := time.Now().Add(doubtTime)
	for try := range maxTries {
		if err := s.transmit(packet); err != nil {
			return nil, because(ErrNetwork, fmt.Errorf("%w: %w", errUnsent, err))
		}
		wait := s.patience(try)
		if s.doubtful() {
			wait = min(wait, time.Until(doubt))
		}
		again := time.NewTimer(wait)
		select {
		case m := <-x.inbox:
			again.Stop()
			return &m, nil
		case <-acked:
			again.Stop()
			return nil, nil
		case <-s.gone:
			again.Stop()
			return nil, because(ErrNoAnswer, errGone)
		case <-ctx.Done():
			again.Stop()
			return nil, because(ErrStopped, fmt.Errorf("%w: %w", errUnheard, ctx.Err()))
		case <-again.C:
		}
		if s.doubtful() && !time.Now().Before(doubt) {
			break
		}
	}
	return nil, because(ErrNoAnswer, errUnheard)
}

// patience is the time until the next try. It grows, and chance keeps two
// senders from meeting again and again.
func (s *session) patience(try int) time.Duration {
	s.link.mu.Lock()
	base := s.timing.idle
	if time.Since(s.heard) < s.timing.awake {
		base = s.timing.active
	}
	s.link.mu.Unlock()
	return backOff(base, try, rand.Float64())
}

func backOff(base time.Duration, try int, chance float64) time.Duration {
	d := float64(base) * 1.1
	for range try - 1 {
		d *= 1.6
	}
	return time.Duration(d * (1 + 0.25*chance))
}
