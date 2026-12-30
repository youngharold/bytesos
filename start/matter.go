// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"bytesos/lights"
	"bytesos/matter"
)

// Lamps that speak Matter, the common language of the newer ones, on the page with all others. A
// lamp stays in the app it is in, and that app gives out a code with which this device joins too.
// What speaks to them is in ../matter.

// ownMatter holds the keys of this household. Whoever has them can switch all that has joined, and
// without them it all has to join again
const ownMatter = kept + "/matter.json"

const joinFor = time.Minute

// speaker is what the page needs from a place, whatever language it speaks
type speaker interface {
	Same(context.Context) error
	Lamps(context.Context) ([]lights.Lamp, error)
	Switch(context.Context, string, bool) error
	Dim(context.Context, string, int) error
}

// matterLine is what we use of matter.Controller
type matterLine interface {
	Join(context.Context, string) (matter.Device, error)
	Leave(context.Context, matter.Device) error
	Lights(context.Context, matter.Device) ([]matter.Light, error)
	Switch(context.Context, matter.Light, bool) error
	Dim(context.Context, matter.Light, int) error
}

var openMatter = func(f *matter.Fabric) (matterLine, error) { return matter.Open(f) }

type matterHouse struct {
	matterLine
	ready func() // the network card needs an address of the kind that Matter uses
	mu    sync.Mutex
	seen  map[string]matter.Light // how dark and how bright each can be is in there
}

var errLostKeys = errors.New("The keys for your Matter lamps are lost. Take these lamps away here, then they can join again.")

// matter begins to speak it. For the first lamp it makes the keys. While others are here that need the
// old ones, no new ones are made: these could not be switched any more, and nobody would know why
func (s *Screen) matter(first bool) (*matterHouse, error) {
	l := &s.lamps
	if l.matter != nil {
		return l.matter, nil
	}
	name := filepath.Join(s.root, ownMatter)
	f := new(matter.Fabric)
	b, err := os.ReadFile(name)
	first = first && !slices.ContainsFunc(l.all, func(h *lampHome) bool { return h.Shared != nil })
	bad := err == nil && json.Unmarshal(b, f) != nil
	var line matterLine
	if err == nil && !bad {
		if line, err = openMatter(f); errors.Is(err, matter.ErrKeys) { // it can be read, and is no key
			bad, line, err = true, nil, nil
		} else if err != nil {
			return nil, err
		}
	}
	switch {
	case bad && !first:
		return nil, errLostKeys
	case line != nil:
	case first && !l.read:
		return nil, errors.New("I cannot read my list of lamps just now.")
	case first && (bad || errors.Is(err, fs.ErrNotExist)):
		if bad {
			log.Print("matter: the keys were damaged")
			if err := os.Rename(name, name+".damaged"); err != nil {
				return nil, err
			}
		}
		if f, err = matter.NewFabric(); err == nil {
			if b, err = json.Marshal(f); err == nil {
				err = writeSafely(name, append(b, '\n')) // before anything joins, or it could never be switched after the next start
			}
		}
		if err != nil {
			log.Print("matter: ", err)
			return nil, errors.New("I have no place to keep the keys for such lamps.")
		}
	case errors.Is(err, fs.ErrNotExist):
		return nil, errLostKeys
	default:
		return nil, err
	}
	if line == nil {
		if line, err = openMatter(f); err != nil {
			return nil, err
		}
	}
	root, cable := s.root, s.plug.Card
	if c, is := line.(*matter.Controller); is {
		c.Road = newRoads(root, cable).find
	}
	l.matter = &matterHouse{matterLine: line, ready: func() { houseCards(root, cable) }, seen: map[string]matter.Light{}}
	return l.matter, nil
}

// speaks is who switches the lamps of this place
func (s *Screen) speaks(h *lampHome) speaker {
	if h.Shared == nil {
		return h.Place
	}
	m, err := s.matter(false)
	return shared{m, *h.Shared, err}
}

// shared is a device that is in another app as well
type shared struct {
	*matterHouse
	device matter.Device
	err    error
}

func (d shared) key(end uint16) string { return fmt.Sprint(d.device.Node, "/", end) }

func (d shared) Lamps(ctx context.Context) ([]lights.Lamp, error) {
	all, err := d.lamps(ctx)
	return all, shortly(err)
}

func (d shared) lamps(ctx context.Context) ([]lights.Lamp, error) {
	if d.err != nil {
		return nil, d.err
	}
	d.ready()
	found, err := d.Lights(ctx, d.device)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var all []lights.Lamp
	for _, x := range found {
		d.seen[d.key(x.Endpoint)] = x
		l := lights.Lamp{ID: strconv.Itoa(int(x.Endpoint)), Name: x.Name, On: x.On, Dims: x.Dims, Plug: x.Plug, Gone: !x.Reachable}
		if x.Dims {
			l.Level = min(max(x.Percent, 1), 100)
		}
		all = append(all, l)
	}
	return all, nil
}

func (d shared) one(ctx context.Context, id string) (matter.Light, error) {
	if d.err != nil {
		return matter.Light{}, d.err
	}
	n, err := strconv.ParseUint(id, 10, 16)
	if err != nil {
		return matter.Light{}, matter.ErrStrange
	}
	for try := 0; ; try++ {
		d.mu.Lock()
		x, ok := d.seen[d.key(uint16(n))]
		d.mu.Unlock()
		if ok {
			return x, nil
		}
		if try > 0 {
			return x, lights.ErrUnknown
		}
		if _, err := d.lamps(ctx); err != nil {
			return x, err
		}
	}
}

// Same: it proves with its key who it is, each time that anybody speaks to it
func (d shared) Same(context.Context) error { return nil }

func (d shared) Switch(ctx context.Context, id string, on bool) error {
	x, err := d.one(ctx, id)
	if err == nil {
		d.ready()
		err = d.matterHouse.Switch(ctx, x, on)
	}
	return shortly(err)
}

func (d shared) Dim(ctx context.Context, id string, level int) error {
	x, err := d.one(ctx, id)
	if err == nil {
		d.ready()
		err = d.matterHouse.Dim(ctx, x, min(max(level, 1), 100))
	}
	return shortly(err)
}

// shortly says it in words that fit beside the name of a lamp. The whole reason goes to the log
func shortly(err error) error {
	if err == nil || errors.Is(err, lights.ErrAway) || errors.Is(err, lights.ErrUnknown) {
		return err
	}
	log.Print("matter: ", matter.Reason(err))
	switch {
	case errors.Is(err, matter.ErrNoAnswer), errors.Is(err, matter.ErrStopped), errors.Is(err, matter.ErrNetwork):
		return lights.ErrAway
	case errors.Is(err, matter.ErrForgotten):
		return errors.New("it has forgotten this device")
	case errors.Is(err, matter.ErrKeys), errors.Is(err, errLostKeys):
		return errors.New("the keys for it are lost")
	case errors.Is(err, matter.ErrBusy):
		return errors.New("it is busy")
	case errors.Is(err, matter.ErrRefused):
		return errors.New("it did not do it")
	}
	return errors.New("its answer makes no sense")
}

// joinLamp makes this device one more that may switch it
func (s *Screen) joinLamp(code string) {
	l, later := &s.lamps, s.later()
	if l.busy != "" {
		return
	}
	l.say, l.good = "", false
	if _, err := matter.ParseCode(code); err != nil {
		l.say = "This code is not right. It has 11 digits, and its app shows it for some minutes only."
		return
	}
	if len(l.all) >= mostHomes {
		l.say = tooManyHomes
		return
	}
	m, err := s.matter(true)
	if err != nil {
		l.say = err.Error()
		return
	}
	l.busy = "I look for the lamp with this code, and join it. That can take a minute…"
	go func() {
		ctx, end := context.WithTimeout(context.Background(), joinFor)
		defer end()
		m.ready()
		d, err := m.Join(ctx, code)
		var all []lights.Lamp
		var why, stays error
		if err == nil {
			if all, why = (shared{matterHouse: m, device: d}).Lamps(ctx); why == nil && len(all) == 0 {
				stays = m.Leave(ctx, d)
			}
		}
		later <- func(s *Screen) {
			l := &s.lamps
			l.busy = ""
			switch {
			case err != nil:
				log.Print("matter: ", matter.Reason(err))
				l.say = err.Error()
			case why == nil && len(all) == 0:
				l.say = "It has nothing that could be switched on and off, so I left it again."
				if stays != nil {
					l.say = "It has nothing that could be switched on and off. It still knows this device, and its app can take that away."
				}
			default: // also when it says nothing just now: it has joined, and must not be forgotten
				p := lights.Place{Kind: "matter", ID: fmt.Sprintf("matter %x", d.Node), Name: d.Name}
				if p.Name == "" {
					p.Name = "Matter lamp"
				}
				d.MakerCertificates = nil // nobody here asks for them
				s.keepLamps(p, all, &d)
				if l.home(p.ID) == nil { // others came in the meantime, and there is no more room
					s.leaveLamp(&lampHome{Place: p, Shared: &d})
				} else if why != nil && l.good {
					l.say = l.home(p.ID).Name + " is here now."
				}
			}
		}
	}()
}

// leaveLamp tells it to forget this device
func (s *Screen) leaveLamp(h *lampHome) {
	const still = " still knows this device. The app that shared it can take that away."
	m, err := s.matter(false)
	if err != nil {
		s.lamps.say, s.lamps.good = h.Name+still, false
		return
	}
	d, name, later := *h.Shared, h.Name, s.later()
	go func() {
		ctx, end := context.WithTimeout(context.Background(), 20*time.Second)
		defer end()
		m.ready()
		if err := m.Leave(ctx, d); err != nil && !errors.Is(err, matter.ErrForgotten) {
			log.Print("matter: ", matter.Reason(err))
			later <- func(s *Screen) {
				if l := &s.lamps; l.say == "" {
					l.say, l.good = name+" did not answer. It"+still, false
				}
			}
		}
	}()
}
