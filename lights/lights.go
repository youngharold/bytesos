// SPDX-License-Identifier: GPL-2.0-only

// Package lights switches lamps and plugs in the house, over its own network. It speaks to them
// directly, or to the bridge that they belong to. No company's server is asked, and nothing here
// needs an account. Each kind is written after what its maker says about it in public, see docs/lights.md.
package lights

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Place is a device with one lamp or some, or a bridge with many. The one who calls keeps it.
type Place struct {
	Kind     string `json:"kind"`               // hue, shelly, shelly1, tasmota or wled
	ID       string `json:"id"`                 // its own number, which stays when its address changes
	Name     string `json:"name"`               //
	Address  string `json:"address"`            // like 10.0.0.7 or 10.0.0.7:8080
	Password string `json:"password,omitempty"` // of this device, when somebody has set one
	Key      string `json:"key,omitempty"`      // what a bridge gave us after the press on its button
	Print    string `json:"print,omitempty"`    // of the certificate that the bridge had then
}

// Lamp can be on or off. It is a plug as well
type Lamp struct {
	ID    string // of this lamp at its place
	Name  string
	Room  string // when its place knows that
	On    bool
	Dims  bool
	Level int  // 1 to 100, when it can be dimmed. Of one that is off it is the one it will have
	Plug  bool // what hangs on it can be anything, and not only a light
	Gone  bool // its bridge cannot reach it, mostly because its wall switch is off
}

var (
	ErrPassword = errors.New("it wants its password")
	ErrWrong    = errors.New("its password is another one")
	ErrButton   = errors.New("the button on the bridge has not been pressed yet")
	ErrAway     = errors.New("it does not answer")
	ErrKey      = errors.New("the bridge does not know this device any more. Take it away here and add it again")
	ErrOther    = errors.New("another device answers there now")
	ErrUnknown  = errors.New("it is no lamp or plug that BytesOS knows")
)

const (
	mostAnswer = 1 << 20
	mostLamps  = 200
	mostName   = 40 // letters
	patience   = 5 * time.Second
)

// kind is what each of them can do. A level of 0 means that only on or off is wanted.
type kind struct {
	lamps func(ctx context.Context, p Place) ([]Lamp, error)
	set   func(ctx context.Context, p Place, id string, on bool, level int) error
}

func kindOf(p Place) (kind, error) {
	switch p.Kind {
	case "hue":
		return kind{hueLamps, hueSet}, nil
	case "shelly":
		return kind{shellyLamps, shellySet}, nil
	case "shelly1":
		return kind{shelly1Lamps, shelly1Set}, nil
	case "tasmota":
		return kind{tasmotaLamps, tasmotaSet}, nil
	case "wled":
		return kind{wledLamps, wledSet}, nil
	}
	return kind{}, ErrUnknown
}

// Lamps says what is there, and how it is now
func (p Place) Lamps(ctx context.Context) ([]Lamp, error) {
	k, err := kindOf(p)
	if err != nil {
		return nil, err
	}
	all, err := k.lamps(ctx, p)
	twice := map[string]bool{}
	all = slices.DeleteFunc(all, func(l Lamp) bool {
		defer func() { twice[l.ID] = true }()
		return twice[l.ID]
	})
	if len(all) > mostLamps {
		all = all[:mostLamps]
	}
	for i := range all {
		l := &all[i]
		if l.Name, l.Room = readable(l.Name), readable(l.Room); l.Name == "" {
			l.Name = p.Name
			if len(all) > 1 {
				l.Name = fmt.Sprintf("%s %d", p.Name, i+1)
			}
		}
		if !l.Dims {
			l.Level = 0
		} else {
			l.Level = min(max(l.Level, 1), 100)
		}
	}
	return all, err
}

// Same says whether the device that was added is still the one at this address. A router gives an
// address to somebody else one day, and what hangs there then can be a freezer. Lamps looks by
// itself. Before Switch and Dim somebody has to ask this, when the last look was a while ago.
func (p Place) Same(ctx context.Context) error {
	var is Place
	var err error
	switch p.Kind {
	case "hue": // its certificate says so with every answer
		return nil
	case "shelly", "shelly1":
		is, err = whoShelly(ctx, p.Address)
	case "wled":
		is, err = whoWled(ctx, p.Address)
	case "tasmota":
		_, err = tasmotaStatus(ctx, p)
		return err
	default:
		return ErrUnknown
	}
	if silent(err) {
		return err
	}
	if err != nil || is.Kind != p.Kind || is.ID != p.ID {
		return ErrOther
	}
	return nil
}

// Switch turns one on or off. Whatever it was before, it is that afterwards: so nothing goes wrong
// when somebody else has pressed the switch on the wall meanwhile.
func (p Place) Switch(ctx context.Context, id string, on bool) error {
	k, err := kindOf(p)
	if err != nil {
		return err
	}
	return k.set(ctx, p, id, on, 0)
}

// Dim turns it on with this level, 1 to 100
func (p Place) Dim(ctx context.Context, id string, level int) error {
	k, err := kindOf(p)
	if err != nil {
		return err
	}
	return k.set(ctx, p, id, true, min(max(level, 1), 100))
}

// Good says whether this is an address inside the house. A lamp is nowhere else, and
// nobody should be able to send this device to any other place.
func Good(address string) bool {
	host := address
	if h, port, err := net.SplitHostPort(address); err == nil {
		if host = h; port == "" {
			return false
		}
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.Zone() == "" && (a.IsPrivate() || a.IsLinkLocalUnicast() || a.IsLoopback())
}

// base is the client for all of them: no proxy, no other address than the one it was given, and
// no connection that stays open. These devices are small and have few of them.
func base(t *tls.Config) *http.Client {
	return &http.Client{
		Timeout:       patience,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DisableKeepAlives: true, TLSClientConfig: t, MaxResponseHeaderBytes: 32 << 10, ResponseHeaderTimeout: patience},
	}
}

type ask struct {
	method, scheme, address, path string
	query                         url.Values
	body                          any
	header                        map[string]string
}

func (a ask) request(ctx context.Context) (*http.Request, error) {
	if !Good(a.address) {
		return nil, errors.New("this address is not inside the house")
	}
	host := a.address
	if at, err := netip.ParseAddr(host); err == nil && at.Is6() {
		host = "[" + host + "]"
	}
	u := url.URL{Scheme: a.scheme, Host: host, Path: a.path, RawQuery: strings.ReplaceAll(a.query.Encode(), "+", "%20")}
	if u.Scheme == "" {
		u.Scheme = "http"
	}
	var body io.Reader
	if a.body != nil {
		b, err := json.Marshal(a.body)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	method := a.method
	if method == "" {
		method = http.MethodGet
	}
	r, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range a.header {
		r.Header.Set(k, v)
	}
	return r, nil
}

// send returns the answer whatever its status is
func send(c *http.Client, r *http.Request) (*http.Response, []byte, error) {
	res, err := c.Do(r)
	if err != nil {
		if errors.Is(err, ErrOther) {
			return nil, nil, ErrOther
		}
		return nil, nil, ErrAway // the mistake itself has the address in it, and with some also the password
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, mostAnswer))
	if err != nil {
		return nil, nil, ErrAway
	}
	return res, b, nil
}

// get asks for something and reads it into v, which may be nil
func get(ctx context.Context, c *http.Client, a ask, v any) error {
	r, err := a.request(ctx)
	if err != nil {
		return err
	}
	res, b, err := send(c, r)
	if err != nil {
		return err
	}
	return into(res.StatusCode, b, v)
}

// problem is an answer that is none
type problem int

func (p problem) Error() string { return fmt.Sprintf("it answers with %d", int(p)) }

// silent says whether this can be the right device, that only has no answer just now
func silent(err error) bool {
	var p problem
	return errors.Is(err, ErrAway) || errors.As(err, &p) && p >= 500
}

func into(status int, b []byte, v any) error {
	if status < 200 || status > 299 {
		return problem(status)
	}
	if v == nil {
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return errors.New("its answer is not one that I understand")
	}
	return nil
}

// percent is this part of all, and never 0 for something that is there
func percent(part, all float64) int {
	return min(max(int(part*100/all+0.5), 1), 100)
}

// readable is a name that a screen can show. Somebody else has written it.
func readable(s string) string {
	if !utf8.ValidString(s) {
		return ""
	}
	r := []rune(strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)), " "))
	return strings.TrimSpace(string(r[:min(len(r), mostName)]))
}

func sorted(all []Lamp) []Lamp {
	slices.SortStableFunc(all, func(a, b Lamp) int {
		return strings.Compare(strings.ToLower(a.Room)+"\x00"+strings.ToLower(a.Name), strings.ToLower(b.Room)+"\x00"+strings.ToLower(b.Name))
	})
	return all
}
