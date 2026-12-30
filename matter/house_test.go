// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"bytesos/matter/mdns"
)

func newHouse(t testing.TB, f *Fabric, devices ...*lamp) *Controller {
	t.Helper()
	if f == nil {
		var err error
		if f, err = NewFabric(); err != nil {
			t.Fatal(err)
		}
	}
	c, err := open(f, "127.0.0.1:0", mdns.Client{Ask: announce(devices...), Near: func(a netip.Addr) bool { return a.IsLoopback() }})
	if err != nil {
		t.Fatal(err)
	}
	c.look = 700 * time.Millisecond
	c.link.reply = 700 * time.Millisecond
	t.Cleanup(c.Close)
	return c
}

func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(Reason(err))
	}
}

func wants(t testing.TB, err, want error) {
	t.Helper()
	if !errors.Is(err, want) || err.Error() != want.Error() {
		t.Fatalf("got %q, want %q", Reason(err), want)
	}
}

// asBefore checks that a device which did not join is not left half joined.
func (d *lamp) asBefore(t testing.TB) {
	t.Helper()
	d.change(func() {
		if len(d.members) != 1 || d.failSafe || d.root != nil || !d.sharing {
			t.Errorf("the lamp is not as it was: %d members, fail-safe %v", len(d.members), d.failSafe)
		}
	})
}

func TestJoinAndSwitch(t *testing.T) {
	for name, trouble := range map[string]func(*lamp){
		"good network": func(*lamp) {},
		"loses":        func(d *lamp) { d.lossy = true },
		"repeats":      func(d *lamp) { d.twice = true },
		"both":         func(d *lamp) { d.lossy, d.twice, d.pieces = true, true, true },
	} {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			d := newLamp(t)
			trouble(d)
			f, err := NewFabric()
			must(t, err)
			c := newHouse(t, f, d)
			dev, err := c.Join(ctx, lampCode)
			must(t, err)
			if dev.Name != "Glow One" || dev.Maker != "Lamp Works" || dev.VendorID != 0xfff2 || dev.MakerChecked || len(dev.MakerCertificates) != 2 {
				t.Errorf("%q %q %#x", dev.Name, dev.Maker, dev.VendorID)
			}
			lights, err := c.Lights(ctx, dev)
			must(t, err)
			if len(lights) != 1 || lights[0].Name != "Glow One" || lights[0].On || !lights[0].Dims || lights[0].Percent != 100 {
				t.Fatalf("%+v", lights)
			}
			l := lights[0]
			must(t, c.Switch(ctx, l, true))
			l, err = c.State(ctx, l)
			must(t, err)
			if !l.On {
				t.Error("it is not on")
			}
			must(t, c.Dim(ctx, l, 40))
			l, err = c.State(ctx, l)
			must(t, err)
			if !l.On || l.Percent != 40 {
				t.Errorf("%+v", l)
			}
			must(t, c.Dim(ctx, l, 0))
			must(t, c.Toggle(ctx, l))
			l, err = c.State(ctx, l)
			must(t, err)
			if !l.On || d.count("6/2") != 1 {
				t.Errorf("%+v after %d times", l, d.count("6/2"))
			}

			// The next day, with everything from the disk.
			c.Close()
			stored, err := json.Marshal([]any{f, dev, l})
			must(t, err)
			var again struct {
				f   Fabric
				dev Device
				l   Light
			}
			must(t, json.Unmarshal(stored, &[]any{&again.f, &again.dev, &again.l}))
			c = newHouse(t, &again.f, d)
			must(t, c.Switch(ctx, again.l, false))
			d.change(func() {
				if d.parts[0].on {
					t.Error("it is still on")
				}
			})
			must(t, c.Leave(ctx, again.dev))
			d.change(func() {
				if len(d.members) != 1 || d.members[0].name != "first app" {
					t.Error("the wrong app was removed")
				}
			})
			wants(t, c.Switch(ctx, again.l, true), ErrNoAnswer)
		})
	}
}

func TestBridge(t *testing.T) {
	d := newLamp(t,
		&lampLight{endpoint: 3, name: "Kitchen", kind: 0x0101, on: true, level: 127},
		&lampLight{endpoint: 4, name: "Hall", kind: 0x0100},
		&lampLight{endpoint: 9, name: "Garden", kind: 0x010a, lost: true})
	d.pieces = true
	c := newHouse(t, nil, d)
	dev, err := c.Join(t.Context(), lampCode)
	must(t, err)
	lights, err := c.Lights(t.Context(), dev)
	must(t, err)
	want := []Light{
		{Node: dev.Node, Endpoint: 3, Name: "Kitchen", On: true, Dims: true, Percent: 50, Reachable: true, Min: 1, Max: 254},
		{Node: dev.Node, Endpoint: 4, Name: "Hall", Reachable: true, Min: 1, Max: 254},
		{Node: dev.Node, Endpoint: 9, Name: "Garden", Plug: true, Min: 1, Max: 254},
	}
	if !slices.Equal(lights, want) {
		t.Fatalf("%+v", lights)
	}
	// All at once, from several callers.
	var wait sync.WaitGroup
	for i, l := range lights[:2] {
		wait.Go(func() {
			if err := c.Switch(t.Context(), l, i == 1); err != nil {
				t.Error(Reason(err))
			}
		})
	}
	wait.Wait()
	wants(t, c.Switch(t.Context(), lights[2], true), ErrRefused)
	d.change(func() {
		if d.parts[0].on || !d.parts[1].on || d.parts[2].on {
			t.Error("wrong lamps were switched")
		}
	})
}

func TestNamesOfParts(t *testing.T) {
	number := func(n uint64) element { return element{tag: noTag, kind: kindUint, num: n} }
	list := func(kids ...element) element { return element{kind: kindArray, kids: kids} }
	kind := func(n uint64) element {
		k := number(n)
		k.tag = 0
		return list(element{tag: noTag, kind: kindStruct, kids: []element{k}})
	}
	text := func(s string) element { return element{kind: kindText, data: []byte(s)} }
	off := element{kind: kindBool}
	// A bridged thing with two lamps in it, and a power strip without names.
	values := []value{
		{path{0, clusterDescriptor, attrParts}, list(number(1), number(2), number(3), number(4), number(7), number(8))},
		{path{2, clusterDescriptor, attrParts}, list(number(3), number(4))},
		{path{2, clusterBridged, attrLabel}, text("Mirror")},
		{path{3, clusterDescriptor, attrTypes}, kind(0x0100)}, {path{3, clusterOnOff, attrOnOff}, off},
		{path{4, clusterDescriptor, attrTypes}, kind(0x0100)}, {path{4, clusterOnOff, attrOnOff}, off},
		{path{8, clusterDescriptor, attrTypes}, kind(0x010a)}, {path{8, clusterOnOff, attrOnOff}, off},
		{path{7, clusterDescriptor, attrTypes}, kind(0x010a)}, {path{7, clusterOnOff, attrOnOff}, off},
		{path{9, clusterDescriptor, attrTypes}, kind(0x0103)}, // a switch that only sends
	}
	var names []string
	for _, l := range lightsOf(Device{Name: "Strip"}, values) {
		names = append(names, l.Name)
	}
	if got := strings.Join(names, ", "); got != "Mirror 1, Mirror 2, Strip 1, Strip 2" {
		t.Error(got)
	}
}

func TestWrongCode(t *testing.T) {
	d := newLamp(t)
	c := newHouse(t, nil, d)
	d.change(func() { d.passcode, d.w0 = 1, new(big.Int).Add(d.w0, big.NewInt(1)) })
	_, err := c.Join(t.Context(), lampCode)
	wants(t, err, ErrCode)
	d.asBefore(t)
	_, err = c.Join(t.Context(), "34970112333")
	wants(t, err, ErrCode)
	if n := len(d.done); n != 0 {
		t.Error("the lamp was told something:", d.done)
	}
}

// Two devices with the same hint: only one knows the passcode.
func TestSameHint(t *testing.T) {
	other, d := newLamp(t), newLamp(t)
	other.w0 = big.NewInt(5)
	for _, order := range [][]*lamp{{other, d}, {d, other}} {
		c := newHouse(t, nil, order...)
		d.change(func() { d.sharing = true })
		_, err := c.Join(t.Context(), lampCode)
		must(t, err)
	}
	other.asBefore(t)
}

func TestNobodyThere(t *testing.T) {
	d := newLamp(t)
	d.sharing = false
	c := newHouse(t, nil, d)
	_, err := c.Join(t.Context(), lampCode)
	wants(t, err, ErrNotFound)
	c.find.Ask = func(context.Context, <-chan []byte, func([]byte, string)) error { return errors.New("cable is out") }
	_, err = c.Join(t.Context(), lampCode)
	wants(t, err, ErrNetwork)
	_, err = c.Lights(t.Context(), Device{Node: 5})
	wants(t, err, ErrNoAnswer)
}

func TestStopsInTheMiddle(t *testing.T) {
	// The lamp says nothing any more, from this command on.
	for _, at := range []string{"30/0", "3e/2", "3e/4", "3e/b", "3e/6", "30/4"} {
		t.Run("silent at "+strings.ReplaceAll(at, "/", "-"), func(t *testing.T) {
			d := newLamp(t)
			d.silentAt = at
			c := newHouse(t, nil, d)
			_, err := c.Join(t.Context(), lampCode)
			wants(t, err, ErrNoAnswer)
			if len(c.lines) != 0 || len(c.link.sessions) != 0 || len(c.link.starting) != 0 {
				t.Error("something of the attempt is left")
			}
		})
	}
	// It still listens, so this side can and must take everything back.
	for name, test := range map[string]struct {
		trouble func(*lamp)
		want    error
	}{
		"no CASE":         {func(d *lamp) { d.noCase = true }, ErrNoAnswer},
		"full":            {func(d *lamp) { d.full = true }, ErrFull},
		"wrong signature": {func(d *lamp) { d.wrongSign = true }, ErrTrust},
		"wrong maker key": {func(d *lamp) { d.makerCert = newLamp(d.t).makerCert }, ErrTrust},
	} {
		t.Run(name, func(t *testing.T) {
			d := newLamp(t)
			test.trouble(d)
			c := newHouse(t, nil, d)
			_, err := c.Join(t.Context(), lampCode)
			wants(t, err, test.want)
			d.asBefore(t)
		})
	}
	t.Run("busy", func(t *testing.T) {
		d := newLamp(t)
		d.busy = true
		_, err := newHouse(t, nil, d).Join(t.Context(), lampCode)
		wants(t, err, ErrBusy)
		d.asBefore(t)
	})
	t.Run("caller gives up", func(t *testing.T) {
		d := newLamp(t)
		d.noCase = true
		ctx, cancel := context.WithTimeout(t.Context(), 400*time.Millisecond)
		defer cancel()
		_, err := newHouse(t, nil, d).Join(ctx, lampCode)
		wants(t, err, ErrStopped)
		d.asBefore(t)
	})
}

// The lamp completes the membership, but its answer never comes.
func TestLostLastAnswer(t *testing.T) {
	d := newLamp(t)
	d.noAnswer["30/4"] = true
	c := newHouse(t, nil, d)
	dev, err := c.Join(t.Context(), lampCode)
	must(t, err)
	_, err = c.Lights(t.Context(), dev)
	must(t, err)
}

func TestTwice(t *testing.T) {
	d := newLamp(t)
	c := newHouse(t, nil, d)
	dev, err := c.Join(t.Context(), lampCode)
	must(t, err)
	d.change(func() { d.sharing = true })
	again, err := c.Join(t.Context(), lampCode)
	must(t, err)
	d.change(func() {
		if again.Node != dev.Node || len(d.members) != 2 || d.failSafe || d.root != nil {
			t.Errorf("node %x became %x, %d members, fail-safe %v", dev.Node, again.Node, len(d.members), d.failSafe)
		}
	})
	_, err = c.Lights(t.Context(), dev)
	must(t, err)
	if n := len(c.link.sessions); n != 1 {
		t.Error(n, "sessions with one lamp")
	}
}

func TestPowerCut(t *testing.T) {
	d := newLamp(t)
	c := newHouse(t, nil, d)
	dev, err := c.Join(t.Context(), lampCode)
	must(t, err)
	lights, err := c.Lights(t.Context(), dev)
	must(t, err)
	d.cut()
	must(t, c.Switch(t.Context(), lights[0], true))
	d.cut()
	must(t, c.Toggle(t.Context(), lights[0]))
	d.change(func() {
		if d.parts[0].on {
			t.Error("toggle did not turn it off")
		}
	})
	if d.count("6/2") != 1 {
		t.Error("toggled more than once")
	}
	// A command whose answer is lost is not given again.
	d.change(func() { d.noAnswer["6/2"] = true })
	wants(t, c.Toggle(t.Context(), lights[0]), ErrNoAnswer)
	if d.count("6/2") != 2 {
		t.Error("toggled more than once")
	}
	// The other app has thrown this controller out.
	d.change(func() { clear(d.sessions); d.members[1].fabric++ })
	wants(t, c.Switch(t.Context(), lights[0], true), ErrForgotten)
	d.change(func() { d.members[1].fabric--; d.silent = true })
	wants(t, c.Switch(t.Context(), lights[0], true), ErrNoAnswer)
}

// Somebody else in the network takes the name of the lamp. It even knows the
// group key, as every member does, but it has only its own certificate.
func TestImpostor(t *testing.T) {
	d := newLamp(t)
	c := newHouse(t, nil, d)
	first, err := c.Join(t.Context(), lampCode)
	must(t, err)
	d.change(func() { d.sharing = true })
	other := newLamp(t)
	c.find.Ask = announce(other)
	second, err := c.Join(t.Context(), lampCode)
	must(t, err)
	if first.Node == second.Node {
		t.Fatal("same number twice")
	}
	c.find.Ask = announce(d)
	d.change(func() { clear(d.sessions); d.impostor = other.members[1] })
	_, err = c.Lights(t.Context(), first)
	wants(t, err, ErrTrust)

	// A certificate from another household.
	stranger := newLamp(t)
	_, err = newHouse(t, nil, stranger).Join(t.Context(), lampCode)
	must(t, err)
	d.change(func() { d.impostor = stranger.members[1] })
	_, err = c.Lights(t.Context(), first)
	wants(t, err, ErrTrust)
}

// The device side of the pretended lamp against a recorded pairing between
// public implementations: PasePairingTest.ts of matter.js.
func TestLampPase(t *testing.T) {
	w0 := number(t, "501f85a83d1da77983ff6f0c1f742d6d98f6d0ab0ba740a38032200099c8981f")
	l, err := readPoint(unhex(t, "0463e7f225296bcd9b100e605d636a3d2c84524665cbd9b8b75e737d04bca1241486b37bdba74284de76f2db9df271d2c5bda21b8e26bc0943dcbf0542665c3aa8"))
	must(t, err)
	x, err := readPoint(unhex(t, "04db4f7c7f4dbf478440753d578825da01ae177c89dad6637f9c91ef86880e8d67571b2fdc0e0564985cd6b2cbbee82ab5655b0fbae7254ff4b13f88a30076612c"))
	must(t, err)
	seen := hashOf([]byte(paseContext),
		unhex(t, "15300120913cc0622eca85f8d4c132c89663c5d7afa780667be930e5c11bec865479c6172502e68b240300280418"),
		unhex(t, "15300120913cc0622eca85f8d4c132c89663c5d7afa780667be930e5c11bec865479c6173002205682c0732b37c045ebeb416904c187a58b5341088e0172123becfb855f94a72c2503844235042501e8033002202bb41e9d75f30c2e6b2f059410c56965717cc2bf14ed6c73a169435326a896521818"))
	share, _, _, proof := lampSpake(t, seen, number(t, "fee695b4972a4f620951010c87390d3fe1313efce399fbc2c9c7cdc04d22b4c6"), w0, l, x)
	same(t, "share of the device", share.bytes(), "04cd3a2937c598cfd46e197e786e4194e65164ed1a0bf23f224947b4f4c140f72b4742792b86ae6c427ae9d4a6d345cd6e1f9ae0f950d5399d38c8031d7975ca82")
	same(t, "proof of the device", proof, "52b9b5cb79dafd150b8729102ede22795d0f522ad884d29452818d8c54ca7508")
}
