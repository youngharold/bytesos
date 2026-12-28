// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"errors"
	"image"
	"image/color"
	"strings"
)

// A square code that a camera can read, after ISO/IEC 18004: bytes only,
// error correction M, versions 1 to 6 (up to 106 bytes). Enough for a link.

type square struct {
	n          int
	dark, used [][]bool
}

// per version: bytes of correction in each block, blocks, data bytes in all
var qrSizes = [7][3]int{{}, {10, 1, 16}, {16, 1, 28}, {26, 1, 44}, {18, 2, 64}, {24, 2, 86}, {16, 4, 108}}

func qr(text string) (*square, error) {
	v := 1
	for ; v < 7 && len(text)+2 > qrSizes[v][2]; v++ {
	}
	if v == 7 {
		return nil, errors.New("too long for the square code")
	}
	// The message: kind, length, bytes, end, filling
	bits := []bool{}
	put := func(x, n int) {
		for i := n - 1; i >= 0; i-- {
			bits = append(bits, x>>i&1 == 1)
		}
	}
	put(4, 4)
	put(len(text), 8)
	for _, b := range []byte(text) {
		put(int(b), 8)
	}
	put(0, 4)
	data := make([]byte, 0, qrSizes[v][2])
	for i := 0; i < len(bits); i += 8 {
		b := 0
		for _, x := range bits[i : i+8] {
			b *= 2
			if x {
				b++
			}
		}
		data = append(data, byte(b))
	}
	for i := 0; len(data) < qrSizes[v][2]; i++ {
		data = append(data, []byte{0xec, 0x11}[i%2])
	}
	// Correction for each block, then all blocks woven into each other
	ec, blocks := qrSizes[v][0], qrSizes[v][1]
	size := len(data) / blocks
	out := []byte{}
	for i := 0; i < size; i++ {
		for b := 0; b < blocks; b++ {
			out = append(out, data[b*size+i])
		}
	}
	fix := make([][]byte, blocks)
	for b := range fix {
		fix[b] = correction(data[b*size:(b+1)*size], ec)
	}
	for i := 0; i < ec; i++ {
		for b := range fix {
			out = append(out, fix[b][i])
		}
	}
	best, least := (*square)(nil), 1<<30
	for mask := 0; mask < 8; mask++ {
		s := place(v, out, mask)
		if p := s.penalty(); p < least {
			best, least = s, p
		}
	}
	return best, nil
}

func times(a, b byte) byte {
	r := 0
	for x, y := int(a), int(b); y > 0; y >>= 1 {
		if y&1 == 1 {
			r ^= x
		}
		if x <<= 1; x > 255 {
			x ^= 0x11d
		}
	}
	return byte(r)
}

func correction(data []byte, n int) []byte {
	g := []byte{1}
	for i, root := 0, byte(1); i < n; i, root = i+1, times(root, 2) {
		next := make([]byte, len(g)+1)
		for j, c := range g {
			next[j] ^= c
			next[j+1] ^= times(c, root)
		}
		g = next
	}
	rest := append(append([]byte{}, data...), make([]byte, n)...)
	for i := range data {
		if f := rest[i]; f != 0 {
			for j, c := range g {
				rest[i+j] ^= times(c, f)
			}
		}
	}
	return rest[len(data):]
}

func place(v int, data []byte, mask int) *square {
	n := 17 + 4*v
	s := &square{n: n, dark: make([][]bool, n), used: make([][]bool, n)}
	for i := range s.dark {
		s.dark[i], s.used[i] = make([]bool, n), make([]bool, n)
	}
	set := func(r, c int, d bool) {
		if r >= 0 && c >= 0 && r < n && c < n {
			s.dark[r][c], s.used[r][c] = d, true
		}
	}
	for i := 0; i < n; i++ {
		set(6, i, i%2 == 0)
		set(i, 6, i%2 == 0)
	}
	ring := func(r, c, size int) {
		for y := -size; y <= size; y++ {
			for x := -size; x <= size; x++ {
				d := max(y, -y, x, -x)
				set(r+y, c+x, size == 4 && d != 2 && d != 4 || size == 2 && d != 1)
			}
		}
	}
	ring(3, 3, 4)
	ring(3, n-4, 4)
	ring(n-4, 3, 4)
	if v > 1 {
		ring(n-7, n-7, 2)
	}
	// Which correction and which mask, twice, with its own correction
	f := mask // level M is 00
	e := f << 10
	for i := 14; i >= 10; i-- {
		if e>>i&1 == 1 {
			e ^= 0x537 << (i - 10)
		}
	}
	f = (f<<10 | e) ^ 0x5412
	for i := 0; i < 15; i++ {
		d := f>>i&1 == 1
		switch {
		case i < 6:
			set(i, 8, d)
		case i < 8:
			set(i+1, 8, d)
		case i == 8:
			set(8, 7, d)
		default:
			set(8, 14-i, d)
		}
		if i < 8 {
			set(8, n-1-i, d)
		} else {
			set(n-15+i, 8, d)
		}
	}
	set(n-8, 8, true)
	i := 0
	for right, up := n-1, true; right > 0; right, up = right-2, !up {
		if right == 6 {
			right--
		}
		for k := 0; k < n; k++ {
			r := k
			if up {
				r = n - 1 - k
			}
			for _, c := range []int{right, right - 1} {
				if s.used[r][c] {
					continue
				}
				d := i < len(data)*8 && data[i/8]>>(7-i%8)&1 == 1
				i++
				s.dark[r][c] = d != masked(mask, r, c)
			}
		}
	}
	return s
}

func masked(m, r, c int) bool {
	switch m {
	case 0:
		return (r+c)%2 == 0
	case 1:
		return r%2 == 0
	case 2:
		return c%3 == 0
	case 3:
		return (r+c)%3 == 0
	case 4:
		return (r/2+c/3)%2 == 0
	case 5:
		return r*c%2+r*c%3 == 0
	case 6:
		return (r*c%2+r*c%3)%2 == 0
	}
	return ((r+c)%2+r*c%3)%2 == 0
}

func (s *square) penalty() int {
	p, dark := 0, 0
	line := func(at func(int) bool) {
		run := 1
		var b strings.Builder
		for i := 0; i < s.n; i++ {
			if at(i) {
				b.WriteByte('1')
			} else {
				b.WriteByte('0')
			}
			if i > 0 && at(i) == at(i-1) {
				if run++; run == 5 {
					p += 3
				} else if run > 5 {
					p++
				}
			} else {
				run = 1
			}
		}
		for _, x := range []string{"10111010000", "00001011101"} {
			p += 40 * strings.Count(b.String(), x)
		}
	}
	for i := 0; i < s.n; i++ {
		line(func(k int) bool { return s.dark[i][k] })
		line(func(k int) bool { return s.dark[k][i] })
		for k := 0; k < s.n; k++ {
			if s.dark[i][k] {
				dark++
			}
			if i > 0 && k > 0 && s.dark[i][k] == s.dark[i-1][k] && s.dark[i][k] == s.dark[i][k-1] && s.dark[i][k] == s.dark[i-1][k-1] {
				p += 3
			}
		}
	}
	off := dark*100/(s.n*s.n) - 50
	return p + max(off, -off)/5*10
}

// picture has the quiet white border that cameras need.
func (s *square) picture(scale int) image.Image {
	m := image.NewGray(image.Rect(0, 0, (s.n+8)*scale, (s.n+8)*scale))
	for y := range m.Rect.Max.Y {
		for x := range m.Rect.Max.X {
			r, c := y/scale-4, x/scale-4
			g := color.Gray{Y: 255}
			if r >= 0 && c >= 0 && r < s.n && c < s.n && s.dark[r][c] {
				g.Y = 0
			}
			m.SetGray(x, y, g)
		}
	}
	return m
}

// String shows it in a terminal, two rows in one line.
func (s *square) String() string {
	var b strings.Builder
	at := func(r, c int) bool { return r >= 0 && c >= 0 && r < s.n && c < s.n && s.dark[r][c] }
	for r := -2; r < s.n+2; r += 2 {
		for c := -2; c < s.n+2; c++ {
			b.WriteString(map[[2]bool]string{{true, true}: " ", {true, false}: "▄", {false, true}: "▀", {false, false}: "█"}[[2]bool{at(r, c), at(r+1, c)}])
		}
		b.WriteByte('\n')
	}
	return b.String()
}
