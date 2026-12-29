// SPDX-License-Identifier: GPL-2.0-only
package view

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	crand "crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io"
	"math/big"
	"math/rand/v2"
	"net"
	"slices"
	"strings"
	"testing"
	"time"
)

var big16 = binary.BigEndian.AppendUint16
var big32 = binary.BigEndian.AppendUint32

// server is the other side: a picture, and every way there is to send a part of it
type server struct {
	t    testing.TB
	conn net.Conn
	r    *bufio.Reader
	w, h int
	pix  []uint32
	rnd  *rand.Rand
	z    *zlib.Writer
	zb   bytes.Buffer
}

func (s *server) take(n int) []byte {
	b := make([]byte, n)
	if _, err := io.ReadFull(s.r, b); err != nil {
		panic(err)
	}
	return b
}

func hello(w, h int, name string) []byte {
	b := big16(big16(nil, uint16(w)), uint16(h))
	b = append(b, make([]byte, 16)...)
	return append(big32(b, uint32(len(name))), name...)
}

func (s *server) paint(r image.Rectangle) {
	kind := s.rnd.IntN(4)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			k := uint32(0x336699)
			switch kind {
			case 1:
				k = s.rnd.Uint32() & 0xffffff
			case 2:
				k = uint32(s.rnd.IntN(12)) * 0x111111
			case 3:
				k = uint32(x/9%30) * 0x080401
			}
			s.pix[y*s.w+x] = 0xff000000 | k
		}
	}
}

func three(b []byte, k uint32) []byte { return append(b, byte(k), byte(k>>8), byte(k>>16)) }

// tile picks one of the ways that are possible for it
func (s *server) tile(r image.Rectangle) (b []byte) {
	var all, few []uint32
	for y := r.Min.Y; y < r.Max.Y; y++ {
		all = append(all, s.pix[y*s.w+r.Min.X:y*s.w+r.Max.X]...)
	}
	for _, k := range all {
		if len(few) < 200 && !slices.Contains(few, k) {
			few = append(few, k)
		}
	}
	runs := func(do func(k uint32, n int)) {
		for i := 0; i < len(all); {
			n := 1
			for i+n < len(all) && all[i+n] == all[i] {
				n++
			}
			do(all[i], n)
			i += n
		}
	}
	long := func(n int) {
		for n--; n >= 255; n -= 255 {
			b = append(b, 255)
		}
		b = append(b, byte(n))
	}
	ways := []int{0, 128}
	if len(few) == 1 {
		ways = append(ways, 1)
	}
	if len(few) >= 2 && len(few) <= 16 {
		ways = append(ways, 2)
	}
	if len(few) >= 2 && len(few) <= 127 {
		ways = append(ways, 130)
	}
	palette := func() {
		for _, k := range few {
			b = three(b, k)
		}
	}
	switch ways[s.rnd.IntN(len(ways))] {
	case 0:
		b = append(b, 0)
		for _, k := range all {
			b = three(b, k)
		}
	case 1:
		b = three(append(b, 1), few[0])
	case 2:
		b = append(b, byte(len(few)))
		palette()
		n := 4
		if len(few) == 2 {
			n = 1
		} else if len(few) <= 4 {
			n = 2
		}
		for y := range r.Dy() {
			line := make([]byte, (r.Dx()*n+7)/8)
			for x := range r.Dx() {
				i := slices.Index(few, all[y*r.Dx()+x])
				line[x*n/8] |= byte(i << (8 - n - x*n%8))
			}
			b = append(b, line...)
		}
	case 128:
		b = append(b, 128)
		runs(func(k uint32, n int) { b = three(b, k); long(n) })
	case 130:
		b = append(b, byte(128+len(few)))
		palette()
		runs(func(k uint32, n int) {
			i := byte(slices.Index(few, k))
			if n == 1 {
				b = append(b, i)
				return
			}
			b = append(b, 128|i)
			long(n)
		})
	}
	return b
}

func head(r image.Rectangle, kind int32) []byte {
	b := big16(big16(nil, uint16(r.Min.X)), uint16(r.Min.Y))
	return big32(big16(big16(b, uint16(r.Dx())), uint16(r.Dy())), uint32(kind))
}

func (s *server) part(r image.Rectangle) []byte {
	switch s.rnd.IntN(4) {
	case 0:
		b := head(r, asRaw)
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for _, k := range s.pix[y*s.w+r.Min.X : y*s.w+r.Max.X] {
				b = binary.LittleEndian.AppendUint32(b, k&0xffffff)
			}
		}
		return b
	}
	return s.zrle(r)
}

func (s *server) zrle(r image.Rectangle) []byte {
	if s.z == nil {
		s.z = zlib.NewWriter(&s.zb)
	}
	s.zb.Reset()
	for y := r.Min.Y; y < r.Max.Y; y += 64 {
		for x := r.Min.X; x < r.Max.X; x += 64 {
			s.z.Write(s.tile(image.Rect(x, y, min(x+64, r.Max.X), min(y+64, r.Max.Y))))
		}
	}
	s.z.Flush()
	return append(big32(head(r, asZRLE), uint32(s.zb.Len())), s.zb.Bytes()...)
}

func (s *server) some() image.Rectangle {
	x, y := s.rnd.IntN(s.w), s.rnd.IntN(s.h)
	return image.Rect(x, y, x+1+s.rnd.IntN(s.w-x), y+1+s.rnd.IntN(s.h-y))
}

// pair is a view and the other side of it, after the hello
func pair(t testing.TB, w, h int, seed uint64) (*View, *server) {
	a, b := pipe(t)
	s := &server{t: t, conn: b, r: bufio.NewReader(b), w: w, h: h, pix: make([]uint32, w*h), rnd: rand.New(rand.NewPCG(seed, 1))}
	done := make(chan bool)
	go func() {
		defer close(done)
		io.WriteString(b, "RFB 003.008\n")
		s.take(12)
		b.Write([]byte{1, 1})
		s.take(1)
		b.Write(big32(nil, 0))
		s.take(1)
		b.Write(hello(w, h, "A desk\x1b[2J"))
		s.take(20 + 4 + 6*4)
	}()
	v := &View{}
	err := v.begin(a, To{})
	if err != nil {
		t.Fatal(err)
	}
	<-done
	if v.Name != "A desk[2J" {
		t.Errorf("%q", v.Name)
	}
	return v, s
}

func pipe(t testing.TB) (a, b net.Conn) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if a, err = net.Dial("tcp", l.Addr().String()); err != nil {
		t.Fatal(err)
	}
	if b, err = l.Accept(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close(); b.Close() })
	return
}

func same(t *testing.T, v *View, s *server, what string) {
	t.Helper()
	v.Read(func(pix []uint32, w, h int) {
		if w != s.w || h != s.h {
			t.Fatalf("%s: %d x %d, want %d x %d", what, w, h, s.w, s.h)
		}
		for i := range pix {
			if pix[i] != s.pix[i] {
				t.Fatalf("%s: at %d,%d it is %08x, want %08x", what, i%w, i/w, pix[i], s.pix[i])
			}
		}
	})
}

// Whatever happens there, afterwards the picture here is the same, and every change was told
func TestPicture(t *testing.T) {
	for seed := range uint64(6) {
		v, s := pair(t, 301, 207, seed)
		for i := range s.pix {
			s.pix[i] = 0xff000000
		}
		old := slices.Clone(s.pix)
		for round := range 60 {
			n := 1 + s.rnd.IntN(5)
			b := []byte{0, 0}
			last := s.rnd.IntN(3) == 0
			if b = big16(b, uint16(n)); last {
				b = big16(b[:2], 65535)
			}
			switch s.rnd.IntN(12) { // things that say nothing about the picture
			case 0:
				b = append([]byte{2}, b...)
			case 1:
				b = append(append([]byte{3, 0, 0, 0}, 0, 0, 0, 3, 'a', 'b', 'c'), b...)
			case 2:
				b = append(append([]byte{1, 0, 0, 0, 0, 2}, make([]byte, 12)...), b...)
			}
			for range n {
				r := s.some()
				if s.rnd.IntN(4) == 0 {
					to := image.Pt(s.rnd.IntN(s.w-r.Dx()+1), s.rnd.IntN(s.h-r.Dy()+1))
					was := slices.Clone(s.pix)
					for y := range r.Dy() {
						copy(s.pix[(to.Y+y)*s.w+to.X:][:r.Dx()], was[(r.Min.Y+y)*s.w+r.Min.X:])
					}
					b = append(b, head(image.Rectangle{Min: to, Max: to.Add(r.Size())}, asCopy)...)
					b = big16(big16(b, uint16(r.Min.X)), uint16(r.Min.Y))
					continue
				}
				s.paint(r)
				b = append(b, s.part(r)...)
			}
			if last {
				b = append(b, head(image.Rectangle{}, lastRect)...)
			}
			go s.conn.Write(b)
			where, err := v.Next()
			if err != nil {
				t.Fatalf("seed %d, round %d: %v", seed, round, err)
			}
			same(t, v, s, fmt.Sprint(seed, round))
			for i := range s.pix {
				if s.pix[i] != old[i] && !slices.ContainsFunc(where, func(r image.Rectangle) bool { return image.Pt(i%s.w, i/s.w).In(r) }) {
					t.Fatalf("seed %d, round %d: nobody hears that %d,%d has changed", seed, round, i%s.w, i/s.w)
				}
			}
			copy(old, s.pix)
		}
	}
}

func TestSize(t *testing.T) {
	v, s := pair(t, 100, 50, 1)
	want := func(b ...byte) {
		t.Helper()
		s.conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		if got := s.take(len(b)); !bytes.Equal(got, b) {
			t.Fatalf("% x, want % x", got, b)
		}
	}
	v.Want()
	want(3, 0, 0, 0, 0, 0, 0, 100, 0, 50) // first all of it
	v.asked = false
	v.Want()
	want(3, 1, 0, 0, 0, 0, 0, 100, 0, 50)
	if ok, err := v.Fit(1280, 720); ok || err != nil {
		t.Error("it has not said that this can be done")
	}
	screen := func(why, how, w, h int) []byte {
		b := head(image.Rect(why, how, why+w, how+h), newLayout)
		return append(append([]byte{0, 0, 0, 1}, b...), 1, 0, 0, 0, 0, 0, 0, 7, 0, 0, 0, 0, byte(w>>8), byte(w), byte(h>>8), byte(h), 1, 2, 3, 4)
	}
	s.conn.Write(screen(0, 0, 100, 50))
	if where, err := v.Next(); err != nil || len(where) != 0 {
		t.Error(where, err)
	}
	if ok, err := v.Fit(1280, 720); !ok || err != nil {
		t.Error(ok, err)
	}
	want(251, 0, 5, 0, 2, 208, 1, 0, 0, 0, 0, 7, 0, 0, 0, 0, 5, 0, 2, 208, 1, 2, 3, 4)
	s.conn.Write(screen(1, 1, 1280, 720)) // no
	if v.Next(); len(v.pix) != 5000 {
		t.Error("it has not become larger")
	}
	s.conn.Write(screen(1, 0, 1280, 720))
	if where, err := v.Next(); err != nil || len(where) != 1 || where[0] != image.Rect(0, 0, 1280, 720) || len(v.pix) != 1280*720 {
		t.Error(where, err)
	}
	v.Want()
	want(3, 0, 0, 0, 0, 0, 5, 0, 2, 208)
	s.conn.Write(append([]byte{0, 0, 0, 1}, head(image.Rect(0, 0, 640, 480), newSize)...))
	if v.Next(); len(v.pix) != 640*480 {
		t.Error("the old way of saying it")
	}
	v.Point(700, -4, Left)
	want(5, 1, 2, 127, 0, 0)
	v.Key(0xff0d, true)
	want(4, 1, 0, 0, 0, 0, 255, 13)
	s.conn.Write(append([]byte{0, 0, 0, 1}, head(image.Rect(0, 0, 9000, 480), newSize)...))
	if _, err := v.Next(); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Error(err)
	}
}

func TestSignIn(t *testing.T) {
	ok, no := big32(nil, 0), append(big32(big32(nil, 1), 3), "bad"...)
	for _, c := range []struct {
		name, who, word string
		version         string
		serve           func(s *server) error
		want            string
	}{
		{"old and free", "", "", "003.003", func(s *server) error { s.conn.Write(big32(nil, 1)); return nil }, ""},
		{"3.7 and free", "", "", "003.007", func(s *server) error { s.conn.Write([]byte{1, 1}); s.take(1); return nil }, ""},
		{"a password", "", "secret", "003.008", func(s *server) error {
			s.conn.Write([]byte{2, 5, 2})
			if b := s.take(1); b[0] != 2 {
				return errors.New("another way")
			}
			thrown := []byte("0123456789abcdef")
			s.conn.Write(thrown)
			if !bytes.Equal(s.take(16), answer(thrown, "secret")) {
				return errors.New("a wrong answer")
			}
			s.conn.Write(ok)
			return nil
		}, ""},
		{"a wrong password", "", "secret", "003.008", func(s *server) error {
			s.conn.Write([]byte{1, 2})
			s.take(1)
			s.conn.Write(make([]byte, 16))
			s.take(16)
			s.conn.Write(no)
			return nil
		}, "it does not take this password"},
		{"no password", "", "", "003.008", func(s *server) error { s.conn.Write([]byte{1, 2}); return nil }, "it wants a password"},
		{"no name", "", "x", "003.889", func(s *server) error { s.conn.Write([]byte{1, 30}); return nil }, "it wants a name and a password"},
		{"unknown", "", "x", "003.008", func(s *server) error { s.conn.Write([]byte{1, 16}); return nil }, "it wants people to sign in in a way that I do not know"},
		{"refused", "", "", "003.008", func(s *server) error { s.conn.Write(append(big32([]byte{0}, 4), "full"...)); return nil }, "it refuses: full"},
		{"a Mac", "me", "secret", "003.889", func(s *server) error {
			s.conn.Write([]byte{4, 30, 33, 36, 35})
			if b := s.take(1); b[0] != 30 {
				return errors.New("another way")
			}
			p, _ := new(big.Int).SetString("FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD129024E088A67CC74020BBEA63B139B22514A08798E3404DDEF9519B3CD3A431B302B0A6DF25F14374FE1356D6D51C245E485B576625E7EC6F44C42E9A637ED6B0BFF5CB6F406B7EDEE386BFB5A899FA5AE9F24117C4B1FE649286651ECE65381FFFFFFFFFFFFFFFF", 16)
			mine := big.NewInt(987654321)
			b := big16(big16(nil, 2), 128)
			b = append(b, p.FillBytes(make([]byte, 128))...)
			s.conn.Write(append(b, new(big.Int).Exp(big.NewInt(2), mine, p).FillBytes(make([]byte, 128))...))
			text, theirs := s.take(128), new(big.Int).SetBytes(s.take(128))
			key := md5.Sum(new(big.Int).Exp(theirs, mine, p).FillBytes(make([]byte, 128)))
			k, _ := aes.NewCipher(key[:])
			for i := 0; i < 128; i += 16 {
				k.Decrypt(text[i:], text[i:])
			}
			if !bytes.HasPrefix(text, []byte("me\x00")) || !bytes.HasPrefix(text[64:], []byte("secret\x00")) {
				return errors.New("another name or password")
			}
			s.conn.Write(ok)
			return nil
		}, ""},
	} {
		a, b := pipe(t)
		s := &server{t: t, conn: b, r: bufio.NewReader(b)}
		done := make(chan error, 1)
		go func() {
			defer func() {
				if e := recover(); e != nil {
					done <- fmt.Errorf("%v", e)
				}
			}()
			io.WriteString(b, "RFB "+c.version+"\n")
			s.take(12)
			err := c.serve(s)
			if c.want == "" && err == nil {
				s.take(1)
				b.Write(hello(10, 10, "x"))
				s.take(48)
			}
			if err != nil {
				b.Close()
			}
			done <- err
		}()
		err := new(View).begin(a, To{User: c.who, Password: c.word})
		if fmt.Sprint(err) != c.want && (err != nil || c.want != "") {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
		if err := <-done; err != nil {
			t.Errorf("%s: the server says %v", c.name, err)
		}
	}
	// From the description of others: the word is only as good as its first eight letters
	if !bytes.Equal(answer(make([]byte, 16), "12345678"), answer(make([]byte, 16), "123456789")) {
		t.Error("the ninth letter counts")
	}
	a, b := pipe(t)
	go io.WriteString(b, "HTTP/1.1 400\r\n\r\n")
	if err := new(View).begin(a, To{}); err == nil || !strings.Contains(err.Error(), "something else") {
		t.Error(err)
	}
}

func TestOver(t *testing.T) {
	v, _ := pair(t, 10, 10, 1)
	go func() { time.Sleep(20 * time.Millisecond); v.Close() }()
	if _, err := v.Next(); err != ErrOver {
		t.Error(err)
	}
	v, s := pair(t, 10, 10, 1)
	s.conn.Close()
	if _, err := v.Next(); err == nil || err == ErrOver {
		t.Error(err)
	}
	if _, err := Open(t.Context(), To{Address: "127.0.0.1:1"}); err == nil || !strings.Contains(err.Error(), "let anybody see") {
		t.Error(err)
	}
}

// A server that sends rubbish gets an error, and nothing else happens
func FuzzNext(f *testing.F) {
	for seed := range uint64(4) {
		_, s := pair(f, 90, 70, seed)
		b := []byte{0, 0, 0, 3}
		for range 3 {
			r := s.some()
			s.paint(r)
			b = append(b, s.part(r)...)
		}
		f.Add(b)
	}
	f.Add(append([]byte{0, 0, 0, 1}, head(image.Rect(0, 0, 640, 480), newLayout)...))
	f.Fuzz(func(t *testing.T, b []byte) {
		v := &View{conn: quiet{}, r: bufio.NewReader(bytes.NewReader(b))}
		v.resize(90, 70)
		for {
			where, err := v.Next()
			if err != nil {
				return
			}
			w, h := v.Size()
			for _, r := range where {
				if !r.In(image.Rect(0, 0, w, h)) && !r.In(image.Rect(0, 0, mostSide, mostSide)) {
					t.Fatal(r)
				}
			}
		}
	})
}

type quiet struct{ net.Conn }

func (quiet) SetReadDeadline(time.Time) error { return nil }

func TestAhead(t *testing.T) {
	v, s := pair(t, 100, 50, 1)
	heard := func(what string, want ...byte) {
		t.Helper()
		s.conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		b, _ := io.ReadAll(s.r) // until nothing more comes
		if !bytes.Equal(b, want) {
			t.Errorf("%s: % x, want % x", what, b, want)
		}
	}
	some := func(more ...byte) {
		t.Helper()
		s.conn.Write(append([]byte{0, 0, 0, 1}, more...))
		if _, err := v.Next(); err != nil {
			t.Fatal(err)
		}
	}
	point := append(head(image.Rect(1, 1, 2, 2), asRaw), 1, 2, 3, 0)
	v.Want()
	v.Want()
	heard("once", 3, 0, 0, 0, 0, 0, 0, 100, 0, 50)
	some(point...)
	heard("nobody has asked")
	v.Ahead(true)
	v.Want()
	heard("the next one", 3, 1, 0, 0, 0, 0, 0, 100, 0, 50)
	some(point...)
	heard("ahead", 3, 1, 0, 0, 0, 0, 0, 100, 0, 50)
	v.Want()
	heard("it is on its way")
	some(head(image.Rect(0, 0, 60, 40), newSize)...)
	v.Want()
	heard("another size", 3, 1, 0, 0, 0, 0, 0, 100, 0, 50, 3, 0, 0, 0, 0, 0, 0, 60, 0, 40)
	v.Ahead(false)
	some(point...)
	heard("not any more")
}

// What a slow processor has to do for a full picture
func BenchmarkZRLE(b *testing.B) {
	for name, kind := range map[string]int{"flat": 0, "film": 1, "few": 2, "many": 3} {
		v, s := pair(b, 1280, 720, 3)
		for y := 0; y < s.h; y++ {
			for x := range s.w {
				k := uint32(0x336699)
				switch kind {
				case 1: // colours that change a little from point to point
					k = uint32(x/10+s.rnd.IntN(6))<<16 | uint32(y/6+s.rnd.IntN(6))<<8 | uint32((x+y)/16)
				case 2: // letters
					if n := uint32(y/16*7919+x/9) * 2654435761 >> 13; y%16 < 11 && x%9 < 7 && n>>(x%9)&1 == 1 {
						k = 0x202428
					}
				case 3:
					k = uint32(x/9%30) * 0x080401
				}
				s.pix[y*s.w+x] = 0xff000000 | k
			}
		}
		all := s.zrle(image.Rect(0, 0, s.w, s.h))
		b.Run(fmt.Sprintf("%s-%dKB", name, len(all)>>10), func(b *testing.B) {
			for b.Loop() {
				v.z = unpacker{}
				v.r = bufio.NewReader(bytes.NewReader(all[12:]))
				if err := v.zrle(image.Rect(0, 0, s.w, s.h)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// veiled is a server that encrypts, up to the answer whether somebody is let in
func veiled(t *testing.T, c net.Conn, cert tls.Certificate, kinds []uint32, who, word string) {
	defer c.Close()
	take := func(c net.Conn, n int) []byte {
		b := make([]byte, n)
		if _, err := io.ReadFull(c, b); err != nil {
			return nil
		}
		return b
	}
	io.WriteString(c, "RFB 003.008\n")
	take(c, 12)
	c.Write([]byte{2, 19, 2})
	if b := take(c, 1); b == nil || b[0] != 19 {
		if b != nil && b[0] == 2 { // without
			c.Write(make([]byte, 16))
			take(c, 16)
			c.Write(big32(nil, 0))
			take(c, 1)
			c.Write(hello(20, 10, "open"))
			take(c, 20+4+24)
		}
		return
	}
	c.Write([]byte{0, 2})
	take(c, 2)
	b := []byte{0, byte(len(kinds))}
	for _, k := range kinds {
		b = big32(b, k)
	}
	c.Write(b)
	if b = take(c, 4); b == nil {
		return
	}
	kind := binary.BigEndian.Uint32(b)
	c.Write([]byte{1})
	s := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{cert}})
	ok := true
	switch kind {
	case secretWithName:
		if b = take(s, 8); b == nil {
			return
		}
		n, m := int(binary.BigEndian.Uint32(b)), int(binary.BigEndian.Uint32(b[4:]))
		ok = string(take(s, n+m)) == who+word
	case secretPassword:
		s.Write(make([]byte, 16))
		ok = bytes.Equal(take(s, 16), answer(make([]byte, 16), word))
	}
	if !ok {
		s.Write(big32(nil, 1))
		s.Write(append(big32(nil, 2), "no"...))
		return
	}
	s.Write(big32(nil, 0))
	take(s, 1)
	s.Write(hello(20, 10, "hidden"))
	take(s, 20+4+24)
	s.Write(append(append([]byte{0, 0, 0, 1}, head(image.Rect(1, 1, 2, 2), asRaw)...), 1, 2, 3, 0))
	take(s, 1)
}

func newCert(t *testing.T) (tls.Certificate, string) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), crand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	about := &x509.Certificate{SerialNumber: big.NewInt(1)}
	b, err := x509.CreateCertificate(crand.Reader, about, about, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return tls.Certificate{Certificate: [][]byte{b}, PrivateKey: key}, hex.EncodeToString(sum[:])
}

func TestHidden(t *testing.T) {
	cert, seal := newCert(t)
	other, otherSeal := newCert(t)
	for _, c := range []struct {
		what      string
		kinds     []uint32
		cert      tls.Certificate
		to        To
		who, word string
		name, say string // what comes of it
	}{
		{"free", []uint32{257, 260}, cert, To{}, "", "", "hidden", ""},
		{"a password", []uint32{261}, cert, To{Password: "geheim"}, "", "geheim", "hidden", ""},
		{"the wrong one", []uint32{261}, cert, To{Password: "falsch"}, "", "geheim", "", "does not take this password"},
		{"a name", []uint32{262, 261}, cert, To{User: "ich", Password: "geheim"}, "ich", "geheim", "hidden", ""},
		{"a name, wrong", []uint32{262}, cert, To{User: "ich", Password: "falsch"}, "ich", "geheim", "", "does not take this password"},
		{"no password", []uint32{261}, cert, To{}, "", "geheim", "", "it wants a password"},
		{"no name", []uint32{262}, cert, To{Password: "geheim"}, "", "", "", "a name and a password"},
		{"known", []uint32{261}, cert, To{Password: "geheim", Seal: seal}, "", "geheim", "hidden", ""},
		{"somebody else", []uint32{261}, other, To{Password: "geheim", Seal: seal}, "", "geheim", "", "another certificate"},
		{"nobody known", []uint32{258}, cert, To{Password: "geheim"}, "", "geheim", "open", ""},
		{"nobody any more", []uint32{258}, cert, To{Password: "geheim", Seal: seal}, "", "geheim", "", "now it does not"},
	} {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			for {
				n, err := l.Accept()
				if err != nil {
					return
				}
				go veiled(t, n, c.cert, c.kinds, c.who, c.word)
			}
		}()
		c.to.Address = l.Addr().String()
		v, err := Open(t.Context(), c.to)
		l.Close()
		if err != nil {
			if c.say == "" || !strings.Contains(err.Error(), c.say) {
				t.Errorf("%s: %v, want %q", c.what, err, c.say)
			}
			if o := (*Other)(nil); errors.As(err, &o) && (c.what == "somebody else") != (o.Seal == otherSeal) {
				t.Errorf("%s: the seal is %q", c.what, o.Seal)
			}
			continue
		}
		if c.say != "" || v.Name != c.name || (v.Seal == seal) != (c.name == "hidden") {
			t.Errorf("%s: it is let in to %q, seal %q", c.what, v.Name, v.Seal)
		}
		if c.name == "hidden" {
			if r, err := v.Next(); err != nil || len(r) != 1 {
				t.Errorf("%s: %v, %v", c.what, r, err)
			}
		}
		v.Close()
	}
	// an old server, or somebody in its place, that knows nothing of it
	for _, first := range []string{"RFB 003.003\n", "RFB 003.008\n"} {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			io.WriteString(b, first)
			io.ReadFull(b, make([]byte, 12))
			if first[10] == '3' {
				b.Write(big32(nil, 2))
			} else {
				b.Write([]byte{1, 2})
			}
			if n, _ := b.Read(make([]byte, 1)); n > 0 {
				t.Error("it goes on with", first)
			}
		}()
		err := new(View).begin(a, To{Password: "geheim", Seal: seal})
		if o := (*Other)(nil); !errors.As(err, &o) || o.Seal != "" {
			t.Errorf("%q: %v", first, err)
		}
		a.Close()
	}
}

// A server that changes its size all the time gets no more memory for that
func TestOnePicture(t *testing.T) {
	v := &View{}
	v.resize(1000, 1000)
	at := &v.pix[0]
	for _, w := range []int{10, 1000, 500, 1000} {
		if v.resize(w, 1000); &v.pix[0] != at || len(v.pix) != w*1000 {
			t.Error("a new one for", w)
		}
	}
}
