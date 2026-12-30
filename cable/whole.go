package cable

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A computer that was started over its cable has BytesOS only in its memory, and there is
// no drive in it from which its own screen could put it on a disk, or wake an AI. So it
// fetches them from where it came. It asks for each part by its sum, and it knows those
// sums from its start line. So a part is as good as the system that runs there already,
// whoever answers.

// From is the word in the start line. Behind it: address/size/sum of the whole drive
const From = "plug.from="

const wholeDoor = 4245

// patience is how long a part may take, over the slowest cable
func patience(size int64) time.Duration {
	return 2*time.Minute + time.Duration(size>>19)*time.Second
}

// Part is something that the other computer may fetch
type Part struct {
	Of       io.ReaderAt
	At, Size int64
	Say      string // for a person, when it has arrived
}

// besides is our address on this card that needs no router. It is the same after a restart
func besides(card int) string {
	c, err := net.InterfaceByIndex(card)
	if err != nil {
		return ""
	}
	all, _ := c.Addrs()
	for _, a := range all {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() == nil && n.IP.IsLinkLocalUnicast() {
			return n.IP.String()
		}
	}
	return ""
}

// One computer needs two of these connections, when somebody installs BytesOS while the AI is
// still on its way. More than a few are ones whose cable was out
const mostTalks, mostForOne = 16, 3

type talk struct {
	c       net.Conn
	at, sum string
}

// serve gives the parts to everybody on the same cable. There is nothing in them that only
// some may know. The only thing that somebody can say here is a sum
func (s *starter) serve(l net.Listener, parts map[string]Part) {
	var mu sync.Mutex
	var all []*talk // the oldest first
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		} else if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		at, ok := c.RemoteAddr().(*net.TCPAddr)
		if !ok || !at.IP.IsLinkLocalUnicast() {
			c.Close()
			continue
		}
		t := &talk{c: c, at: at.IP.String()}
		mu.Lock()
		var same []*talk
		for _, o := range all {
			if o.at == t.at {
				same = append(same, o)
			}
		}
		if len(same) >= mostForOne {
			all = slices.DeleteFunc(all, func(o *talk) bool { return o == same[0] })
			same[0].c.Close()
		}
		if ok = len(all) < mostTalks; ok {
			all = append(all, t)
		}
		mu.Unlock()
		if !ok {
			c.Close()
			continue
		}
		go func() {
			defer func() {
				c.Close()
				mu.Lock()
				all = slices.DeleteFunc(all, func(o *talk) bool { return o == t })
				mu.Unlock()
			}()
			sum := make([]byte, 2*sha256.Size)
			c.SetDeadline(time.Now().Add(10 * time.Second))
			if _, err := io.ReadFull(c, sum); err != nil {
				return
			}
			mu.Lock()
			t.sum = string(sum)
			for _, o := range all { // its cable was out, and it begins anew
				if o != t && o.at == t.at && o.sum == t.sum {
					o.c.Close()
				}
			}
			mu.Unlock()
			if p, ok := parts[t.sum]; ok && pour(c, p) == nil {
				if t.sum == runsHere(s.mark) || strings.HasSuffix(s.whole, "/"+t.sum) {
					s.itRuns() // or it has fetched itself, so it does
				}
				if p.Say != "" {
					s.say(p.Say, "%s", p.Say)
				}
			}
		}()
	}
}

func pour(c net.Conn, p Part) error {
	b := make([]byte, 64<<10)
	c.SetDeadline(time.Now().Add(patience(p.Size)))
	for at := int64(0); at < p.Size; {
		n, err := p.Of.ReadAt(b[:min(int64(len(b)), p.Size-at)], p.At+at)
		if n == 0 {
			return errors.Join(err, io.ErrUnexpectedEOF)
		}
		if _, err := c.Write(b[:n]); err != nil {
			return err
		}
		at += int64(n)
	}
	return nil
}

// where reads what From says
func where(from string, most int64) (at netip.Addr, size int64, sum []byte, err error) {
	bad := errors.New("the start line does not say where this system came from")
	w := strings.Split(from, "/")
	if len(w) != 3 {
		return at, 0, nil, bad
	}
	at, err = netip.ParseAddr(w[0])
	if err != nil || !at.Is6() || at.Is4In6() || !at.IsLinkLocalUnicast() || at.Zone() != "" {
		return at, 0, nil, bad
	}
	if size, err = strconv.ParseInt(w[1], 10, 64); err != nil || size <= 512 {
		return at, 0, nil, bad
	}
	if size > most {
		return at, 0, nil, fmt.Errorf("the drive with %d MB is too big for this computer", size>>20)
	}
	if sum, err = hex.DecodeString(w[2]); err != nil || len(sum) != sha256.Size {
		return at, 0, nil, bad
	}
	return at, size, sum, nil
}

// Fetch gets the whole drive through one of these cards
func Fetch(ctx context.Context, from string, cards []string, most int64) ([]byte, error) {
	_, size, sum, err := where(from, most)
	if err != nil {
		return nil, err
	}
	r, err := Open(ctx, from, cards, hex.EncodeToString(sum), size)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b := make([]byte, size)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	if got := sha256.Sum256(b); !bytes.Equal(got[:], sum) {
		return nil, errors.New("the drive that arrived is another one")
	}
	return b, nil
}

// Open begins to fetch the part with this sum. Whoever reads it has to check the sum
func Open(ctx context.Context, from string, cards []string, sum string, size int64) (io.ReadCloser, error) {
	at, _, _, err := where(from, math.MaxInt64)
	if err != nil {
		return nil, err
	}
	why := errors.New("no network cable is connected")
	for _, card := range cards {
		r, err := open(ctx, net.JoinHostPort(at.WithZone(card).String(), strconv.Itoa(wholeDoor)), sum, size)
		if err == nil {
			return r, nil
		}
		why = err
	}
	return nil, why
}

// Runs tells the computer that this one was started from that BytesOS runs here. Whoever never says
// so gets another way at its next start
func Runs(ctx context.Context, from, mark string, cards []string) error {
	r, err := Open(ctx, from, cards, runsHere(mark), 1)
	if err != nil {
		return err
	}
	defer r.Close()
	_, err = io.ReadFull(r, make([]byte, 1))
	return err
}

func open(ctx context.Context, at, sum string, size int64) (io.ReadCloser, error) {
	gone := errors.New("the computer that has started this one does not answer any more")
	d := net.Dialer{Timeout: 5 * time.Second}
	c, err := d.DialContext(ctx, "tcp6", at)
	if err != nil {
		return nil, gone
	}
	c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, sum); err != nil {
		c.Close()
		return nil, gone
	}
	return &incoming{c: c, left: size, last: time.Now().Add(patience(size)), stop: context.AfterFunc(ctx, func() { c.Close() })}, nil
}

// incoming is a part on its way
type incoming struct {
	c    net.Conn
	left int64
	last time.Time
	stop func() bool
}

func (r *incoming) Read(b []byte) (int, error) {
	if r.left == 0 {
		return 0, io.EOF
	}
	soon := time.Now().Add(20 * time.Second) // when nothing comes
	if soon.After(r.last) {
		soon = r.last
	}
	r.c.SetReadDeadline(soon)
	n, err := r.c.Read(b[:min(int64(len(b)), r.left)])
	if r.left -= int64(n); err != nil && r.left > 0 {
		return n, errors.New("it did not arrive completely")
	}
	return n, nil
}

func (r *incoming) Close() error {
	r.stop()
	return r.c.Close()
}
