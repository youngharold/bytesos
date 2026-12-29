package main

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// moved is a large disk of which only the part with the places is real
type moved struct {
	*platter
	from int64
}

func (d moved) ReadAt(b []byte, at int64) (int, error)  { return d.platter.ReadAt(b, at-d.from) }
func (d moved) WriteAt(b []byte, at int64) (int, error) { return d.platter.WriteAt(b, at-d.from) }

func TestPlaces(t *testing.T) {
	dir := t.TempDir()
	r := rand.New(rand.NewSource(1))
	file := func(name string, n int) string {
		b := make([]byte, n)
		r.Read(b)
		os.WriteFile(filepath.Join(dir, name), b, 0o600)
		return filepath.Join(dir, name)
	}
	k, s := file("k", 1<<20+700), file("s", 99999)
	p := &platter{b: make([]byte, 2<<20), safe: make([]byte, 2<<20), left: -1, r: r}
	const keep, size = 1 << 20, 4 << 30
	d := moved{p, placeAt(keep, 2)}
	same := func(n int) bool {
		to := t.TempDir()
		a, b, err := getPlace(d, keep, n, to)
		if err != nil {
			return false
		}
		x := func(f, g string) bool {
			a, _ := os.ReadFile(f)
			b, _ := os.ReadFile(g)
			return len(a) > 0 && bytes.Equal(a, b)
		}
		if !x(a, k) || !x(b, s) {
			t.Fatal("something else than was written")
		}
		return true
	}
	if same(2) {
		t.Error("a system out of nothing")
	}
	p.left = 1 << 30
	if err := putPlace(d, size, keep, 2, k, s); err != nil || !same(2) {
		t.Fatal(err)
	}
	all := 1<<30 - p.left
	for i := range 200 { // the power goes: all of it or nothing
		p.left = r.Intn(all + 1)
		if i < 5 {
			p.left = all - i
		}
		err := putPlace(d, size, keep, 2, k, s)
		p.off()
		if ok := same(2); err == nil && !ok {
			t.Fatal("done, and yet not there")
		}
	}
	if err := putPlace(d, size, keep, 2, k, s); err != nil {
		t.Fatal(err)
	}
	p.b[5000] ^= 1
	if same(2) {
		t.Error("damaged, and it would start")
	}
	if putPlace(d, 1<<29, keep, 2, k, s) == nil || putPlace(d, size, keep, 3, k, s) == nil {
		t.Error("writes behind the end")
	}
}

// Whatever an update does, the computer comes back with one that works
func TestNext(t *testing.T) {
	o := Own{Key: "k", Home: "h"}
	if n, x := o.next(); n != 0 || x != o {
		t.Error("a new computer runs its first system: ", n, x)
	}
	// 1 arrives, works, and stays
	o = o.try(o.spare()).fine(1)
	for range 10 {
		n, x := o.next()
		if n != 1 || x.Starts != 1 {
			t.Fatal(n, x)
		}
		o = x.fine(1)
	}
	// 2 arrives and is never heard of again: back to 1
	if o.spare() != 2 {
		t.Fatal("overwrites the one that works")
	}
	o = o.try(2)
	n, o := o.next()
	if n != 1 || o.spare() != 2 {
		t.Fatal(n, o)
	}
	// and now 1 does not start any more either: after three times the first one
	for i := range 2 {
		if n, o = o.next(); n != 1 {
			t.Fatal("given up after ", i+1)
		}
	}
	for range 5 {
		if n, o = o.next(); n != 0 {
			t.Fatal("tries for ever: ", o)
		}
	}
	// A first update that fails: the first system
	if n, _ := (Own{}).try(1).next(); n != 0 {
		t.Error(n)
	}
}

func TestNextLine(t *testing.T) {
	const stick = "quiet plug.home=AAAA plug.report=ttyS0"
	if a := nextLine(stick, "memory", "BBBB"); !strings.Contains(a, "plug.home=AAAA") {
		t.Fatal("a system through the door of the stick forgot whose it is:", a)
	}
	for _, p := range []string{byHome, "2"} {
		if a := nextLine(stick, p, "BBBB"); strings.Contains(a, "plug.home") || !strings.Contains(a, "plug.place="+p) {
			t.Fatal("a system from its own home still listens to the stick:", a)
		}
	}
	a := nextLine("quiet panic=30 oops=panic plug.place=disk plug.report=ttyS0\n", "memory", "")
	if a != "quiet plug.report=ttyS0 plug.place=memory panic=20 oops=panic" || nextLine(a, "memory", "") != a {
		t.Fatal(a)
	}
}
