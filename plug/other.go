//go:build !linux

package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"

	"bytesos/view"
)

// On anything but the computer it was made for, plug can only pretend to be
// that computer, to try out the phone: plug NETWORK-CARD REPORT.json
func main() {
	if len(os.Args) != 3 {
		fmt.Println("plug runs on the computer it was started on, with Linux")
		os.Exit(2)
	}
	err := pretend(os.Args[1], os.Args[2])
	fmt.Println(err)
	os.Exit(1)
}

func pretend(card, file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	// Home finds a computer without anything on it: it must not read this one
	root, err := os.MkdirTemp("", "pretend")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	if root, err = filepath.EvalSymlinks(root); err != nil {
		return err
	}
	for _, d := range []string{"proc", "sys", "run"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o700); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(root, "proc/cpuinfo"), []byte("processor : pretended\n"), 0o600); err != nil {
		return err
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	report := func() []byte { return b }
	all := func(w io.Writer) error { return machine(root, w, b, nil) }
	d := &doorway{key: key, root: root, next: func(kernel, system, _ string) error {
		k, err := os.Stat(kernel)
		if err != nil {
			return err
		}
		s, err := os.Stat(system)
		if err != nil {
			return err
		}
		fmt.Printf("a new system has arrived: %d and %d bytes\n", k.Size(), s.Size())
		return nil
	}}
	// Its disk is a file that is gone afterwards
	d.onDisk = func(name, id string, do func(d disk, size int64) error) error {
		f, err := os.CreateTemp("", "pretended-disk")
		if err != nil {
			return err
		}
		defer os.Remove(f.Name())
		defer f.Close()
		if err := errors.Join(f.Truncate(smallest), do(paper{f}, smallest)); err != nil {
			return err
		}
		own, err := ownOf(f)
		fmt.Printf("BytesOS is on %s, %s, and obeys %.6s\n", name, id, own.Home)
		return err
	}
	d.news = func() { fmt.Println("the code is", d.code()) }
	log := func() []byte { return []byte("pretended\n") }
	screen := &mirror{d: d, show: pretendedScreen()}
	return serve(card, report, all, func() { fmt.Println("the phone has read the report") }, func(own *net.IPAddr, end <-chan bool) {
		fmt.Println("the door is closed:", d.serve(own, screen.on(context.Background(), d.handler(report, log, all)), end))
	})
}

func health(string) (wear, bool) { return wear{}, false }

// pretendedScreen has a picture that knows where somebody has touched it. A finger leaves a
// square, and a key a line below, as high as its number.
func pretendedScreen() func(ctx context.Context, c net.Conn, r io.Reader) error {
	const w, h = 1280, 800
	var mu sync.Mutex
	pix, keys := make([]uint32, w*h), 0
	fill := func(x0, y0, x1, y1 int, colour uint32) {
		mu.Lock()
		defer mu.Unlock()
		for y := max(y0, 0); y < min(y1, h); y++ {
			for x := max(x0, 0); x < min(x1, w); x++ {
				pix[y*w+x] = colour
			}
		}
	}
	for y := range h {
		for x := range w {
			if pix[y*w+x] = uint32(x*255/w)<<16 | uint32(y*255/h)<<8 | 0x40; x%160 == 0 || y%160 == 0 {
				pix[y*w+x] = 0xffffff
			}
		}
	}
	return func(ctx context.Context, c net.Conn, r io.Reader) error {
		fmt.Println("the phone shows the screen")
		hand := &hands{w: w, h: h, typed: func(b []byte) {
			fmt.Printf("typed %q\n", b)
			fill(20+keys*12, h-20-int(b[0]), 28+keys*12, h-20, 0xffff00)
			keys = (keys + 1) % 100
		}, touch: func(t touch) {
			x, y := t.X*w>>16, t.Y*h>>16
			fmt.Println("finger", t.Kind, x, y)
			fill(x-20, y-20, x+20, y+20, map[string]uint32{"down": 0xff0000, "up": 0x00ff00}[t.Kind])
		}}
		err := (&view.Here{Name: "Pretended", W: w, H: h, Point: hand.point, Key: hand.key, Look: func(p []uint32) error {
			mu.Lock()
			defer mu.Unlock()
			copy(p, pix)
			return nil
		}}).Serve(ctx, c, r)
		fmt.Println("the phone shows it no longer:", err)
		return err
	}
}
