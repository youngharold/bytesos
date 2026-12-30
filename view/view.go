// SPDX-License-Identifier: GPL-2.0-only

// Package view shows the screen of another computer and hands on what a finger does there. It
// speaks RFB, the language of VNC, because so much understands it already: the screen sharing
// of a Mac, desktops with Linux, and every virtual computer. The other side is not trusted.
// Whatever it sends, there is a picture or an error.
//
// The language is described in https://github.com/rfbproto/rfbproto
package view

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"io"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Port is where such a server listens when nobody says anything else
const Port = "5900"

const (
	mostSide   = 8192
	mostPoints = 16 << 20 // 64 MB
	mostText   = 4 << 10
	patience   = 20 * time.Second // in the middle of something. Between two pictures it may be silent
)

// How a picture comes, and what else the server may tell
const (
	asRaw     = 0
	asCopy    = 1
	asZRLE    = 16
	newSize   = -223
	lastRect  = -224
	newLayout = -308
)

// View is one connection. Next belongs to one goroutine, everything else to any.
type View struct {
	Name string // what the other computer calls it
	Seal string // the SHA-256 of its certificate, or nothing when the picture is not encrypted on its way

	open bool // it was asked already whether it encrypts
	conn net.Conn
	r    *bufio.Reader
	z    unpacker
	line []byte

	mu     sync.Mutex
	w, h   int
	pix    []uint32 // 0xffRRGGBB
	layout []byte   // its screens, once it has said that their size can change
	fresh  bool     // all of it has to come again
	asked  bool     // the next one is on its way already
	ahead  bool     // see Ahead

	out sync.Mutex // one message after the other
}

// To is a computer, and what it takes to be let in
type To struct {
	Address  string
	User     string // only for one that wants a name as well, like a Mac
	Password string
	Seal     string // the one that it had the last time. Then no other will do, see Other

	// Dial is another way there than the network. Who answers is clear then, and nobody listens
	Dial func(ctx context.Context) (net.Conn, error)
}

var dialer = net.Dialer{Timeout: 8 * time.Second, Control: Impatient, KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 20 * time.Second, Interval: 5 * time.Second, Count: 4}}

// Open connects and signs in
func Open(ctx context.Context, to To) (*View, error) {
	v, err := open(ctx, to, &View{})
	if errors.Is(err, errOpen) {
		v, err = open(ctx, to, &View{open: true})
	}
	return v, err
}

func open(ctx context.Context, to To, v *View) (*View, error) {
	if to.Dial == nil {
		to.Dial = func(ctx context.Context) (net.Conn, error) { return dial(ctx, to.Address) }
	}
	c, err := to.Dial(ctx)
	if err != nil {
		return nil, Plain(err)
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if err := v.begin(c, to); err != nil {
		c.Close()
		return nil, Plain(err)
	}
	return v, nil
}

func dial(ctx context.Context, address string) (net.Conn, error) {
	if _, _, err := net.SplitHostPort(address); err != nil {
		address = net.JoinHostPort(strings.Trim(address, "[]"), Port)
	}
	return dialer.DialContext(ctx, "tcp", address)
}

func (v *View) begin(c net.Conn, to To) error {
	v.conn, v.r = c, bufio.NewReaderSize(c, 64<<10)
	c.SetDeadline(time.Now().Add(patience))
	if err := v.signIn(to.User, to.Password, to.Seal); err != nil {
		return err
	}
	c = v.conn                                    // it may be encrypted now
	if _, err := c.Write([]byte{1}); err != nil { // others may look as well
		return err
	}
	b, err := v.take(24)
	if err != nil {
		return err
	}
	w, h := int(binary.BigEndian.Uint16(b)), int(binary.BigEndian.Uint16(b[2:]))
	name, err := v.text(binary.BigEndian.Uint32(b[20:]))
	if err != nil {
		return err
	}
	if v.Name = name; w == 0 || h == 0 { // it may get one later
		w, h = 1, 1
	}
	if err := v.resize(w, h); err != nil {
		return err
	}
	hello := []byte{0, 0, 0, 0, 32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 16, 8, 0, 0, 0, 0} // 32 bits, blue first
	can := []int32{asZRLE, asCopy, asRaw, newLayout, newSize, lastRect}
	hello = append(hello, 2, 0, 0, byte(len(can)))
	for _, n := range can {
		hello = binary.BigEndian.AppendUint32(hello, uint32(n))
	}
	if _, err := c.Write(hello); err != nil {
		return err
	}
	return c.SetDeadline(time.Time{})
}

// take is valid until the next read
func (v *View) take(n int) ([]byte, error) {
	if len(v.line) < n {
		v.line = make([]byte, max(n, 4096))
	}
	_, err := io.ReadFull(v.r, v.line[:n])
	return v.line[:n], err
}

func (v *View) text(n uint32) (string, error) {
	b, err := v.take(int(min(n, mostText)))
	if err != nil {
		return "", err
	}
	s := strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r == 0xfffd {
			return -1
		}
		return r
	}, string(b))
	return strings.TrimSpace(s), v.skip(int64(n) - int64(len(b)))
}

func (v *View) skip(n int64) error {
	if n <= 0 {
		return nil
	}
	_, err := io.CopyN(io.Discard, v.r, n)
	return err
}

func (v *View) resize(w, h int) error {
	if w < 1 || h < 1 || w > mostSide || h > mostSide || w*h > mostPoints {
		return fmt.Errorf("its picture of %d x %d is too large for me", w, h)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if w == v.w && h == v.h {
		return nil
	}
	if cap(v.pix) < w*h { // the old one goes first, and one is enough for a size that comes and goes
		v.pix = nil
		v.pix = make([]uint32, w*h)
	}
	v.w, v.h, v.pix, v.fresh = w, h, v.pix[:w*h], true
	fill(v.pix, 0xff000000)
	return nil
}

// Close ends it, also a Next that waits
func (v *View) Close() { v.conn.Close() }

// Read gives the picture to do, which must not keep it
func (v *View) Read(do func(pix []uint32, w, h int)) {
	v.mu.Lock()
	defer v.mu.Unlock()
	do(v.pix, v.w, v.h)
}

// Size is that of the picture
func (v *View) Size() (w, h int) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.w, v.h
}

func (v *View) send(b []byte) error {
	v.out.Lock()
	defer v.out.Unlock()
	v.conn.SetWriteDeadline(time.Now().Add(patience))
	_, err := v.conn.Write(b)
	return Plain(err)
}

// Want asks for the next picture. Until it is asked, the other side sends none, so nobody has
// to work for a screen that rests. Asking twice is the same as once.
func (v *View) Want() error {
	v.mu.Lock()
	if v.asked && !v.fresh {
		v.mu.Unlock()
		return nil
	}
	v.asked = true
	b := []byte{3, 1, 0, 0, 0, 0}
	if v.fresh {
		b[1], v.fresh = 0, false
	}
	b = binary.BigEndian.AppendUint16(b, uint16(v.w))
	b = binary.BigEndian.AppendUint16(b, uint16(v.h))
	v.mu.Unlock()
	return v.send(b)
}

// Ahead asks for the next picture as soon as one begins to come. Then the other side can make it
// while this one is still unpacked.
func (v *View) Ahead(on bool) {
	v.mu.Lock()
	v.ahead = on
	v.mu.Unlock()
}

func (v *View) begins() error {
	v.mu.Lock()
	v.asked = false
	on := v.ahead
	v.mu.Unlock()
	if on {
		return v.Want()
	}
	return nil
}

// The buttons of a mouse
const (
	Left  = 1
	Right = 4
	Up    = 8 // its wheel
	Down  = 16
)

func (v *View) Point(x, y int, buttons byte) error {
	w, h := v.Size()
	b := binary.BigEndian.AppendUint16([]byte{5, buttons}, uint16(max(0, min(w-1, x))))
	return v.send(binary.BigEndian.AppendUint16(b, uint16(max(0, min(h-1, y)))))
}

// Key says that a key goes down or up. The numbers are those of X11: a letter is itself.
func (v *View) Key(sym uint32, down bool) error {
	b := []byte{4, 0, 0, 0}
	if down {
		b[1] = 1
	}
	return v.send(binary.BigEndian.AppendUint32(b, sym))
}

// Fit asks the other side to make its screen this large. That does something where the screen
// is only made for us. It answers whether that can be asked at all.
func (v *View) Fit(w, h int) (bool, error) {
	v.mu.Lock()
	l, same := v.layout, v.w == w && v.h == h
	v.mu.Unlock()
	if l == nil || w < 1 || h < 1 || w > mostSide || h > mostSide {
		return false, nil
	}
	if same {
		return true, nil
	}
	b := []byte{251, 0}
	b = binary.BigEndian.AppendUint16(b, uint16(w))
	b = binary.BigEndian.AppendUint16(b, uint16(h))
	b = append(b, 1, 0)
	b = append(b, l[:4]...) // its number
	b = append(b, 0, 0, 0, 0)
	b = binary.BigEndian.AppendUint16(b, uint16(w))
	b = binary.BigEndian.AppendUint16(b, uint16(h))
	return true, v.send(append(b, l[12:16]...))
}

// Next waits until the picture has changed, and says where. After a change of its size that is
// everywhere, also where nothing has come yet.
func (v *View) Next() ([]image.Rectangle, error) {
	for {
		v.conn.SetReadDeadline(time.Time{})
		kind, err := v.r.ReadByte()
		if err != nil {
			return nil, Plain(err)
		}
		v.conn.SetReadDeadline(time.Now().Add(patience))
		var some []image.Rectangle
		switch kind {
		case 0:
			if err = v.begins(); err == nil {
				some, err = v.update()
			}
			if err == nil {
				return some, nil
			}
		case 1: // colours, for a picture of another kind than ours
			var b []byte
			if b, err = v.take(5); err == nil {
				err = v.skip(6 * int64(binary.BigEndian.Uint16(b[3:])))
			}
		case 2: // it rings
		case 3: // somebody has copied a text there
			var b []byte
			if b, err = v.take(7); err == nil {
				n := int64(int32(binary.BigEndian.Uint32(b[3:])))
				err = v.skip(max(n, -n))
			}
		default:
			err = errStrange
		}
		if err != nil {
			return nil, Plain(err)
		}
	}
}

var errStrange = errors.New("it says something that I do not understand")

func (v *View) update() ([]image.Rectangle, error) {
	b, err := v.take(3)
	if err != nil {
		return nil, err
	}
	var all []image.Rectangle
	for n := int(binary.BigEndian.Uint16(b[1:])); n > 0; n-- {
		if b, err = v.take(12); err != nil {
			return nil, err
		}
		u := func(at int) int { return int(binary.BigEndian.Uint16(b[at:])) }
		r, what := image.Rect(u(0), u(2), u(0)+u(4), u(2)+u(6)), int32(binary.BigEndian.Uint32(b[8:]))
		switch what {
		case lastRect:
			return all, nil
		case newSize, newLayout:
			before := image.Pt(v.w, v.h)
			failed := what == newLayout && r.Min.X == 1 && r.Min.Y != 0 // what it was asked for
			w, h := r.Dx(), r.Dy()
			if what == newLayout {
				if err = v.screens(); err != nil {
					return nil, err
				}
			}
			if failed || w == 0 || h == 0 {
				continue
			}
			if err = v.resize(w, h); err != nil {
				return nil, err
			}
			if before != image.Pt(w, h) {
				all = []image.Rectangle{image.Rect(0, 0, w, h)}
			}
			continue
		}
		if !r.In(image.Rect(0, 0, v.w, v.h)) {
			return nil, errStrange
		}
		v.conn.SetReadDeadline(time.Now().Add(patience))
		if !r.Empty() {
			switch what {
			case asRaw:
				err = v.raw(r)
			case asCopy:
				err = v.copy(r)
			case asZRLE:
				err = v.zrle(r)
			default:
				err = errStrange
			}
			if err != nil {
				return nil, err
			}
			all = add(all, r)
		} else if what == asCopy {
			err = v.skip(4)
		} else if what == asZRLE {
			err = v.zrle(r)
		}
		if err != nil {
			return nil, err
		}
	}
	return all, nil
}

// add keeps the list short. Whoever draws it wants a few large places and not a thousand
func add(all []image.Rectangle, r image.Rectangle) []image.Rectangle {
	if n := len(all); n > 0 && (n >= 64 || r.In(all[n-1])) {
		all[n-1] = all[n-1].Union(r)
		return all
	}
	return append(all, r)
}

func (v *View) screens() error {
	b, err := v.take(4)
	if err != nil {
		return err
	}
	n := int(b[0])
	if b, err = v.take(16 * n); err != nil {
		return err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.layout = nil
	if n == 1 { // with more than one it is no business of ours
		v.layout = append(v.layout, b...)
	}
	return nil
}

func (v *View) raw(r image.Rectangle) error {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		b, err := v.take(4 * r.Dx())
		if err != nil {
			return err
		}
		v.mu.Lock()
		to := v.pix[y*v.w+r.Min.X : y*v.w+r.Max.X]
		for i := range to {
			to[i] = 0xff000000 | binary.LittleEndian.Uint32(b[4*i:])
		}
		v.mu.Unlock()
	}
	return nil
}

func (v *View) copy(r image.Rectangle) error {
	b, err := v.take(4)
	if err != nil {
		return err
	}
	x, y := int(binary.BigEndian.Uint16(b)), int(binary.BigEndian.Uint16(b[2:]))
	v.mu.Lock()
	defer v.mu.Unlock()
	if x+r.Dx() > v.w || y+r.Dy() > v.h {
		return errStrange
	}
	line := func(i int) {
		from, to := (y+i)*v.w+x, (r.Min.Y+i)*v.w+r.Min.X
		copy(v.pix[to:to+r.Dx()], v.pix[from:from+r.Dx()])
	}
	if y < r.Min.Y { // from the bottom, before it is written over
		for i := r.Dy() - 1; i >= 0; i-- {
			line(i)
		}
		return nil
	}
	for i := range r.Dy() {
		line(i)
	}
	return nil
}

// Plain turns an error of the network into words for a person
func Plain(err error) error {
	var t net.Error
	switch {
	case err == nil:
		return nil
	case errors.Is(err, syscall.ECONNREFUSED):
		return errors.New("it does not let anybody see its screen now")
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return errors.New("it has ended the connection")
	case errors.Is(err, net.ErrClosed), errors.Is(err, context.Canceled):
		return ErrOver
	case errors.As(err, &t):
		return errors.New("it does not answer")
	}
	return err
}

// No is an answer that stays the same, however often somebody asks: a wrong password, or a way
// of signing in that this does not know
type No string

func (n No) Error() string { return string(n) }

// ErrOver comes after a Close
var ErrOver = errors.New("it is over")
