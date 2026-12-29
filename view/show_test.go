// SPDX-License-Identifier: GPL-2.0-only
package view

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"image"
	"io"
	"log"
	"math"
	"math/rand/v2"
	"net"
	"os"
	"testing"
	"time"
)

// A computer on which something moves, to see how fast a device can follow:
// SHOW=:5912 SCENE=scroll go test -run Show -timeout 1h
// SIZE is 1280x720 or what it says. The scenes: type (some letters), scroll (a page of text), film (640 x 360 of it).
func TestShow(t *testing.T) {
	if os.Getenv("SHOW") == "" {
		t.Skip("nobody wants to see it")
	}
	l, err := net.Listen("tcp", os.Getenv("SHOW"))
	if err != nil {
		t.Fatal(err)
	}
	for {
		c, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		func() {
			defer func() { recover(); c.Close() }()
			show(t, c, os.Getenv("SCENE"))
		}()
	}
}

func show(t *testing.T, c net.Conn, scene string) {
	w, h := 1280, 720
	if v := os.Getenv("SIZE"); v != "" {
		fmt.Sscanf(v, "%dx%d", &w, &h)
	}
	s := &server{t: t, conn: c, r: bufio.NewReader(c), w: w, h: h, pix: make([]uint32, w*h), rnd: rand.New(rand.NewPCG(1, 1))}
	io.WriteString(c, "RFB 003.008\n")
	s.take(12)
	c.Write([]byte{1, 1})
	s.take(1)
	c.Write(big32(nil, 0))
	s.take(1)
	c.Write(hello(w, h, "show"))
	letters := func(line, x int) uint32 { // something as thin and as irregular as letters
		n := uint32(line*7919+x/9) * 2654435761 >> 13
		if x%9 < 7 && n%6 > 0 && n>>(x%9)&1 == 1 {
			return 0xff202428
		}
		return 0xfff4f4f6
	}
	n, was, sent, from := 0, 0, 0, time.Now()
	for {
		switch s.take(1)[0] {
		case 0:
			s.take(19)
			continue
		case 2:
			s.take(1)
			s.take(4 * int(binary.BigEndian.Uint16(s.take(2))))
			continue
		case 4:
			s.take(7)
			continue
		case 5:
			s.take(5)
			continue
		case 3:
		}
		all := s.take(9)[0] == 0
		n++
		r := image.Rect(100, 60, 1180, 660)
		switch scene {
		case "type":
			r = image.Rect(100+n%100*9, 60+n/100%30*16, 109+n%100*9, 76+n/100%30*16)
			time.Sleep(100 * time.Millisecond)
		case "film":
			r = image.Rect(320, 180, 960, 540)
		}
		if all {
			r = image.Rect(0, 0, w, h)
		}
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				k := uint32(0xffd0d4dc)
				switch {
				case scene == "film" && x >= 320 && x < 960 && y >= 180 && y < 540:
					v := math.Sin(float64(x+3*n)/37) + math.Cos(float64(y-2*n)/29)
					b := uint32(128 + 50*v)
					k = 0xff000000 | (b+uint32(s.rnd.IntN(6)))<<16 | (200-b/2)<<8 | (b/3 + uint32(s.rnd.IntN(6)))
				case x >= 100 && x < 1180 && y >= 60 && y < 660:
					if v := y - 60 + 4*n; scene == "scroll" && v%16 < 11 {
						k = letters(v/16*16+v%16, x)
					} else if scene != "scroll" && y%16 < 11 {
						k = letters(y+n/3000, x)
					} else {
						k = 0xfff4f4f6
					}
				}
				s.pix[y*w+x] = k
			}
		}
		b := append([]byte{0, 0, 0, 1}, s.zrle(r)...)
		sent += len(b)
		if _, err := c.Write(b); err != nil {
			panic(err)
		}
		if d := time.Since(from); d > 3*time.Second {
			log.Printf("%.1f pictures and %.0f KB in a second", float64(n-was)/d.Seconds(), float64(sent)/1024/d.Seconds())
			was, sent, from = n, 0, time.Now()
		}
	}
}
