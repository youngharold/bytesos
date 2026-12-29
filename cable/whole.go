package cable

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A computer that was started over its cable has BytesOS only in its memory, and there is
// no drive in it from which its own screen could put it on a disk. So it fetches the whole
// drive from where it came. The start line says where that is, how big it is and its sum.
// So the drive is as good as the system that runs there already, whoever answers.

// From is the word in the start line. Behind it: address/size/sum
const From = "plug.from="

const (
	wholeDoor = 4245
	toPour    = 5 * time.Minute // all of it, over the slowest cable
)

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

// wholes gives the drive to everybody on the same cable. There is nothing in it that only
// some may know, and nothing to ask, so nothing that somebody says is read here
func (s *starter) wholes(l net.Listener, drive io.ReaderAt) {
	busy := map[string]net.Conn{} // one for each, so that nobody holds all the places
	var mu sync.Mutex
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		} else if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		at, ok := c.RemoteAddr().(*net.TCPAddr)
		mu.Lock()
		if ok = ok && at.IP.IsLinkLocalUnicast(); ok {
			if old := busy[at.IP.String()]; old != nil {
				old.Close() // its cable was out, and it begins anew
			} else if len(busy) >= 16 {
				ok = false
			}
		}
		if ok {
			busy[at.IP.String()] = c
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
				if busy[at.IP.String()] == c {
					delete(busy, at.IP.String())
				}
				mu.Unlock()
			}()
			if pour(c, drive) == nil {
				s.say("whole", "It has fetched BytesOS for its disk. You can end this when its own screen says that it is done.")
			}
		}()
	}
}

func pour(c net.Conn, drive io.ReaderAt) error {
	b := make([]byte, 64<<10)
	c.SetDeadline(time.Now().Add(toPour))
	for at := int64(0); ; {
		n, err := drive.ReadAt(b, at)
		if n > 0 {
			if _, err := c.Write(b[:n]); err != nil {
				return err
			}
			at += int64(n)
		}
		if err == io.EOF {
			return nil
		} else if err != nil {
			return err
		}
	}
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
	at, size, sum, err := where(from, most)
	if err != nil {
		return nil, err
	}
	why := errors.New("no network cable is connected")
	for _, card := range cards {
		b, err := draw(ctx, net.JoinHostPort(at.WithZone(card).String(), strconv.Itoa(wholeDoor)), size, sum)
		if err == nil {
			return b, nil
		}
		why = err
	}
	return nil, why
}

func draw(ctx context.Context, at string, size int64, sum []byte) ([]byte, error) {
	d := net.Dialer{Timeout: 5 * time.Second}
	c, err := d.DialContext(ctx, "tcp6", at)
	if err != nil {
		return nil, errors.New("the computer that has started this one does not answer any more")
	}
	defer c.Close()
	defer context.AfterFunc(ctx, func() { c.Close() })()
	b := make([]byte, size)
	last := time.Now().Add(toPour)
	for n := 0; n < len(b); {
		soon := time.Now().Add(20 * time.Second) // when nothing comes
		if soon.After(last) {
			soon = last
		}
		c.SetReadDeadline(soon)
		m, err := c.Read(b[n:])
		if n += m; err != nil && n < len(b) {
			return nil, errors.New("the drive did not arrive completely")
		}
	}
	if got := sha256.Sum256(b); !bytes.Equal(got[:], sum) {
		return nil, errors.New("the drive that arrived is another one")
	}
	return b, nil
}
