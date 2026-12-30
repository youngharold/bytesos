// SPDX-License-Identifier: GPL-2.0-only

package matter

import (
	"cmp"
	"context"
	"fmt"
	"slices"
)

const (
	clusterOnOff      = 0x0006
	clusterLevel      = 0x0008
	clusterDescriptor = 0x001d
	clusterBridged    = 0x0039

	attrOnOff     = 0x00
	attrLevel     = 0x00
	attrMinLevel  = 0x02
	attrMaxLevel  = 0x03
	attrTypes     = 0x00
	attrParts     = 0x03
	attrReachable = 0x11

	cmdOff         = 0x00
	cmdOn          = 0x01
	cmdToggle      = 0x02
	cmdMoveToLevel = 0x04 // together with on and off
)

// lightType says what a kind of endpoint is.
type lightType struct{ plug, dims bool }

var lightTypes = map[uint64]lightType{
	0x0100: {false, false}, // lamp
	0x0101: {false, true},  // lamp that dims
	0x010c: {false, true},  // lamp with warm and cold white
	0x010d: {false, true},  // lamp with colours
	0x010a: {true, false},  // plug
	0x010b: {true, true},   // plug that dims
	// Switches in the wall or at a cable. They do not say what hangs on them: it
	// can be a lamp, but also a boiler or a pump.
	0x010f: {true, false},
	0x0110: {true, true}, // the same, and it dims
}

// Light is one thing that can be switched. A bridge or a power strip has
// several.
type Light struct {
	Node      uint64 `json:"node,string"`
	Endpoint  uint16 `json:"endpoint"`
	Name      string `json:"name"`
	Plug      bool   `json:"plug"`      // a plug or a wall switch: anything can hang on it, not only a lamp
	Reachable bool   `json:"reachable"` // false: the bridge has lost it
	On        bool   `json:"on"`
	Dims      bool   `json:"dims"`
	Percent   int    `json:"percent"` // how bright, 1 to 100; kept while it is off
	Min       uint8  `json:"min"`     // the range of the device itself
	Max       uint8  `json:"max"`
}

// Lights asks a device for everything in it that can be switched, with names
// and state.
func (c *Controller) Lights(ctx context.Context, d Device) ([]Light, error) {
	var values []value
	err := c.with(ctx, d.Node, func(s *session) (err error) {
		values, err = s.read(ctx,
			path{everyEndpoint, clusterDescriptor, attrTypes},
			path{everyEndpoint, clusterDescriptor, attrParts},
			path{everyEndpoint, clusterBridged, attrLabel},
			path{everyEndpoint, clusterBridged, attrProduct},
			path{everyEndpoint, clusterBridged, attrReachable},
			path{everyEndpoint, clusterOnOff, attrOnOff},
			path{everyEndpoint, clusterLevel, attrLevel},
			path{everyEndpoint, clusterLevel, attrMinLevel},
			path{everyEndpoint, clusterLevel, attrMaxLevel},
		) // nine paths: the most that every device must understand at once
		return err
	})
	if err != nil {
		return nil, err
	}
	return lightsOf(d, values), nil
}

// maxLights keeps a device from giving this side endless work.
const maxLights = 256

func lightsOf(d Device, values []value) []Light {
	all := indexOf(values)
	above := all.namesAbove()
	lights := []Light{}
	for p, types := range all {
		if p.cluster != clusterDescriptor || p.attribute != attrTypes {
			continue
		}
		t, is := typeOf(types)
		if !is || all.get(p.endpoint, clusterOnOff, attrOnOff).kind != kindBool {
			continue
		}
		l := Light{Node: d.Node, Endpoint: uint16(p.endpoint), Plug: t.plug, Dims: t.dims, Reachable: true}
		l.Name = cmp.Or(all.name(p.endpoint), above[p.endpoint].name, d.Name)
		l.update(all)
		lights = append(lights, l)
	}
	slices.SortFunc(lights, func(a, b Light) int { return int(a.Endpoint) - int(b.Endpoint) })
	lights = lights[:min(len(lights), maxLights)]
	// A power strip has one name for all its sockets; numbers tell them apart.
	named, count := map[string]int{}, map[string]int{}
	for _, l := range lights {
		named[l.Name]++
	}
	for i, l := range lights {
		if named[l.Name] > 1 {
			count[l.Name]++
			lights[i].Name = fmt.Sprintf("%s %d", l.Name, count[l.Name])
		}
	}
	return lights
}

func typeOf(list element) (t lightType, is bool) {
	for _, k := range list.kids {
		n, _ := k.get(0).uint(1<<32 - 1)
		if found, ok := lightTypes[n]; ok {
			t.plug, t.dims, is = t.plug || found.plug, t.dims || found.dims, true
		}
	}
	return t, is
}

// index holds what was read by its place, so that a device with long lists
// cannot make this side search through them again and again.
type index map[path]element

func indexOf(values []value) index {
	all := make(index, len(values))
	for _, v := range values {
		if _, has := all[v.path]; !has {
			all[v.path] = v.data
		}
	}
	return all
}

func (all index) get(endpoint int, cluster, attribute uint32) element {
	return all[path{endpoint, cluster, attribute}]
}

// name is what a bridge calls an endpoint.
func (all index) name(endpoint int) string {
	if name := clean(all.get(endpoint, clusterBridged, attrLabel)); name != "" {
		return name
	}
	return clean(all.get(endpoint, clusterBridged, attrProduct))
}

// above is an endpoint with a name that has others as its parts.
type above struct {
	name            string
	parts, endpoint int
}

// namesAbove returns for every part the name of the endpoint above it, for lamps
// with several parts. Of all that list a part, the one with the shortest list is
// the nearest.
func (all index) namesAbove() map[int]above {
	nearest := map[int]above{}
	for p, list := range all {
		if p.cluster != clusterDescriptor || p.attribute != attrParts {
			continue
		}
		a := above{all.name(p.endpoint), len(list.kids), p.endpoint}
		if a.name == "" {
			continue
		}
		for _, k := range list.kids {
			n, ok := k.uint(0xffff)
			old, has := nearest[int(n)]
			if ok && (!has || a.parts < old.parts || a.parts == old.parts && a.endpoint < old.endpoint) {
				nearest[int(n)] = a
			}
		}
	}
	return nearest
}

// update takes the state from what was read.
func (l *Light) update(all index) {
	get := func(cluster, attribute uint32) element { return all.get(int(l.Endpoint), cluster, attribute) }
	l.On = get(clusterOnOff, attrOnOff).isTrue()
	if r := get(clusterBridged, attrReachable); r.kind == kindBool {
		l.Reachable = r.isTrue()
	}
	l.Min, l.Max = 1, 254
	if n, ok := get(clusterLevel, attrMinLevel).uint(254); ok {
		l.Min = uint8(n)
	}
	if n, ok := get(clusterLevel, attrMaxLevel).uint(254); ok && uint8(n) > l.Min {
		l.Max = uint8(n)
	}
	level := get(clusterLevel, attrLevel)
	if level.kind == kindNone {
		l.Dims = false
	}
	if n, ok := level.uint(254); ok && l.Dims {
		l.Percent = max(1, int(n*100+127)/254)
	}
}

// State returns the light as it is now.
func (c *Controller) State(ctx context.Context, l Light) (Light, error) {
	err := c.with(ctx, l.Node, func(s *session) error { return s.state(ctx, &l) })
	return l, err
}

func (s *session) state(ctx context.Context, l *Light) error {
	at := int(l.Endpoint)
	values, err := s.read(ctx,
		path{at, clusterOnOff, attrOnOff}, path{at, clusterBridged, attrReachable}, path{at, clusterLevel, attrLevel},
		path{at, clusterLevel, attrMinLevel}, path{at, clusterLevel, attrMaxLevel})
	if err != nil {
		return err
	}
	all := indexOf(values)
	if all.get(at, clusterOnOff, attrOnOff).kind != kindBool {
		return because(ErrRefused, errMessage)
	}
	l.update(all)
	return nil
}

// Switch turns a light on or off.
func (c *Controller) Switch(ctx context.Context, l Light, on bool) error {
	command := uint32(cmdOff)
	if on {
		command = cmdOn
	}
	return c.with(ctx, l.Node, func(s *session) error {
		_, err := s.invoke(ctx, l.Endpoint, clusterOnOff, command, nil)
		return err
	})
}

// Toggle turns a light on if it is off, and off if it is on. It reads the state
// first, so that the session is surely alive: this command must not go out
// twice.
func (c *Controller) Toggle(ctx context.Context, l Light) error {
	var alive *session
	if err := c.with(ctx, l.Node, func(s *session) error {
		alive = s
		return s.state(ctx, &l)
	}); err != nil {
		return err
	}
	_, err := alive.invoke(ctx, l.Endpoint, clusterOnOff, cmdToggle, nil)
	if lost(err) {
		alive.close()
	}
	return err
}

// Dim makes a light so bright, in percent. 0 turns it off, everything else
// turns it on.
func (c *Controller) Dim(ctx context.Context, l Light, percent int) error {
	if percent <= 0 {
		return c.Switch(ctx, l, false)
	}
	return c.with(ctx, l.Node, func(s *session) error {
		_, err := s.invoke(ctx, l.Endpoint, clusterLevel, cmdMoveToLevel, func(w *tlvWriter) {
			w.uint(0, uint64(l.level(percent)))
			w.uint(1, 0) // at once
			w.uint(2, 0) // no special options
			w.uint(3, 0)
		})
		return err
	})
}

// level turns percent into the 254 steps of the device. The lowest step of a
// device means off for this command, so the darkest light is one above it.
func (l Light) level(percent int) uint8 {
	low, high := int(l.Min), int(l.Max)
	if high <= low {
		low, high = 1, 254
	}
	return uint8(min(high, max(low+1, (min(percent, 100)*254+50)/100)))
}
