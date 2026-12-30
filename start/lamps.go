// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"bytesos/lights"
	"bytesos/matter"
	"bytesos/view"
)

// The lamps and plugs of the house on this device. What speaks to them is in ../lights, and in
// matter.go for those with the common language of the newer ones. They are
// asked how they are only while somebody looks at this page.

const ownLights = kept + "/lights.json"

const (
	askLamps   = 5 * time.Second
	seekLamps  = 20 * time.Second
	againLamps = time.Minute      // until one that does not answer is looked for at another address
	pairFor    = 90 * time.Second // to walk to the bridge
	mostHomes  = 40
	settles    = time.Second      // a bridge still says the old thing for a moment
	surely     = 15 * time.Second // so long after its last answer it is surely still the same device
	tooLate    = 20 * time.Second // nobody expects any more that this touch does something
)

// lampHome is a device with lamps, or a bridge
type lampHome struct {
	lights.Place
	Bulbs  []*bulb        `json:"lamps"`            // as they were called when somebody last looked
	Shared *matter.Device `json:"matter,omitempty"` // it is in another app as well
	why    string         // it does not say how they are
	asks   bool
	seen   time.Time // when it last said who it is
	line   *lampLine
}

// lampLine lets one thing after the other go to a device: a bridge cannot do ten at once
type lampLine struct {
	sync.Mutex
	silent time.Time // since then it has not answered
}

type bulb struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Room    string `json:"room,omitempty"`
	Plug    bool   `json:"plug,omitempty"`
	Dims    bool   `json:"dims,omitempty"`
	is      lights.Lamp
	known   bool
	want    *bulbWish // what somebody has just touched, until it is so
	sends   bool
	settled time.Time
	bad     string
	timed   *timedWish // it is to do that by itself, see times.go
	touched time.Time  // since then somebody wants something else of it than a list that is at work, see atonce.go
	at      *lampHome
}

type bulbWish struct {
	on    bool
	level int
}

type lamps struct {
	all     []*lampHome
	read    bool // the storage can be there later than the screen
	lost    bool // the last change is not in it
	asked   time.Time
	seeking bool
	sought  time.Time
	found   []lights.Place
	near    func(context.Context) []lights.Place // for tests
	say     string                               // about adding one
	good    bool
	busy    string       // what is being tried
	sure    string       // the one that somebody wants to take away
	wants   lights.Place // it wants its password
	fresh   lights.Place // it wants the button on it
	order   string       // how the list stood when it was drawn
	until   time.Time    // the button counts
	pairs   bool
	matter  *matterHouse

	times      []*lampTime // what they do by themselves
	timesRead  bool
	timesLost  bool
	timesTried time.Time
	draft      lampTime  // the one that somebody is setting
	draws      *lampTime // and which one it was before
}

var tooManyHomes = fmt.Sprintf("I cannot keep more than %d of these.", mostHomes)

func (s *Screen) readLights() {
	l := &s.lamps
	if l.read || s.pc != nil {
		return
	}
	name := filepath.Join(s.root, ownLights)
	if _, err := os.Stat(filepath.Dir(name)); err != nil {
		return
	}
	var all []*lampHome
	b, err := os.ReadFile(name)
	if err == nil {
		if err = json.Unmarshal(b, &all); err != nil {
			os.Rename(name, name+".damaged")
			all = nil
		}
	}
	var damaged *json.SyntaxError
	var other *json.UnmarshalTypeError
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		if log.Print("the lamps: ", err); !errors.As(err, &damaged) && !errors.As(err, &other) {
			return // it is there and cannot be read just now, so nobody may write over it
		}
	}
	l.read = true
	mine := l.all
	for _, h := range all {
		if h != nil && (lights.Good(h.Address) || h.Shared != nil) && !slices.ContainsFunc(l.all, func(o *lampHome) bool { return o.Place.ID == h.Place.ID }) && len(l.all) < mostHomes {
			h.Bulbs = slices.DeleteFunc(h.Bulbs, func(b *bulb) bool { return b == nil })
			for _, b := range h.Bulbs {
				b.at = h
			}
			h.line = new(lampLine)
			l.all = append(l.all, h)
		}
	}
	if len(mine) > 0 {
		s.writeLights()
	}
}

func (s *Screen) writeLights() {
	l := &s.lamps
	l.lost = true
	if s.readLights(); !l.read {
		return
	}
	b, err := json.MarshalIndent(l.all, "", "  ")
	if err == nil {
		err = writeSafely(filepath.Join(s.root, ownLights), append(b, '\n'))
	}
	if l.lost = err != nil; err != nil {
		log.Print("the lamps: ", err)
	}
}

// bulbs are all of them, by room
func (l *lamps) bulbs() (all []*bulb) {
	for _, h := range l.all {
		all = append(all, h.Bulbs...)
	}
	slices.SortStableFunc(all, func(a, b *bulb) int {
		if (a.Room == "") != (b.Room == "") { // those without a room are the last ones
			return map[bool]int{true: 1, false: -1}[a.Room == ""]
		}
		return cmp.Or(strings.Compare(strings.ToLower(a.Room), strings.ToLower(b.Room)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	return
}

// now is how it is, or how somebody wants it
func (b *bulb) now() (on bool, level int) {
	on, level = b.is.On, b.is.Level
	if b.want != nil {
		on, level = b.want.on, cmp.Or(b.want.level, level)
	}
	return
}

// shining are the lights that are on. What hangs on a plug can be anything, a freezer as well, so
// these are never switched with all the others.
func (l *lamps) shining() (all []*bulb) {
	for _, b := range l.bulbs() {
		if on, _ := b.now(); on && !b.Plug && (b.known || b.want != nil) && !b.is.Gone {
			all = append(all, b)
		}
	}
	return
}

func (s *Screen) looksAt(page string) bool {
	return !s.resting && !s.shut() && s.at().page == page
}

func (s *Screen) tendLights() {
	l := &s.lamps
	if s.looksAt("lights") && time.Since(l.asked) >= askLamps && len(l.all) > 0 {
		s.askLights()
	}
	away := (s.looksAt("lights") || l.tries()) && time.Since(l.sought) >= againLamps && slices.ContainsFunc(l.all, (*lampHome).lost)
	if !l.seeking && (away || s.looksAt("lamps") && time.Since(l.sought) >= seekLamps) {
		s.seekLights()
	}
	if s.at().page != "pair" {
		l.until = time.Time{}
	} else if !l.pairs && !s.resting && time.Now().Before(l.until) {
		s.pairLamp()
	}
}

// lost says whether it can be at another address now
func (h *lampHome) lost() bool {
	return h.Shared == nil && h.why != "" && !slices.Contains([]string{lights.ErrPassword.Error(), lights.ErrWrong.Error(), lights.ErrKey.Error()}, h.why)
}

type lampNews struct {
	all []lights.Lamp
	err error
}

// askLights asks each of them by itself, so that one that is silent does not hold up the others
func (s *Screen) askLights() {
	l := &s.lamps
	l.asked = time.Now()
	began, later, few := time.Now(), s.later(), make(chan bool, 8)
	for _, h := range l.all {
		if h.asks {
			continue
		}
		h.asks = true
		p, who := h.Place, s.speaks(h)
		go func() {
			few <- true
			ctx, end := context.WithTimeout(context.Background(), 8*time.Second)
			var n lampNews
			n.all, n.err = who.Lamps(ctx)
			end()
			<-few
			later <- func(s *Screen) {
				h.asks = false
				if s.lamps.home(p.ID) == h && h.Address == p.Address && h.Key == p.Key && h.Password == p.Password && h.saw(n, began) {
					s.writeLights()
				}
			}
		}()
	}
}

func (l *lamps) home(id string) *lampHome {
	if i := slices.IndexFunc(l.all, func(h *lampHome) bool { return h.Place.ID == id }); i >= 0 {
		return l.all[i]
	}
	return nil
}

// saw takes over what one of them said, and says whether there is something to keep
func (h *lampHome) saw(n lampNews, began time.Time) (changed bool) {
	if n.err != nil {
		h.why = n.err.Error()
		for _, b := range h.Bulbs {
			b.known = false
		}
		return false
	}
	h.why, h.seen = "", time.Now()
	var all []*bulb
	for _, x := range n.all {
		b := &bulb{ID: x.ID, at: h}
		if i := slices.IndexFunc(h.Bulbs, func(o *bulb) bool { return o.ID == x.ID }); i >= 0 {
			b = h.Bulbs[i]
		} else {
			changed = true
		}
		name, room := plain.Replace(x.Name), plain.Replace(x.Room)
		changed = changed || b.Name != name || b.Room != room || b.Dims != x.Dims || b.Plug != x.Plug
		b.Name, b.Room, b.Dims, b.Plug = name, room, x.Dims, x.Plug
		if !b.known || began.After(b.settled.Add(settles)) {
			b.is, b.known = x, true
		}
		if b.bad != "" && began.After(b.settled.Add(askLamps)) {
			b.bad = ""
		}
		all = append(all, b)
	}
	changed = changed || len(all) != len(h.Bulbs)
	h.Bulbs = all
	return
}

// setBulb switches one of them. Of many touches only the last one counts
func (s *Screen) setBulb(b *bulb, on bool, level int) {
	b.want, b.bad, b.timed, b.touched = &bulbWish{on, level}, "", nil, time.Now()
	if b.sends {
		return
	}
	b.sends = true
	w, h, p, id, line, later := *b.want, b.at, s.speaks(b.at), b.ID, b.at.line, s.later()
	began, sure := time.Now(), time.Since(h.seen) < surely
	go func() {
		line.Lock()
		ctx, end := context.WithTimeout(context.Background(), 8*time.Second)
		var err error
		if line.silent.After(began) || time.Since(began) > tooLate {
			err = lights.ErrAway
		} else if !sure {
			err = p.Same(ctx)
		}
		if err == nil && w.on && w.level > 0 {
			err = p.Dim(ctx, id, w.level)
		} else if err == nil {
			err = p.Switch(ctx, id, w.on)
		}
		if errors.Is(err, lights.ErrAway) {
			line.silent = time.Now()
		}
		end()
		line.Unlock()
		later <- func(s *Screen) {
			b.sends, b.settled = false, time.Now()
			// At a set time nobody looks at the page that would find out where it is now
			if (errors.Is(err, lights.ErrOther) || b.timed != nil && errors.Is(err, lights.ErrAway)) && s.lamps.home(h.Place.ID) == h {
				h.why = err.Error()
			}
			if err == nil {
				h.why = "" // it is where it should be
				if b.is.On, b.known = w.on, true; w.level > 0 {
					b.is.Level = w.level
				}
			}
			if *b.want != w {
				timed, touched := b.timed, b.touched
				s.setBulb(b, b.want.on, b.want.level)
				b.timed, b.touched = timed, touched
				return
			}
			if b.want = nil; err != nil {
				log.Print("a lamp: ", err)
				b.bad = err.Error()
			} else {
				b.timed = nil
			}
		}
	}()
}

func (s *Screen) lightsOff() {
	for _, b := range s.lamps.shining() {
		s.setBulb(b, false, 0)
	}
}

func nearLamps(ctx context.Context) []lights.Place {
	var all []lights.Seen
	for _, v := range view.Browse(ctx, 2*time.Second, lights.Services...) {
		at := v.At.Addr().String()
		if p := v.At.Port(); p != 80 && p != 443 {
			at = v.At.String()
		}
		all = append(all, lights.Seen{Service: v.Kind, Name: v.Name, Address: at})
	}
	return lights.Which(ctx, all)
}

func (s *Screen) seekLights() {
	l := &s.lamps
	l.seeking = true
	near, later := l.near, s.later()
	if near == nil {
		near = nearLamps
	}
	go func() {
		ctx, end := context.WithTimeout(context.Background(), 15*time.Second)
		defer end()
		all := near(ctx)
		later <- func(s *Screen) {
			l := &s.lamps
			l.seeking, l.sought, l.found = false, time.Now(), nil
			moved := false
			for _, p := range all {
				h := l.home(p.ID)
				if h == nil && p.Kind == "tasmota" && slices.ContainsFunc(l.all, func(o *lampHome) bool { return o.Kind == p.Kind && o.Address == p.Address && o.Password != "" }) {
					continue // with a password it does not say its number to everybody, and this one is here already
				} else if h == nil {
					p.Name = plain.Replace(p.Name)
					l.found = append(l.found, p)
				} else if h.lost() && h.Address != p.Address { // the router has given it another one
					h.Address, h.why, moved, l.asked = p.Address, "", true, time.Time{}
				}
			}
			if moved {
				s.writeLights()
			}
		}
	}()
}

// addLamps begins with one that was found, or that somebody has named
func (s *Screen) addLamps(p lights.Place) {
	l := &s.lamps
	l.say, l.good, l.sure = "", false, ""
	if p.Kind == "hue" {
		l.fresh, l.until = p, time.Now().Add(pairFor)
		s.open(visit{page: "pair"})
		return
	}
	s.tryLamps(p.Address, p.Password, p)
}

// tryLamps asks what is at this address and keeps it when there is something to switch
func (s *Screen) tryLamps(address, password string, p lights.Place) {
	l, later := &s.lamps, s.later()
	if l.busy != "" {
		return
	}
	l.busy, l.say, l.good = "I ask what is at "+address+"…", "", false
	go func() {
		ctx, end := context.WithTimeout(context.Background(), 12*time.Second)
		defer end()
		var all []lights.Lamp
		p, err := p, error(nil)
		if p.Kind == "" || password != "" { // with its password some say who they are, and not before
			p, err = lights.Who(ctx, address, password)
		}
		if err == nil && p.Kind != "hue" {
			all, err = p.Lamps(ctx)
		}
		later <- func(s *Screen) {
			l := &s.lamps
			l.busy = ""
			switch {
			case err == nil && p.Kind == "hue":
				if s.at().page == "lamps" {
					s.addLamps(p)
				}
			case errors.Is(err, lights.ErrPassword) || errors.Is(err, lights.ErrWrong):
				if p.Address == "" {
					p = lights.Place{Address: address, Name: address}
				}
				l.wants = p
				l.say = upper(err.Error()) + "."
				if s.at().page == "lamps" {
					s.writeLamp("password")
				}
			case err != nil:
				l.say = address + ": " + err.Error() + "."
			case len(all) == 0:
				l.say = p.Name + " has nothing that could be switched on and off."
			default:
				s.keepLamps(p, all, nil)
			}
		}
	}()
}

func (s *Screen) keepLamps(p lights.Place, all []lights.Lamp, d *matter.Device) {
	l := &s.lamps
	if h := l.home(p.ID); h != nil {
		h.Place, h.Shared = p, d
	} else if len(l.all) >= mostHomes {
		l.say, l.good = tooManyHomes, false
		return
	} else {
		p.Name = plain.Replace(p.Name)
		l.all = append(l.all, &lampHome{Place: p, Shared: d, line: new(lampLine)})
	}
	l.home(p.ID).saw(lampNews{all: all}, time.Now())
	l.found = slices.DeleteFunc(l.found, func(o lights.Place) bool { return o.ID == p.ID })
	s.writeLights()
	what := "1 lamp or plug"
	if len(all) != 1 {
		what = fmt.Sprint(len(all), " lamps and plugs")
	}
	l.say, l.good = l.home(p.ID).Name+" is here now, with "+what+".", true
	l.wants = lights.Place{}
	s.newLamps()
}

func (s *Screen) removeLamps(id string) {
	l := &s.lamps
	h := l.home(id)
	l.all = slices.DeleteFunc(l.all, func(h *lampHome) bool { return h.Place.ID == id })
	l.sure, l.sought, l.say = "", time.Time{}, ""
	s.writeLights()
	s.newLamps()
	if h != nil && h.Shared != nil {
		s.leaveLamp(h)
	}
}

// newLamps takes back what was offered about lamps: the same name can mean another one now
func (s *Screen) newLamps() {
	s.offers = slices.DeleteFunc(s.offers, func(do string) bool {
		do = strings.ToLower(do)
		return strings.HasPrefix(do, "switch ") || strings.HasPrefix(do, "dim ") || strings.HasPrefix(do, "lamp time ")
	})
}

// pairLamp asks the bridge again and again whether somebody has pressed its button
func (s *Screen) pairLamp() {
	l, later := &s.lamps, s.later()
	l.pairs = true
	p := l.fresh
	go func() {
		ctx, end := context.WithTimeout(context.Background(), 10*time.Second)
		defer end()
		q, err := lights.Pair(ctx, p)
		var all []lights.Lamp
		if err == nil { // it has given its key, so it is kept, also when it says nothing else just now
			all, _ = q.Lamps(ctx)
		} else if errors.Is(err, lights.ErrButton) {
			time.Sleep(time.Second)
		}
		later <- func(s *Screen) {
			l := &s.lamps
			l.pairs = false
			if s.at().page != "pair" || l.fresh.ID != p.ID {
				if err == nil { // somebody was quicker with going back than the bridge with its answer
					s.keepLamps(q, all, nil)
				}
				return
			}
			switch {
			case err == nil:
				s.back()
				s.keepLamps(q, all, nil)
			case !errors.Is(err, lights.ErrButton):
				l.say, l.good, l.until = upper(err.Error())+".", false, time.Time{}
			}
		}
	}()
}

// writeLamp opens the keys for an address or a password
func (s *Screen) writeLamp(what string) {
	s.typed, s.typing, s.signs, s.big, s.readable = "", true, false, false, false
	s.open(visit{page: "words", group: "lamp", check: what})
}

func (s *Screen) lampTyped() {
	what, said := s.at().check, s.typed
	s.back()
	s.typed, s.typing = "", false
	l := &s.lamps
	if what == "password" {
		if p := l.wants; said != "" && p.Address != "" {
			s.tryLamps(p.Address, said, p)
		}
		return
	}
	said = strings.TrimSpace(said)
	switch {
	case said == "":
	case what == "code":
		s.joinLamp(said)
	case !lights.Good(said):
		l.say, l.good = "It needs an address of this house, like 192.168.1.30.", false
	default:
		s.tryLamps(said, "", lights.Place{Address: said})
	}
}

var lampKinds = map[string]string{"hue": "Hue bridge", "matter": "Matter", "shelly": "Shelly", "shelly1": "Shelly", "tasmota": "Tasmota", "wled": "WLED"}

func (s *Screen) lightsRow(c *canvas, r rect) {
	l, mid := &s.lamps, r.y+r.h/2
	var names []string
	for _, b := range l.bulbs() {
		if n := cmp.Or(b.Room, b.Name); !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	say := "The lamps and plugs of the house"
	if len(names) > 0 {
		say = strings.Join(names, "  ·  ")
	}
	c.text("title", r.x+40, mid-16, white, "Lights")
	c.text("small", r.x+40, mid+76, grey, c.cut("small", say, r.w-80))
}

func (s *Screen) lightList(c *canvas, v *visit) {
	l := &s.lamps
	on := len(l.shining())
	say := ""
	if on > 0 {
		say = "Lights off"
	}
	y := s.head(c, "Lights", say, accent) + 24
	if on > 0 {
		s.touchable(c, rect{c.w - margin - 700, 0, 700 + margin, 230}, func(s *Screen) { s.lightsOff() })
		s.places[len(s.places)-1].say = say
		c.right("body", c.w-margin, 166, accent, say)
	}
	if len(l.all) == 0 {
		for _, t := range c.lines("body", "Switch the lamps and plugs of the house from here. I speak to them in your own network, and no company hears of it.", c.w-2*margin-40, 5) {
			y += 80
			c.text("body", margin+20, y, grey, t)
		}
		s.choice(c, rect{margin, y + 70, 760, 180}, "Look for them", false, func(s *Screen) { s.openLamps() })
		if s.tvs.hidden {
			s.choice(c, rect{margin, y + 290, 760, 180}, "The TVs", false, func(s *Screen) { s.open(s.theTVs()) })
		}
		return
	}
	if l.lost {
		for _, t := range c.lines("body", "I could not write this list down. The last change is gone after the next start.", c.w-2*margin-40, 3) {
			y += 80
			c.text("body", margin+20, y, paint["slow"], t)
		}
		y += 30
	}
	// one line for each lamp, for each place that is silent, and for what is added. The silent ones
	// stand below, so that no lamp moves when one falls silent
	type line func(r rect)
	var all []line
	order := ""
	mine := l.bulbs()
	names := labels(mine)
	for i, b := range mine {
		order += b.at.Place.ID + " " + b.ID + "\n"
		all = append(all, func(r rect) { s.bulbRow(c, r, b, names[i]) })
	}
	if order != l.order { // something else lies under the finger now
		if l.order != "" {
			s.calm = time.Now().Add(700 * time.Millisecond)
		}
		l.order = order
	}
	for _, h := range l.all {
		if h.why != "" {
			all = append(all, func(r rect) {
				c.right("body", r.x+r.w-20, r.y+95, paint["down"], c.cut("body", h.why, r.w*6/10))
				c.text("body", r.x+20, r.y+95, white, c.cut("body", h.Place.Name, r.w-80-min(c.width("body", h.why), r.w*6/10)))
			})
		}
	}
	all = append(all, func(r rect) { s.timeRow(c, r) })
	all = append(all, func(r rect) {
		s.touchable(c, r, func(s *Screen) { s.openLamps() })
		s.places[len(s.places)-1].say = "Add or take away"
		c.text("body", r.x+20, r.y+95, accent, "Add or take away")
	})
	if s.tvs.hidden {
		all = append(all, func(r rect) {
			s.touchable(c, r, func(s *Screen) { s.open(s.theTVs()) })
			s.places[len(s.places)-1].say = "The TVs"
			c.text("body", r.x+20, r.y+95, accent, "The TVs")
		})
	}
	const high = 150
	most := (c.h - margin/2 - y) / high
	if len(all) > most {
		most--
	}
	if v.shift >= len(all) {
		v.shift = 0
	}
	to := min(len(all), v.shift+most)
	for i := v.shift; i < to; i++ {
		all[i](rect{margin, y + (i-v.shift)*high, c.w - 2*margin, high})
	}
	if to < len(all) || v.shift > 0 {
		r := rect{margin, y + most*high, c.w - 2*margin, high}
		s.touchable(c, r, func(s *Screen) { s.turnPage(to, len(all)) })
		s.places[len(s.places)-1].say = "More"
		c.right("body", r.x+r.w-20, r.y+95, accent, "More ›")
	}
}

// labels are names that mean one lamp each. When two are called the same, the room or the place says which
func labels(all []*bulb) []string {
	ways := []func(b *bulb) string{
		func(b *bulb) string { return b.Name },
		func(b *bulb) string { return b.Name + " (" + cmp.Or(b.Room, "in no room") + ")" },
		func(b *bulb) string { return b.Name + " (" + b.at.Place.Name + ")" },
		func(b *bulb) string { return b.Name + " (" + b.at.Address + ", " + b.ID + ")" },
	}
	out := make([]string, len(all))
	taken := map[string]int{}
	for _, way := range ways {
		many := map[string]int{}
		for _, b := range all {
			many[strings.ToLower(way(b))]++
		}
		for i, b := range all {
			if n := way(b); out[i] == "" && many[strings.ToLower(n)] == 1 {
				out[i] = n
			}
		}
	}
	for _, n := range out {
		taken[strings.ToLower(n)]++
	}
	for i, n := range out {
		if taken[strings.ToLower(n)] > 1 { // one is really called like that
			out[i] = ""
		}
	}
	return out
}

func (s *Screen) bulbRow(c *canvas, r rect, b *bulb, label string) {
	on, level := b.now()
	dark := !b.known && b.want == nil
	k, name, say := accent, white, "on"
	switch {
	case b.bad == lights.ErrAway.Error() || b.bad == lights.ErrOther.Error():
		k, say = faint, "no answer"
	case b.bad != "":
		k, say = faint, b.bad
	case dark && b.at.why == lights.ErrAway.Error():
		k, name, say = faint, grey, "no answer"
	case dark: // the reason stands below, if there is one
		k, name, say = faint, grey, ""
	case b.is.Gone && b.want == nil:
		k, name, say = faint, grey, "no power"
	case !on:
		k, say = faint, "off"
	case b.Dims:
		say = fmt.Sprintf("%d %%", level)
	}
	// how bright it is, in steps that a finger can hit
	steps, wide := 10, 84
	if c.w < c.h {
		steps, wide = 5, 104
	}
	end := r.x + r.w - steps*wide - 70 // of the words
	dims := b.Dims
	if b.bad != "" || dark && b.at.why != "" || say == "no power" { // it has no brightness now, and the words need the room
		dims, end = false, r.x+r.w-10
	}
	bar := rect{r.x + r.w - steps*wide, r.y, steps * wide, r.h}
	left := rect{r.x, r.y, r.w - steps*wide - 40, r.h}
	if !dims {
		left.w = r.w
	}
	s.touchable(c, left, func(s *Screen) { s.setBulb(b, dark || !on, 0) })
	s.places[len(s.places)-1].say = b.Name
	c.dot(r.x+40, r.y+76, 22, k)
	ink := grey
	if b.bad != "" {
		ink = paint["down"]
	} else if on && !dark {
		ink = white
	}
	say = c.cut("body", say, left.w/2)
	c.right("body", end, r.y+95, ink, say)
	x, room := r.x+100, end-r.x-c.width("body", say)-140
	small := b.Room
	if small == "" && label != b.Name { // there is another one with this name
		small = b.at.Place.Name + "  ·  " + b.at.Address
	}
	if t := small; t != "" {
		c.text("body", x, r.y+75, name, c.cut("body", b.Name, room))
		c.text("small", x, r.y+128, grey, c.cut("small", t, room))
	} else {
		c.text("body", x, r.y+95, name, c.cut("body", b.Name, room))
	}
	if dims {
		for i := range steps {
			p := rect{bar.x + i*wide, bar.y, wide, bar.h}
			to := (i + 1) * 100 / steps
			s.touchable(c, p, func(s *Screen) { s.setBulb(b, true, to) })
			s.places[len(s.places)-1].say = fmt.Sprintf("%s %d", b.Name, to)
			fill := faint
			if on && !dark && level > to-100/steps {
				fill = accent
			}
			c.fill(rect{p.x + 6, p.y + 50, p.w - 12, 50}, fill)
		}
	}
	c.fill(rect{r.x, r.y + r.h - 2, r.w, 2}, faint)
}

func (s *Screen) openLamps() {
	l := &s.lamps
	l.say, l.sure, l.good, l.sought = "", "", false, time.Time{}
	s.open(visit{page: "lamps"})
}

// lampHomes is the page on which they come and go
func (s *Screen) lampHomes(c *canvas, v *visit) {
	l := &s.lamps
	y := s.head(c, "Your lamps", "", grey) + 24
	s.touchable(c, rect{c.w - margin - 700, 0, 700 + margin, 230}, func(s *Screen) {
		s.lamps.say = ""
		s.writeLamp("address")
	})
	s.places[len(s.places)-1].say = "Type an address"
	c.right("body", c.w-margin, 166, accent, "Type an address")
	say, k := l.say, paint["slow"]
	switch {
	case l.busy != "":
		say, k = l.busy, grey
	case say != "" && l.good:
		k = paint["ok"]
	case say == "" && len(l.found) == 0 && (l.seeking || l.sought.IsZero()):
		say, k = "I look in the network…", grey
	case say == "" && len(l.found) == 0:
		say, k = "I see no other ones. I find Hue, Shelly and WLED. One with the Matter sign needs its code, and a Tasmota mostly its address.", grey
	}
	if say != "" {
		for _, t := range c.lines("body", say, c.w-2*margin-40, 3) {
			y += 76
			c.text("body", margin+20, y, k, t)
		}
		y += 40
	}
	const high = 150
	all := len(l.all) + len(l.found) + 1
	most := (c.h - margin/2 - y) / high
	if all > most {
		most--
	}
	if v.shift >= all {
		v.shift = 0
	}
	to := min(all, v.shift+most)
	for i := v.shift; i < to; i++ {
		r := rect{margin, y + (i-v.shift)*high, c.w - 2*margin, high}
		if i == all-1 {
			s.touchable(c, r, func(s *Screen) {
				s.lamps.say = ""
				s.writeLamp("code")
			})
			s.places[len(s.places)-1].say = "Type a Matter code"
			c.text("body", r.x+20, r.y+95, accent, "Type a Matter code")
			break
		}
		p, at, do, mine := lights.Place{}, "", "Add", i < len(l.all)
		if mine {
			p, do = l.all[i].Place, "Take it away"
			if at = p.Address; l.all[i].Shared != nil {
				at = plain.Replace(l.all[i].Shared.Maker)
			}
			if l.sure == p.ID {
				do = "Yes, take it away"
			}
		} else {
			p = l.found[i-len(l.all)]
			at = p.Address
		}
		w := c.width("body", do) + 60
		s.touchable(c, rect{r.x + r.w - w, r.y, w, r.h}, func(s *Screen) {
			switch l := &s.lamps; {
			case !mine:
				s.addLamps(p)
			case l.sure == p.ID:
				s.removeLamps(p.ID)
			default:
				l.sure = p.ID
				s.calm = time.Now().Add(700 * time.Millisecond) // "Yes" lies at the same place
			}
		})
		s.places[len(s.places)-1].say = do + " " + p.Name
		c.right("body", r.x+r.w-20, r.y+95, accent, do)
		name := white
		if !mine {
			name = grey
		}
		c.text("body", r.x+20, r.y+75, name, c.cut("body", p.Name, r.w-w-40))
		c.text("small", r.x+20, r.y+128, grey, c.cut("small", lampKinds[p.Kind]+"  ·  "+at, r.w-w-40))
		c.fill(rect{r.x, r.y + r.h - 2, r.w, 2}, faint)
	}
	if to < all || v.shift > 0 {
		r := rect{margin, y + most*high, c.w - 2*margin, high}
		s.touchable(c, r, func(s *Screen) { s.turnPage(to, all) })
		s.places[len(s.places)-1].say = "More"
		c.right("body", r.x+r.w-20, r.y+95, accent, "More ›")
	}
}

func (s *Screen) pairPage(c *canvas) {
	l := &s.lamps
	y := s.head(c, l.fresh.Name, "", grey) + 130
	left := time.Until(l.until)
	switch {
	case l.say != "":
		for _, t := range c.lines("title", l.say, c.w-2*margin, 3) {
			c.text("title", margin, y, paint["down"], t)
			y += 110
		}
	case left <= 0:
		c.text("title", margin, y, white, "Nobody has pressed the button.")
	default:
		for _, t := range c.lines("title", "Now press the round button on the bridge.", c.w-2*margin, 3) {
			c.text("title", margin, y, white, t)
			y += 110
		}
		c.text("body", margin, y, grey, fmt.Sprintf("I wait for it, %d seconds more.", int(left.Seconds())+1))
		return
	}
	s.choice(c, rect{margin, c.h - 270, 760, 150}, "Once more", true, func(s *Screen) {
		s.lamps.say, s.lamps.until = "", time.Now().Add(pairFor)
	})
}

// canLight is what somebody can want from them, see can.go
func (s *Screen) canLight(acts *[]act, add func(do, title, small, why string, run func(*Screen)), each func(what, name, title, small, why string, run func(*Screen))) {
	all := s.lamps.bulbs()
	if len(all) == 0 {
		add("lights", "Look for lamps", "And for plugs, in this network", "switch a lamp or a plug of the house; none is known here yet, so this looks for them first", func(s *Screen) {
			s.open(visit{page: "lights"})
			s.openLamps()
		})
		return
	}
	last := func() *act { return &(*acts)[len(*acts)-1] }
	show := func(s *Screen) { s.open(visit{page: "lights"}) }
	add("lights", "Show the lights", "", "show all lamps and plugs of the house and which are on, or make one of them brighter or darker", show)
	add("lights off", "Switch all lights off", "Not what hangs on a plug", "switch all lamps of the house off at once, only when the owner means all of them. Everything off means this, and no plug", func(s *Screen) {
		s.open(visit{page: "lights"})
		s.darkness()
	})
	last().does = (*Screen).goDark
	names := labels(all)
	add("lamp times", "Lamps at set times", "On or off by themselves", "open the list of what the lamps do by themselves at set times, to see, change or end it", func(s *Screen) {
		s.open(visit{page: "lights"})
		s.openList("times")
	})
	add("lamp time", "", "", `a lamp shall go on or off by itself later or regularly. Say it in this form: a time from 00:00 to 23:59, then "every day", "weekdays", "weekend" or "once", then on or off, then the name of one lamp or "all lamps", which can only go off. For example: lamp time 22:30 every day off all lamps. It counts only after the owner has said yes to it`, nil)
	at := len(*acts) - 1
	(*acts)[at].title, (*acts)[at].small, (*acts)[at].run = (*acts)[at-1].title, (*acts)[at-1].small, (*acts)[at-1].run
	(*acts)[at].of, (*acts)[at].fill = "lamp time HH:MM DAYS on|off NAME", func(said string) (act, bool) { return timeSaid(said, all, names, (*acts)[at-1]) }
	// bright is one with this brightness, or with the one that it had
	bright := func(b *bulb, on bool, level int) (func(*Screen), func(*Screen) ends) {
		return func(s *Screen) { show(s); s.setBulb(b, on, level) }, func(s *Screen) ends { return s.switches(b, on, level) }
	}
	for i, b := range all {
		name := names[i]
		if name == "" {
			continue
		}
		for _, on := range []bool{true, false} {
			way, small := pick(on, "on", "off"), b.Room
			if b.Plug {
				small = "A plug: what hangs on it goes " + way
			}
			run, does := bright(b, on, 0)
			why := "switch one lamp or plug of the house on"
			if !on {
				why = "switch one of them off, and a plug only when the owner has named it"
			}
			each("switch "+way, name, "Switch "+way+" "+name, small, why, run)
			a := last()
			a.or, a.does, a.lamp, a.quiet = way+" "+name, does, b, i >= mostHeard
			if b.Plug {
				a.plug = b
			}
		}
	}
	add("dim", "Show the lights", "", "make one lamp brighter or darker, only when the owner says a number, else use lights. N is from 1 to 100, and NAME is one of the lamps, but no plug", show)
	last().of, last().fill = "dim NAME to N", func(said string) (act, bool) {
		w := saidBright.FindStringSubmatch(said)
		if w == nil {
			return act{}, false
		}
		level, _ := strconv.Atoi(w[2])
		i := slices.IndexFunc(names, func(n string) bool { return n != "" && strings.EqualFold(n, w[1]) })
		if i < 0 || !all[i].Dims || all[i].Plug || level < 1 || level > 100 {
			return act{}, false
		}
		run, does := bright(all[i], true, level)
		return act{deed: deed{fmt.Sprintf("dim %s to %d", names[i], level), fmt.Sprintf("%s to %d %%", names[i], level), all[i].Room}, run: run, does: does, lamp: all[i]}, true
	}
}

const mostHeard = 60 // lamps of which the model hears

var saidBright = regexp.MustCompile(`(?i)^(.+) to (?:N )?(\d{1,3}) ?(?:%|percent)?$`)

// darkness is lightsOff for somebody who has not looked at them before: nobody knows yet which are on.
// It says which ones it has told
func (s *Screen) darkness(but ...*bulb) (all []*bulb) {
	for _, b := range s.lamps.bulbs() {
		if !b.Plug && !slices.Contains(but, b) {
			s.setBulb(b, false, 0)
			all = append(all, b)
		}
	}
	return
}
