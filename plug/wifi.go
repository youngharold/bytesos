package main

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"bytesos/wifi"
)

// A computer on whose disk BytesOS is installed can join the Wi-Fi of its home,
// so it needs no cable. Home gives it the name of the network and the key that
// is made from the password. The password itself never comes here.
//
// On the Wi-Fi the same rules count as on a cable, see lasting.go: it answers its
// own home and stays silent to everybody else.

type network struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// It lies beside what this computer keeps about itself, in a place of its own: the
// first system on a disk is never changed and writes the other one at every start,
// so it may be older than this.
var airMark = []byte("BytesOS air 1\n\x00\x00")

func airRecord(keep int64) record { return record{keep + 4*place, place, airMark} }

type kept struct {
	Of string `json:"of"` // the installation that it belongs to, see Own.mark
	network
}

func putAir(d disk, keep int64, own Own, n network) error {
	if n == (network{}) {
		return airRecord(keep).forget(d)
	}
	for range 2 { // into both places, so that nothing of the one before is left
		if err := airRecord(keep).put(d, kept{own.mark(), n}); err != nil {
			return err
		}
	}
	return nil
}

func getAir(d io.ReaderAt, keep int64, own Own) (network, error) {
	var k kept
	if found, err := airRecord(keep).get(d, &k); err != nil || !found || k.Of != own.mark() || k.check() != nil {
		return network{}, err
	}
	return k.network, nil
}

func (n network) check() error {
	if k, err := hex.DecodeString(n.Key); err != nil || len(k) != 32 {
		return errors.New("that is no key of a Wi-Fi")
	}
	if len(n.Name) < 1 || len(n.Name) > 32 || !utf8.ValidString(n.Name) || strings.ContainsFunc(n.Name, unicode.IsControl) {
		return errors.New("the name of a network has 1 to 32 letters")
	}
	return nil
}

// air is the computer's own Wi-Fi: what it should do, and what it does
type air struct {
	mu    sync.Mutex
	of    string // the key of the installation that this comes from
	want  network
	up    map[string]bool // cards that have joined
	said  string          // the last thing the station had to say
	turn  chan bool       // look at it again now
	stick bool            // a stick has brought it. It counts as long as this start lasts, whatever is on the disk

	// A new network is on trial when the one before works: a wrong letter in the
	// password would cut this computer off for ever
	trial  bool
	before network
	until  time.Time
	near   func(card string) bool // the phone hangs on this card, so somebody stands there
	wrong  int                    // how often the new network did not take the key
	why    string                 // how the last trial ended
}

const (
	longestTrial = 3 * time.Minute
	onTrial      = "joined, but not yet for good: home has to ask here through this Wi-Fi" // home/wifi.go knows these words
)

func newAir() *air { return &air{up: map[string]bool{}, turn: make(chan bool, 1)} }

// knows says that it has the settings of this installation. They are taken from
// the disk once. After that only put changes them, or an older look at the disk
// could undo a newer wish.
func (a *air) knows(own Own) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.of == own.Key || a.stick
}

func (a *air) load(own Own, n network) {
	if !a.knows(own) {
		a.put(own.Key, n)
	}
}

func (a *air) put(of string, n network) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.of, a.trial, a.why = of, false, ""
	a.change(n)
}

func (a *air) change(n network) {
	if n != a.want {
		a.want, a.said = n, ""
		clear(a.up)
	}
	select {
	case a.turn <- true:
	default:
	}
}

// risky says that this network has to go on trial, because the one before works.
// That stays so when home says the same once more during the trial.
func (a *air) risky(n network) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return n.Name != "" && (a.trial || len(a.up) > 0 && n != a.want)
}

func (a *air) try(n network, until time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !a.trial {
		a.before = a.want
	}
	a.trial, a.until, a.why, a.wrong = true, until, "", 0
	a.change(n)
}

// proved is asked when home is here, through this card: has the new network passed?
// Home has to come through it. A question over a cable proves nothing, because the
// cable may go. Only when the phone is there, it is enough to have joined.
func (a *air) proved(card string) (n network, yes bool) {
	near := a.near != nil && a.near(card)
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.want, a.trial && (a.up[card] || near && len(a.up) > 0)
}

// late ends a trial that took too long
func (a *air) late(now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.trial && now.After(a.until) {
		a.trial, a.why = false, "home did not reach it in the new network"
		if len(a.up) == 0 {
			a.why = "it could not join the new network"
			if a.said != "" {
				a.why += " (" + a.said + ")"
			}
		}
		if a.wrong > 0 {
			a.why = "the new network did not take the key, " + wifi.WrongPassword
		}
		if a.before.Name != "" {
			a.why += ", so it went back to the one before"
		}
		a.change(a.before)
	}
}

// bring takes the network that lies on the stick which started this computer, or
// that the system before this one had from there. The file goes away.
func (a *air) bring(file string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil // there is none
	}
	os.Remove(file)
	var n network
	if err := json.Unmarshal(b, &n); err != nil {
		return err
	}
	if err := n.check(); err != nil {
		return err
	}
	a.put("", n)
	a.stick = true
	return nil
}

// brought is the network from the stick. One on trial does not count yet.
func (a *air) brought() (n network, yes bool) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.trial {
		return a.before, a.stick
	}
	return a.want, a.stick
}

func (a *air) wanted() network {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.want
}

// hears is called when the station of one card has something to say. It counts
// only as long as the card should still be in this network.
func (a *air) hears(n network, line string) (new bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if n != a.want {
		return false
	}
	if a.trial && strings.Contains(line, wifi.WrongPassword) {
		if a.wrong++; a.wrong >= 2 { // once may be bad luck
			a.until = time.Time{}
		}
	}
	if a.said == line {
		return false
	}
	a.said = line
	return true
}

func (a *air) set(card string, n network, up bool) (changed bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if up && n != a.want || a.up[card] == up {
		return false
	}
	if a.up[card] = up; !up {
		delete(a.up, card)
	}
	return true
}

func (a *air) isUp(card string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.up[card]
}

// tried says how the trial of this network goes: joined, or over and why
func (a *air) tried(n network) (joined, over bool, why string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.want == n && !a.trial && a.why == "" { // home has been here in the meantime, and that proves it too
		return true, false, ""
	}
	if a.want != n || !a.trial {
		return false, true, cmp.Or(a.why, "it was changed by somebody else")
	}
	return len(a.up) > 0, false, a.said
}

// stop ends a trial at once
func (a *air) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.trial {
		a.trial = false
		a.change(a.before)
	}
}

// forNow takes a network that somebody has chosen at the keyboard. It counts like
// one from a stick: for this start, and an installation takes it along.
func (a *air) forNow(n network) {
	a.put("", n)
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stick = true
}

// state is for home: one word, and in the next line the reason
func (a *air) state() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := "looking\n"
	switch {
	case a.want.Name == "":
		return "off\n"
	case len(a.up) > 0 && a.trial:
		s = onTrial + "\n"
	case len(a.up) > 0:
		s = "joined\n"
	}
	for _, l := range []string{a.said, a.why} {
		if l != "" {
			s += l + "\n"
		}
	}
	return s
}

// handle answers home. join writes the settings to the disk and calls put, or it
// says that they are on trial.
func (a *air) handle(mux *http.ServeMux, join func(n network, proved bool, home string) (trial bool, err error)) {
	change := func(w http.ResponseWriter, r *http.Request, n network, proved bool) (ok bool) {
		trial, err := join(n, proved, r.URL.Query().Get("home"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
		} else if !proved {
			io.WriteString(w, map[bool]string{true: "on trial\n", false: "written down\n"}[trial])
		}
		return err == nil
	}
	mux.HandleFunc("GET /wifi", func(w http.ResponseWriter, r *http.Request) {
		card := ""
		if at, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
			card = at.Zone
		}
		if n, yes := a.proved(card); !yes || change(w, r, n, true) {
			io.WriteString(w, a.state())
		}
	})
	mux.HandleFunc("PUT /wifi", func(w http.ResponseWriter, r *http.Request) {
		var n network
		d := json.NewDecoder(io.LimitReader(r.Body, 1000))
		d.DisallowUnknownFields()
		err := d.Decode(&n)
		if err == nil {
			err = n.check()
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		change(w, r, n, false)
	})
	mux.HandleFunc("DELETE /wifi", func(w http.ResponseWriter, r *http.Request) { change(w, r, network{}, false) })
}
