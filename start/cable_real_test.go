// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bufio"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/door"
	"bytesos/view"
)

// This plays the device for a virtual computer that has started from its drive, see
// ../tools/show-test.sh. It does what stands in the lines that it reads.
func TestRealCable(t *testing.T) {
	card := os.Getenv("CARD")
	if card == "" {
		t.Skip("only with a computer")
	}
	home, _ := door.Load(filepath.Join(t.TempDir(), "home"))
	root := t.TempDir()
	os.MkdirAll(root+"/data/settings", 0o755)
	w, err := newWay(root, door.Name(door.Public(home)))
	if err != nil {
		t.Fatal(err)
	}
	var c *Computer
	for range 60 {
		if c, err = findComputer(card); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(c.from)
	if err != nil {
		t.Fatal(err)
	}
	for range 30 {
		if err = w.knock(fmt.Sprintf("[%s]:%d", u.Hostname(), door.Port)); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		t.Fatal(err)
	}
	from := time.Now()
	v, err := view.Open(t.Context(), view.To{Dial: w.screen})
	if err != nil {
		t.Fatal(err)
	}
	defer v.Close()
	wide, high := v.Size()
	fmt.Printf("SCREEN %d %d %q after %v, code %s\n", wide, high, v.Name, time.Since(from).Round(time.Millisecond), w.Code)
	came := make(chan int, 100)
	go func() {
		defer close(came)
		for v.Want() == nil {
			where, err := v.Next()
			if err != nil {
				fmt.Println("END", err)
				return
			}
			n := 0
			for _, r := range where {
				n += r.Dx() * r.Dy()
			}
			came <- n
		}
	}()
	pictures, points := 0, 0
	calm := func(most time.Duration) { // until nothing has come for a second
		for end := time.After(most); ; {
			select {
			case n, ok := <-came:
				if !ok {
					return
				}
				pictures, points = pictures+1, points+n
			case <-time.After(time.Second):
				return
			case <-end:
				return
			}
		}
	}
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		what, rest, _ := strings.Cut(lines.Text(), " ")
		switch what {
		case "shot":
			calm(20 * time.Second)
			f, err := os.Create(rest)
			if err != nil {
				t.Fatal(err)
			}
			v.Read(func(p []uint32, wide, high int) {
				o := bufio.NewWriter(f)
				fmt.Fprintf(o, "P6\n%d %d\n255\n", wide, high)
				for _, k := range p {
					o.Write([]byte{byte(k >> 16), byte(k >> 8), byte(k)})
				}
				o.Flush()
			})
			f.Close()
		case "key":
			var sym uint32
			fmt.Sscanf(rest, "%v", &sym)
			v.Key(sym, true)
			v.Key(sym, false)
		case "type":
			for _, r := range rest {
				v.Key(uint32(r), true)
				v.Key(uint32(r), false)
			}
		case "tap":
			var x, y int
			fmt.Sscan(rest, &x, &y)
			v.Point(x, y, 0)
			v.Point(x, y, view.Left)
			time.Sleep(50 * time.Millisecond)
			v.Point(x, y, 0)
		}
		fmt.Println("DONE", what, pictures, points)
	}
}
