// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"
)

// from is a visitor with a pretended address
type from struct {
	net.Conn
	at   string
	over atomic.Bool
}

func (f *from) RemoteAddr() net.Addr {
	a, _ := net.ResolveTCPAddr("tcp4", f.at)
	return a
}
func (f *from) Close() error { f.over.Store(true); return f.Conn.Close() }

type street chan *from

func (s street) Accept() (net.Conn, error) {
	if c, ok := <-s; ok {
		return c, nil
	}
	return nil, errors.New("closed")
}
func (s street) Close() error   { return nil }
func (s street) Addr() net.Addr { return &net.TCPAddr{} }

// One device that never shows a key cannot take all the places
func TestFew(t *testing.T) {
	in := make(street)
	l := &few{Listener: in, in: make(chan bool, mostVisitors), unknown: map[string][]*visitor{}}
	come := func(at string) (*from, *visitor) {
		t.Helper()
		a, b := net.Pipe()
		t.Cleanup(func() { b.Close() })
		f := &from{Conn: a, at: at}
		got := make(chan net.Conn, 1)
		go func() {
			c, _ := l.Accept()
			got <- c
		}()
		select {
		case in <- f:
			return f, (<-got).(*visitor)
		case <-time.After(2 * time.Second):
			t.Fatal("nobody gets in any more")
			return nil, nil
		}
	}
	var all []*from
	for range 5 * mostVisitors {
		f, _ := come("192.0.2.9:1000")
		all = append(all, f)
	}
	open := 0
	for _, f := range all {
		if !f.over.Load() {
			open++
		}
	}
	if open != mostUnknown || all[len(all)-1].over.Load() {
		t.Error("open: ", open)
	}
	// Those that have shown the right key do not count, also behind the same address
	var home []*from
	var known []*visitor
	for range mostUnknown + 2 {
		f, v := come("192.0.2.9:2000")
		v.known()
		home, known = append(home, f), append(known, v)
	}
	for range 2 * mostUnknown {
		come("192.0.2.9:1000")
	}
	for _, f := range home {
		if f.over.Load() {
			t.Error("home is sent away")
		}
	}
	for _, v := range known {
		v.Close()
		v.Close()
	}
	if len(l.in) != mostUnknown || len(l.unknown) != 1 {
		t.Error("places that are never free again: ", len(l.in), len(l.unknown))
	}
}
