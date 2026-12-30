// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/lights"
)

// A pretended house: a shelf light, a device with two relays, and a bridge with lamps. None of it is real
type aHouse struct {
	mu            sync.Mutex
	shelf         map[string]any
	relays        [2]bool
	hue           map[string]map[string]any
	pressed, dead bool
	password      bool
	asked         []string
	at            [3]string
}

const hueID = "11111111-2222-3333-4444-55555555555"

func pretendHouse(t *testing.T) *aHouse {
	h := &aHouse{shelf: map[string]any{"on": true, "bri": 128.0}, hue: map[string]map[string]any{}}
	names := []string{"Reading lamp", "Ceiling", "Floor lamp", "Night light"}
	for i := range names {
		h.hue[fmt.Sprint(hueID, i)] = map[string]any{"on": i < 2, "bri": 40.0 + 20*float64(i)}
	}
	serve := func(n int, secure bool, f func(w http.ResponseWriter, r *http.Request, body map[string]any)) {
		s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			body := map[string]any{}
			json.Unmarshal(b, &body)
			h.mu.Lock()
			defer h.mu.Unlock()
			if h.dead {
				panic(http.ErrAbortHandler)
			}
			if r.Method != "GET" || strings.Contains(r.URL.Path, "Set") {
				h.asked = append(h.asked, strings.TrimSpace(r.URL.RequestURI()+" "+string(b)))
			}
			f(w, r, body)
		}))
		if secure {
			s.StartTLS()
		} else {
			s.Start()
		}
		t.Cleanup(s.Close)
		h.at[n] = s.Listener.Addr().String()
	}
	say := func(w http.ResponseWriter, v any) { json.NewEncoder(w).Encode(v) }
	serve(0, false, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		switch r.URL.Path {
		case "/json/state":
			for k, v := range body {
				h.shelf[k] = v
			}
			say(w, map[string]bool{"success": true})
		case "/json/si":
			say(w, map[string]any{"state": h.shelf, "info": map[string]string{"name": "Shelf", "ver": "0.15", "mac": "60019423b441"}})
		default:
			w.WriteHeader(404)
		}
	})
	serve(1, false, func(w http.ResponseWriter, r *http.Request, _ map[string]any) {
		if h.password && r.URL.Path != "/shelly" && !strings.HasPrefix(r.Header.Get("Authorization"), "Digest ") {
			w.Header().Set("WWW-Authenticate", `Digest qop="auth", realm="x", nonce="1", algorithm=SHA-256`)
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/shelly":
			io.WriteString(w, `{"name":"Kitchen counter","id":"shellypro2-0a1b2c3d4e5f","mac":"0A1B2C3D4E5F","gen":2}`)
		case "/rpc/Shelly.GetStatus":
			say(w, map[string]any{"switch:0": map[string]bool{"output": h.relays[0]}, "switch:1": map[string]bool{"output": h.relays[1]}})
		case "/rpc/Shelly.GetConfig":
			io.WriteString(w, `{"switch:0":{"name":"Freezer"},"switch:1":{"name":"Coffee machine"}}`)
		case "/rpc/Switch.Set":
			h.relays[r.URL.Query().Get("id")[0]-'0'] = r.URL.Query().Get("on") == "true"
			io.WriteString(w, `{}`)
		default:
			w.WriteHeader(404)
		}
	})
	serve(2, true, func(w http.ResponseWriter, r *http.Request, body map[string]any) {
		p := strings.TrimPrefix(r.URL.Path, "/clip/v2/resource/")
		switch {
		case r.URL.Path == "/api/0/config":
			io.WriteString(w, `{"name":"Hue Bridge","bridgeid":"001788FFFE100491"}`)
		case r.URL.Path == "/api" && !h.pressed:
			io.WriteString(w, `[{"error":{"type":101}}]`)
		case r.URL.Path == "/api":
			io.WriteString(w, `[{"success":{"username":"abcdefghij0123456789"}}]`)
		case strings.HasPrefix(p, "light/"):
			l := h.hue[p[6:]]
			if on, ok := body["on"].(map[string]any); ok {
				l["on"] = on["on"]
			}
			if d, ok := body["dimming"].(map[string]any); ok {
				l["bri"] = d["brightness"]
			}
			io.WriteString(w, `{"data":[],"errors":[]}`)
		case p == "light":
			var all []any
			for i := range names {
				id := fmt.Sprint(hueID, i)
				l := map[string]any{"id": id, "owner": map[string]string{"rid": fmt.Sprint("d", i)}, "on": map[string]any{"on": h.hue[id]["on"]}}
				l["dimming"] = map[string]any{"brightness": h.hue[id]["bri"]}
				all = append(all, l)
			}
			say(w, map[string]any{"data": all})
		case p == "device":
			var all []any
			for i, n := range names {
				all = append(all, map[string]any{"id": fmt.Sprint("d", i), "metadata": map[string]string{"name": n}})
			}
			say(w, map[string]any{"data": all})
		case p == "room":
			io.WriteString(w, `{"data":[{"metadata":{"name":"Living room"},"children":[{"rid":"d0"},{"rid":"d1"},{"rid":"d2"}]},{"metadata":{"name":"Bedroom"},"children":[{"rid":"d3"}]}]}`)
		default:
			io.WriteString(w, `{"data":[{"owner":{"rid":"d3"},"status":"connectivity_issue"}]}`)
		}
	})
	return h
}

func (h *aHouse) places() []lights.Place {
	return []lights.Place{{Kind: "hue", ID: "hue 001788fffe100491", Name: "Hue Bridge", Address: h.at[2]}, {Kind: "shelly", ID: "shelly 0a1b2c3d4e5f", Name: "Kitchen counter", Address: h.at[1]}, {Kind: "wled", ID: "wled 60019423b441", Name: "Shelf", Address: h.at[0]}}
}

func (h *aHouse) last() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.asked) == 0 {
		return ""
	}
	return h.asked[len(h.asked)-1]
}

func (h *aHouse) set(f func()) { h.mu.Lock(); f(); h.mu.Unlock() }

// quits does what the main loop does, until nothing is on its way any more
func (s *Screen) quits(t *testing.T) {
	t.Helper()
	for {
		l := &s.lamps
		busy := slices.ContainsFunc(l.all, func(h *lampHome) bool { return h.asks }) || l.seeking || l.busy != "" || l.pairs
		for _, b := range l.bulbs() {
			busy = busy || b.sends
		}
		if !busy {
			return
		}
		s.comes(t)
	}
}

func TestLights(t *testing.T) {
	h := pretendHouse(t)
	s := lockable(t)
	s.now = time.Now()
	s.recall()
	s.lamps.near = func(context.Context) []lights.Place { return h.places() }
	c, _ := newCanvas(1440, 2560, topLeft)
	up, _ := newCanvas(1440, 2560, upright)
	picture := func(name string) {
		if dir := os.Getenv("PICTURES"); dir != "" {
			s.draw(c)
			save(t, c, filepath.Join(dir, "lights-"+name+".png"))
			s.draw(up)
			save(t, up, filepath.Join(dir, "lights-"+name+"-up.png"))
			s.draw(c)
		}
	}
	has := func(what string, words ...string) string {
		t.Helper()
		p := newWords(s, c)
		for _, w := range words {
			no, not := strings.CutPrefix(w, "!")
			if strings.Contains(p, no) == not {
				t.Errorf("%s: %q in %s", what, w, p)
			}
		}
		return p
	}

	// None yet
	s.open(visit{page: "lights"})
	if s.tendLights(); s.lamps.seeking {
		t.Error("it asks before anybody wants that")
	}
	has("empty", "no company hears of it", "!Lights off")
	picture("0")
	s.press(t, c, "Look for them")
	s.tendLights()
	has("looking", "I look in the network")
	s.quits(t)
	has("found", "Hue Bridge", "Kitchen counter", "Shelf", "Add", "!Take it away")
	picture("1")

	// The one with a password
	h.set(func() { h.password = true })
	s.press(t, c, "Add Kitchen counter")
	s.quits(t)
	if v := s.at(); v.page != "words" || v.check != "password" {
		t.Fatal(v)
	}
	has("the password", "Its password", "It wants its password")
	s.typed = "secret1"
	if p := has("dots", "!secret"); !strings.Contains(p, "******") {
		t.Error(p)
	}
	s.typeKey("Done")
	s.quits(t)
	has("added", "Kitchen counter is here now, with 2 lamps and plugs", "Take it away")
	h.set(func() { h.password = false })
	s.press(t, c, "Add Shelf")
	s.quits(t)

	// The bridge
	s.press(t, c, "Add Hue Bridge")
	s.tendLights()
	has("the button", "Now press the round button")
	picture("2")
	s.quits(t)
	h.set(func() { h.pressed = true })
	s.tendLights()
	s.quits(t)
	has("paired", "Hue Bridge is here now, with 4 lamps and plugs")
	picture("3")
	s.back()

	// All of them
	s.tendLights()
	s.quits(t)
	has("the list", "Reading lamp", "Living room", "40 %", "Freezer", "no power", "Lights off", "!Shelf")
	picture("4")
	s.press(t, c, "More")
	has("the rest of it", "Shelf", "50 %", "Add or take away", "!Freezer")
	s.press(t, c, "More")
	s.press(t, c, "Reading lamp")
	if on, _ := s.lamps.bulbs()[slices.IndexFunc(s.lamps.bulbs(), func(b *bulb) bool { return b.Name == "Reading lamp" })].now(); on {
		t.Error("it does not show at once what somebody wants")
	}
	s.quits(t)
	if l := h.last(); l != `/clip/v2/resource/light/`+hueID+`0 {"on":{"on":false}}` {
		t.Error(l)
	}
	s.press(t, c, "More")
	s.press(t, c, "Shelf 80")
	s.quits(t)
	if l := h.last(); l != `/json/state {"bri":204,"on":true}` {
		t.Error(l)
	}
	has("brighter", "80 %")
	s.press(t, c, "More")
	s.press(t, c, "Freezer")
	s.quits(t)
	if !h.relays[0] {
		t.Error("the plug is off")
	}
	// Many quick touches: the last one is what comes of it
	n := len(h.asked)
	for _, l := range []string{"Floor lamp 20", "Floor lamp 40", "Floor lamp 60", "Floor lamp 100", "Floor lamp 30"} {
		s.press(t, c, l)
	}
	s.quits(t)
	if l := h.last(); l != `/clip/v2/resource/light/`+hueID+`2 {"dimming":{"brightness":30},"on":{"on":true}}` || len(h.asked)-n > 2 {
		t.Error(h.asked[n:])
	}
	// All lights off, and never what hangs on a plug
	s.press(t, c, "Lights off")
	s.quits(t)
	if !h.relays[0] || h.shelf["on"] != false || h.hue[hueID+"1"]["on"] != false || h.hue[hueID+"2"]["on"] != false {
		t.Error(h.relays, h.shelf, h.hue)
	}
	has("dark", "!Lights off", "Freezer")

	// An old look does not turn back what somebody has done since
	s.lamps.asked = time.Time{}
	s.tendLights()
	s.press(t, c, "Ceiling")
	s.quits(t)
	if b := s.lamps.home("hue 001788fffe100491").Bulbs; !b[1].is.On {
		t.Error("the old news wins")
	}

	// It is written down, with what it was called
	b, err := os.ReadFile(filepath.Join(s.root, ownLights))
	if f, _ := os.Stat(filepath.Join(s.root, ownLights)); err != nil || f.Mode().Perm() != 0o600 {
		t.Fatal(err, f)
	}
	for _, w := range []string{"secret1", "abcdefghij0123456789", "Freezer", `"print"`} {
		if !strings.Contains(string(b), w) {
			t.Error("not kept: ", w)
		}
	}
	again := &Screen{root: s.root, now: s.now, conf: s.conf}
	again.recall()
	if p := again.lamps.bulbs(); len(p) != 7 || p[0].Room != "Bedroom" || p[6].Name != "Shelf" || p[0].at == nil {
		t.Error(p)
	}
	s.lamps.asked = time.Time{}
	again.way = []visit{{page: "home"}, {page: "lights"}}
	if p := newWords(again, c); !strings.Contains(p, "Reading lamp") || strings.Contains(p, "%") || strings.Contains(p, "Lights off") {
		t.Error("before the first answer: ", p)
	}

	// Nobody answers, and then the router has given them other addresses
	h.set(func() { h.dead = true })
	s.press(t, c, "More")
	s.press(t, c, "Shelf")
	s.quits(t)
	has("one that is gone", "no answer")
	s.press(t, c, "More")
	s.lamps.asked = time.Time{}
	s.lamps.sought = time.Now()
	s.tendLights()
	s.quits(t)
	has("all gone", "no answer", "!Lights off")
	picture("5")
	s.press(t, c, "More")
	has("all gone, below", "it does not answer", "Kitchen counter")
	s.press(t, c, "More")
	h.set(func() { h.dead = false })
	for _, o := range s.lamps.all {
		o.Address = "127.0.0.1:1"
	}
	s.lamps.sought = time.Time{}
	s.tendLights()
	s.quits(t)
	s.tendLights()
	s.quits(t)
	has("found again", "!no answer", "Reading lamp")
	s.press(t, c, "More")

	// Take one away
	s.press(t, c, "Add or take away")
	s.tendLights()
	s.quits(t)
	s.press(t, c, "Take it away Shelf")
	has("sure", "Yes, take it away")
	s.press(t, c, "Yes, take it away Shelf")
	if b, _ := os.ReadFile(filepath.Join(s.root, ownLights)); len(s.lamps.all) != 2 || strings.Contains(string(b), "Shelf") {
		t.Error(string(b))
	}

	// By its address
	for typed, says := range map[string]string{"8.8.8.8": "an address of this house", "example.org": "an address of this house", h.at[0]: "Shelf is here now", "127.0.0.1:1": "it does not answer"} {
		s.press(t, c, "Type an address")
		s.typed = typed
		s.typeKey("Done")
		s.quits(t)
		has(typed, says)
	}
	s.press(t, c, "Type an address")
	s.typeKey("Done")
	has("nothing typed", "Your lamps")

	// The bridge is asked no more when somebody goes away
	s.removeLamps("hue 001788fffe100491")
	h.set(func() { h.pressed = false })
	s.addLamps(h.places()[0])
	s.back()
	if s.tendLights(); s.lamps.pairs {
		t.Error("it goes on asking the bridge")
	}
}

func TestLightOffers(t *testing.T) {
	h := pretendHouse(t)
	h.pressed = true
	s := lockable(t)
	s.now = time.Now()
	s.recall()
	find := func(do string) *act {
		for _, a := range s.can() {
			if a.do == do {
				return &a
			}
		}
		return nil
	}
	if find("lights") == nil || find("lights off") != nil {
		t.Error("without a lamp")
	}
	for _, p := range h.places() {
		if p.Kind == "hue" {
			p, _ = lights.Pair(t.Context(), p)
		}
		all, err := p.Lamps(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s.keepLamps(p, all, nil)
	}
	text, do := named("It is dark there.\nDO switch on Floor lamp", s.can())
	if text != "It is dark there." || !slices.Equal(do, []string{"switch on Floor lamp"}) {
		t.Fatal(text, do)
	}
	if h.last() != `/api {"devicetype":"bytesos#device","generateclientkey":true}` {
		t.Error("something was switched before anybody pressed: ", h.last())
	}
	find("switch on Floor lamp").run(s)
	s.quits(t)
	if h.hue[hueID+"2"]["on"] != true || s.at().page != "lights" {
		t.Error("it stays dark")
	}
	h.relays[0] = true
	find("lights off").run(s)
	s.quits(t)
	if !h.relays[0] || h.hue[hueID+"0"]["on"] != false || h.shelf["on"] != false {
		t.Error(h.relays, h.hue, h.shelf)
	}
	if w := inWords(s.can()); !strings.Contains(w["switch off NAME"], "Freezer") || !strings.Contains(w["switch on NAME"], "Shelf") {
		t.Error(w)
	}
}

// What the lamps of a pretended house look like after they were added
func allAdded(t *testing.T, h *aHouse) (*Screen, *canvas) {
	h.pressed = true
	s := lockable(t)
	s.now = time.Now()
	s.recall()
	s.lamps.near = func(context.Context) []lights.Place { return nil }
	for _, p := range h.places() {
		if p.Kind == "hue" {
			p, _ = lights.Pair(t.Context(), p)
		}
		all, err := p.Lamps(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s.keepLamps(p, all, nil)
	}
	c, _ := newCanvas(1440, 2560, topLeft)
	s.open(visit{page: "lights"})
	return s, c
}

// The router gives the address of the shelf light to a plug with a freezer
func TestLightsMoved(t *testing.T) {
	h := pretendHouse(t)
	s, _ := allAdded(t, h)
	freezer := `{"Status":{"FriendlyName":["Freezer"]},"StatusNET":{"Mac":"00:00:00:00:00:99"},"StatusSTS":{"POWER":"ON"}}`
	var mu sync.Mutex
	var asked []string
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if asked = append(asked, r.Method+" "+r.URL.RequestURI()); r.URL.Path == "/cm" {
			io.WriteString(w, freezer)
			return
		}
		w.WriteHeader(404)
	}))
	defer other.Close()
	was := s.lamps.home("wled 60019423b441")
	right := was.Address
	was.Address, was.seen = other.Listener.Addr().String(), time.Time{}
	s.darkness()
	s.quits(t)
	mu.Lock()
	for _, a := range asked {
		if strings.HasPrefix(a, "POST") || strings.Contains(a, "ower") {
			t.Error("the freezer heard ", a)
		}
	}
	mu.Unlock()
	if was.why != lights.ErrOther.Error() || !was.lost() {
		t.Error(was.why)
	}
	// And then it looks for the right one, and finds it
	s.lamps.near = func(context.Context) []lights.Place { return h.places() }
	s.lamps.sought, s.lamps.asked = time.Time{}, time.Now()
	s.tendLights()
	s.quits(t)
	if was.Address != right || was.why != "" {
		t.Error(was.Address, was.why)
	}
	h.set(func() { h.shelf["on"] = false })
	s.setBulb(was.Bulbs[0], true, 0)
	s.quits(t)
	if h.set(func() {}); h.shelf["on"] != true {
		t.Error("it is not switched at its new address")
	}
}

// Nothing moves under a finger, and two lamps with one name stay two
func TestLightsOrder(t *testing.T) {
	h := pretendHouse(t)
	s, c := allAdded(t, h)
	where := func(name string) rect {
		s.draw(c)
		for _, p := range s.places {
			if p.say == name {
				return p.rect
			}
		}
		t.Fatal("no ", name)
		return rect{}
	}
	was := where("Floor lamp")
	s.calm = time.Time{}
	s.lamps.home("shelly 0a1b2c3d4e5f").why = lights.ErrAway.Error()
	if is := where("Floor lamp"); is != was || !s.calm.IsZero() {
		t.Error("it moves when another one falls silent: ", was, is)
	}
	s.lamps.all[0].Bulbs[1].Name = "Zebra lamp"
	if s.draw(c); time.Until(s.calm) < 100*time.Millisecond {
		t.Error("another order, and a finger that was on its way counts")
	}

	two := []*bulb{{ID: "POWER", Name: "Tasmota", at: &lampHome{Place: lights.Place{Name: "Tasmota", Address: "10.0.0.7"}}}, {ID: "POWER", Name: "tasmota", at: &lampHome{Place: lights.Place{Name: "Tasmota", Address: "10.0.0.8"}}},
		{ID: "1", Name: "Ceiling", Room: "Hall", at: &lampHome{}}, {ID: "2", Name: "Ceiling", Room: "Attic", at: &lampHome{}}, {ID: "3", Name: "Desk", at: &lampHome{}},
		{ID: "4", Name: "Ceiling (Attic)", at: &lampHome{}}}
	if got := labels(two); !slices.Equal(got, []string{"Tasmota (10.0.0.7, POWER)", "tasmota (10.0.0.8, POWER)", "Ceiling (Hall)", "", "Desk", ""}) {
		t.Errorf("%q", got)
	}
	// An offer about lamps is gone as soon as others are here
	s.offers = []string{"switch on Floor lamp", "news"}
	s.removeLamps("wled 60019423b441")
	if !slices.Equal(s.offers, []string{"news"}) {
		t.Error(s.offers)
	}
}

// One that hangs holds up nobody else, and nothing is switched long after the touch
func TestLightsSlow(t *testing.T) {
	h := pretendHouse(t)
	s, _ := allAdded(t, h)
	free := make(chan bool)
	var once sync.Once
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-free }))
	defer slow.Close()
	defer once.Do(func() { close(free) })
	bad := s.lamps.home("wled 60019423b441")
	bad.Address = slow.Listener.Addr().String()
	s.lamps.asked = time.Time{}
	s.tendLights()
	for began := time.Now(); slices.ContainsFunc(s.lamps.all, func(o *lampHome) bool { return o != bad && o.asks }); s.comes(t) {
		if time.Since(began) > 3*time.Second {
			t.Fatal("the others wait for the slow one")
		}
	}
	if !bad.asks || !s.lamps.all[0].Bulbs[0].known {
		t.Error("nothing is known about the others")
	}
	bad.line.silent = time.Now().Add(time.Minute) // the one before this has waited in vain
	began := time.Now()
	s.setBulb(bad.Bulbs[0], false, 0)
	for bad.Bulbs[0].sends {
		s.comes(t)
	}
	if time.Since(began) > time.Second || bad.Bulbs[0].bad != lights.ErrAway.Error() {
		t.Error(time.Since(began), bad.Bulbs[0].bad)
	}
	once.Do(func() { close(free) })
	s.quits(t)
}

// A file that cannot be read just now is not written over, and a damaged one is put aside
func TestLightsFile(t *testing.T) {
	h := pretendHouse(t)
	s, _ := allAdded(t, h)
	name := filepath.Join(s.root, ownLights)
	before, _ := os.ReadFile(name)
	os.Chmod(name, 0)
	again := &Screen{root: s.root, now: s.now, conf: s.conf}
	again.recall()
	if again.lamps.read {
		t.Skip("this user may read everything")
	}
	again.keepLamps(lights.Place{Kind: "wled", ID: "wled 5", Name: "New", Address: "10.0.0.5"}, []lights.Lamp{{ID: "all", Name: "New"}}, nil)
	os.Chmod(name, 0o600)
	if b, _ := os.ReadFile(name); string(b) != string(before) || !again.lamps.lost {
		t.Error("the old list is gone")
	}
	again.writeLights() // now it can, and both are in it
	if b, _ := os.ReadFile(name); !strings.Contains(string(b), "Reading lamp") || !strings.Contains(string(b), `"wled 5"`) {
		t.Error(string(b))
	}
	os.WriteFile(name, []byte(`[{"kind":7}]`), 0o600)
	again = &Screen{root: s.root, now: s.now, conf: s.conf}
	if again.recall(); !again.lamps.read || len(again.lamps.all) != 0 {
		t.Error("damaged")
	}
	if b, _ := os.ReadFile(name + ".damaged"); string(b) != `[{"kind":7}]` {
		t.Error("the damaged one is gone")
	}
}
