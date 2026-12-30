// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/lights"
	"bytesos/matter"
)

// A pretended household with a lamp and a power strip that speak Matter. The real talking is tested in ../matter
type aShared struct {
	mu    sync.Mutex
	keys  uint64
	in    map[uint64]bool
	is    map[uint16]*matter.Light
	why   error
	asked []string
}

const goodCode = "3497-011-2332"

func (h *aShared) do(say string, f func()) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.asked = append(h.asked, say)
	if h.why == nil && f != nil {
		f()
	}
	return h.why
}

func (h *aShared) Join(_ context.Context, code string) (d matter.Device, err error) {
	err = h.do("join "+code, func() {
		h.in[77] = true
		d = matter.Device{Node: 77, Name: "Hall strip", Maker: "Example Maker", MakerCertificates: [][]byte{{1, 2, 3}}}
	})
	return
}
func (h *aShared) Leave(_ context.Context, d matter.Device) error {
	return h.do(fmt.Sprint("leave ", d.Node), func() { delete(h.in, d.Node) })
}
func (h *aShared) Lights(_ context.Context, d matter.Device) (all []matter.Light, err error) {
	err = h.do("lights", func() {
		for i := uint16(1); i < 9; i++ {
			if l := h.is[i]; l != nil {
				all = append(all, *l)
			}
		}
	})
	return
}
func (h *aShared) Switch(_ context.Context, l matter.Light, on bool) error {
	return h.do(fmt.Sprint("switch ", l.Endpoint, on), func() { h.is[l.Endpoint].On = on })
}
func (h *aShared) Dim(_ context.Context, l matter.Light, p int) error {
	return h.do(fmt.Sprint("dim ", l.Endpoint, " ", p, " of ", l.Min, "-", l.Max), func() { h.is[l.Endpoint].On, h.is[l.Endpoint].Percent = true, p })
}

// leaves waits until somebody has told the lamp to forget us
func (h *aShared) leaves(t *testing.T) {
	t.Helper()
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		h.mu.Lock()
		in := h.in[77]
		h.mu.Unlock()
		if !in {
			return
		} else if time.Now().After(end) {
			t.Fatal("it is still in, and nobody knows")
		}
	}
}

func sharedHouse(t *testing.T) *aShared {
	h := &aShared{in: map[uint64]bool{}, is: map[uint16]*matter.Light{
		1: {Node: 77, Endpoint: 1, Name: "Hall lamp", Reachable: true, On: true, Dims: true, Percent: 60, Min: 3, Max: 254},
		2: {Node: 77, Endpoint: 2, Name: "Fridge", Plug: true, Reachable: true, On: true},
		3: {Node: 77, Endpoint: 3, Name: "Cellar", Dims: true},
	}}
	old := openMatter
	openMatter = func(f *matter.Fabric) (matterLine, error) {
		if h.keys == 0 {
			h.keys = f.ID
		}
		if f.ID != h.keys || len(f.RootKey) == 0 {
			return nil, matter.ErrKeys
		}
		return h, nil
	}
	t.Cleanup(func() { openMatter = old })
	return h
}

func TestLightsMatter(t *testing.T) {
	h := sharedHouse(t)
	s := lockable(t)
	s.now = time.Now()
	s.recall()
	s.lamps.near = func(context.Context) []lights.Place { return nil }
	c, _ := newCanvas(1440, 2560, topLeft)
	up, _ := newCanvas(1440, 2560, upright)
	picture := func(name string) {
		if dir := os.Getenv("PICTURES"); dir != "" {
			s.draw(c)
			save(t, c, filepath.Join(dir, "matter-"+name+".png"))
			s.draw(up)
			save(t, up, filepath.Join(dir, "matter-"+name+"-up.png"))
			s.draw(c)
		}
	}
	page := func(what string, words ...string) {
		t.Helper()
		p := newWords(s, c)
		for _, w := range words {
			no, not := strings.CutPrefix(w, "!")
			if strings.Contains(p, no) == not {
				t.Errorf("%s: %q in %s", what, w, p)
			}
		}
	}
	add := func(code string) {
		t.Helper()
		s.press(t, c, "Type a Matter code")
		s.typed = code
		s.typeKey("Done")
		s.quits(t)
	}
	file := filepath.Join(s.root, ownMatter)

	s.open(visit{page: "lights"})
	s.press(t, c, "Look for them")
	s.tendLights()
	s.quits(t)
	page("nothing yet", "Matter sign", "Type a Matter code")
	picture("1")
	s.press(t, c, "Type a Matter code")
	page("the code", "Its Matter code", "11 digits")
	picture("2")
	s.back()

	// A wrong code asks nobody, and makes no keys
	add("12345")
	page("wrong", "This code is not right")
	if _, err := os.Stat(file); err == nil || len(h.asked) > 0 {
		t.Error("it did something with a wrong code: ", h.asked)
	}
	h.why = matter.ErrNotFound
	add(goodCode)
	page("not there", "No device with this code answers")
	f, err := os.Stat(file)
	if err != nil || f.Mode().Perm() != 0o600 {
		t.Fatal(err, f)
	}

	// It joins, and is one of all the others then
	h.why = nil
	s.press(t, c, "Type a Matter code")
	s.typed = goodCode
	s.typeKey("Done")
	page("on the way", "I look for the lamp with this code")
	s.quits(t)
	page("joined", "is here now, with 3 lamps and plugs", "Matter", "Example Maker")
	picture("3")
	s.back()
	s.tendLights()
	s.quits(t)
	page("the list", "Hall lamp", "60 %", "Fridge", "Cellar", "no power", "Lights off")
	picture("4")
	s.press(t, c, "Hall lamp 30")
	s.quits(t)
	if l := h.asked[len(h.asked)-1]; l != "dim 1 30 of 3-254" {
		t.Error(l)
	}
	s.press(t, c, "Lights off")
	s.quits(t)
	if h.is[1].On || !h.is[2].On {
		t.Error("the fridge is off, or the lamp is on")
	}

	// After the next start it still knows it, and switches before anybody has looked
	b, _ := os.ReadFile(filepath.Join(s.root, ownLights))
	if strings.Contains(string(b), "maker_certificates") || !strings.Contains(string(b), `"node": "77"`) {
		t.Error(string(b))
	}
	again := &Screen{root: s.root, now: s.now, conf: s.conf}
	again.recall()
	if l := again.lamps.bulbs(); len(l) != 3 {
		t.Fatal(l)
	}
	for _, b := range again.lamps.bulbs() {
		if b.Name == "Hall lamp" {
			again.setBulb(b, true, 80)
		}
	}
	again.quits(t)
	if h.is[1].Percent != 80 || !h.is[1].On {
		t.Error(h.is[1], h.asked)
	}

	// It says nothing, or has forgotten us
	for why, says := range map[error]string{matter.ErrNoAnswer: "it does not answer", matter.ErrForgotten: "it has forgotten this device", matter.ErrBusy: "it is busy"} {
		h.why, s.lamps.asked = why, time.Time{}
		s.tendLights()
		s.quits(t)
		if page("silent", says); strings.Contains(newWords(s, c), "no answer") != (why == matter.ErrNoAnswer) {
			t.Error(why, newWords(s, c))
		}
		if s.lamps.seeking {
			t.Error("it looks for its address")
		}
	}
	picture("5")

	// Taken away, while it is silent and while it is there
	s.press(t, c, "Add or take away")
	h.why = matter.ErrNoAnswer
	s.press(t, c, "Take it away Hall strip")
	s.press(t, c, "Yes, take it away Hall strip")
	if len(s.lamps.all) != 0 {
		t.Error("still there")
	}
	s.comes(t)
	page("gone", "did not answer. It still knows this device")
	h.why = nil
	add(goodCode)
	s.press(t, c, "Take it away Hall strip")
	s.press(t, c, "Yes, take it away Hall strip")
	h.leaves(t)

	// Nothing to switch in it: it is left again
	h.is = nil
	add(goodCode)
	page("nothing in it", "nothing that could be switched")
	if h.in[77] || len(s.lamps.all) > 0 {
		t.Error("it stays in it")
	}

	// Lost or damaged keys are said while there is a lamp that needs them, and never replaced on the quiet
	h.is = sharedHouse(t).is
	openMatter = func(f *matter.Fabric) (matterLine, error) { return h, nil }
	add(goodCode)
	if len(s.lamps.all) != 1 {
		t.Fatal(s.lamps.say)
	}
	openMatter = func(f *matter.Fabric) (matterLine, error) {
		if len(f.RootKey) == 0 { // it could be read, and there is no key in it
			return nil, matter.ErrKeys
		}
		return h, nil
	}
	for _, how := range []func(){func() { os.WriteFile(file, []byte("{"), 0o600) }, func() { os.WriteFile(file, []byte("null"), 0o600) }, func() { os.Remove(file) }} {
		how()
		before, _ := os.ReadFile(file)
		s.lamps.matter = nil
		add(goodCode)
		page("lost keys", "are lost. Take these lamps away here")
		if b, _ := os.ReadFile(file); string(b) != string(before) {
			t.Error("new keys")
		}
	}
	s.back()
	s.lamps.asked = time.Time{}
	s.tendLights()
	s.quits(t)
	page("lost keys", "the keys for it are lost")
	s.press(t, c, "Add or take away")
	os.WriteFile(file, []byte("{"), 0o600)
	s.press(t, c, "Take it away Hall strip")
	s.press(t, c, "Yes, take it away Hall strip")
	page("gone without keys", "Hall strip still knows this device")
	add(goodCode) // nobody needs the old ones any more, so there is a way out
	page("new keys", "Hall strip is here now")
	if b, _ := os.ReadFile(file + ".damaged"); string(b) != "{" {
		t.Error("the damaged ones are gone")
	}
	s.removeLamps(s.lamps.all[0].Place.ID)
	h.leaves(t)
	os.WriteFile(file, []byte("{}"), 0o600)
	s.lamps.matter = nil
	add(goodCode)
	page("new keys in place of empty ones", "Hall strip is here now")

	// It is said once and right what a lamp answers, also when it is asked for its parts first
	h.why = matter.ErrForgotten
	d := shared{matterHouse: &matterHouse{matterLine: h, ready: func() {}, seen: map[string]matter.Light{}}, device: *s.lamps.all[0].Shared}
	if err := d.Switch(t.Context(), "1", true); err == nil || !strings.Contains(err.Error(), "forgotten") {
		t.Error(err)
	}
	h.why = nil
	s.removeLamps(s.lamps.all[0].Place.ID)
	h.leaves(t)

	// While it joined, the last place was taken: it is left again
	full := make([]*lampHome, mostHomes)
	for i := range full {
		full[i] = &lampHome{Place: lights.Place{Kind: "wled", ID: fmt.Sprint("wled ", i), Name: "x"}, line: new(lampLine)}
	}
	s.joinLamp(goodCode)
	s.lamps.all = full
	s.quits(t)
	page("full", "more than")
	h.leaves(t)
	s.lamps.all = nil

	// Without a place for the keys nothing joins
	s.lamps.matter, s.root = nil, filepath.Join(t.TempDir(), "none")
	n := len(h.asked)
	add(goodCode)
	page("no place", "no place to keep the keys")
	if len(h.asked) != n {
		t.Error(h.asked[n:])
	}
}
