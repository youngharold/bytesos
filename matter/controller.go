// SPDX-License-Identifier: GPL-2.0-only

// Package matter switches lamps and plugs in the house over the local network,
// without the cloud of a company. A device that is already in some home app can
// be shared with this controller: the app shows a code, and Join takes it.
//
// It works over Wi-Fi and Ethernet only, and it is not certified.
package matter

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"bytesos/matter/mdns"
)

// Device is something that joined: a lamp, a plug or a bridge with many lamps.
// The caller stores it and gives it back to switch its lights.
type Device struct {
	Node      uint64 `json:"node,string"`
	Name      string `json:"name"`
	Maker     string `json:"maker"`
	Product   string `json:"product"`
	VendorID  uint16 `json:"vendor_id"`
	ProductID uint16 `json:"product_id"`

	// MakerChecked is always false: Maker and Product are only what the device
	// says about itself. MakerCertificates are the certificates (X.509) that it
	// showed, for whoever wants to check them against the makers' roots.
	MakerChecked      bool     `json:"maker_checked"`
	MakerCertificates [][]byte `json:"maker_certificates,omitempty"`
}

// Controller holds the lines to all devices of one Fabric. All its functions
// can be used at the same time.
type Controller struct {
	m    *membership
	link *link
	find mdns.Client
	look time.Duration // how long to search for a device

	// Road, when it is set, is asked before a new line to a device is opened. Some devices are in a small
	// network of their own, and somebody has to know the way there. It has to be set before the first use.
	Road func(ctx context.Context, to []netip.Addr)

	mu    sync.Mutex
	lines map[uint64]*lineTo
}

// lineTo is the way to one device. Only who has the turn may use the rest, so
// that two callers do not open it twice.
type lineTo struct {
	turn chan struct{} // holds one entry while it is taken
	s    *session
	last place // where the device was before; nothing if it was not met yet
}

func (l *lineTo) take(ctx context.Context) error {
	select {
	case l.turn <- struct{}{}:
		return nil
	case <-ctx.Done():
		return because(ErrStopped, ctx.Err())
	}
}

func (l *lineTo) give() { <-l.turn }

func (l *lineTo) close() {
	l.take(context.Background())
	defer l.give()
	if l.s != nil {
		l.s.close()
		l.s = nil
	}
}

// Open starts a controller with the stored keys.
func Open(f *Fabric) (*Controller, error) { return open(f, ":0", mdns.Client{}) }

func open(f *Fabric, address string, find mdns.Client) (*Controller, error) {
	m, err := f.open()
	if err != nil {
		return nil, err
	}
	l, err := openLink(address)
	if err != nil {
		return nil, err
	}
	return &Controller{m: m, link: l, find: find, look: lookTime, lines: map[uint64]*lineTo{}}, nil
}

// Close ends all sessions. The devices stay joined.
func (c *Controller) Close() {
	c.mu.Lock()
	old := c.lines
	c.lines = map[uint64]*lineTo{}
	c.mu.Unlock()
	for _, l := range old {
		l.close()
	}
	c.link.conn.Close()
}

const (
	serviceShared = "_matterc._udp" // devices that wait for a new controller
	serviceMember = "_matter._tcp"  // devices of a fabric; it is UDP in spite of the name

	lookTime  = 10 * time.Second
	lookAgain = 1500 * time.Millisecond // for a device whose last address is known
	maxAddrs  = 8
)

// place is where a device can be reached.
type place struct {
	to     []netip.AddrPort
	timing timing
}

func placeOf(s mdns.Service) place {
	p := place{timing: defaultTiming()}
	for _, a := range s.Addrs[:min(len(s.Addrs), maxAddrs)] {
		p.to = append(p.to, netip.AddrPortFrom(a, s.Port))
	}
	for i, key := range []string{"sii", "sai", "sat"} {
		if n, err := strconv.ParseUint(s.Text[key], 10, 32); err == nil {
			p.timing.set(i+1, n)
		}
	}
	return p
}

// memberName is the name of a node in the network: fabric and node, so that
// only who knows the fabric can say whose it is.
func memberName(compact []byte, node uint64) string { return fmt.Sprintf("%X-%016X", compact, node) }

func (c *Controller) findMember(ctx context.Context, node uint64, look time.Duration) (place, error) {
	ctx, cancel := context.WithTimeout(ctx, look)
	defer cancel()
	s, err := c.find.Lookup(ctx, memberName(c.m.compact, node), serviceMember)
	if err != nil {
		return place{}, because(ErrNoAnswer, err)
	}
	return placeOf(s), nil
}

// line returns the way to a node.
func (c *Controller) line(node uint64) *lineTo {
	c.mu.Lock()
	defer c.mu.Unlock()
	l := c.lines[node]
	if l == nil {
		l = &lineTo{turn: make(chan struct{}, 1)}
		c.lines[node] = l
	}
	return l
}

// keep stores the first session with a device that has joined.
func (c *Controller) keep(node uint64, s *session) {
	l := c.line(node)
	l.take(context.Background())
	defer l.give()
	if l.s != nil {
		l.s.close() // of an earlier membership
	}
	l.s = s
}

// session returns the open line to a node, or makes a new one.
func (c *Controller) session(ctx context.Context, node uint64) (*session, error) {
	l := c.line(node)
	if err := l.take(ctx); err != nil {
		return nil, err
	}
	defer l.give()
	look := c.look
	if l.s != nil {
		if l.s.reuse() {
			return l.s, nil
		}
		l.last, l.s = l.s.place(), nil
	}
	if l.last.to != nil {
		look = min(look, lookAgain)
	}
	where, err := c.findMember(ctx, node, look)
	if ctx.Err() != nil {
		return nil, because(ErrStopped, ctx.Err())
	}
	if err != nil {
		// It is without power, or it was removed in another app and announces
		// itself no more. Where it was before, it can say so itself.
		if l.last.to == nil {
			return nil, err
		}
		where = l.last
	}
	c.road(ctx, where)
	l.s, err = c.link.openCase(ctx, c.m, where.to, where.timing, node)
	return l.s, err
}

func (c *Controller) road(ctx context.Context, where place) {
	if c.Road == nil {
		return
	}
	var to []netip.Addr
	for _, a := range where.to {
		to = append(to, a.Addr())
	}
	c.Road(ctx, to)
}

// lost says that nobody at the other end has heard a message, so that the
// session must not be used again. A real device does not tell that it has
// forgotten one.
func lost(err error) bool {
	return errors.Is(err, errUnheard) || errors.Is(err, errUnsent) || errors.Is(err, errGone)
}

// with runs f on a session with the node. If that was lost, because the device
// was without power, f runs once more on a new one. So f must be something that
// does no harm twice.
func (c *Controller) with(ctx context.Context, node uint64, f func(*session) error) error {
	for try := 0; ; try++ {
		s, err := c.session(ctx, node)
		if err != nil {
			return err
		}
		if err = f(s); !lost(err) {
			return err
		}
		s.close() // also when the caller has no more time: for the next one
		if try == 1 || ctx.Err() != nil {
			return err
		}
	}
}

// clean makes a text from a device fit for a screen: one short line without
// characters that move or hide something.
func clean(e element) string {
	if e.kind != kindText {
		return ""
	}
	text := strings.Join(strings.FieldsFunc(string(e.data), func(r rune) bool {
		return r == ' ' || !strconv.IsPrint(r)
	}), " ")
	if r := []rune(text); len(r) > 64 {
		text = string(r[:64])
	}
	return strings.TrimSpace(text) // the cut may have left a blank
}
