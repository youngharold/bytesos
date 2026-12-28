package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"bytesos/door"
)

// Way is the way from home to the computer on the cable. This device stands in
// the middle: it knows the key of home from its settings, and the key of the
// computer because a person has compared a code on both screens. It lets through
// what is on its list and writes down everything it lets through.
type Way struct {
	key    ed25519.PrivateKey
	home   string // the name of home
	record string // the file with what home did

	mu       sync.Mutex
	computer string // the name of the one on the cable
	at       string // its address
	Code     string
	stop     func()
}

// what home may ask, and what it means to a person who reads the record
var through = map[string]string{
	"GET /hello": "", "GET /report": "read the report", "GET /log": "read what the kernel says",
	"GET /file": "read", "GET /machine": "read what the kernel knows", "PUT /system": "started another BytesOS in its memory",
}

const longestVisit = 4 * time.Hour

func newWay(root, home string) (*Way, error) {
	if home == "" {
		return nil, nil // nobody at home has a key, so there is no door
	}
	k, err := door.Load(filepath.Join(root, "data/settings/door.key"))
	if err != nil {
		return nil, err
	}
	return &Way{key: k, home: home, record: filepath.Join(root, "data/learned/record.txt")}, nil
}

func (w *Way) to(at func() string, may func(ed25519.PublicKey) bool) (*http.Transport, error) {
	conf, err := door.Config(w.key, may)
	if err != nil {
		return nil, err
	}
	return &http.Transport{Proxy: nil, DisableCompression: true, IdleConnTimeout: 20 * time.Second, MaxResponseHeaderBytes: 8 << 10,
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: conf}
			return d.DialContext(ctx, "tcp6", at())
		}}, nil
}

// knock asks the computer for its key, so that both can show the code.
func (w *Way) knock(at string) error {
	var name, code string
	t, err := w.to(func() string { return at }, func(k ed25519.PublicKey) bool {
		name, code = door.Name(k), door.Code(k, door.Public(w.key))
		return true // a person decides, when they see the code
	})
	if err != nil {
		return err
	}
	defer t.CloseIdleConnections()
	res, err := (&http.Client{Transport: t, Timeout: 8 * time.Second}).Get("https://plug/hello")
	if err != nil {
		return err
	}
	res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("the computer opens no door: " + res.Status)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if name != w.computer { // another one, or the same after a new start: ask again
		w.closeLocked()
	}
	w.computer, w.at, w.Code = name, at, code
	return nil
}

func (w *Way) closeLocked() {
	if w.stop != nil {
		w.stop()
		w.stop = nil
	}
}

// forget closes the door. The next computer is asked for its code again.
func (w *Way) forget() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closeLocked()
	w.computer, w.at, w.Code = "", "", ""
}

func (w *Way) state() (code string, open bool) {
	if w == nil {
		return "", false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Code, w.stop != nil
}

func (w *Way) note(what string) {
	f, err := os.OpenFile(w.record, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Print("record: ", err)
		return
	}
	defer f.Close()
	io.WriteString(f, time.Now().Format("2006-01-02 15:04:05 ")+strconv.QuoteToASCII(what)+"\n")
}

// open lets home in, on one address of the house. code is the one that was on
// the screen when the person said yes.
func (w *Way) open(listen, code string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stop != nil {
		return nil
	}
	if w.computer == "" || code == "" || code != w.Code {
		return errors.New("that is another computer than a moment ago")
	}
	// Plugged in again it may have another address
	t, err := w.to(func() string { w.mu.Lock(); defer w.mu.Unlock(); return w.at }, door.Known(w.computer))
	if err != nil {
		return err
	}
	conf, err := door.Config(w.key, door.Known(w.home))
	if err != nil {
		return err
	}
	l, err := tls.Listen("tcp4", listen, conf)
	if err != nil {
		return err
	}
	p := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "https", Host: "plug"})
	p.Transport, p.FlushInterval = t, -1
	p.ErrorHandler = func(r http.ResponseWriter, _ *http.Request, err error) {
		http.Error(r, "the computer: "+err.Error(), http.StatusBadGateway)
	}
	s := &http.Server{ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 8 << 10,
		Handler: http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			what, ok := through[r.Method+" "+r.URL.Path]
			if !ok {
				http.Error(rw, "not through this door", http.StatusForbidden)
				return
			}
			if what != "" {
				if f := r.URL.Query().Get("path"); f != "" {
					what += " " + f
				}
				w.note("home " + what)
			}
			p.ServeHTTP(rw, r)
		})}
	end := time.AfterFunc(longestVisit, w.forget)
	w.stop = func() { end.Stop(); s.Close(); t.CloseIdleConnections(); w.note("the door is closed") }
	w.note("the door is open, code " + code)
	go func() {
		if err := s.Serve(l); !errors.Is(err, http.ErrServerClosed) {
			log.Print("door: ", err)
			w.forget()
		}
	}()
	return nil
}

// meet keeps the code up to date, for as long as a computer is on the cable.
func (s *Screen) meet(c *Computer) {
	if s.door == nil || c.from == "" || s.now.Sub(s.knocked) < 8*time.Second {
		return
	}
	s.knocked = s.now
	u, err := url.Parse(c.from)
	if err != nil {
		return
	}
	at := net.JoinHostPort(u.Hostname(), strconv.Itoa(door.Port))
	go func() {
		if err := s.door.knock(at); err != nil {
			log.Print("door: ", err)
		}
	}()
}

// atHome is the address of this device in the house: not the cable, not itself.
func atHome(cable string) (string, error) {
	all, err := net.Interfaces()
	if err != nil {
		return "", err
	}
	for _, i := range all {
		if i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagUp == 0 || i.Name == cable {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				return net.JoinHostPort(n.IP.String(), strconv.Itoa(door.Port)), nil
			}
		}
	}
	return "", errors.New("I am not in the house's network")
}
