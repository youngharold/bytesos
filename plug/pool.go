// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bufio"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"bytesos/ai"
	"bytesos/door"
	"bytesos/view"
)

// Several computers of one home can calculate one model together, see docs/pool.md. The
// hub runs the AI, and each member a program that calculates some layers for it. All of
// these programs are locked in and have no network. What the hub's one and a member's one
// say to each other goes from a socket in the folder of the first, through the door of the
// member, to a socket in the folder of the second. This program carries it and never looks
// at it: it comes from a program that may be broken, and this one has every right here.

const (
	carryPath    = "/carry/" + ai.Part
	mostDialling = 5 * time.Second  // on one network card
	mostGreeting = 10 * time.Second // until the door has answered
)

var mostLeaving = 3 * time.Second // of the one before

// Member is a computer that calculates a part of the model of this one
type Member struct {
	Name   string `json:"name"`             // its key
	At     string `json:"at"`               // the address that its network card has given itself
	Called string `json:"called,omitempty"` // by people
}

func (m Member) label() string { return cmp.Or(aLabel(m.Called), m.Name[:min(len(m.Name), 10)]) }

func labels(all []Member) (l []string) {
	for _, m := range all {
		l = append(l, m.label())
	}
	return
}

func checkedMembers(all []Member) error {
	if len(all) > ai.Members {
		return errors.New("so many computers cannot calculate together")
	}
	seen := map[string]bool{}
	for _, m := range all {
		a, err := netip.ParseAddr(m.At)
		if err != nil || !a.Is6() || a.Is4In6() || a.Zone() != "" || !a.IsLinkLocalUnicast() || !aKey(m.Name) || seen[m.Name] {
			return errors.New("a member that cannot be: " + plainWord(m.Name))
		}
		seen[m.Name] = true
	}
	return nil
}

// The side of a member

// letIn is the one other computer that may use the part program here
type letIn struct {
	Of   string `json:"of"`   // the installation, see Own.mark
	Home string `json:"home"` // who has said so. For another home it counts for nothing
	Hub  string `json:"hub"`
}

// It lies beside the name, in a place of its own like that one, see clock.go
var poolMark = []byte("BytesOS pool 1\n\x00")

func poolRecord(keep int64) record { return record{keep + 10*place, place, poolMark} }

// isHub says whether the home of this computer has let this one in
func (s *workshop) isHub(home, k ed25519.PublicKey) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pool != nil && s.pool.Hub != "" && s.pool.Home == door.Name(home) && s.pool.Hub == door.Name(k)
}

// letHub lets one in, or with no name nobody any more. That counts at once, and the way of
// the one before is cut. An error says that the disk does not know it.
func (s *workshop) letHub(home, hub string) error {
	s.keeping.Lock()
	defer s.keeping.Unlock()
	s.mu.Lock()
	now := letIn{s.home, home, hub}
	if hub == "" {
		now = letIn{}
	}
	other, cut := s.pool == nil || *s.pool != now, s.cut
	s.pool = &now
	s.mu.Unlock()
	if other && cut != nil {
		cut()
	}
	if s.disk == nil {
		return errors.New("it has no disk of its own")
	}
	return s.disk(func(d disk, _, keep int64) error {
		var old letIn
		if found, err := poolRecord(keep).get(d, &old); err == nil && old == now && found == (hub != "") {
			return nil
		}
		if hub == "" {
			return poolRecord(keep).forget(d)
		}
		for range 2 { // into both places, so that nothing of the one before is left
			if err := poolRecord(keep).put(d, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// knowHub reads it after a start, unless home has said something newer already
func (s *workshop) knowHub(d io.ReaderAt, keep int64) {
	var old letIn
	if _, err := poolRecord(keep).get(d, &old); err != nil {
		s.tell("who may use the part program here: %v", err)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pool == nil && old.Of == s.home {
		s.pool = &old
	}
}

func (d *doorway) isHub(k ed25519.PublicKey) bool { return d.work.isHub(d.phone, k) }

func (d *doorway) handlePool(mux *http.ServeMux) {
	mux.HandleFunc("GET "+carryPath, d.carry)
	mux.HandleFunc("PUT /pool", func(w http.ResponseWriter, r *http.Request) {
		home, hub := door.Other(r.TLS), r.URL.Query().Get("hub")
		if !aKey(hub) || hub == door.Name(home) || hub == door.Name(door.Public(d.key)) || d.friend != nil && hub == door.Name(d.friend) {
			http.Error(w, "that is no other computer", http.StatusBadRequest)
			return
		}
		if err := d.work.letHub(door.Name(home), hub); err != nil {
			io.WriteString(w, "the hub is let in, but only until this computer starts again: "+err.Error()+"\n")
			return
		}
		io.WriteString(w, "the hub is let in\n")
	})
	mux.HandleFunc("DELETE /pool", func(w http.ResponseWriter, r *http.Request) {
		if err := d.work.letHub("", ""); err != nil {
			http.Error(w, "nobody else is let in now, but that may change when this computer starts again: "+err.Error(), http.StatusBadGateway)
			return
		}
		io.WriteString(w, "nobody else is let in\n")
	})
}

// carry connects home or the hub with the part program here, one at a time
func (d *doorway) carry(w http.ResponseWriter, r *http.Request) {
	s, who := d.work, door.Other(r.TLS)
	x := s.running(ai.Part)
	if x == nil {
		http.Error(w, "it has no part of a model", http.StatusNotFound)
		return
	}
	if r.Header.Get("Upgrade") != ai.Part {
		http.Error(w, "this way is for a program", http.StatusUpgradeRequired)
		return
	}
	// A hub speaks several times in a row, and its last way may just be closing
	for end := time.Now().Add(mostLeaving); !s.carrying.TryLock(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) || r.Context().Err() != nil {
			http.Error(w, "it calculates for somebody else", http.StatusConflict)
			return
		}
	}
	defer s.carrying.Unlock()
	to, err := s.dial(r.Context(), filepath.Join(x.in.Dir, "talk", ai.PartSocket))
	if err != nil {
		http.Error(w, "it is not ready yet", http.StatusServiceUnavailable)
		return
	}
	defer to.Close()
	from, rest, err := http.NewResponseController(w).Hijack()
	if err != nil {
		http.Error(w, "this way is for a program", http.StatusUpgradeRequired)
		return
	}
	defer from.Close()
	ctx, cut := context.WithCancel(context.Background())
	defer cut()
	s.connected(cut)
	defer s.connected(nil)
	may := func() bool { // from here on nobody asks at the door any more
		return (d.phone.Equal(who) || d.isHub(who)) && (d.over == nil || !d.over()) && s.running(ai.Part) == x
	}
	if !may() {
		return
	}
	go func() {
		defer cut()
		for t := time.NewTicker(time.Second); ; {
			select {
			case <-ctx.Done():
				t.Stop()
				return
			case <-x.stop:
				return
			case <-t.C:
				if !may() {
					return
				}
			}
		}
	}()
	patient(from)
	from.SetDeadline(time.Now().Add(mostGreeting))
	if _, err := io.WriteString(from, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: "+ai.Part+"\r\n\r\n"); err != nil {
		return
	}
	from.SetDeadline(time.Time{})
	bothWays(ctx, passage{from, rest.Reader}, to)
}

// connected notes how the way that is in use can be cut
func (s *workshop) connected(cut func()) {
	s.mu.Lock()
	s.cut = cut
	s.mu.Unlock()
	s.news()
}

// Both sides

// passage is a connection of which something may have been read already
type passage struct {
	net.Conn
	r io.Reader
}

func (p passage) Read(b []byte) (int, error) { return p.r.Read(b) }

// stillThere makes the kernel ask whether the other end is still there: somebody may have
// pulled its plug. It may calculate for minutes without a word, and its kernel answers then.
var stillThere = net.KeepAliveConfig{Enable: true, Idle: 10 * time.Second, Interval: 5 * time.Second, Count: 4}

// patient does that for a connection that has come in
func patient(c net.Conn) {
	if t, ok := c.(*tls.Conn); ok {
		c = t.NetConn()
	}
	if t, ok := c.(*net.TCPConn); ok {
		t.SetKeepAliveConfig(stillThere)
		if raw, err := t.SyscallConn(); err == nil {
			view.Impatient("", "", raw)
		}
	}
}

// bothWays carries bytes both ways until one side ends or ctx does, and says whether it was a
// that ended. Then both are closed.
func bothWays(ctx context.Context, a, b net.Conn) (byA bool) {
	shut := func() { a.Close(); b.Close() }
	defer context.AfterFunc(ctx, shut)()
	over := make(chan bool, 2)
	one := func(to, from net.Conn, fromA bool) {
		for b := make([]byte, 64<<10); ; {
			n, err := from.Read(b)
			if _, bad := to.Write(b[:n]); bad != nil {
				over <- !fromA
				return
			}
			if err != nil {
				over <- fromA
				return
			}
		}
	}
	go one(b, a, true)
	go one(a, b, false)
	byA = <-over
	shut()
	<-over
	return
}

// The side of the hub

var (
	errGone    = errors.New("does not answer")
	errKeeps   = errors.New("does not let this computer in")
	errNoPart  = errors.New("has no part of the model")
	errBusyOne = errors.New("calculates for another computer")
	errNotYet  = errors.New("is not ready yet")
)

// knockAt opens the door of a member and asks for the way to its part program. dial makes the bare
// connection. What the member answers is only compared, never shown to anybody.
func knockAt(ctx context.Context, key ed25519.PrivateKey, m Member, dial func(ctx context.Context, at string) (net.Conn, error)) (net.Conn, error) {
	conf, err := door.Config(key, door.Known(m.Name))
	if err != nil {
		return nil, err
	}
	bare, err := dial(ctx, m.At)
	if err != nil {
		return nil, errGone
	}
	c := tls.Client(bare, conf)
	defer context.AfterFunc(ctx, func() { bare.Close() })()
	c.SetDeadline(time.Now().Add(mostGreeting))
	fail := func(err error) (net.Conn, error) { c.Close(); return nil, err }
	if err := c.HandshakeContext(ctx); err != nil {
		return fail(errGone)
	}
	if _, err := io.WriteString(c, "GET "+carryPath+" HTTP/1.1\r\nHost: plug\r\nConnection: Upgrade\r\nUpgrade: "+ai.Part+"\r\n\r\n"); err != nil {
		return fail(errKeeps)
	}
	most := &io.LimitedReader{R: c, N: 8 << 10} // of its first answer
	r := bufio.NewReader(most)
	a, err := http.ReadResponse(r, nil)
	if err != nil { // a door that does not know this key says so only now
		return fail(errKeeps)
	}
	switch a.StatusCode {
	case http.StatusSwitchingProtocols:
	case http.StatusNotFound:
		return fail(errNoPart)
	case http.StatusConflict:
		return fail(errBusyOne)
	case http.StatusServiceUnavailable:
		return fail(errNotYet)
	default:
		return fail(errKeeps)
	}
	most.N = math.MaxInt64
	c.SetDeadline(time.Time{})
	return passage{c, r}, nil
}

// links are the sockets of one run of the hub's program, one for each member
type links struct {
	s    *workshop
	all  []Member
	ctx  context.Context
	shut context.CancelFunc
	lost chan bool // a member has gone

	mu   sync.Mutex
	gone []string // which ones, and why
	ls   []net.Listener
}

func (s *workshop) linksTo(all []Member, stop <-chan bool) *links {
	w := &links{s: s, all: all, lost: make(chan bool, 1)}
	w.ctx, w.shut = context.WithCancel(context.Background())
	if len(all) > 0 {
		go func() {
			select {
			case <-stop:
				w.shut()
			case <-w.ctx.Done():
			}
		}()
	}
	return w
}

// missing asks each member whether its program listens. The AI does not start before that: it would
// only read the whole model again and again.
func (w *links) missing() error {
	var wg sync.WaitGroup
	for _, m := range w.all {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, err := w.s.callPart(w.ctx, m)
			if err != nil {
				w.without(m, err)
				return
			}
			c.Close()
		}()
	}
	wg.Wait()
	return cmp.Or(w.why(), w.ctx.Err())
}

func (w *links) without(m Member, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.ctx.Err() == nil { // else it is us who have ended it
		w.gone = append(w.gone, m.label()+" "+err.Error())
		select {
		case w.lost <- true:
		default:
		}
	}
}

func (w *links) why() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.gone) == 0 {
		return nil
	}
	return poolError(strings.Join(w.gone, ", "))
}

// poolError says which members are missing
type poolError string

func (e poolError) Error() string { return string(e) }

// open makes the sockets, in the folder that both sides see. The program has not started yet.
func (w *links) open(talk string, user int) error {
	for i, m := range w.all {
		file := filepath.Join(talk, ai.AtHub(i))
		l, err := net.ListenUnix("unix", &net.UnixAddr{Name: file, Net: "unix"})
		if err != nil {
			return err
		}
		l.SetUnlinkOnClose(false) // the folder goes as a whole, and the next one has the same name
		w.mu.Lock()
		w.ls = append(w.ls, l)
		w.mu.Unlock()
		if os.Getuid() == 0 {
			if err := os.Lchown(file, user, user); err != nil {
				return err
			}
		}
		go w.serve(l, m)
	}
	return nil
}

// serve carries what the program says to one member. It speaks to each through one connection at a
// time, so nobody waits long here.
func (w *links) serve(l net.Listener, m Member) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		to, err := w.s.callPart(w.ctx, m)
		if err != nil {
			w.without(m, err)
			c.Close()
			return
		}
		if byUs := bothWays(w.ctx, c, to); !byUs {
			w.without(m, errors.New("is gone"))
			return
		}
	}
}

// close ends all of them, and says which member was missing, if that was the reason
func (w *links) close() error {
	why := w.why()
	w.shut()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, l := range w.ls {
		l.Close()
	}
	return why
}

// callsAs is the key with which this computer knocks at the doors of its members
func (s *workshop) callsAs(key ed25519.PrivateKey, dial func(ctx context.Context, at string) (net.Conn, error)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.call = func(ctx context.Context, m Member) (net.Conn, error) { return knockAt(ctx, key, m, dial) }
}

func (s *workshop) callPart(ctx context.Context, m Member) (net.Conn, error) {
	s.mu.Lock()
	call := s.call
	s.mu.Unlock()
	if call == nil {
		return nil, errNotYet
	}
	return call(ctx, m)
}

// waitsFor are the members that its AI cannot do without, for the report
func (s *workshop) waitsFor() (gone string) {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.all[aiName]; w != nil && !w.w.Runs {
		return w.w.Missing
	}
	return ""
}
