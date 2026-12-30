// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"time"

	"bytesos/door"
	"bytesos/view"
)

// The screen of the computer that was started from this device, over the same cable. So a computer
// whose own screen is broken, or that has none, can still be used: this is its screen, its keyboard
// and its mouse. Only a person here can do that. Home has no way to it, see through in door.go.

// theCable is what that one is called here
const theCable = "The computer on my cable"

// farOf is a computer whose screen can be shown here
func (s *Screen) farOf(name string) *Far {
	if name != theCable {
		return s.conf.far(name)
	}
	if s.door == nil || s.computer == nil { // it has gone, or changes to another BytesOS
		return nil
	}
	_, who, _ := s.door.state()
	return &Far{Name: theCable, dial: s.door.screen, who: who}
}

// screen asks the computer for its picture. It is the one that knocked, or none.
func (w *Way) screen(ctx context.Context) (net.Conn, error) {
	w.mu.Lock()
	at, who := w.at, w.computer
	w.mu.Unlock()
	if at == "" || who == "" {
		return nil, errors.New("no computer is on my cable")
	}
	conf, err := door.Config(w.key, door.Known(who))
	if err != nil {
		return nil, err
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second, Control: view.Impatient, KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 10 * time.Second, Interval: 3 * time.Second, Count: 3}}, Config: conf}
	c, err := d.DialContext(ctx, "tcp6", at)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	c.SetDeadline(time.Now().Add(10 * time.Second)) // it may have to make itself a screen first
	most := &io.LimitedReader{R: c, N: 16 << 10}    // nobody has more to say before the picture begins
	r := bufio.NewReaderSize(most, 16<<10)
	_, err = io.WriteString(c, "GET /screen HTTP/1.1\r\nHost: plug\r\nConnection: Upgrade\r\nUpgrade: rfb\r\n\r\n")
	if err == nil {
		var a *http.Response
		if a, err = http.ReadResponse(r, nil); err == nil && a.StatusCode != http.StatusSwitchingProtocols {
			err = errors.New("this computer cannot show its screen here")
		}
	}
	if err != nil {
		c.Close()
		return nil, err
	}
	c.SetDeadline(time.Time{})
	most.N = math.MaxInt64
	return &begun{c, r}, nil
}

// begun is a connection of which something was read already
type begun struct {
	net.Conn
	r *bufio.Reader
}

func (b *begun) Read(p []byte) (int, error) { return b.r.Read(p) }
