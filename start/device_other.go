// SPDX-License-Identifier: GPL-2.0-only
//go:build !linux

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Elsewhere this program only draws pictures, for tests.
type panel struct {
	w, h int
	old  []uint32
	seen func(*canvas, [][2]int) // each picture that is sent
}

var errNotHere = errors.New("this runs on Linux only")

func openPanel(dev, tty string) (*panel, error)      { return nil, errNotHere }
func (p *panel) show(c *canvas) error                { return p.send(c, c.changes(p.old)) }
func (p *panel) send(c *canvas, l [][2]int) error    { p.seen(c, l); return nil }
func (p *panel) close()                              {}
func lines(program string, take func(string)) error  { return errNotHere }
func openTouch(w, h int) (*os.File, *fingers, error) { return nil, nil, errNotHere }

func openPower() (*os.File, error) { return nil, errNotHere }

func openGlass(dev string, turn int) (*glass, error) { return nil, errNotHere }
func openMice(dev string, out chan<- move) error     { return errNotHere }

func stored(string) error { return nil }

func tie(*exec.Cmd) {}

func group(c *exec.Cmd)    { c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func endGroup(c *exec.Cmd) { syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }

func onlyOn(string) func(_, _ string, _ syscall.RawConn) error {
	return func(_, _ string, _ syscall.RawConn) error { return errNotHere }
}
