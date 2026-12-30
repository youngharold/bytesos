// SPDX-License-Identifier: GPL-2.0-only
package tv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/tv/internal/near"
	"bytesos/tv/pretend"
)

var kinds = []string{"roku", "lg", "samsung", "google"}

var realWakes = wakes // as it is outside of the tests

func TestMain(m *testing.M) {
	near.Here.Store(true)
	each, wakes, holds, patience = 30*time.Millisecond, 20*time.Millisecond, time.Millisecond, time.Second
	os.Exit(m.Run())
}

func whoIs(t *testing.T, v *pretend.TV) Set {
	t.Helper()
	s, err := Who(t.Context(), v.Address)
	if err != nil || s.Kind != v.Kind || s.ID == "" {
		t.Fatal(v.Kind, s, err)
	}
	return s
}

// added is one that this device may control
func added(t *testing.T, v *pretend.TV) *Talk {
	t.Helper()
	s := whoIs(t, v)
	var err error
	if ShowsCode(s.Kind) {
		var p *Pairing
		if p, err = Begin(t.Context(), s); err == nil {
			var code string
			v.Do(func() { code = v.Code })
			s, err = p.Finish(t.Context(), strings.ToLower(code[:2])+" "+code[2:])
		}
	} else {
		s, err = Pair(t.Context(), s)
	}
	if err != nil {
		t.Fatal(v.Kind, err)
	}
	b, _ := json.Marshal(s) // as it comes back from the storage
	s = Set{}
	json.Unmarshal(b, &s)
	k, err := To(s)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(k.Rest)
	v.Went()
	return k
}

func short(t *testing.T, d time.Duration) context.Context {
	ctx, end := context.WithTimeout(t.Context(), d)
	t.Cleanup(end)
	return ctx
}

// went waits for what comes without an answer
func went(t *testing.T, v *pretend.TV, want string) {
	t.Helper()
	got := ""
	for range 200 {
		if got = strings.TrimSpace(got + " " + v.Went()); got == want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Errorf("%s did %q and not %q", v.Kind, got, want)
}

func TestKeys(t *testing.T) {
	for kind, want := range map[string]string{
		"roku":    "Up Down Left Right Select Back Home VolumeUp VolumeDown VolumeMute Play",
		"lg":      "UP DOWN LEFT RIGHT ENTER BACK HOME audio/volumeUp audio/volumeDown MUTE media.controls/play media.controls/pause",
		"samsung": "KEY_UP KEY_DOWN KEY_LEFT KEY_RIGHT KEY_ENTER KEY_RETURN KEY_HOME KEY_VOLUP KEY_VOLDOWN KEY_MUTE KEY_PLAY KEY_PAUSE KEY_SOURCE",
		"google":  "19 20 21 22 23 4 3 24 25 164 85 178",
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			v := pretend.New(t, kind)
			k := added(t, v)
			if is, err := k.Look(t.Context()); err != nil || !is.On || !is.Known {
				t.Fatal(is, err)
			}
			words := strings.Split(want, " ")
			for i, key := range Keys(kind) {
				if err := k.Press(t.Context(), key); err != nil {
					t.Fatal(key, err)
				}
				went(t, v, words[i])
			}
			if len(words) != len(Keys(kind)) || !errors.Is(k.Press(t.Context(), "erase"), ErrCannot) {
				t.Error(Keys(kind))
			}
			// The TV hangs up, and the next key opens it again
			v.Hang()
			time.Sleep(30 * time.Millisecond)
			if err := k.Press(t.Context(), "up"); err != nil {
				t.Error(err)
			}
			went(t, v, words[0])
		})
	}
}

func TestChoices(t *testing.T) {
	for kind, c := range map[string]struct{ names, first, last string }{
		"roku":    {"HDMI 1, Netflix, You Tube", "launch/tvinput.hdmi1", "launch/837"},
		"lg":      {"Game console, HDMI 2, Netflix, YouTube", "input:HDMI_1", "app:youtube.leanback.v4"},
		"samsung": {"Internet, Netflix", "app:org.tizen.browser:NATIVE_LAUNCH", "app:11101200001:DEEP_LINK"},
		"google":  {"", "", ""},
	} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			v := pretend.New(t, kind)
			k := added(t, v)
			all, err := k.Choices(t.Context())
			var names []string
			for _, a := range all {
				names = append(names, a.Name)
			}
			if err != nil || strings.Join(names, ", ") != c.names {
				t.Fatal(names, err)
			}
			if len(all) == 0 {
				return
			}
			if k.Choose(t.Context(), all[0]) != nil {
				t.Error("it does not take the first one")
			}
			went(t, v, c.first)
			if k.Choose(t.Context(), all[len(all)-1]) != nil {
				t.Error("it does not take the last one")
			}
			went(t, v, c.last)
			if err := k.Choose(t.Context(), Choice{ID: "../keypress/PowerOff"}); !errors.Is(err, ErrCannot) {
				t.Error(err)
			}
			// One that does not list its apps any more
			if kind == "samsung" || kind == "lg" {
				v.Do(func() { v.Lists = false })
				if all, err = k.Choices(t.Context()); err != nil || kind == "samsung" && len(all) != 0 || kind == "lg" && len(all) != 2 {
					t.Error(all, err)
				}
			}
		})
	}
}

// Off is only what the TV says, or a TV that does not answer any more
func TestOff(t *testing.T) {
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			v := pretend.New(t, kind)
			k := added(t, v)
			if was, err := k.Off(short(t, 8*time.Second)); was || err != nil || v.IsOn() {
				t.Fatal(was, err, v.IsOn())
			}
			went(t, v, "OFF")
			// It is off already, and the same key would switch it on again
			if was, err := k.Off(short(t, 8*time.Second)); !was || err != nil || v.IsOn() {
				t.Fatal(was, err)
			}
			went(t, v, "")
			// One that leaves the network
			v.Do(func() { v.On, v.Leaves = true, true })
			k.Rest()
			if was, err := k.Off(short(t, 8*time.Second)); was || err != nil || v.IsOn() {
				t.Fatal(was, err)
			}
			time.Sleep(100 * time.Millisecond)                                      // now it has left
			if _, err := k.Off(short(t, 8*time.Second)); !errors.Is(err, ErrAway) { // nobody can know
				t.Error(err)
			}
			// One that does not obey. It is this end that has no more time, and that is not a TV that is silent
			v.Up()
			v.Do(func() { v.On, v.Leaves, v.Stays = true, false, true })
			k.Rest()
			if _, err := k.Off(short(t, 600*time.Millisecond)); !errors.Is(err, ErrStays) {
				t.Error(err)
			}
			// One that says nothing about it
			if kind == "google" { // it always does
				return
			}
			v.Do(func() { v.Mute = true })
			v.Went()
			want := ErrUnsure
			if kind == "samsung" { // its only key could switch it on
				want = ErrMute
			}
			if _, err := k.Off(short(t, 600*time.Millisecond)); !errors.Is(err, want) {
				t.Error(err)
			}
			if kind != "samsung" {
				return
			}
			v.Do(func() { v.On, v.Stays, v.Starts = false, false, true })
			if _, err := k.Off(short(t, 600*time.Millisecond)); !errors.Is(err, ErrMute) || v.IsOn() {
				t.Error("off has switched it on", err)
			}
			went(t, v, "")
			if err := k.Toggle(t.Context()); err != nil { // but somebody in front of it may press it
				t.Error(err)
			}
			went(t, v, "OFF")
		})
	}
}

// Somebody else switches it off just while we are at it. Then the key would switch it on again
func TestMeanwhile(t *testing.T) {
	v := pretend.New(t, "samsung")
	k := added(t, v)
	v.Do(func() { v.Opening = func() { time.Sleep(50 * time.Millisecond); v.Do(func() { v.On = false }) } })
	if _, err := k.Off(short(t, 2*time.Second)); err != nil || v.IsOn() {
		t.Error("samsung", err, v.IsOn())
	}
	went(t, v, "")
	v = pretend.New(t, "google")
	k = added(t, v)
	if is, err := k.Look(t.Context()); err != nil || !is.On {
		t.Fatal(is, err)
	}
	v.Do(func() { v.On = false })
	v.Hang()
	time.Sleep(50 * time.Millisecond)
	_, err := k.way.power(t.Context(), false)
	if time.Sleep(200 * time.Millisecond); v.IsOn() { // a key would need a moment to arrive
		t.Error("google", err)
	}
	went(t, v, "")
}

// lost is one that nobody could tell anything, and then it is silent
type lost struct {
	slow
	told bool
}

func (w *lost) power(context.Context, bool) (bool, error) { return w.told, ErrAway }
func (w *lost) look(ctx context.Context) (State, error) {
	if w.looks++; w.looks == 1 {
		return State{Known: true, On: true}, nil
	}
	return State{}, ErrAway
}

func TestOffLost(t *testing.T) {
	k := &Talk{Set: Set{Kind: "google", Address: "127.0.0.1:1"}, way: &lost{}}
	if _, err := k.Off(short(t, time.Second)); !errors.Is(err, ErrAway) {
		t.Error("it was never told: ", err)
	}
	k.way = &lost{told: true} // it has heard it, and hung up instead of an answer
	if was, err := k.Off(short(t, time.Second)); was || err != nil {
		t.Error("it was told: ", err)
	}
}

// It has heard the word, and hangs up without an answer
func TestOffCut(t *testing.T) {
	v := pretend.New(t, "roku")
	k := added(t, v)
	if _, err := k.Look(t.Context()); err != nil {
		t.Fatal(err)
	}
	v.Do(func() { v.Cut = true })
	if told, err := k.way.power(t.Context(), false); !told || !errors.Is(err, ErrAway) {
		t.Error(told, err)
	}
	v.Down()
	if told, err := k.way.power(t.Context(), false); told || !errors.Is(err, ErrAway) {
		t.Error("nobody was there: ", told, err)
	}
}

// The keys are for a TV that is on. Some would start because of the socket alone
func TestPressOff(t *testing.T) {
	for _, kind := range kinds {
		v := pretend.New(t, kind)
		k := added(t, v)
		v.Do(func() { v.On, v.Starts = false, true })
		k.Rest()
		if err := k.Press(t.Context(), "home"); !errors.Is(err, ErrOff) || v.IsOn() {
			t.Error(kind, err, v.IsOn())
		}
		went(t, v, "")
	}
	// It was on a moment ago, and has hung up since
	v := pretend.New(t, "samsung")
	k := added(t, v)
	if is, err := k.Look(t.Context()); err != nil || !is.On {
		t.Fatal(is, err)
	}
	v.Do(func() { v.On, v.Starts = false, true })
	if err := k.Press(t.Context(), "home"); !errors.Is(err, ErrOff) || v.IsOn() {
		t.Error(err, v.IsOn())
	}
	went(t, v, "")
}

// While it wakes up it still says "standby", and the key would send it back to sleep
func TestWaking(t *testing.T) {
	if realWakes < 15*time.Second {
		t.Error("it does not wait long enough: ", realWakes)
	}
	defer func(w time.Duration) { wakes = w }(wakes)
	wakes = 2 * time.Second
	v := pretend.New(t, "samsung")
	k := added(t, v)
	v.Do(func() { v.On, v.Wakes = false, 300*time.Millisecond })
	v.Down()
	from := time.Now()
	if err := k.On(short(t, 5*time.Second), v.Wake); err != nil || !v.IsOn() {
		t.Error(err, v.IsOn())
	}
	if d := time.Since(from); d > 1500*time.Millisecond {
		t.Error("it does not see at once that it is on: ", d)
	}
	went(t, v, "")
}

func TestGoogleCannot(t *testing.T) {
	v := pretend.New(t, "google")
	v.Do(func() { v.Can = 1 | 2 | 32 | 4096 })
	k := added(t, v) // the pretended one looks at what is said
	if is, err := k.Look(t.Context()); err != nil || !is.On {
		t.Error(is, err)
	}
}

// slow is on, then a word gets lost, and then it takes longer than anybody waits
type slow struct {
	google
	looks int
}

func (w *slow) rest()                                     {}
func (w *slow) power(context.Context, bool) (bool, error) { return true, nil }
func (w *slow) look(ctx context.Context) (State, error) {
	if w.looks++; w.looks == 1 {
		return State{Known: true, On: true}, nil
	}
	if w.looks > 2 {
		<-ctx.Done()
	}
	return State{}, ErrAway
}

func TestOffSlow(t *testing.T) {
	k := &Talk{Set: Set{Kind: "google", Address: "127.0.0.1:1"}, way: &slow{}}
	if _, err := k.Off(short(t, 300*time.Millisecond)); !errors.Is(err, ErrStays) {
		t.Error("nobody knows whether it is off: ", err)
	}
}

func TestOn(t *testing.T) {
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			v := pretend.New(t, kind)
			k := added(t, v)
			calls := 0
			call := func(cards []string) { calls++; v.Wake(cards) }
			if err := k.On(t.Context(), call); err != nil || calls > 0 || !v.IsOn() { // it is on already
				t.Fatal(err, calls)
			}
			went(t, v, "")
			// Off, but still in the network
			v.Do(func() { v.On = false })
			k.Rest()
			deaf := func([]string) { calls++ }
			if kind == "lg" { // only the call wakes it
				deaf = call
			}
			if err := k.On(short(t, 5*time.Second), deaf); err != nil || !v.IsOn() {
				t.Fatal(err)
			}
			if kind != "lg" {
				went(t, v, "ON")
			}
			// Its network card is all that is awake
			v.Do(func() { v.On = false })
			v.Down()
			err := k.On(short(t, 5*time.Second), call)
			if kind == "google" { // it has not told its number
				if !errors.Is(err, ErrAway) {
					t.Error(err)
				}
				return
			}
			if err != nil || !v.IsOn() || calls == 0 {
				t.Fatal(err, calls)
			}
			v.Down()
			if err := k.On(short(t, 300*time.Millisecond), deaf); kind != "lg" && !errors.Is(err, ErrAsleep) {
				t.Error(err)
			}
		})
	}
}

// Some start by themselves when somebody opens the socket, and then the key would switch them off again
func TestOnTwice(t *testing.T) {
	v := pretend.New(t, "samsung")
	k := added(t, v)
	v.Do(func() { v.On, v.Starts = false, true })
	if err := k.On(short(t, 5*time.Second), func([]string) {}); err != nil || !v.IsOn() {
		t.Fatal(err)
	}
	went(t, v, "")
	v.Do(func() { v.On, v.Starts, v.Stays = false, false, true })
	k.Rest()
	if err := k.On(short(t, 500*time.Millisecond), func([]string) {}); !errors.Is(err, ErrDark) {
		t.Error(err)
	}
	went(t, v, "ON") // only once
	v.Do(func() { v.On, v.Stays, v.Frame = true, false, true })
	if _, err := k.Off(short(t, 8*time.Second)); err != nil || v.IsOn() {
		t.Error("one that hangs like a picture", err)
	}
}

func TestRefused(t *testing.T) {
	for _, kind := range []string{"lg", "samsung"} {
		v := pretend.New(t, kind)
		s := whoIs(t, v)
		v.Do(func() { v.Person = "no" })
		if p, err := Pair(t.Context(), s); !errors.Is(err, ErrNo) || p.Key != "" {
			t.Error(kind, err)
		}
		v.Do(func() { v.Person = "" })
		if _, err := Pair(short(t, 200*time.Millisecond), s); !errors.Is(err, ErrNo) {
			t.Error(kind, "nobody is there", err)
		}
	}
	v := pretend.New(t, "roku")
	s := whoIs(t, v)
	v.Do(func() { v.Limits = true })
	if _, err := Pair(t.Context(), s); !errors.Is(err, ErrSetting) {
		t.Error(err)
	}
	v.Do(func() { v.Limits = false })
	k := added(t, v)
	v.Do(func() { v.Forbids = true })
	if err := k.Press(t.Context(), "up"); !errors.Is(err, ErrSetting) || !strings.Contains(err.Error(), "Control by mobile apps") {
		t.Error(err)
	}
	if _, err := k.Off(short(t, 8*time.Second)); !errors.Is(err, ErrSetting) {
		t.Error(err)
	}
}

func TestCode(t *testing.T) {
	v := pretend.New(t, "google")
	s := whoIs(t, v)
	p, err := Begin(t.Context(), s)
	if err != nil {
		t.Fatal(err)
	}
	var code string
	v.Do(func() { code = v.Code })
	other := "0"
	if code[0] == '0' {
		other = "1"
	}
	for _, c := range []string{"", "12", "zzzzzz", code + "00", other + code[1:]} {
		if _, err := p.Finish(t.Context(), c); !errors.Is(err, ErrCode) {
			t.Errorf("%q: %v", c, err)
		}
	}
	if s, err = p.Finish(t.Context(), code); err != nil { // a slip is no reason to begin again
		t.Fatal(err)
	}
	if s.Print == "" || !strings.Contains(s.Key, "PRIVATE") {
		t.Error("it keeps too little")
	}
	// The TV itself says no
	if p, err = Begin(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	v.Do(func() { code, v.Person = v.Code, "no" })
	if _, err := p.Finish(t.Context(), code); !errors.Is(err, ErrCode) {
		t.Error(err)
	}
	// Somebody else has the address by now
	v.NewCertificate()
	if _, err := Begin(t.Context(), s); !errors.Is(err, ErrOther) {
		t.Error(err)
	}
}

// Nobody else gets the key, whatever he says who he is
func TestOther(t *testing.T) {
	for _, kind := range kinds {
		v := pretend.New(t, kind)
		k := added(t, v)
		if kind != "roku" {
			v.NewCertificate()
			k.Rest()
			for what, err := range map[string]error{"look": second(k.Look(t.Context())), "press": k.Press(t.Context(), "up"), "off": second(k.Off(short(t, 8*time.Second))), "on": k.On(t.Context(), func([]string) {})} {
				if !errors.Is(err, ErrOther) {
					t.Error(kind, what, err)
				}
			}
			went(t, v, "")
			// Without the print of its certificate nobody is told the key
			s := k.Set
			s.Print = ""
			if _, err := To(s); !errors.Is(err, ErrKey) {
				t.Error(kind, err)
			}
		}
		if kind == "google" {
			continue
		}
		// The same with another number: the router has given the address to the TV of the children
		w := pretend.New(t, kind)
		k = added(t, w)
		w.Do(func() { w.ID = "another" })
		k.Rest()
		if err := k.Press(t.Context(), "up"); !errors.Is(err, ErrOther) {
			t.Error(kind, err)
		}
		went(t, w, "")
	}
}

func second[T any](_ T, err error) error { return err }

func TestForgotten(t *testing.T) {
	for _, kind := range []string{"lg", "samsung", "google"} {
		v := pretend.New(t, kind)
		k := added(t, v)
		v.Forget()
		k.Rest()
		err := k.Press(short(t, 700*time.Millisecond), "up")
		want := map[string]error{"lg": ErrKey, "samsung": ErrAsks, "google": ErrAway}[kind]
		if !errors.Is(err, want) {
			t.Error(kind, err)
		}
		if kind == "samsung" { // and somebody says no there
			v.Do(func() { v.Person = "no" })
			if err := k.Press(t.Context(), "up"); !errors.Is(err, ErrKey) {
				t.Error(err)
			}
		}
	}
}

func TestOldLG(t *testing.T) {
	v := pretend.New(t, "lg")
	v.Do(func() { v.Old = true })
	k := added(t, v)
	if !k.Set.Plain || k.Set.Print != "" {
		t.Fatal(k.Set.Plain)
	}
	if err := k.Press(t.Context(), "up"); err != nil {
		t.Error(err)
	}
	went(t, v, "UP")
	// But one that could encrypt is never asked without it
	w := pretend.New(t, "lg")
	k = added(t, w)
	w.Do(func() { w.Old = true })
	k.Rest()
	if err := k.Press(t.Context(), "up"); err == nil {
		t.Error("it told the key without encryption")
	}
	went(t, w, "")
}

// Whatever comes from a TV: it ends soon, and with an error
func TestNonsense(t *testing.T) {
	for _, kind := range kinds {
		for what, bad := range map[string]func(*pretend.TV){
			"silent":  func(v *pretend.TV) { v.Silent = true },
			"garbage": func(v *pretend.TV) { v.Garbage = true },
			"huge":    func(v *pretend.TV) { v.Huge = true },
			"cut":     func(v *pretend.TV) { v.Cut = true },
		} {
			if what == "cut" && kind == "google" {
				continue
			}
			t.Run(kind+" "+what, func(t *testing.T) {
				t.Parallel()
				v := pretend.New(t, kind)
				k := added(t, v)
				v.Do(func() { bad(v) })
				k.Rest()
				from := time.Now()
				for i, err := range []error{second(k.Look(t.Context())), k.Press(t.Context(), "up"), second(Who(t.Context(), v.Address))} {
					if err == nil && !(i == 2 && kind == "google" && what == "huge") { // who it is stands in its certificate already
						t.Error("that was no TV")
					}
				}
				if _, err := k.Choices(t.Context()); err == nil && kind != "google" {
					t.Error("it has a list")
				}
				if strings.Contains(v.Went(), "ALL") {
					t.Error("it reads without an end")
				}
				if d := time.Since(from); d > 10*time.Second {
					t.Error("that took", d)
				}
			})
		}
	}
}

// Nothing in an answer may stop this program: it is the one that draws the screen
func TestBroken(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	good := packet(nil).part(1, packet(nil).num(1, 1<<40).part(2, []byte("name"))).num(8, 77).part(40, packet(nil).num(1, 1))
	for range 20000 {
		b := slices.Clone(good)
		for range 1 + r.IntN(4) {
			b[r.IntN(len(b))] = byte(r.Uint32())
		}
		b = b[:r.IntN(len(b)+1)]
		b.open()
		heard([]byte("HTTP/1.1 200 OK\r\n" + string(b)))
		readable(string(b))
	}
	if n, p, ok := good.open(); !ok || n[8] != 77 || len(p[40]) != 2 {
		t.Error("a good one is not read")
	}
	if _, err := readPacket(strings.NewReader("\x81\x80\x04" + strings.Repeat("x", mostPacket+1))); !errors.Is(err, ErrOdd) {
		t.Error("it reads more than it should: ", err)
	}
	if _, _, ok := (packet{0x0a, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 1}).open(); ok {
		t.Error("a piece without an end")
	}
	many := []Choice{{ID: "a", Name: " "}, {ID: "b\n", Name: "b"}, {ID: "c", Name: strings.Repeat("long ", 50)}, {ID: "d", Name: "One"}, {ID: "e", Name: "one"}, {ID: "d", Name: "Two"}}
	for i := range 500 {
		many = append(many, Choice{ID: fmt.Sprint("x", i), Name: fmt.Sprint("App ", i)})
	}
	if all := tidy(many); len(all) != mostChoices || len([]rune(all[len(all)-1].Name)) > mostName {
		t.Error(len(all))
	}
	if c := cardsOf("", "x", "00:00:00:00:00:00", "ff:ff:ff:ff:ff:ff", "01:00:5e:00:00:01", "02-00-00-00-00-0A", "02:00:00:00:00:0a"); !slices.Equal(c, []string{"02:00:00:00:00:0a"}) {
		t.Error(c)
	}
}

func TestGood(t *testing.T) {
	pretend.Strict(t)
	for _, a := range []string{"127.0.0.1", "127.0.0.1:8060", "::1", "::ffff:127.0.0.1", "localhost"} {
		if Good(a) {
			t.Error("this machine is no TV of the house: ", a)
		}
	}
	for a, want := range map[string]bool{"192.168.1.30": true, "10.0.0.7:8060": true, "169.254.1.1": true, "fe80::1": true, "8.8.8.8": false, "203.0.113.9": false, "example.org": false, "": false,
		"192.168.1.30:": false, "192.168.1.30:0": false, "192.168.1.30:x": false, "224.0.0.251": false, "0.0.0.0": false, "192.168.1.30/x": false, "fe80::1%eth0": false} {
		if Good(a) != want {
			t.Error(a)
		}
	}
	if _, err := To(Set{Kind: "roku", Address: "203.0.113.9"}); !errors.Is(err, ErrOutside) {
		t.Error(err)
	}
	// This one ends on this machine, also when the rule is gone: no test may send anything into a network
	if _, err := Who(t.Context(), "0.0.0.0"); !errors.Is(err, ErrOutside) {
		t.Error(err)
	}
	if _, err := dial(t.Context(), "0.0.0.0:9"); !errors.Is(err, ErrOutside) {
		t.Error(err)
	}
}

// A pretended network on this machine alone
func TestSearch(t *testing.T) {
	c, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	go func() {
		b := make([]byte, 2000)
		for {
			n, from, err := c.ReadFromUDP(b)
			if err != nil {
				return
			}
			if strings.Contains(string(b[:n]), "ST: urn:schemas-upnp-org:service:RenderingControl:1\r\n") {
				c.WriteToUDP([]byte("HTTP/1.1 200 OK\r\nST: urn:schemas-upnp-org:service:RenderingControl:1\r\nSERVER: anything\r\n\r\n"), from)
			}
			if q := string(b[:n]); strings.Contains(q, "ST: roku:ecp\r\n") && strings.Contains(q, `MAN: "ssdp:discover"`) {
				for _, a := range []string{"HTTP/1.1 200 OK\r\nCache-Control: max-age=3600\r\nst: roku:ecp\r\nLocation: http://203.0.113.9:8060/\r\n\r\n", "HTTP/1.1 200 OK\r\nST: upnp:rootdevice\r\n\r\n", "NOTIFY * HTTP/1.1\r\nST: roku:ecp\r\n\r\n", "\x00\xff", ""} {
					c.WriteToUDP([]byte(a), from)
				}
			}
		}
	}()
	here := netip.MustParsePrefix("127.0.0.1/8")
	all := search(t.Context(), 300*time.Millisecond, c.LocalAddr().(*net.UDPAddr), []netip.Prefix{here})
	slices.SortFunc(all, func(a, b Seen) int { return strings.Compare(a.Kind, b.Kind) })
	// the one who answers, and not whom it names. And whatever plays music may be a Samsung
	if !slices.Equal(all, []Seen{{Kind: "roku", Address: "127.0.0.1"}, {Kind: "samsung", Address: "127.0.0.1"}}) {
		t.Error(all)
	}
	if all = search(t.Context(), 200*time.Millisecond, c.LocalAddr().(*net.UDPAddr), []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32"), {}}); len(all) != 2 {
		t.Error(all)
	}
	if all = search(t.Context(), 200*time.Millisecond, c.LocalAddr().(*net.UDPAddr), []netip.Prefix{netip.PrefixFrom(here.Addr(), -1)}); len(all) != 0 {
		t.Error("somebody from another network: ", all)
	}
	v, w := pretend.New(t, "google"), pretend.New(t, "lg")
	sets := Which(t.Context(), []Seen{{"google", "Bedroom\x00 TV", v.Address}, {"lg", "", w.Address}, {"lg", "", w.Address}, {"roku", "", w.Address}, {"lg", "", "0.0.0.0"}, {"x", "", v.Address}})
	if len(sets) != 2 || sets[0].Name != "Bedroom TV" || sets[1].Name != "LG OLED55C1" {
		t.Error(sets)
	}
}

// No word of what goes wrong has the address or the key in it
func TestQuiet(t *testing.T) {
	for _, kind := range kinds {
		v := pretend.New(t, kind)
		k := added(t, v)
		v.Down()
		k.Rest()
		for _, err := range []error{k.Press(t.Context(), "up"), second(k.Look(t.Context())), second(k.Choices(t.Context()))} {
			if err != nil && (strings.Contains(err.Error(), "127.0.0.1") || strings.Contains(err.Error(), "pretended")) || err == nil && kind != "google" {
				t.Error(kind, err)
			}
		}
	}
}
