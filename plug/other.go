//go:build !linux

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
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
	d := &doorway{key: key, root: root, next: func(kernel, system string) error {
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
	d.onDisk = func(name, model string, gb int, do func(d disk, size int64) error) error {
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
		fmt.Printf("BytesOS is on %s, %s, %d GB, and obeys %.6s\n", name, model, gb, own.Home)
		return err
	}
	d.seen = func() { fmt.Println("the code is", d.code()) }
	log := func() []byte { return []byte("pretended\n") }
	return serve(card, report, all, func() { fmt.Println("the phone has read the report") }, func(own *net.IPAddr, end <-chan bool) {
		fmt.Println("the door is closed:", d.serve(own, d.handler(report, log, all), end))
	})
}

func health(string) (wear, bool) { return wear{}, false }

type paper struct{ *os.File }

func (paper) Forget() error { return nil }
