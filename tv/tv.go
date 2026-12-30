// SPDX-License-Identifier: GPL-2.0-only

// Package tv is a remote control for the TVs of the house, over its own network. It speaks to them
// directly. No company's server is asked, and nothing here needs an account. Each kind is written after
// what its maker or others have found out about it in public, see docs/tv.md.
package tv

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"bytesos/tv/internal/near"
)

// Set is one TV, or a small box behind one. The one who calls keeps it.
type Set struct {
	Kind    string   `json:"kind"`            // google, lg, roku or samsung
	ID      string   `json:"id"`              // its own number, which stays when its address changes
	Name    string   `json:"name"`            //
	Address string   `json:"address"`         // like 192.168.1.30
	Key     string   `json:"key,omitempty"`   // what the TV gave us after the yes, or with google our own
	Cert    string   `json:"cert,omitempty"`  // with google: what we show there
	Print   string   `json:"print,omitempty"` // of the certificate that the TV had then
	Plain   bool     `json:"plain,omitempty"` // an old one that cannot encrypt
	Cards   []string `json:"cards,omitempty"` // of its network cards, to wake it
}

// State is how it is now. Some do not say it
type State struct{ Known, On bool }

// Choice is an app or an input of a TV
type Choice struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Input  bool   `json:"input,omitempty"`
	Native bool   `json:"native,omitempty"` // samsung starts these in another way
}

var (
	ErrAway    = errors.New("it does not answer")
	ErrNet     = errors.New("this device has no network just now")
	ErrOther   = errors.New("something else answers there now. If it is still your TV, take it away here and add it again")
	ErrKey     = errors.New("the TV does not know this device any more. Ask it again on its page, under Change")
	ErrNo      = errors.New("nobody has said yes on the TV")
	ErrCode    = errors.New("that is not the code on the TV")
	ErrSetting = errors.New("the TV forbids it. Allow it there: Settings, System, Advanced system settings, Control by mobile apps")
	ErrAsks    = errors.New("the TV may be asking on its own screen whether this device is allowed. Say yes there")
	ErrBusy    = errors.New("it is not ready yet")
	ErrCannot  = errors.New("this TV cannot do that")
	ErrStays   = errors.New("it says that it is still on")
	ErrDark    = errors.New("it answers, but it stays off")
	ErrUnsure  = errors.New("I have told it, but it does not say whether it is off")
	ErrOff     = errors.New("it is off")
	ErrMute    = errors.New("this TV does not tell whether it is on, so I do not switch it blindly")
	ErrAsleep  = errors.New("I have called it, and it does not wake up")
	ErrOdd     = errors.New("its answer is not one that I understand")
	ErrUnknown = errors.New("it is no TV that BytesOS knows")
	ErrOutside = errors.New("this address is not inside the house")
)

const (
	mostName    = 40 // letters
	mostChoices = 80
	mostAnswer  = 1 << 20
)

var patience = 3 * time.Second // shorter in the tests

// way is what each kind can do
type way interface {
	look(context.Context) (State, error)
	press(context.Context, string) error
	power(context.Context, bool) (told bool, err error) // tells it once when it is not so already, and does not wait for it
	choices(context.Context) ([]Choice, error)
	choose(context.Context, Choice) error
	rest()
}

// Talk is a conversation with one TV. It opens when there is something to say, and stays open until
// Rest, so that the second press on "louder" is quicker than the first. One at a time may use it.
type Talk struct {
	Set  Set // a TV can give a newer key, or say more about itself
	way  way
	seen time.Time // when it last was on, for all that it says
}

// To begins one. Nothing is sent yet
func To(s Set) (*Talk, error) {
	t := &Talk{Set: s}
	if !Good(s.Address) {
		return nil, ErrOutside
	}
	switch s.Kind {
	case "roku": // it has no key, and nothing that is encrypted
		t.way = &roku{s: &t.Set}
		return t, nil
	case "lg":
		t.way = &lg{s: &t.Set}
	case "samsung":
		t.way = &samsung{s: &t.Set}
	case "google":
		t.way = &google{s: &t.Set}
	default:
		return nil, ErrUnknown
	}
	if s.Print == "" && (s.Kind != "lg" || !s.Plain) { // then anybody could get the key
		return nil, ErrKey
	}
	return t, nil
}

// Rest closes the connection. The next word opens it again
func (t *Talk) Rest() { t.way.rest() }

func (t *Talk) Look(ctx context.Context) (State, error) {
	ctx, end := context.WithTimeout(ctx, 2*patience)
	defer end()
	is, err := t.way.look(ctx)
	if t.seen = (time.Time{}); err == nil && (is.On || !is.Known) {
		t.seen = time.Now()
	}
	return is, err
}

const lately = 5 * time.Second

// ready is for a key or an app: those are for a TV that is on. Some that are off wake up as soon as
// somebody speaks to them, and nobody has asked for that
func (t *Talk) ready(ctx context.Context) error {
	if time.Since(t.seen) < lately {
		return nil
	}
	is, err := t.Look(ctx)
	if err == nil && is.Known && !is.On {
		return ErrOff
	}
	return err
}

// Press is one of the keys in Keys
func (t *Talk) Press(ctx context.Context, key string) error {
	if !slices.Contains(Keys(t.Set.Kind), key) {
		return ErrCannot
	}
	if err := t.ready(ctx); err != nil {
		return err
	}
	return t.way.press(ctx, key)
}

// Toggle presses the one key that some have for on and off. Only somebody who sees the TV can want that
func (t *Talk) Toggle(ctx context.Context) error {
	m, ok := t.way.(*samsung)
	if !ok {
		return ErrCannot
	}
	t.seen = time.Time{}
	return m.toggle(ctx)
}

// Toggles says whether this kind has only that key, and may not say whether it is on
func Toggles(kind string) bool { return kind == "samsung" }

// Choices are its inputs and its apps, when it lists them
func (t *Talk) Choices(ctx context.Context) ([]Choice, error) {
	all, err := t.way.choices(ctx)
	return tidy(all), err
}

func (t *Talk) Choose(ctx context.Context, c Choice) error {
	if !goodChoice.MatchString(c.ID) {
		return ErrCannot
	}
	if err := t.ready(ctx); err != nil {
		return err
	}
	return t.way.choose(ctx, c)
}

var each = time.Second // between two looks, while it goes on or off

// Off switches it off, and returns nothing only when the TV has said so or does not answer any more.
// was says that it was off before: many a TV has one key for on and off, so this looks first.
func (t *Talk) Off(ctx context.Context) (was bool, err error) {
	t.Rest() // what an open connection remembers can be old
	is, err := t.Look(ctx)
	if err != nil {
		return false, err
	}
	if is.Known && !is.On {
		return true, nil
	}
	told, err := t.way.power(ctx, false)
	if err == nil && !told { // somebody else was quicker
		return true, nil
	}
	if err != nil && !errors.Is(err, ErrAway) { // some hang up instead of an answer
		return false, err
	}
	silent, said := 0, is.Known
	for wait(ctx, each) {
		is, err = t.Look(ctx)
		switch {
		case ctx.Err() != nil: // it is this one that has no more time, and not the TV that is silent
		case errors.Is(err, ErrAway):
			if silent++; silent == 2 { // once can be a lost word
				if !told { // then its silence says nothing
					return false, err
				}
				return false, nil
			}
			continue
		case errors.Is(err, ErrNet), errors.Is(err, ErrOther), errors.Is(err, ErrKey):
			return false, err
		case err == nil && is.Known && !is.On:
			return false, nil
		case err == nil:
			said = is.Known
		}
		silent = 0
	}
	if said {
		return false, ErrStays
	}
	return false, ErrUnsure
}

// On wakes it, and waits until it says that it is on. wake calls its network cards
func (t *Talk) On(ctx context.Context, wake func(cards []string)) error {
	told, last := false, ErrAsleep
	t.Rest()
	for {
		is, err := t.Look(ctx)
		switch {
		case ctx.Err() != nil:
			return last
		case err == nil && is.On:
			return nil
		case err == nil && !is.Known:
			return ErrMute
		case err == nil:
			last = ErrDark
			t.call(wake)
			if !told { // once: many a TV has one key for on and off
				if told, err = t.way.power(ctx, true); err != nil && !errors.Is(err, ErrAway) && !errors.Is(err, ErrBusy) {
					return err
				}
			}
		case errors.Is(err, ErrAway):
			if len(t.Set.Cards) == 0 {
				return err
			}
			t.call(wake)
		case !errors.Is(err, ErrBusy):
			return err
		}
		if !wait(ctx, each) {
			return last
		}
	}
}

func (t *Talk) call(wake func([]string)) {
	if len(t.Set.Cards) > 0 {
		wake(slices.Clone(t.Set.Cards))
	}
}

func wait(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

// The keys of a remote control
var (
	most = []string{"up", "down", "left", "right", "ok", "back", "home", "louder", "quieter", "mute", "play"}
	keys = map[string]map[string]string{"roku": rokuKeys, "lg": lgKeys, "samsung": samsungKeys, "google": googleKeys}
)

// Keys are those that this kind has. Without "pause" its "play" is for both
func Keys(kind string) (all []string) {
	for _, k := range append(slices.Clone(most), "pause", "source") {
		if keys[kind][k] != "" {
			all = append(all, k)
		}
	}
	return
}

// Pair asks the TV whether this device may control it, and waits for the yes of a person there. A Roku
// asks nobody. One that shows a code needs Begin.
func Pair(ctx context.Context, s Set) (Set, error) {
	if !Good(s.Address) {
		return s, ErrOutside
	}
	switch s.Kind {
	case "roku":
		return pairRoku(ctx, s)
	case "lg":
		return pairLG(ctx, s)
	case "samsung":
		return pairSamsung(ctx, s)
	}
	return s, ErrUnknown
}

// ShowsCode says that this kind shows a code, which somebody has to type here
func ShowsCode(kind string) bool { return kind == "google" }

// Good says whether this is an address inside the house. A TV is nowhere else, and nobody
// should be able to send this device to any other place.
func Good(address string) bool {
	host := address
	if h, port, err := net.SplitHostPort(address); err == nil {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65534 {
			return false
		}
		host = h
	}
	a, err := netip.ParseAddr(host)
	return err == nil && a.Zone() == "" && (a.IsPrivate() || a.IsLinkLocalUnicast() || near.Here.Load() && a.IsLoopback())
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

var goodChoice = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// tidy leaves out what cannot be shown or chosen, and what is there twice
func tidy(all []Choice) (out []Choice) {
	names, ids := map[string]bool{}, map[string]bool{}
	for _, c := range all {
		c.Name = readable(c.Name)
		n := strings.ToLower(c.Name)
		if n == "" || names[n] || ids[c.ID] || !goodChoice.MatchString(c.ID) || len(out) >= mostChoices {
			continue
		}
		names[n], ids[c.ID] = true, true
		out = append(out, c)
	}
	slices.SortStableFunc(out, func(a, b Choice) int {
		if a.Input != b.Input {
			return map[bool]int{true: -1, false: 1}[a.Input]
		}
		return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return
}

// cardsOf keeps what can be the number of a network card
func cardsOf(all ...string) (out []string) {
	for _, a := range all {
		m, err := net.ParseMAC(strings.TrimSpace(a))
		if err == nil && len(m) == 6 && m[0]&1 == 0 && !slices.Equal(m, make(net.HardwareAddr, 6)) && !slices.Contains(out, m.String()) {
			out = append(out, m.String())
		}
	}
	return
}
