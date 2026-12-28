package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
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

	one      sync.Mutex // one talk at a time
	mu       sync.Mutex
	computer string // the name of the one on the cable
	at       string // its address
	Code     string // what both screens show
	broken   int    // talks about the code that ended in the middle
	stop     func()
	wish     *Wish // what home asks now
	allowed  *Wish // what a person has said yes to, once
	until    time.Time
}

// Wish is a disk on which home wants to put BytesOS. Everything on it would be
// gone, so a person answers.
type Wish struct {
	Disk, Model string
	GB          int
	answer      chan bool
}

// what home may ask, and what it means to a person who reads the record
var through = map[string]string{
	"GET /hello": "", "GET /report": "read the report", "GET /log": "read what the kernel says",
	"GET /file": "read", "GET /machine": "read what the kernel knows",
	"PUT /system": "starts another BytesOS in its memory", "POST /wish": "asks",
	"PUT /disk": "puts BytesOS on its disk",
}

const (
	longestVisit = 4 * time.Hour
	longestWish  = 10 * time.Minute
	mostVisitors = 16
	fullRecord   = 1 << 20
)

func newWay(root, home string) (*Way, error) {
	if home == "" {
		return nil, nil // nobody at home has a key, so there is no door
	}
	k, err := door.Load(filepath.Join(root, "data/settings/door.key"))
	if err != nil {
		return nil, err
	}
	// Whoever sets up home reads it here, over the cable, and knows this device
	name := []byte(door.Name(door.Public(k)) + "\n")
	return &Way{key: k, home: home, record: filepath.Join(root, "data/learned/record.txt")},
		errors.Join(os.WriteFile(filepath.Join(root, "data/settings/door.name"), name, 0o644), os.MkdirAll(filepath.Join(root, "data/learned"), 0o755))
}

func (w *Way) to(at func() string, may func(ed25519.PublicKey) bool) (*http.Client, error) {
	conf, err := door.Config(w.key, may)
	if err != nil {
		return nil, err
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: conf}
	return door.Straight(func(ctx context.Context) (net.Conn, error) { return d.DialContext(ctx, "tcp6", at()) }), nil
}

// knock asks the computer who it is, and makes the code with it when there is
// none yet for this one. See door.Code.
func (w *Way) knock(at string) error {
	if !w.one.TryLock() {
		return nil
	}
	defer w.one.Unlock()
	var who ed25519.PublicKey
	c, err := w.to(func() string { return at }, func(k ed25519.PublicKey) bool {
		if who == nil {
			who = append(who, k...)
		}
		return who.Equal(k) // a person decides whether it is the right one, when they see the code
	})
	if err != nil {
		return err
	}
	defer c.CloseIdleConnections()
	c.Timeout = 8 * time.Second
	ask := func(what string) (string, error) {
		res, err := c.Get("https://plug" + what)
		if err != nil {
			return "", err
		}
		defer res.Body.Close()
		b, err := io.ReadAll(io.LimitReader(res.Body, 100))
		if err == nil && res.StatusCode != http.StatusOK {
			err = fmt.Errorf("the computer opens no door: %s %q", res.Status, b)
		}
		return strings.TrimSpace(string(b)), err
	}
	if _, err := ask("/hello"); err != nil {
		return err
	}
	name, me := door.Name(who), door.Public(w.key)
	w.mu.Lock()
	if name != w.computer { // another one, or the same after a new start: ask again
		w.closeLocked()
		w.computer, w.Code = name, ""
	}
	w.at = at
	enough, tired := w.Code != "", w.broken >= 5
	w.mu.Unlock()
	if enough {
		return nil
	}
	if tired {
		return errors.New("the talk about the code broke off too often")
	}
	promise, err := ask("/meet")
	if err != nil {
		return err
	}
	mine := door.Random()
	theirs, err := ask("/meet?number=" + mine)
	w.mu.Lock()
	defer w.mu.Unlock()
	if err == nil && door.Commit(who, me, theirs) != promise {
		err = errors.New("the computer does not keep its promise")
	}
	if err != nil { // whoever tries for a code that fits does not get many chances
		w.broken++
		return err
	}
	if w.computer == name {
		w.Code = door.Code(who, me, theirs, mine)
	}
	return nil
}

func (w *Way) closeLocked() {
	w.wish, w.allowed = nil, nil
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
	w.computer, w.at, w.Code, w.broken = "", "", "", 0
}

// state says which code is on both screens, for which computer, and whether
// home may work on it.
func (w *Way) state() (code, who string, open bool) {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Code, w.computer, w.stop != nil
}

// asks is the question of home that waits for a person.
func (w *Way) asks() *Wish {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.wish
}

func (w *Wish) say(yes bool) {
	select {
	case w.answer <- yes:
	default: // there was an answer already
	}
}

func (w *Way) note(what string) error {
	if i, err := os.Stat(w.record); err == nil && i.Size() > fullRecord {
		os.Rename(w.record, w.record+".old")
	}
	f, err := os.OpenFile(w.record, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err == nil {
		_, err = io.WriteString(f, time.Now().Format("2006-01-02 15:04:05 ")+strconv.QuoteToASCII(what)+"\n")
		err = errors.Join(err, f.Close())
	}
	if err != nil {
		log.Print("record: ", err)
	}
	return err
}

// open lets home in, on one address of the house. who is the computer whose code
// was on the screen when the person said yes.
func (w *Way) open(listen, who string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.stop != nil {
		return nil
	}
	if who == "" || who != w.computer || w.Code == "" {
		return errors.New("that is another computer than a moment ago")
	}
	// Plugged in again it may have another address
	c, err := w.to(func() string { w.mu.Lock(); defer w.mu.Unlock(); return w.at }, door.Known(w.computer))
	if err != nil {
		return err
	}
	conf, err := door.Config(w.key, door.Known(w.home))
	if err != nil {
		return err
	}
	if err := w.note("the door is open, code " + w.Code); err != nil {
		return err
	}
	l, err := net.Listen("tcp4", listen)
	if err != nil {
		return err
	}
	p := &httputil.ReverseProxy{Transport: c.Transport, FlushInterval: -1,
		Rewrite: func(r *httputil.ProxyRequest) {
			r.Out.URL.Scheme, r.Out.URL.Host, r.Out.Host = "https", "plug", "plug"
		},
		ModifyResponse: func(r *http.Response) error {
			if r.StatusCode < 200 || r.StatusCode >= 300 && r.StatusCode < 400 {
				return errors.New("it answers " + r.Status)
			}
			if r.Request.Method != http.MethodGet {
				w.note("home " + through[r.Request.Method+" "+r.Request.URL.Path] + ": " + r.Status)
			}
			return nil
		},
		ErrorHandler: func(r http.ResponseWriter, q *http.Request, err error) {
			if q.Method != http.MethodGet {
				w.note("home " + through[q.Method+" "+q.URL.Path] + ": it did not work")
			}
			http.Error(r, "the computer: "+err.Error(), http.StatusBadGateway)
		}}
	s := &http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: time.Minute, MaxHeaderBytes: 8 << 10, Handler: w.gate(p)}
	end := time.AfterFunc(longestVisit, w.forget)
	w.stop = func() { end.Stop(); s.Close(); c.CloseIdleConnections(); w.note("the door is closed") }
	go func() {
		if err := s.Serve(tls.NewListener(few{l, make(chan bool, mostVisitors)}, conf)); !errors.Is(err, http.ErrServerClosed) {
			log.Print("door: ", err)
			w.forget()
		}
	}()
	return nil
}

// gate lets through what is on the list, and nothing that is not written down.
func (w *Way) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		what, ok := through[r.Method+" "+r.URL.Path]
		if !ok || r.Header.Get("Upgrade") != "" || r.Method != http.MethodPut && r.ContentLength != 0 {
			http.Error(rw, "not through this door", http.StatusForbidden)
			return
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/file":
			what += " " + q.Get("path")
		case "/wish":
			w.ask(rw, r, q)
			return
		case "/disk":
			if !w.may(q) {
				http.Error(rw, "nobody at the phone has said yes to this disk", http.StatusForbidden)
				return
			}
			what += " " + q.Get("disk")
		}
		if what != "" && w.note("home "+what) != nil {
			http.Error(rw, "the phone cannot write it down, so it does not do it", http.StatusInsufficientStorage)
			return
		}
		next.ServeHTTP(rw, r)
	})
}

// ask puts the question of home on the screen and waits for a person.
func (w *Way) ask(rw http.ResponseWriter, r *http.Request, q url.Values) {
	gb, err := strconv.Atoi(q.Get("gb"))
	if err != nil || q.Get("disk") == "" {
		http.Error(rw, "which disk?", http.StatusBadRequest)
		return
	}
	wish := &Wish{Disk: q.Get("disk"), Model: q.Get("model"), GB: gb, answer: make(chan bool, 1)}
	w.mu.Lock()
	if w.wish != nil || w.stop == nil {
		w.mu.Unlock()
		http.Error(rw, "there is another question on the screen", http.StatusConflict)
		return
	}
	w.wish, w.allowed = wish, nil
	w.mu.Unlock()
	about := fmt.Sprintf("the disk %s, %s, %d GB", wish.Disk, wish.Model, wish.GB)
	yes := false
	if w.note("home asks for "+about) == nil {
		select {
		case yes = <-wish.answer:
		case <-time.After(longestWish):
		case <-r.Context().Done():
		}
	}
	w.mu.Lock()
	yes = yes && w.wish == wish // the door may have been closed since
	if w.wish == wish {
		w.wish = nil
	}
	if yes {
		w.allowed, w.until = wish, time.Now().Add(longestWish)
	}
	w.mu.Unlock()
	if !yes {
		w.note("nobody said yes to " + about)
		http.Error(rw, "nobody at the phone said yes", http.StatusForbidden)
		return
	}
	w.note("a person said YES to " + about)
	io.WriteString(rw, "yes\n")
}

// may uses up the yes for one disk.
func (w *Way) may(q url.Values) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.allowed
	w.allowed = nil
	return a != nil && time.Now().Before(w.until) && q.Get("disk") == a.Disk && q.Get("model") == a.Model &&
		q.Get("gb") == strconv.Itoa(a.GB) && q.Get("home") == w.home
}

// few takes only so many visitors at a time
type few struct {
	net.Listener
	in chan bool
}

func (l few) Accept() (net.Conn, error) {
	l.in <- true
	c, err := l.Listener.Accept()
	if err != nil {
		<-l.in
		return nil, err
	}
	return visitor{c, sync.OnceFunc(func() { <-l.in })}, nil
}

type visitor struct {
	net.Conn
	gone func()
}

func (v visitor) Close() error { defer v.gone(); return v.Conn.Close() }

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
