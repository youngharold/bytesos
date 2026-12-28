package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"bytesos/door"
)

// doorway is how home works on this computer. The way in is the cable to the
// phone. The first phone that knocks is the one this computer was started from.
// Both show the same code, and the phone lets home in only after a person has
// compared the two. What home can do here: read what the kernel knows, and start
// another BytesOS in the memory. The disks stay locked.
type doorway struct {
	key  ed25519.PrivateKey
	root string
	// next starts another system
	next func(kernel, system string) error
	seen func() // the code is new

	mu    sync.Mutex
	phone ed25519.PublicKey
	busy  sync.Mutex
}

// lets in the first one, and from then on only that one
func (d *doorway) lets(k ed25519.PublicKey) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.phone == nil {
		d.phone = append(ed25519.PublicKey(nil), k...)
		if d.seen != nil {
			go d.seen()
		}
	}
	return d.phone.Equal(k)
}

// code is empty as long as no phone has knocked
func (d *doorway) code() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.phone == nil {
		return ""
	}
	return door.Code(door.Public(d.key), d.phone)
}

const (
	mostKernel = 64 << 20
	mostSystem = 256 << 20
	mostFile   = 16 << 20
)

// open says whether home may read this: what the kernel tells about the
// machine, and nothing that lies on a disk.
func open(name string) bool {
	for _, top := range []string{"/proc/", "/sys/"} {
		if strings.HasPrefix(name+"/", top) {
			// No memory, no kernel messages that are gone after reading, no switches
			for _, no := range []string{"/proc/kcore", "/proc/kmsg", "/proc/sysrq-trigger", "/proc/self", "/proc/thread-self", "/proc/1/", "/sys/kernel/debug", "/sys/kernel/tracing", "/sys/kernel/security"} {
				if strings.HasPrefix(name+"/", strings.TrimSuffix(no, "/")+"/") {
					return false
				}
			}
			return true
		}
	}
	return false
}

func (d *doorway) handler(report, log func() []byte, all func(io.Writer) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "BytesOS\n") })
	mux.HandleFunc("GET /report", func(w http.ResponseWriter, r *http.Request) { w.Write(report()) })
	mux.HandleFunc("GET /log", func(w http.ResponseWriter, r *http.Request) { w.Write(log()) })
	mux.HandleFunc("GET /machine", func(w http.ResponseWriter, r *http.Request) {
		if err := all(w); err != nil {
			panic(http.ErrAbortHandler)
		}
	})
	mux.HandleFunc("GET /file", func(w http.ResponseWriter, r *http.Request) {
		name := path.Clean("/" + r.FormValue("path"))
		// A link may lead anywhere, so the end of it counts
		real, err := filepath.EvalSymlinks(filepath.Join(d.root, name))
		if err != nil {
			http.Error(w, "no such file", http.StatusNotFound)
			return
		}
		if !open(name) || !open("/"+strings.TrimLeft(strings.TrimPrefix(real, d.root), "/")) {
			http.Error(w, "home may read /proc and /sys, and not all of them", http.StatusForbidden)
			return
		}
		i, err := os.Stat(real)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		if i.IsDir() {
			es, _ := os.ReadDir(real)
			var ls []string
			for _, e := range es {
				l := e.Name()
				if to, err := os.Readlink(filepath.Join(real, l)); err == nil {
					l += " -> " + to
				} else if e.IsDir() {
					l += "/"
				}
				ls = append(ls, l)
			}
			sort.Strings(ls)
			io.WriteString(w, strings.Join(ls, "\n")+"\n")
			return
		}
		if !i.Mode().IsRegular() {
			http.Error(w, "that is no ordinary file", http.StatusForbidden)
			return
		}
		b, err := readFor(real, 5*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		w.Write(b)
	})
	mux.HandleFunc("PUT /system", func(w http.ResponseWriter, r *http.Request) {
		if !d.busy.TryLock() {
			http.Error(w, "another one is on its way", http.StatusConflict)
			return
		}
		defer d.busy.Unlock()
		if err := d.take(r); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		io.WriteString(w, "it starts\n")
	})
	return mux
}

// readFor gives up on files that never answer
func readFor(name string, most time.Duration) ([]byte, error) {
	type got struct {
		b   []byte
		err error
	}
	c := make(chan got, 1)
	go func() {
		f, err := os.Open(name)
		if err != nil {
			c <- got{nil, err}
			return
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, mostFile))
		c <- got{b, err}
	}()
	select {
	case g := <-c:
		return g.b, g.err
	case <-time.After(most):
		return nil, errors.New("this file does not answer")
	}
}

// take reads a kernel and a system for it, one behind the other, and starts
// them only when every byte is the one that home has sent.
func (d *doorway) take(r *http.Request) error {
	dir, err := os.MkdirTemp(filepath.Join(d.root, "run"), "next")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	part := func(name string, most int64) (string, error) {
		n, err := strconv.ParseInt(r.FormValue(name), 10, 64)
		if err != nil || n < 1 || n > most {
			return "", fmt.Errorf("the size of the %s: %q", name, r.FormValue(name))
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			return "", err
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.CopyN(io.MultiWriter(f, h), r.Body, n); err != nil {
			return "", fmt.Errorf("the %s ended early: %w", name, err)
		}
		if hex.EncodeToString(h.Sum(nil)) != r.FormValue(name+"-sum") {
			return "", errors.New("the " + name + " arrived damaged")
		}
		return f.Name(), nil
	}
	kernel, err := part("kernel", mostKernel)
	if err != nil {
		return err
	}
	system, err := part("system", mostSystem)
	if err != nil {
		return err
	}
	if err := d.handOver(system); err != nil {
		return err
	}
	return d.next(kernel, system)
}

// handOver puts the key of this computer and the name of its phone behind the
// system that starts next. So it is the same computer for the phone, and nobody
// has to walk there and say yes once more.
func (d *doorway) handOver(system string) error {
	f, err := os.OpenFile(system, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	b := make([]byte, (4-i.Size()%4)%4)
	n := len(b)
	entry := func(name, data string, mode int) { // as the kernel wants it, see cpio
		b = fmt.Appendf(b, "070701%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%08X%s\x00", 1, mode, 0, 0, 1, 0, len(data), 0, 0, 0, 0, len(name)+1, 0, name)
		b = append(b, make([]byte, (4-(len(b)-n)%4)%4)...)
		b = append(b, data...)
		b = append(b, make([]byte, (4-(len(b)-n)%4)%4)...)
	}
	entry("door.next", door.Name(ed25519.PublicKey(d.key.Seed()))+" "+door.Name(d.phone)+"\n", 0o100600)
	entry("TRAILER!!!", "", 0)
	_, err = f.Write(b)
	return err
}

// takeOver is the other side of it, and makes the file go away.
func (d *doorway) takeOver() {
	file := filepath.Join(d.root, "door.next")
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	os.Remove(file)
	seed, phone, _ := strings.Cut(strings.TrimSpace(string(b)), " ")
	s, err1 := base64.RawURLEncoding.DecodeString(seed)
	p, err2 := base64.RawURLEncoding.DecodeString(phone)
	if err1 == nil && err2 == nil && len(s) == ed25519.SeedSize && len(p) == ed25519.PublicKeySize {
		d.key, d.phone = ed25519.NewKeyFromSeed(s), p
	}
}

// serve runs until the network card is gone
func (d *doorway) serve(own *net.IPAddr, h http.Handler, end <-chan bool) error {
	conf, err := door.Config(d.key, d.lets)
	if err != nil {
		return err
	}
	l, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: own.IP, Zone: own.Zone, Port: door.Port})
	if err != nil {
		return err
	}
	// A new system is large and an old port slow, so only the beginning has a limit
	s := http.Server{Handler: h, TLSConfig: conf, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 8 << 10,
		TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){}}
	go func() { <-end; s.Close() }()
	return s.ServeTLS(l, "", "")
}
