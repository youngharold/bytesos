// SPDX-License-Identifier: GPL-2.0-only
package internet

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"net"
	"net/netip"
	"sync/atomic"
	"time"
)

// PublicClock is asked when nobody at home knows the time.
const PublicClock = "time.cloudflare.com"

var since1900 = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

// Resolver asks these computers for names, whatever the system says about it.
func Resolver(names []netip.Addr) *net.Resolver {
	var n atomic.Uint32 // Go asks for both kinds of addresses at the same time
	return &net.Resolver{PreferGo: true, StrictErrors: false, Dial: func(ctx context.Context, how, _ string) (net.Conn, error) {
		if len(names) == 0 {
			return nil, errors.New("the router has named nobody who knows the names")
		}
		to := names[int(n.Add(1)-1)%len(names)]
		return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, how, netip.AddrPortFrom(to, 53).String())
	}}
}

// Time asks them one after the other what time it is. What is not between the two
// times cannot be right. Nobody proves that he says the truth, so this is only for a
// computer whose own clock is wrong for certain.
func Time(ctx context.Context, d *net.Dialer, whom []string, after, before time.Time) (time.Time, error) {
	for _, w := range whom {
		t, err := oneTime(ctx, d, w)
		if err == nil && t.After(after) && t.Before(before) {
			return t, nil
		}
		if ctx.Err() != nil {
			break
		}
	}
	return time.Time{}, errors.New("nobody could say what time it is")
}

func oneTime(ctx context.Context, d *net.Dialer, whom string) (t time.Time, err error) {
	ctx, stop := context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	if _, _, err := net.SplitHostPort(whom); err != nil {
		whom = net.JoinHostPort(whom, "123")
	}
	c, err := d.DialContext(ctx, "udp4", whom)
	if err != nil {
		return t, err
	}
	defer c.Close()
	end, _ := ctx.Deadline()
	c.SetDeadline(end)
	q := make([]byte, 48)
	q[0] = 4<<3 | 3 // version 4, and we ask
	rand.Read(q[40:])
	if _, err := c.Write(q); err != nil {
		return t, err
	}
	b := make([]byte, 100)
	for {
		n, err := c.Read(b)
		if err != nil {
			return t, err
		}
		if n >= 48 && string(b[24:32]) == string(q[40:]) { // it answers us and nobody else
			break
		}
	}
	if b[0]&7 != 4 || b[0]>>6 == 3 || b[1] == 0 || b[1] > 15 {
		return t, errors.New("it does not know the time itself")
	}
	s := int64(binary.BigEndian.Uint32(b[40:]))
	if s < 1<<31 { // since the year 2036
		s += 1 << 32
	}
	return since1900.Add(time.Duration(s) * time.Second), nil
}
