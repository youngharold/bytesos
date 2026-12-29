// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"encoding/binary"
	"fmt"
	"os"
)

// openGlass takes the screen as the computer has set it up at the start. Any
// graphics chip can do that much.
func openGlass(dev string, turn int) (*glass, error) {
	f, err := os.OpenFile(dev, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	const varInfo, fixInfo = 0x4600, 0x4602
	v, x := make([]byte, 160), make([]byte, 80)
	if err = control(f, varInfo, v, 0); err == nil {
		err = control(f, fixInfo, x, 0)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	n := func(b []byte, at int) int { return int(binary.LittleEndian.Uint32(b[at:])) }
	g := &glass{w: n(v, 0), h: n(v, 4), turn: turn, step: n(x, 48), size: n(v, 24) / 8,
		lay: [3][2]int{{n(v, 32), n(v, 36)}, {n(v, 44), n(v, 48)}, {n(v, 56), n(v, 60)}},
		put: func(b []byte, at int64) error { _, err := f.WriteAt(b, at); return err }}
	if err := g.fits(n(v, 24)); err != nil {
		f.Close()
		return nil, err
	}
	g.ready()
	return g, nil
}

func openMice(dev string, out chan<- move) error {
	f, err := os.Open(dev)
	if err != nil {
		return err
	}
	go func() {
		var m mouse
		b := make([]byte, 96)
		for {
			n, err := f.Read(b)
			if err != nil || n == 0 {
				fmt.Fprintln(os.Stderr, "mouse:", err)
				return
			}
			for _, x := range m.read(b[:n]) {
				out <- x
			}
		}
	}()
	return nil
}
