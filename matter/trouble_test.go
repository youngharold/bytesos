// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/netip"
	"testing"
	"time"
)

// Days in the life of a lamp that has joined: it loses its power, is thrown out
// of a household, or shares the network with something hostile.

func joined(t testing.TB, d *lamp) (*Controller, Device, Light) {
	t.Helper()
	c := newHouse(t, nil, d)
	dev, err := c.Join(t.Context(), lampCode)
	must(t, err)
	lights, err := c.Lights(t.Context(), dev)
	must(t, err)
	return c, dev, lights[0]
}

func within(t testing.TB, d time.Duration) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), d)
	t.Cleanup(cancel)
	return ctx
}

// cut takes the power of the lamp away for a moment: it forgets its sessions
// and, as real ones do, says nothing about it.
func (d *lamp) cut() { d.change(func() { clear(d.sessions); d.silent = false; d.cuts++ }) }

// rest lets the last word of the lamp be a minute ago.
func (c *Controller) rest(node uint64) {
	c.link.mu.Lock()
	defer c.link.mu.Unlock()
	for _, s := range c.link.sessions {
		if s != nil && s.peerNode == node {
			s.heard = time.Now().Add(-time.Minute)
		}
	}
}

// A caller with a screen waits 8 seconds. That must do, also for a lamp that
// says it listens only every 5 seconds.
func TestSwitchAfterPowerCut(t *testing.T) {
	for _, idle := range []int{500, 800, 5000} {
		t.Run(fmt.Sprint(idle, " ms"), func(t *testing.T) {
			t.Parallel()
			d := newLamp(t)
			d.idle = idle
			c, dev, l := joined(t, d)
			d.cut()
			c.rest(dev.Node)
			must(t, c.Switch(within(t, 8*time.Second), l, true))
			d.change(func() {
				if !d.parts[0].on {
					t.Error("it is not on")
				}
			})
		})
	}
}

// Whatever ends a question that nobody has heard, the next one must not go into
// the same dead session.
func TestDeadSession(t *testing.T) {
	t.Run("time runs out", func(t *testing.T) {
		d := newLamp(t)
		d.idle = 800
		c, dev, l := joined(t, d)
		d.change(func() { d.silent = true })
		c.rest(dev.Node)
		wants(t, c.Switch(within(t, 300*time.Millisecond), l, true), ErrStopped)
		d.cut()
		must(t, c.Switch(within(t, 2*time.Second), l, true)) // too short for doubt
	})
	t.Run("sending fails", func(t *testing.T) {
		d := newLamp(t)
		c, _, l := joined(t, d)
		c.link.mu.Lock()
		for _, s := range c.link.sessions {
			// The socket of this test has no IPv6.
			s.to = []netip.AddrPort{netip.MustParseAddrPort("[::1]:9")}
		}
		c.link.mu.Unlock()
		must(t, c.Switch(t.Context(), l, true))
	})
	t.Run("somebody else waits", func(t *testing.T) {
		d := newLamp(t)
		c, _, l := joined(t, d)
		d.change(func() { d.silent, d.idle = true, 1000 })
		other := make(chan error)
		go func() { other <- c.Switch(within(t, 2*time.Second), l, true) }()
		time.Sleep(700 * time.Millisecond) // it looks for a new way by now
		begin := time.Now()
		if err := c.Switch(within(t, 100*time.Millisecond), l, true); err == nil || time.Since(begin) > 500*time.Millisecond {
			t.Error(err, "after", time.Since(begin))
		}
		if <-other == nil {
			t.Error("the lamp was silent")
		}
	})
	t.Run("toggle", func(t *testing.T) {
		d := newLamp(t)
		c, dev, l := joined(t, d)
		d.change(func() { d.muteAt = "6/2" })
		if err := c.Toggle(within(t, 5*time.Second), l); err == nil {
			t.Error("nobody has confirmed this")
		}
		d.change(func() { d.muteAt = "" })
		d.cut()
		c.rest(dev.Node)
		light, err := c.State(within(t, 2*time.Second), l)
		must(t, err)
		if !light.On || d.count("6/2") != 1 {
			t.Errorf("on %v after %d times", light.On, d.count("6/2"))
		}
	})
}

// Whoever has recorded a packet can send it again from anywhere.
func TestReplayedPacket(t *testing.T) {
	d := newLamp(t)
	c, dev, l := joined(t, d)
	c.rest(dev.Node)
	var old []byte
	d.change(func() { old = d.last }) // the answer with the lights, which has arrived
	s := c.lines[dev.Node].s
	now := func() (netip.AddrPort, time.Time) {
		c.link.mu.Lock()
		defer c.link.mu.Unlock()
		return s.to[0], s.heard
	}
	to, heard := now()
	c.link.receive(old, netip.MustParseAddrPort("127.0.0.1:9"))
	if there, when := now(); there != to || when != heard {
		t.Error("an old packet has moved the session to", there)
	}
	must(t, c.Switch(within(t, 2*time.Second), l, true))
}

// The lamp was removed in another app. It no longer announces itself to us.
func TestThrownOut(t *testing.T) {
	d := newLamp(t)
	c, dev, l := joined(t, d)
	d.change(func() { d.end(d.members[1]); d.members = d.members[:1] })
	wants(t, c.Switch(within(t, 8*time.Second), l, true), ErrForgotten)
	wants(t, c.Leave(within(t, 8*time.Second), dev), ErrForgotten)
	d.change(func() { d.sharing = true })
	_, err := c.Join(t.Context(), lampCode)
	must(t, err)
}

// The last step of joining is done, but this side does not learn it.
func TestLateLastStep(t *testing.T) {
	t.Run("and the lamp hears us", func(t *testing.T) {
		d := newLamp(t)
		ctx, cancel := context.WithCancel(t.Context())
		d.at, d.noAnswer = map[string]func(){"30/4": cancel}, map[string]bool{"30/4": true}
		_, err := newHouse(t, nil, d).Join(ctx, lampCode)
		wants(t, err, ErrStopped)
		d.change(func() {
			if len(d.members) != 1 || d.failSafe {
				t.Errorf("%d members, fail-safe %v", len(d.members), d.failSafe)
			}
		})
	})
	t.Run("and the lamp is without power", func(t *testing.T) {
		d := newLamp(t)
		d.muteAt = "30/4"
		c := newHouse(t, nil, d)
		if _, err := c.Join(within(t, 5*time.Second), lampCode); err == nil {
			t.Error("nobody has confirmed this")
		}
		d.cut()
		var node uint64
		d.change(func() {
			if len(d.members) != 2 {
				t.Fatal("the lamp should have kept it")
			}
			node, d.muteAt, d.sharing = d.members[1].node, "", true
		})
		dev, err := c.Join(t.Context(), lampCode)
		must(t, err)
		if dev.Node != node || dev.Name != "Glow One" {
			t.Errorf("%x, but the lamp knows %x", dev.Node, node)
		}
		lights, err := c.Lights(t.Context(), dev)
		must(t, err)
		must(t, c.Switch(t.Context(), lights[0], true))
		must(t, c.Leave(t.Context(), dev))
		d.change(func() {
			if len(d.members) != 1 {
				t.Error("it is still a member")
			}
		})
	})
}

// A device with a right code says that it is already a member, under the number of
// another lamp of ours. Then that lamp would get the name of this one.
func TestStolenNumber(t *testing.T) {
	good := newLamp(t)
	c, dev, l := joined(t, good)
	bad := newLamp(t)
	bad.members = append(bad.members, good.members[1])
	c.find.Ask = announce(bad, good)
	bad.change(func() {
		bad.members[1] = &lampMember{index: 2, root: bad.members[1].root, fabric: bad.members[1].fabric, node: dev.Node}
	})
	_, err := c.Join(t.Context(), lampCode)
	wants(t, err, ErrTrust)
	must(t, c.Switch(t.Context(), l, true))
	bad.change(func() {
		if bad.failSafe || len(bad.members) != 2 {
			t.Error("the attempt is not undone")
		}
	})
}

// A device with the same hint announces itself first and never answers.
func TestSilentNeighbour(t *testing.T) {
	other, d := newLamp(t), newLamp(t)
	other.silent, other.idle = true, 10000
	c := newHouse(t, nil, other, d)
	begin := time.Now()
	_, err := c.Join(within(t, 8*time.Second), lampCode)
	must(t, err)
	if used := time.Since(begin); used > 3*time.Second {
		t.Error("it took", used)
	}
	if len(c.link.starting) != 0 || len(c.link.sessions) != 1 {
		t.Error("something of the attempts is left")
	}
}

// Boilers and pumps can hang on these; nobody may take them for lamps.
func TestLoadControls(t *testing.T) {
	d := newLamp(t, &lampLight{endpoint: 1, kind: 0x010f}, &lampLight{endpoint: 2, kind: 0x0110}, &lampLight{endpoint: 3, kind: 0x0100})
	c := newHouse(t, nil, d)
	dev, err := c.Join(t.Context(), lampCode)
	must(t, err)
	lights, err := c.Lights(t.Context(), dev)
	must(t, err)
	if len(lights) != 3 || !lights[0].Plug || !lights[1].Plug || lights[2].Plug {
		t.Errorf("%+v", lights)
	}
}

// As much as fits into an answer, made to cost this side as much as possible.
func TestHostileLists(t *testing.T) {
	number := func(tag int, n uint64) element { return element{tag: tag, kind: kindUint, num: n} }
	var everybody, values = element{kind: kindArray}, []value(nil)
	for e := range 256 {
		everybody.kids = append(everybody.kids, number(noTag, uint64(e)))
	}
	lamp := element{kind: kindArray, kids: []element{{tag: noTag, kind: kindStruct, kids: []element{number(0, 0x0100)}}}}
	for e := range 256 {
		values = append(values, value{path{e, clusterDescriptor, attrTypes}, lamp}, value{path{e, clusterOnOff, attrOnOff}, element{kind: kindBool}})
	}
	for e := range maxValues - 3*256 {
		values = append(values, value{path{1000 + e, clusterDescriptor, attrParts}, everybody})
	}
	for e := range 256 {
		values = append(values, value{path{0, clusterDescriptor, attrTypes}, lamp}, value{path{e, 1, 1}, lamp})
	}
	begin := time.Now()
	lights := lightsOf(Device{Name: "x"}, values)
	if used := time.Since(begin); used > 2*time.Second {
		t.Error("it took", used)
	}
	seen := map[uint16]bool{}
	for _, l := range lights {
		if seen[l.Endpoint] {
			t.Fatal("the same endpoint twice")
		}
		seen[l.Endpoint] = true
	}
	if len(lights) != 256 {
		t.Error(len(lights), "lights")
	}
}

func TestKeyRequest(t *testing.T) {
	// The good one of TestCSR_Verify in TestChipCryptoPAL.cpp of connectedhomeip,
	// and the key that belongs to it.
	good := unhex(t, "3081ca3070020100300e310c300a060355040a0c034353523059301306072a8648ce3d020106082a8648ce3d03010703420004a3bea1f54201073c4b7585d8e298ac2ff698dbd95be07ec104d573c5b0907727001e22c7895e4d750789820f49b659d5c5157d93e6805c70890a43103deb3d4aa000300c06082a8648ce3d0403020500034800304502201d8621b4c2e1a9f3bcc87cdab4b9c68cd0e49a9cef029398277e81215d209d320221008b6b49b67d3e679eb122d36382404f49a4dc1735ac4b7abf52055868e0aad28e")
	key, err := keyOfRequest(good)
	must(t, err)
	same(t, "key", key, "04a3bea1f54201073c4b7585d8e298ac2ff698dbd95be07ec104d573c5b0907727001e22c7895e4d750789820f49b659d5c5157d93e6805c70890a43103deb3d4a")

	// The same without the field for attributes, which nothing here needs.
	own, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(t, err)
	public, err := own.PublicKey.Bytes()
	must(t, err)
	request := func(middle ...byte) []byte {
		inner := der(0x30, unhex(t, "020100"), unhex(t, "300e310c300a060355040a0c03435352"), der(0x30, derP256, der(0x03, []byte{0}, public)), middle)
		hash := sha256.Sum256(inner)
		signature, err := ecdsa.SignASN1(rand.Reader, own, hash[:])
		must(t, err)
		return der(0x30, inner, unhex(t, "300a06082a8648ce3d040302"), der(0x03, []byte{0}, signature))
	}
	for what, b := range map[string][]byte{"none": request(), "empty": request(0xa0, 0)} {
		key, err := keyOfRequest(b)
		if err != nil {
			t.Error(what, err)
			continue
		}
		same(t, what, key, hex.EncodeToString(public))
	}

	wrong := map[string][]byte{"end": append(request(), 0), "cut": good[:len(good)-1], "empty": nil}
	for name, at := range map[string]int{"key": 80, "name": 27, "signature": len(good) - 1} {
		b := append([]byte(nil), good...)
		b[at] ^= 1
		wrong[name] = b
	}
	for what, b := range wrong {
		if _, err := keyOfRequest(b); err == nil {
			t.Error("accepted with wrong", what)
		}
	}
}
