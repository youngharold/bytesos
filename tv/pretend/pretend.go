// SPDX-License-Identifier: GPL-2.0-only

// Package pretend has pretended TVs for the tests. They answer on this machine only, the way docs/tv.md
// says that real ones do. No real TV has been asked.
package pretend

import (
	"bufio"
	"cmp"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/tv/internal/near"
)

// TV is one of them. Change its fields only inside Do
type TV struct {
	Kind, Name, Address string
	ID                  string
	Card                string // that wakes it

	On      bool
	Mute    bool   // it does not say whether it is on
	Stays   bool   // it does not obey the power key
	Leaves  bool   // off means that it does not answer any more
	Person  string // yes, no, or nothing while nobody has touched the TV
	Key     string // that it gives after the yes
	Forbids bool   // a setting of a Roku
	Limits  bool   // the same, and it says so when somebody looks
	Frame   bool
	Starts  bool // opening the socket switches it on
	Lists   bool // it says which apps it has
	Old     bool // an LG that cannot encrypt
	Code    string
	Can     uint64        // what a Google TV says that it can do
	Wakes   time.Duration // so long it still says "standby" after a call to its network card
	Opening func()        // happens while a Samsung opens its socket

	Silent, Garbage, Huge, Cut bool

	Did []string // everything that somebody has made it do

	mu    sync.Mutex
	t     testing.TB
	cert  tls.Certificate
	known map[string]bool // certificates of remote controls
	ears  []net.Listener
	conns []net.Conn
	down  bool
}

// Strict lets this machine be no part of the house until the end of the test, as it is for everybody
// else. Nobody may talk to a pretended TV then
func Strict(t testing.TB) {
	was := near.Here.Swap(false)
	t.Cleanup(func() { near.Here.Store(was) })
}

// New is one that is on, and where a person says yes
func New(t testing.TB, kind string) *TV {
	near.Here.Store(true)
	v := &TV{Kind: kind, Name: map[string]string{"roku": "Kitchen TV", "lg": "LG OLED55C1", "samsung": "Living room TV", "google": "Bedroom TV"}[kind],
		ID: kind + "-1234", Card: "02:00:00:00:00:0a", On: true, Person: "yes", Key: "key-of-the-pretended-tv", Lists: true, Can: 0xffff, t: t, known: map[string]bool{}}
	v.NewCertificate()
	beside := map[string]int{"lg": -1, "google": 1}[kind]
	places := []int{cmp.Or(beside, 1), -cmp.Or(beside, 1)} // and nobody else may answer at the doors beside it
	for range 50 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		p := l.Addr().(*net.TCPAddr).Port
		v.ears = []net.Listener{l}
		for _, n := range places {
			if o, err := net.Listen("tcp", fmt.Sprint("127.0.0.1:", p+n)); err == nil {
				v.ears = append(v.ears, o)
			}
		}
		if len(v.ears) < 3 {
			for _, l := range v.ears {
				l.Close()
			}
			continue
		}
		v.Address = l.Addr().String()
		v.serve()
		t.Cleanup(v.Down)
		return v
	}
	t.Fatal("no ports")
	return nil
}

func (v *TV) Do(f func()) { v.mu.Lock(); defer v.mu.Unlock(); f() }

// Went is all that it did, and forgets it
func (v *TV) Went() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	s := strings.Join(v.Did, " ")
	v.Did = nil
	return s
}

func (v *TV) IsOn() bool { v.mu.Lock(); defer v.mu.Unlock(); return v.On && !v.down }

// NewCertificate is what somebody else at the same address has
func (v *TV) NewCertificate() {
	var k any
	var pub any
	if v.Kind == "google" {
		r, _ := rsa.GenerateKey(rand.Reader, 2048)
		k, pub = r, r.Public()
	} else {
		e, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		k, pub = e, e.Public()
	}
	is := &x509.Certificate{SerialNumber: big.NewInt(7), Subject: pkix.Name{CommonName: "a pretended TV"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	b, err := x509.CreateCertificate(rand.Reader, is, is, pub, k)
	if err != nil {
		v.t.Fatal(err)
	}
	v.mu.Lock()
	v.cert = tls.Certificate{Certificate: [][]byte{b}, PrivateKey: k}
	v.mu.Unlock()
}

// Forget is what a TV does when somebody has cleared its list of remote controls
func (v *TV) Forget() {
	v.Do(func() { v.known, v.Key, v.Person = map[string]bool{}, v.Key+"-new", "" })
}

// Down: it has no power any more, or its network card sleeps
func (v *TV) Down() {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.drop()
}

func (v *TV) drop() {
	v.down = true
	for _, l := range v.ears {
		l.Close()
	}
	for _, c := range v.conns {
		c.Close()
	}
	v.conns = nil
}

// Hang closes all connections, and goes on listening
func (v *TV) Hang() {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range v.conns {
		c.Close()
	}
	v.conns = nil
}

// Up: it is there again at the same address
func (v *TV) Up() {
	v.mu.Lock()
	if !v.down {
		v.mu.Unlock()
		return
	}
	for i, l := range v.ears {
		n, err := net.Listen("tcp", l.Addr().String())
		if err != nil {
			v.t.Error(err)
			v.mu.Unlock()
			return
		}
		v.ears[i] = n
	}
	v.down = false
	v.mu.Unlock()
	v.serve()
}

// Wake is the call to its network card
func (v *TV) Wake(cards []string) {
	if slices.Contains(cards, v.Card) {
		v.Do(func() {
			if v.Wakes == 0 {
				v.On = true
			} else if !v.On {
				time.AfterFunc(v.Wakes, func() { v.Do(func() { v.On = true }) })
			}
		})
		v.Up()
	}
}

func (v *TV) did(what string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.Did = append(v.Did, what)
}

// goes is the power key
func (v *TV) goes(on bool) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.Did = append(v.Did, map[bool]string{true: "ON", false: "OFF"}[on]); v.Stays {
		return
	}
	if v.On = on; !on && v.Leaves {
		time.AfterFunc(50*time.Millisecond, v.Down)
	}
}

func (v *TV) serve() {
	beside := map[string]int{"lg": -1, "google": 1}[v.Kind]
	for i, l := range v.ears {
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				v.mu.Lock()
				v.conns = append(v.conns, c)
				silent, garbage, old := v.Silent, v.Garbage, v.Old
				v.mu.Unlock()
				if silent {
					continue
				}
				if garbage {
					junk := make([]byte, 3000)
					rand.Read(junk)
					c.Write(junk)
					c.Close()
					continue
				}
				go func() {
					defer c.Close()
					switch {
					case i == 2 || i == 1 && beside == 0:
					case v.Kind == "roku":
						v.web(c, v.roku)
					case v.Kind == "samsung":
						v.web(v.hides(c, false), v.samsung)
					case v.Kind == "lg" && i == 0:
						if !old {
							v.web(v.hides(c, false), v.lg)
						}
					case v.Kind == "lg":
						if old {
							v.web(c, v.lg)
						}
					case i == 0:
						v.google(v.hides(c, true))
					default:
						v.pairs(v.hides(c, true))
					}
				}()
			}
		}()
	}
}

// hides is the encrypted side. A Google TV wants a certificate, and names somebody whose it would like
func (v *TV) hides(c net.Conn, wants bool) *tls.Conn {
	t := &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
		v.mu.Lock()
		defer v.mu.Unlock()
		return &v.cert, nil
	}}
	if wants {
		t.ClientAuth, t.ClientCAs = tls.RequireAnyClientCert, x509.NewCertPool()
		is, _ := x509.ParseCertificate(v.cert.Certificate[0])
		t.ClientCAs.AddCert(is)
	}
	return tls.Server(c, t)
}

// ---- web pages and web sockets

type answers func(r *http.Request) (code int, body string, talk func(*Sock))

func (v *TV) web(c net.Conn, f answers) {
	b := bufio.NewReader(c)
	r, err := http.ReadRequest(b)
	if err != nil {
		return
	}
	code, body, talk := f(r)
	v.mu.Lock()
	huge, cut := v.Huge, v.Cut
	v.mu.Unlock()
	if cut {
		io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 5000\r\n\r\n{\"dev")
		return
	}
	if talk == nil {
		if huge {
			io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
			for range 5000 {
				if _, err := c.Write([]byte(strings.Repeat("<a>", 1000))); err != nil {
					return
				}
			}
			v.did("ALL") // somebody has read fifteen megabytes
			return
		}
		fmt.Fprintf(c, "HTTP/1.1 %d X\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", code, len(body), body)
		return
	}
	sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	fmt.Fprintf(c, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n", base64.StdEncoding.EncodeToString(sum[:]))
	s := &Sock{C: c, r: b}
	if huge {
		s.C.Write([]byte{0x81, 127, 0, 0, 0, 1, 0, 0, 0, 0})
		for range 5000 {
			if _, err := c.Write(make([]byte, 4096)); err != nil {
				return
			}
		}
		v.did("ALL")
		return
	}
	talk(s)
}

// Sock is the TV's end of a web socket
type Sock struct {
	C net.Conn
	r *bufio.Reader
}

func (s *Sock) Hear() (string, bool) {
	for {
		var h [8]byte
		if _, err := io.ReadFull(s.r, h[:2]); err != nil {
			return "", false
		}
		op, size, masked := h[0]&15, int(h[1]&0x7f), h[1]&0x80 != 0
		if size == 126 {
			io.ReadFull(s.r, h[:2])
			size = int(binary.BigEndian.Uint16(h[:]))
		}
		var mask [4]byte
		b := make([]byte, size)
		if _, err := io.ReadFull(s.r, mask[:]); err != nil || !masked {
			return "", false
		}
		if _, err := io.ReadFull(s.r, b); err != nil || op == 8 {
			return "", false
		}
		for i := range b {
			b[i] ^= mask[i%4]
		}
		if op == 1 {
			return string(b), true
		}
	}
}

func (s *Sock) Send(op byte, b []byte) {
	f := []byte{0x80 | op}
	if len(b) < 126 {
		f = append(f, byte(len(b)))
	} else {
		f = binary.BigEndian.AppendUint16(append(f, 126), uint16(len(b)))
	}
	s.C.Write(append(f, b...))
}

func (s *Sock) Say(v any) {
	b, _ := json.Marshal(v)
	s.Send(1, b)
}

type m = map[string]any

// asks waits for the person at the TV
func (v *TV) asks() string {
	for range 1000 {
		v.mu.Lock()
		p, down := v.Person, v.down
		v.mu.Unlock()
		if p != "" || down {
			return p
		}
		time.Sleep(10 * time.Millisecond)
	}
	return "no"
}

// ---- Roku

func (v *TV) roku(r *http.Request) (int, string, func(*Sock)) {
	v.mu.Lock()
	on, mute, forbids, limits := v.On, v.Mute, v.Forbids, v.Limits
	v.mu.Unlock()
	switch what := strings.Trim(r.URL.Path, "/"); {
	case what == "query/device-info":
		mode, power := "enabled", "<power-mode>PowerOn</power-mode>"
		if limits {
			mode = "limited"
		}
		if !on {
			power = "<power-mode>Ready</power-mode>"
		}
		if mute {
			power = ""
		}
		return 200, `<?xml version="1.0" encoding="UTF-8" ?><device-info><udn>x</udn><serial-number>` + v.ID + `</serial-number><model-name>Roku TV</model-name>` +
			`<wifi-mac>` + v.Card + `</wifi-mac><friendly-device-name>Roku</friendly-device-name><user-device-name>` + v.Name + `</user-device-name>` + power + `<ecp-setting-mode>` + mode + `</ecp-setting-mode></device-info>`, nil
	case r.Method == "GET" && what == "query/apps":
		return 200, `<apps><app id="tvinput.hdmi1" type="tvin" version="1">HDMI 1</app><app id="12" type="appl" version="4">Netflix</app><app id="../x" type="appl">Evil</app><app id="837" type="appl">You` + "\n" + `Tube</app></apps>`, nil
	case r.Method != "POST":
		return 404, "", nil
	case forbids:
		return 403, "ECP command not allowed in Limited mode.", nil
	case what == "keypress/PowerOff", what == "keypress/PowerOn":
		v.goes(what == "keypress/PowerOn")
	default:
		v.did(strings.TrimPrefix(what, "keypress/"))
	}
	return 200, "", nil
}

// ---- LG

func (v *TV) lg(r *http.Request) (int, string, func(*Sock)) {
	if strings.HasPrefix(r.URL.Path, "/resources/abc/") {
		return 0, "", func(s *Sock) {
			for {
				w, ok := s.Hear()
				if !ok {
					return
				}
				v.did(strings.TrimSpace(strings.TrimPrefix(w, "type:button\nname:")))
			}
		}
	}
	return 0, "", func(s *Sock) {
		registered := false
		for {
			w, ok := s.Hear()
			if !ok {
				return
			}
			var q struct {
				Type, ID, URI string
				Payload       struct {
					Key     string `json:"client-key"`
					InputID string
					ID      string
				}
			}
			json.Unmarshal([]byte(w), &q)
			say := func(kind string, p m) { s.Say(m{"type": kind, "id": q.ID, "payload": p}) }
			bad := func(why string) { s.Say(m{"type": "error", "id": q.ID, "error": why, "payload": m{}}) }
			good := func(p m) { p["returnValue"] = true; say("response", p) }
			s.Send(9, []byte("still there?"))
			s.Say(m{"type": "response", "id": "nobody", "payload": m{}})
			s.Send(1, []byte("{"))
			v.mu.Lock()
			key, on, mute, person, lists := v.Key, v.On, v.Mute, v.Person, v.Lists
			v.mu.Unlock()
			uri := strings.TrimPrefix(q.URI, "ssap://")
			switch {
			case q.Type == "hello":
				say("hello", m{"deviceUUID": v.ID, "deviceOS": "webOS"})
			case uri == "system/getSystemInfo":
				good(m{"modelName": strings.TrimPrefix(v.Name, "LG ")})
			case q.Type == "register" && q.Payload.Key == key:
				registered = true
				say("registered", m{"client-key": key})
			case q.Type == "register":
				v.did("ASKED")
				say("response", m{"pairingType": "PROMPT", "returnValue": true})
				if person = v.asks(); person != "yes" {
					bad("403 User denied access")
					continue
				}
				registered = true
				say("registered", m{"client-key": key})
			case !registered:
				bad("401 insufficient permissions")
			case uri == "com.webos.service.connectionmanager/getinfo":
				good(m{"wiredInfo": m{"macAddress": v.Card}, "wifiInfo": m{"macAddress": "ff:ff:ff:ff:ff:ff"}, "p2pInfo": 7})
			case uri == "com.webos.service.tvpower/power/getPowerState" && mute, uri == "com.webos.applicationManager/getForegroundAppInfo" && mute:
				bad("404 no such service or method")
			case uri == "com.webos.service.tvpower/power/getPowerState":
				good(m{"state": map[bool]string{true: "Active", false: "Active Standby"}[on]})
			case uri == "system/turnOff":
				v.goes(false)
			case uri == "com.webos.service.networkinput/getPointerInputSocket": // it names another address, and nobody may go there
				good(m{"socketPath": "wss://203.0.113.9:3001/resources/abc/netinput.pointer.sock"})
			case uri == "tv/getExternalInputList":
				good(m{"devices": []m{{"id": "HDMI_1", "label": "Game console"}, {"id": "HDMI_2", "label": "HDMI 2"}}})
			case uri == "com.webos.applicationManager/listLaunchPoints" && lists:
				good(m{"launchPoints": []m{{"id": "netflix", "title": "Netflix"}, {"id": "youtube.leanback.v4", "title": "YouTube"}, {"id": "a b", "title": "Evil"}}})
			case uri == "tv/switchInput":
				v.did("input:" + q.Payload.InputID)
				good(m{})
			case uri == "system.launcher/launch":
				v.did("app:" + q.Payload.ID)
				good(m{})
			case strings.HasPrefix(uri, "audio/"), strings.HasPrefix(uri, "media.controls/"):
				v.did(uri)
				good(m{})
			default:
				bad("404 no such service or method")
			}
		}
	}
}

// ---- Samsung

func (v *TV) samsung(r *http.Request) (int, string, func(*Sock)) {
	v.mu.Lock()
	on, mute, frame, starts, key, opening := v.On, v.Mute, v.Frame, v.Starts, v.Key, v.Opening
	v.mu.Unlock()
	if r.URL.Path == "/api/v2/" {
		d := m{"id": "uuid:" + v.ID, "name": "[TV] " + v.Name, "wifiMac": v.Card, "FrameTVSupport": fmt.Sprint(frame), "TokenAuthSupport": "true"}
		if !mute {
			d["PowerState"] = map[bool]string{true: "on", false: "standby"}[on]
		}
		b, _ := json.Marshal(m{"device": d, "name": "x"})
		return 200, string(b), nil
	}
	q := r.URL.Query()
	if name, _ := base64.StdEncoding.DecodeString(q.Get("name")); r.URL.Path != "/api/v2/channels/samsung.remote.control" || len(name) == 0 {
		return 404, "", nil
	}
	return 0, "", func(s *Sock) {
		s.Say(m{"event": "ms.remote.touchDisable"})
		if q.Get("token") != key {
			v.did("ASKED")
			if v.asks() != "yes" {
				s.Say(m{"event": "ms.channel.unauthorized"})
				return
			}
		}
		if starts {
			v.Do(func() { v.On = true })
		}
		if opening != nil {
			opening()
		}
		s.Say(m{"event": "ms.channel.connect", "data": m{"id": "x", "token": key}})
		for {
			w, ok := s.Hear()
			if !ok {
				return
			}
			var a struct {
				Params struct {
					Cmd, DataOfCmd, Event string
					Data                  map[string]string
				}
			}
			json.Unmarshal([]byte(w), &a)
			v.mu.Lock()
			lists := v.Lists
			v.mu.Unlock()
			switch p := a.Params; {
			case p.DataOfCmd == "KEY_POWER" && (p.Cmd == "Click" && !frame || p.Cmd == "Release" && frame):
				v.mu.Lock()
				on := v.On
				v.mu.Unlock()
				v.goes(!on)
			case p.DataOfCmd == "KEY_POWER" && p.Cmd == "Press":
			case p.Event == "ed.installedApp.get" && lists:
				s.Say(m{"event": "ed.installedApp.get", "data": m{"data": []m{{"appId": "11101200001", "app_type": 2, "name": "Netflix"}, {"appId": "org.tizen.browser", "app_type": 4, "name": "Internet"}, {"appId": 5, "name": nil}}}})
			case p.Event == "ed.apps.launch":
				v.did("app:" + p.Data["appId"] + ":" + p.Data["action_type"])
			case p.Cmd != "":
				v.did(p.DataOfCmd)
			}
		}
	}
}

// ---- Google

func num(p []byte, field int, n uint64) []byte {
	return binary.AppendUvarint(binary.AppendUvarint(p, uint64(field)<<3), n)
}

func part(p []byte, field int, b []byte) []byte {
	return append(binary.AppendUvarint(binary.AppendUvarint(p, uint64(field)<<3|2), uint64(len(b))), b...)
}

func send(c io.Writer, p []byte) { c.Write(append(binary.AppendUvarint(nil, uint64(len(p))), p...)) }

// take reads one message: its fields, and what is in each of the pieces
func take(r *bufio.Reader) (nums map[int]uint64, parts map[int][]byte, ok bool) {
	n, err := binary.ReadUvarint(r)
	if err != nil || n > 1<<16 {
		return
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return
	}
	nums, parts = fields(b)
	return nums, parts, true
}

func fields(b []byte) (map[int]uint64, map[int][]byte) {
	nums, parts := map[int]uint64{}, map[int][]byte{}
	for len(b) > 0 {
		t, n := binary.Uvarint(b)
		b = b[n:]
		v, n := binary.Uvarint(b)
		if b = b[n:]; t&7 == 2 {
			parts[int(t>>3)], b = b[:v], b[v:]
		} else {
			nums[int(t>>3)] = v
		}
	}
	return nums, parts
}

func (v *TV) pairs(c *tls.Conn) {
	if c.Handshake() != nil {
		return
	}
	r := bufio.NewReader(c)
	say := func(status uint64, field int, b []byte) { send(c, part(num(num(nil, 1, 2), 2, status), field, b)) }
	theirs := c.ConnectionState().PeerCertificates[0]
	code := make([]byte, 3)
	for {
		_, p, ok := take(r)
		if !ok {
			return
		}
		v.mu.Lock()
		huge := v.Huge
		v.mu.Unlock()
		if huge {
			c.Write([]byte{0xff, 0xff, 0xff, 0x7f})
			c.Write(make([]byte, 100000))
			return
		}
		switch {
		case p[10] != nil:
			if a := string(p[10]); !strings.Contains(a, "atvremote") || !strings.Contains(a, "BytesOS") {
				v.t.Error("who is that:", a)
			}
			say(200, 11, nil)
		case p[20] != nil:
			say(200, 20, part(nil, 2, num(num(nil, 1, 3), 2, 6)))
		case p[30] != nil:
			rand.Read(code)
			code[0] = sumOf(theirs, v.cert, code[1:])[0]
			v.Do(func() { v.Code = fmt.Sprintf("%X", code) })
			say(200, 31, nil)
		case p[40] != nil:
			_, in := fields(p[40])
			v.mu.Lock()
			no := v.Person == "no"
			v.mu.Unlock()
			if sum := sumOf(theirs, v.cert, code[1:]); no || !slices.Equal(sum, in[1]) {
				say(402, 41, nil)
				return
			}
			v.Do(func() { v.known[string(theirs.Raw)] = true })
			say(200, 41, part(nil, 1, in[1]))
		}
	}
}

func sumOf(theirs *x509.Certificate, own tls.Certificate, code []byte) []byte {
	is, _ := x509.ParseCertificate(own.Certificate[0])
	h := sha256.New()
	for _, c := range []*x509.Certificate{theirs, is} {
		k := c.PublicKey.(*rsa.PublicKey)
		h.Write(k.N.Bytes())
		h.Write([]byte{1, 0, 1})
	}
	h.Write(code)
	return h.Sum(nil)
}

func (v *TV) google(c *tls.Conn) {
	if c.Handshake() != nil {
		return
	}
	v.mu.Lock()
	known, mute, huge, can := v.known[string(c.ConnectionState().PeerCertificates[0].Raw)], v.Mute, v.Huge, v.Can
	v.mu.Unlock()
	if !known {
		c.CloseWrite()
		return
	}
	if huge {
		c.Write([]byte{0xff, 0xff, 0xff, 0xff, 0x7f})
		c.Write(make([]byte, 100000))
		return
	}
	r := bufio.NewReader(c)
	send(c, part(nil, 1, part(num(nil, 1, can), 2, part(nil, 1, []byte("Pretended")))))
	start := func() {
		v.mu.Lock()
		on := v.On
		v.mu.Unlock()
		b := []byte{8, 0}
		if on {
			b = []byte{8, 1}
		}
		send(c, part(nil, 40, b))
	}
	for {
		_, p, ok := take(r)
		if !ok {
			return
		}
		if p[1] != nil {
			if n, _ := fields(p[1]); n[1] != can&(1|2|32|64|512) {
				v.t.Error("it says that it can do", n[1])
			}
			send(c, part(nil, 2, nil))
		}
		if p[2] != nil {
			if n, _ := fields(p[2]); n[1] != can&(1|2|32|64|512) {
				v.t.Error("it switches on what this TV cannot do", n[1])
			}
			send(c, part(nil, 8, num(nil, 1, 77)))
		}
		if p[9] != nil {
			if n, _ := fields(p[9]); n[1] != 77 {
				v.t.Error("a wrong answer to a call")
			}
			if !mute {
				start()
			}
		}
		if p[10] != nil {
			n, _ := fields(p[10])
			if n[2] != 3 {
				v.t.Error("the key stays down")
			}
			if n[1] != 26 {
				v.did(fmt.Sprint(n[1]))
				continue
			}
			v.mu.Lock()
			on := v.On
			v.mu.Unlock()
			v.goes(!on)
			start()
		}
	}
}
