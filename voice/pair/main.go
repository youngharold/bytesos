// SPDX-License-Identifier: GPL-2.0-only

// pair lets another phone or computer in the house speak for its owner: it
// serves one small page, on which the keyboard's own microphone writes the
// words. Only a device that was shown the square code can send something.
// Every text that arrives is one line on standard output. Every line on
// standard input is an answer for the page.
package main

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
)

//go:embed page.html
var page []byte

var b64 = base64.RawURLEncoding

const longest = 2000 // characters of one text

type friend struct {
	Name string `json:"name"`
	Key  []byte `json:"key"`
	Said uint64 `json:"said"` // number of the last message, so that none counts twice
	wait uint64
	box  []answer // not yet confirmed by the page, the oldest first
}

type answer struct{ id, text string }

type pairing struct {
	mu      sync.Mutex
	file    string
	friends map[string]*friend
	key     []byte // on the screen, for one device
	until   time.Time
	host    string // a name for this device that may be in the address line, besides numbers
	kept    bool   // the friends are in the file
	asked   *friend
	news    chan struct{} // closed when there is an answer
	heard   func(from, text string)
	event   func(string)
}

func open(file string) (*pairing, error) {
	p := &pairing{file: file, friends: map[string]*friend{}, news: make(chan struct{}), heard: func(string, string) {}, event: func(string) {}}
	b, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) || file == "" {
		return p, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &p.friends)
	}
	p.kept = err == nil
	return p, err
}

func (p *pairing) save() error {
	if p.file == "" {
		return nil
	}
	b, _ := json.Marshal(p.friends)
	f, err := os.CreateTemp(filepath.Dir(p.file), ".pair")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if e := f.Sync(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(f.Name(), p.file)
	}
	p.kept = p.kept || err == nil
	return err
}

// invite makes a new secret for the square code. It is good once and not for long.
// It has 128 random bits, so nobody can guess it, and wrong tries need no counting.
func (p *pairing) invite(d time.Duration) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.key, p.until = make([]byte, 16), time.Now().Add(d)
	rand.Read(p.key)
	return b64.EncodeToString(p.key)
}

func mac(key []byte, parts ...[]byte) []byte {
	h := hmac.New(sha256.New, key)
	for _, x := range parts {
		h.Write(x)
	}
	return h.Sum(nil)
}

// seal hides a text and makes it impossible to change: HMAC-SHA256 as a
// stream of random bytes, and a second one over the result. The number is
// never used twice with one key, and "way" keeps the two directions apart.
func seal(key []byte, way string, number uint64, text []byte) []byte {
	n := binary.BigEndian.AppendUint64([]byte(way), number)
	out := stream(key, n, text)
	return append(out, mac(mac(key, []byte("mark")), n, out)[:16]...)
}

func unseal(key []byte, way string, number uint64, b []byte) ([]byte, bool) {
	if len(b) < 16 {
		return nil, false
	}
	n := binary.BigEndian.AppendUint64([]byte(way), number)
	b, tag := b[:len(b)-16], b[len(b)-16:]
	if !hmac.Equal(tag, mac(mac(key, []byte("mark")), n, b)[:16]) {
		return nil, false
	}
	return stream(key, n, b), true
}

func stream(key, n, b []byte) []byte {
	hide, out := mac(key, []byte("hide")), make([]byte, len(b))
	var pad []byte
	for i := range b {
		if i%32 == 0 {
			pad = mac(hide, n, binary.BigEndian.AppendUint32(nil, uint32(i/32)))
		}
		out[i] = b[i] ^ pad[i%32]
	}
	return out
}

type letter struct {
	From   string `json:"from"`
	Number uint64 `json:"number"`
	Box    string `json:"box"`
}

func clean(s string, most int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsPrint(r) }), " ")
	if r := []rune(s); len(r) > most {
		s = string(r[:most])
	}
	return s
}

func (p *pairing) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; img-src data:; form-action 'none'; frame-ancestors 'none'; base-uri 'none'")
	if r.Method == "GET" && r.URL.Path == "/" {
		h.Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
		return
	}
	// Other web pages open in the house must not talk to this one: a browser asks first before it
	// sends JSON to somebody else, and a borrowed name does not count.
	if r.Method != "POST" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || !p.own(r.Host) {
		http.NotFound(w, r)
		return
	}
	var l letter
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err == nil {
		err = json.Unmarshal(b, &l)
	}
	box, err2 := b64.DecodeString(l.Box)
	if err != nil || err2 != nil {
		http.Error(w, "not understood", http.StatusBadRequest)
		return
	}
	switch r.URL.Path {
	case "/pair":
		p.pair(w, l, box)
	case "/say":
		p.say(w, l, box)
	case "/wait":
		p.wait(w, r, l, box)
	default:
		http.NotFound(w, r)
	}
}

func (p *pairing) own(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return net.ParseIP(strings.Trim(host, "[]")) != nil || p.host != "" && strings.EqualFold(host, p.host)
}

// A device that has read the square code brings its name and a key of its own.
func (p *pairing) pair(w http.ResponseWriter, l letter, box []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.key == nil || time.Now().After(p.until) {
		p.key = nil
		http.Error(w, "nobody is waiting for a new device", http.StatusForbidden)
		return
	}
	b, ok := unseal(p.key, "pair", l.Number, box)
	var hello struct {
		Name string `json:"name"`
		Key  string `json:"key"`
	}
	if ok {
		ok = json.Unmarshal(b, &hello) == nil
	}
	key, err := b64.DecodeString(hello.Key)
	if !ok || err != nil || len(key) != 32 || len(l.From) != 11 {
		http.Error(w, "the code does not fit", http.StatusForbidden)
		return
	}
	p.key = nil // good for one device only
	f := &friend{Name: clean(hello.Name, 30), Key: key}
	if f.Name == "" {
		f.Name = "a phone"
	}
	p.friends[l.From] = f
	if err := p.save(); err != nil {
		log.Print("the new device is forgotten after a restart: ", err)
	}
	p.event("paired " + f.Name)
	p.reply(w, f, l.Number, "ok")
}

// Every reply has a key of its own, made from random bytes that go with it. So an old question that
// somebody repeats after a restart gets nothing that could be compared with the old reply.
func (p *pairing) reply(w http.ResponseWriter, f *friend, number uint64, text string) {
	once := make([]byte, 16)
	rand.Read(once)
	fmt.Fprint(w, b64.EncodeToString(append(once, seal(mac(f.Key, []byte("once"), once), "down", number, []byte(text))...)))
}

func (p *pairing) from(w http.ResponseWriter, l letter, box []byte, way string) (*friend, string, bool) {
	if p.kept { // somebody else may have taken the file away to forget them all
		if _, err := os.Stat(p.file); errors.Is(err, os.ErrNotExist) {
			clear(p.friends)
			p.kept, p.asked = false, nil
			p.event("all devices are forgotten")
		}
	}
	f := p.friends[l.From]
	if f == nil {
		http.Error(w, "this device is not paired", http.StatusForbidden)
		return nil, "", false
	}
	b, ok := unseal(f.Key, way, l.Number, box)
	if !ok {
		http.Error(w, "this device is not paired", http.StatusForbidden)
		return nil, "", false
	}
	// Text and waiting are counted apart, because they overtake each other
	last := &f.Said
	if way == "wait" {
		last = &f.wait
	}
	if l.Number <= *last {
		http.Error(w, "this message was here before", http.StatusConflict)
		return nil, "", false
	}
	*last = l.Number
	if way == "up" {
		if err := p.save(); err != nil {
			log.Print(err)
		}
	}
	return f, string(b), true
}

func (p *pairing) say(w http.ResponseWriter, l letter, box []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f, text, ok := p.from(w, l, box, "up")
	if !ok {
		return
	}
	if text = clean(text, longest); text != "" {
		p.asked = f
		p.heard(f.Name, text)
	}
	p.reply(w, f, l.Number, "ok")
}

// wait holds the line until there is an answer, so that nobody has to ask again and again. The page
// says which answer it has seen last. Until then it stays in the box, because a line can be cut.
func (p *pairing) wait(w http.ResponseWriter, r *http.Request, l letter, box []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f, seen, ok := p.from(w, l, box, "wait")
	if !ok {
		return
	}
	for i, a := range f.box {
		if a.id == seen {
			f.box = f.box[i+1:]
			break
		}
	}
	for end := time.After(25 * time.Second); len(f.box) == 0; {
		news := p.news
		p.mu.Unlock()
		select {
		case <-news:
			p.mu.Lock()
		case <-end:
			p.mu.Lock()
			p.reply(w, f, l.Number, "")
			return
		case <-r.Context().Done():
			p.mu.Lock()
			return
		}
	}
	p.reply(w, f, l.Number, f.box[0].id+" "+f.box[0].text)
}

// An answer is for the one who spoke last. If the page is away for long, it gets the newest ones.
func (p *pairing) answer(text string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.asked == nil {
		return
	}
	id := make([]byte, 6)
	rand.Read(id)
	p.asked.box = append(p.asked.box, answer{b64.EncodeToString(id), text})
	if n := len(p.asked.box); n > 20 {
		p.asked.box = p.asked.box[n-20:]
	}
	close(p.news)
	p.news = make(chan struct{})
}

// home says whether an address belongs to the house.
func home(a net.Addr) bool {
	t, ok := a.(*net.TCPAddr)
	return ok && (t.IP.IsPrivate() || t.IP.IsLoopback() || t.IP.IsLinkLocalUnicast())
}

type homeOnly struct{ net.Listener }

func (l homeOnly) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil || home(c.RemoteAddr()) {
			return c, err
		}
		c.Close()
	}
}

func ownAddress() string {
	all, _ := net.InterfaceAddrs()
	for _, a := range all {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsPrivate() {
			return n.IP.String()
		}
	}
	return "127.0.0.1"
}

func main() {
	log.SetFlags(0)
	at := flag.String("listen", ":8091", "address")
	host := flag.String("host", "", "own address for the square code, found out if empty")
	file := flag.String("friends", "", "file for the paired devices, empty: forget them at the end")
	invite := flag.Duration("invite", 0, "show a square code for a new device, good for this long")
	pic := flag.String("picture", "", "write the square code to this PNG file too")
	forget := flag.Bool("forget", false, "forget all paired devices and end")
	flag.Parse()
	if *forget {
		if *file == "" {
			log.Fatal("forget whom? please give -friends")
		}
		if err := os.Remove(*file); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Fatal(err)
		}
		return
	}
	p, err := open(*file)
	if err != nil {
		log.Fatal("paired devices: ", err)
	}
	p.host = *host
	p.event = func(s string) { log.Print(s) }
	p.heard = func(_, text string) { fmt.Println(text) }
	l, err := net.Listen("tcp", *at)
	if err != nil {
		log.Fatal(err)
	}
	if *invite > 0 {
		if *host == "" {
			*host = ownAddress()
		}
		_, port, _ := net.SplitHostPort(l.Addr().String())
		link := "http://" + net.JoinHostPort(*host, port) + "/#" + p.invite(*invite)
		s, err := qr(link)
		if err != nil {
			log.Fatal(err)
		}
		if *pic != "" {
			f, err := os.OpenFile(*pic, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err == nil {
				err = png.Encode(f, s.picture(12))
				f.Close()
			}
			if err != nil {
				log.Fatal(err)
			}
		}
		log.Print(s, link)
	}
	go func() {
		in := bufio.NewScanner(os.Stdin)
		in.Buffer(nil, 1<<20)
		for in.Scan() {
			if t := clean(in.Text(), longest); t != "" {
				p.answer(t)
			}
		}
		if err := in.Err(); err != nil {
			log.Print("no more answers: ", err)
		}
	}()
	srv := http.Server{Handler: p, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 40 * time.Second, MaxHeaderBytes: 8 << 10}
	log.Fatal(srv.Serve(homeOnly{l}))
}
