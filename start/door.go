package main

import (
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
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
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"bytesos/door"
)

// Way is the way from home to the computer on the cable. This device stands in
// the middle: it knows the key of home from its settings, and the key of the
// computer because a person has compared a code on both screens. It lets through
// what is on its list and writes down everything it lets through.
type Way struct {
	root   string
	key    ed25519.PrivateKey
	home   string // the name of home. Without one the door never opens, and only this device itself goes in
	record string // the file with what home did

	one      sync.Mutex // one talk at a time
	mu       sync.Mutex
	computer string       // the name of the one on the cable
	at       string       // its address
	Code     string       // what both screens show
	sure     string       // the computer for which a person has said that they do
	talks    int          // about the code, since a person began
	inside   *http.Client // to that computer, while the door is open
	stop     func()
	copies   atomic.Int32 // of files that go through it now
	wish     *Wish        // what home asks now
	allowed  *Wish        // what a person has said yes to, once
	until    time.Time

	book sync.Mutex // one line of the record after the other
}

// Wish is a disk on which home wants to put BytesOS. Everything on it would be
// gone, so a person answers.
type Wish struct {
	Disk, ID string // which one, and that it is still the same one at the same start
	Is, On   string // what the computer says about it, through the door
	answer   chan bool
}

// what home may ask, and what it means to a person who reads the record
var through = map[string]string{
	"GET /hello": "", "GET /report": "read the report", "GET /log": "read what the kernel says",
	"GET /file": "read", "GET /machine": "read what the kernel knows",
	"GET /windows": "checks the Windows on its disk", "GET /files": "wants a copy of the files on its disks",
	"PUT /system": "starts another BytesOS in its memory", "POST /wish": "asks",
	"PUT /disk": "puts BytesOS on its disk", "PUT /program": "gives it a small program",
	"GET /wifi": "asks about its Wi-Fi", "PUT /wifi": "gives it a Wi-Fi", "DELETE /wifi": "takes its Wi-Fi away",
}

const (
	longestVisit = 4 * time.Hour
	longestWish  = 10 * time.Minute
	mostVisitors = 32
	mostUnknown  = 8 // from one address
	fullRecord   = 1 << 20
	mostRecords  = 20
	mostTalks    = 8
)

func newWay(root, home string) (*Way, error) {
	k, err := door.Load(filepath.Join(root, "data/settings/door.key"))
	if err != nil {
		return nil, err
	}
	// Whoever sets up home reads it here, over the cable, and knows this device
	name := []byte(door.Name(door.Public(k)) + "\n")
	return &Way{root: root, key: k, home: home, record: filepath.Join(root, "data/learned/record.txt")},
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
		w.computer, w.Code, w.sure = name, "", ""
	}
	w.at = at
	enough, tired := w.Code != "", w.talks >= mostTalks
	if !enough && !tired && w.home != "" { // whoever tries for a code that fits does not get many chances
		w.talks++
	}
	w.mu.Unlock()
	if enough || w.home == "" { // the code is only for letting home in
		return nil
	}
	if tired {
		return errors.New("too many talks about a code")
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
	if err != nil {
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

// shut closes the door. Which computer it was stays known, and its code.
func (w *Way) shut() {
	if w != nil {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.closeLocked()
	}
}

// again is for the finger of a person who begins or ends something
func (w *Way) again() {
	if w != nil {
		w.forget()
		w.mu.Lock()
		defer w.mu.Unlock()
		w.talks = 0
	}
}

func (w *Way) tired() bool {
	if w == nil {
		return false
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.Code == "" && w.talks >= mostTalks
}

// forget closes the door. The next computer is asked for its code again.
func (w *Way) forget() {
	if w == nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.closeLocked()
	w.computer, w.at, w.Code, w.sure = "", "", "", ""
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

// knows says that a person has compared the code of this computer already. Its
// name is its key, so it is still the same one and need not show the code again.
func (w *Way) knows(who string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return who != "" && w.sure == who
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

// note writes a line into the record. A full one is put away and never written
// over: when there are too many of them, nothing more is done.
// clean takes the key of this device's Wi-Fi out of what a computer has said
func (w *Way) clean(said string) string {
	if n, ok := wifiAt(w.root); ok && w.root != "" {
		return n.without(said)
	}
	return said
}

func (w *Way) note(what string) error {
	what = w.clean(what)
	w.book.Lock()
	defer w.book.Unlock()
	if i, err := os.Stat(w.record); err == nil && i.Size() > fullRecord {
		n := 1
		for ; n <= mostRecords; n++ {
			if _, err := os.Stat(fmt.Sprintf("%s.%d", w.record, n)); err != nil {
				break
			}
		}
		if n > mostRecords {
			return errors.New("the record is full")
		}
		if err := os.Rename(w.record, fmt.Sprintf("%s.%d", w.record, n)); err != nil {
			return err
		}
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
	if w.home == "" {
		return errors.New("this device knows no home")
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
			r.Out.Header.Del(door.Hand)   // nobody holds this device for home
			if r.In.URL.Path == "/wifi" { // the computer gives this only to an installation of the same home
				r.Out.URL.RawQuery = url.Values{"home": {w.home}}.Encode()
			}
		},
		ModifyResponse: func(r *http.Response) error {
			if r.StatusCode < 200 || r.StatusCode >= 300 && r.StatusCode < 400 {
				return errors.New("it answers " + r.Status)
			}
			if r.Request.Method != http.MethodGet {
				w.note("home " + through[r.Request.Method+" "+r.Request.URL.Path] + ": " + r.Status)
			}
			if r.Request.URL.Path == "/files" && r.StatusCode == http.StatusOK { // somebody there has said yes, and it has begun
				w.copies.Add(1)
				r.Body = &passing{r.Body, sync.OnceFunc(func() { w.copies.Add(-1) })}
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
	visitors := onlyFew(l, s, conf)
	var end *time.Timer
	end = time.AfterFunc(longestVisit, func() {
		if !w.late() {
			end.Reset(5 * time.Minute)
		}
	})
	w.inside, w.sure = c, w.computer
	w.stop = func() { end.Stop(); s.Close(); c.CloseIdleConnections(); w.note("the door is closed") }
	go func() { // the first question tells the computer that a person has said yes
		if r, err := c.Get("https://plug/report"); err == nil {
			r.Body.Close()
		}
	}()
	go func() {
		if err := s.Serve(visitors); !errors.Is(err, http.ErrServerClosed) {
			log.Print("door: ", err)
			w.shut()
		}
	}()
	return nil
}

// passing knows when a copy is through
type passing struct {
	io.ReadCloser
	over func()
}

func (p *passing) Close() error { p.over(); return p.ReadCloser.Close() }

// late closes the door after a long visit, but not while a copy of files goes through it.
// That one ends by itself when home or the computer is gone.
func (w *Way) late() bool {
	if w.copies.Load() > 0 {
		return false
	}
	w.shut()
	return true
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
		if r.URL.Path == "/system" { // the yes was for a disk of the system that runs now
			w.mu.Lock()
			w.wish, w.allowed = nil, nil
			w.mu.Unlock()
		}
		if len(what) > 300 {
			http.Error(rw, "too long", http.StatusBadRequest)
			return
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
	wish := &Wish{Disk: q.Get("disk"), ID: q.Get("id"), answer: make(chan bool, 1)}
	if err := w.describe(wish); err != nil {
		http.Error(rw, err.Error(), http.StatusBadRequest)
		return
	}
	w.mu.Lock()
	if w.wish != nil || w.stop == nil {
		w.mu.Unlock()
		http.Error(rw, "there is another question on the screen", http.StatusConflict)
		return
	}
	w.wish, w.allowed = wish, nil
	w.mu.Unlock()
	about := "the disk " + wish.Is + ", on it " + wish.On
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

// describe asks the computer itself, through the door, what this disk is. What
// home says about it does not count, and nobody on the cable can change it.
func (w *Way) describe(wish *Wish) error {
	w.mu.Lock()
	c := w.inside
	w.mu.Unlock()
	if c == nil {
		return errors.New("the door is closed")
	}
	ctx, end := context.WithTimeout(context.Background(), 30*time.Second)
	defer end()
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://plug/report", nil)
	if err != nil {
		return err
	}
	res, err := c.Do(q)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var r struct {
		Disks []struct {
			ID, Name, Model, Kind, Contents string
			GB                              int
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&r); err != nil {
		return err
	}
	for _, d := range r.Disks {
		if d.ID != "" && d.ID == wish.ID && d.Name == wish.Disk {
			wish.Is, wish.On = printable(fmt.Sprintf("%d GB %s, %s (%s)", d.GB, d.Kind, d.Model, d.Name)), printable(d.Contents)
			if wish.On == "" {
				wish.On = "nothing that I know"
			}
			return nil
		}
	}
	return errors.New("that computer has no such disk, or not any more")
}

// may uses up the yes for one disk.
func (w *Way) may(q url.Values) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	a := w.allowed
	w.allowed = nil
	return a != nil && time.Now().Before(w.until) && q.Get("disk") == a.Disk && q.Get("id") == a.ID && q.Get("home") == w.home
}

// few takes only so many visitors at a time, and from each address only some that have not shown the
// right key yet. Else one device without a key could take all the places again and again. The next
// one from there takes the place of the oldest: home may be behind the same address.
type few struct {
	net.Listener
	in chan bool

	mu      sync.Mutex
	unknown map[string][]*visitor
}

func onlyFew(l net.Listener, s *http.Server, conf *tls.Config) net.Listener {
	s.ConnState = func(c net.Conn, how http.ConnState) {
		if t, ok := c.(*tls.Conn); ok && how == http.StateActive { // it asks something, so its key was the right one
			if v, ok := t.NetConn().(*visitor); ok {
				v.known()
			}
		}
	}
	return tls.NewListener(&few{Listener: l, in: make(chan bool, mostVisitors), unknown: map[string][]*visitor{}}, conf)
}

func (l *few) Accept() (net.Conn, error) {
	l.in <- true
	c, err := l.Listener.Accept()
	if err != nil {
		<-l.in
		return nil, err
	}
	v := &visitor{Conn: c, few: l, gone: sync.OnceFunc(func() { <-l.in })}
	if v.from, _, err = net.SplitHostPort(c.RemoteAddr().String()); err != nil {
		v.from = c.RemoteAddr().String()
	}
	var oldest *visitor
	l.mu.Lock()
	all := l.unknown[v.from]
	if len(all) >= mostUnknown {
		oldest = all[0]
	}
	l.unknown[v.from] = append(all, v)
	l.mu.Unlock()
	if oldest != nil {
		oldest.Close()
	}
	return v, nil
}

type visitor struct {
	net.Conn
	few  *few
	from string
	gone func()
}

// known: it has shown the right key, or it is gone
func (v *visitor) known() {
	l := v.few
	l.mu.Lock()
	defer l.mu.Unlock()
	l.unknown[v.from] = slices.DeleteFunc(l.unknown[v.from], func(o *visitor) bool { return o == v })
	if len(l.unknown[v.from]) == 0 {
		delete(l.unknown, v.from)
	}
}

func (v *visitor) Close() error {
	v.known()
	defer v.gone()
	return v.Conn.Close()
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
	_, ip, err := inHouse(func(card string) bool { return card == cable })
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(ip, strconv.Itoa(door.Port)), nil
}

// inHouse gives the card and the address with which this device is in the network of the house
func inHouse(not func(card string) bool) (card, ip string, err error) {
	all, err := net.Interfaces()
	if err != nil {
		return "", "", err
	}
	for _, i := range all {
		if i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagUp == 0 || not(i.Name) {
			continue
		}
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
				return i.Name, n.IP.String(), nil
			}
		}
	}
	return "", "", errors.New("I am not in the house's network")
}
