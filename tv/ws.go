// SPDX-License-Identifier: GPL-2.0-only
package tv

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// A web socket (RFC 6455), as much of it as a TV needs: short texts in both directions

const (
	mostHead    = 16 << 10
	mostWaiting = 8 // messages that nobody has read yet
)

type sock struct {
	c    net.Conn
	mu   sync.Mutex // one message after the other goes out
	in   chan []byte
	dead chan struct{}
	once sync.Once
}

// upgrade makes a web socket of this connection, or closes it
func upgrade(ctx context.Context, c net.Conn, path string) (*sock, error) {
	c.SetDeadline(time.Now().Add(patience))
	stop := context.AfterFunc(ctx, func() { c.Close() })
	var b [16]byte
	rand.Read(b[:])
	key := base64.StdEncoding.EncodeToString(b[:])
	fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", path, c.RemoteAddr(), key)
	r := bufio.NewReader(c)
	var head []byte
	for !bytes.HasSuffix(head, []byte("\r\n\r\n")) {
		one, err := r.ReadByte()
		if err != nil || len(head) >= mostHead {
			c.Close()
			return nil, pickErr(err != nil, whyNot(err), ErrOdd)
		}
		head = append(head, one)
	}
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	res, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(head)), nil)
	if err != nil || res.StatusCode != http.StatusSwitchingProtocols || res.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(sum[:]) {
		c.Close()
		return nil, ErrOdd
	}
	if !stop() {
		return nil, ErrAway
	}
	c.SetDeadline(time.Time{})
	s := &sock{c: c, in: make(chan []byte, mostWaiting), dead: make(chan struct{})}
	go s.reads(r)
	return s, nil
}

func pickErr(first bool, a, b error) error {
	if first {
		return a
	}
	return b
}

func (s *sock) close() {
	s.once.Do(func() { close(s.dead); s.c.Close() })
}

// alive says whether nobody has hung up yet
func (s *sock) alive() bool {
	if s == nil {
		return false
	}
	select {
	case <-s.dead:
		return false
	default:
		return true
	}
}

// reads takes what comes, and hangs up when it is not what the rules say
func (s *sock) reads(r *bufio.Reader) {
	defer s.close()
	var whole []byte
	begun := false
	for {
		var h [8]byte
		if _, err := io.ReadFull(r, h[:2]); err != nil {
			return
		}
		last, op, size := h[0]&0x80 != 0, h[0]&15, uint64(h[1]&0x7f)
		if h[0]&0x70 != 0 || h[1]&0x80 != 0 {
			return
		}
		switch size {
		case 126:
			if _, err := io.ReadFull(r, h[:2]); err != nil {
				return
			}
			size = uint64(binary.BigEndian.Uint16(h[:]))
		case 127:
			if _, err := io.ReadFull(r, h[:]); err != nil {
				return
			}
			size = binary.BigEndian.Uint64(h[:])
		}
		if size > mostAnswer || uint64(len(whole))+size > mostAnswer || op >= 8 && (size > 125 || !last) {
			return
		}
		b, err := io.ReadAll(io.LimitReader(r, int64(size)))
		if err != nil || uint64(len(b)) < size {
			return
		}
		switch op {
		case 8:
			s.send(8, nil)
			return
		case 9:
			if s.send(10, b) != nil {
				return
			}
			continue
		case 10:
			continue
		case 0:
			if !begun {
				return
			}
		case 1, 2:
			if begun {
				return
			}
		default:
			return
		}
		whole, begun = append(whole, b...), !last
		if !last {
			continue
		}
		select {
		case s.in <- whole:
		default: // nobody has asked for that much
		}
		whole = nil
	}
}

func (s *sock) send(op byte, b []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := []byte{0x80 | op}
	switch n := len(b); {
	case n < 126:
		f = append(f, 0x80|byte(n))
	case n < 1<<16:
		f = binary.BigEndian.AppendUint16(append(f, 0x80|126), uint16(n))
	default:
		f = binary.BigEndian.AppendUint64(append(f, 0x80|127), uint64(n))
	}
	var mask [4]byte
	rand.Read(mask[:])
	f = append(f, mask[:]...)
	for i, x := range b {
		f = append(f, x^mask[i%4])
	}
	s.c.SetWriteDeadline(time.Now().Add(patience))
	if _, err := s.c.Write(f); err != nil {
		s.close()
		return ErrAway
	}
	return nil
}

func (s *sock) say(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return ErrOdd
	}
	return s.send(1, b)
}

// hear is the next thing that is said
func (s *sock) hear(ctx context.Context) ([]byte, error) {
	select {
	case b := <-s.in:
		return b, nil
	default:
	}
	select {
	case b := <-s.in:
		return b, nil
	case <-s.dead:
		return nil, ErrAway
	case <-ctx.Done():
		return nil, ErrAway
	}
}

// forget throws away what nobody has asked for
func (s *sock) forget() {
	for {
		select {
		case <-s.in:
		default:
			return
		}
	}
}

func plainWords(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
