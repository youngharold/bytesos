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
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"bytesos/tv"
	"bytesos/view"
)

// The TVs of the house on this device. What speaks to them is in ../tv, and their pages are in
// tvpages.go. The network is only searched after a touch on "Add a TV", and a TV is only asked how it is
// while somebody looks at its page.

const ownTVs = kept + "/tvs.json"

const (
	mostTVs   = 12
	sayYes    = 100 * time.Second // to find the remote control of the TV
	goesOff   = 25 * time.Second
	goesOn    = 50 * time.Second
	restsTV   = 30 * time.Second // then the connection is closed
	keyLate   = 4 * time.Second  // nobody expects any more that this key does something
	mostKeys  = 6                // that wait
	listsTV   = 10 * time.Minute // then its apps are asked for again
	threeKeys = 3                // "louder" in words is more than one step
)

// tvHome is one that somebody has added
type tvHome struct {
	tv.Set
	Choices []tv.Choice `json:"choices,omitempty"` // as they were when somebody last looked
	is      tv.State
	seen    time.Time // when it last said how it is
	why     string    // what went wrong last
	goes    string    // on or off, while it is on its way there
	talk    *tv.Talk
	line    []tvJob
	busy    bool               // one of these is at work
	stop    context.CancelFunc // ends that one
	mute    bool               // it answers, but does not say whether it is on
	used    time.Time
	asked   time.Time
	listed  time.Time
	touched time.Time // since then somebody wants something else of it than a list that is at work, see atonce.go
}

// tvJob is one thing to do there. They go one after the other, and none waits on the main loop
type tvJob struct {
	do   func(context.Context, *tv.Talk) error
	then func(*Screen, error)
	most time.Duration
	key  time.Time // since when somebody waits for this key
}

var errLate = errors.New("it was busy with something else")

type tvJoin struct {
	set   tv.Set
	until time.Time
	stop  context.CancelFunc
	pair  *tv.Pairing // it shows its code
	busy  bool
	why   string
}

type tvs struct {
	all     []*tvHome
	read    bool // the storage can be there later than the screen
	lost    bool // the last change is not in it
	near    func(context.Context) []tv.Set
	seeking bool
	sought  bool
	found   []tv.Set
	say     string // about adding one
	good    bool
	busy    string  // what is being tried
	sure    string  // the one that somebody wants to take away
	join    *tvJoin // the one that asks a person now
	hidden  bool    // the start page has no room for them
}

func (s *Screen) readTVs() {
	l := &s.tvs
	if l.read || s.pc != nil {
		return
	}
	name := filepath.Join(s.root, ownTVs)
	if _, err := os.Stat(filepath.Dir(name)); err != nil {
		return
	}
	var all []*tvHome
	b, err := os.ReadFile(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Print("the TVs: they cannot be read") // so nobody may write over them
		return
	}
	if err == nil && json.Unmarshal(b, &all) != nil {
		log.Print("the TVs: the file is damaged")
		os.Rename(name, name+".damaged")
		all = nil
	}
	l.read = true
	mine := l.all
	for _, h := range all {
		if h != nil && h.ID != "" && tv.Good(h.Address) && l.home(h.ID) == nil && len(l.all) < mostTVs {
			h.Name = l.free(h.Name, h)
			l.all = append(l.all, h)
		}
	}
	if len(mine) > 0 {
		s.writeTVs()
	}
}

func (s *Screen) writeTVs() {
	l := &s.tvs
	l.lost = true
	if s.readTVs(); !l.read {
		return
	}
	b, err := json.MarshalIndent(l.all, "", "  ")
	if err == nil {
		err = writeSafely(filepath.Join(s.root, ownTVs), append(b, '\n'))
	}
	if l.lost = err != nil; err != nil {
		log.Print("the TVs: ", err)
	}
}

func (l *tvs) home(id string) *tvHome {
	if i := slices.IndexFunc(l.all, func(h *tvHome) bool { return h.ID == id }); i >= 0 {
		return l.all[i]
	}
	return nil
}

// ---- one thing after the other

func (s *Screen) tellTV(h *tvHome, j tvJob) {
	h.line = append(h.line, j)
	s.nextTV(h)
}

func (s *Screen) nextTV(h *tvHome) {
	for !h.busy && len(h.line) > 0 {
		j := h.line[0]
		h.line = h.line[1:]
		if s.tvs.home(h.ID) != h {
			j.then(s, errors.New(notHere))
			continue
		}
		if !j.key.IsZero() && time.Since(j.key) > keyLate {
			j.then(s, errLate)
			continue
		}
		if h.talk == nil {
			t, err := tv.To(h.Set)
			if err != nil {
				j.then(s, err)
				continue
			}
			h.talk = t
		}
		h.busy = true
		t, later := h.talk, s.later()
		ctx, end := context.WithTimeout(context.Background(), j.most)
		h.stop = end
		go func() {
			err := j.do(ctx, t)
			end()
			now := t.Set
			later <- func(s *Screen) {
				h.busy, h.used = false, time.Now()
				if h.talk != t { // it is not here any more, or has another address
					go t.Rest()
				} else if now.Key != h.Key || !slices.Equal(now.Cards, h.Cards) { // some give a new key now and then
					h.Key, h.Cards = now.Key, now.Cards
					s.writeTVs()
				}
				j.then(s, err)
				s.nextTV(h)
			}
		}()
	}
}

// restTV closes the connection to it
func (h *tvHome) restTV() {
	t := h.talk
	if h.talk = nil; t != nil && !h.busy { // whoever is busy with it closes it afterwards
		go t.Rest()
	}
}

func (s *Screen) tendTVs() {
	l, v := &s.tvs, s.at()
	for _, h := range l.all {
		here := s.looksAt("tvs") || (s.looksAt("tv") || s.looksAt("tvapps")) && v.check == h.ID
		if here && !h.busy && len(h.line) == 0 && time.Since(h.asked) >= askLamps {
			s.lookTV(h)
		}
		if !here && !h.busy && h.talk != nil && time.Since(h.used) >= restsTV {
			h.restTV()
		}
	}
	s.tendJoin()
}

// tendJoin ends it when somebody has gone away from its page
func (s *Screen) tendJoin() {
	v := s.at()
	if j := s.tvs.join; j != nil && (s.resting || s.shut() || v.page != "tvyes" && !(v.page == "words" && v.group == "tv")) {
		s.leaveJoin()
	}
}

func (s *Screen) lookTV(h *tvHome) {
	h.asked = time.Now()
	var is tv.State
	s.tellTV(h, tvJob{most: 8 * time.Second, do: func(ctx context.Context, t *tv.Talk) (err error) {
		is, err = t.Look(ctx)
		return
	}, then: func(s *Screen, err error) {
		if s.tvs.home(h.ID) != h {
			return
		}
		was := h.is
		if h.is, h.mute = is, err == nil && !is.Known; err != nil {
			h.is, h.why = tv.State{}, err.Error()
			return
		}
		h.seen = time.Now()
		if was != is || !is.Known || is.On { // what went wrong while it was off is over
			h.why = ""
		}
		if is.On && time.Since(h.listed) >= listsTV {
			s.listTV(h)
		}
	}})
}

// listTV asks for its apps and inputs. Without an answer the old list stays
func (s *Screen) listTV(h *tvHome) {
	h.listed = time.Now()
	var all []tv.Choice
	s.tellTV(h, tvJob{most: 15 * time.Second, do: func(ctx context.Context, t *tv.Talk) (err error) {
		all, err = t.Choices(ctx)
		return
	}, then: func(s *Screen, err error) {
		for i := range all {
			all[i].Name = plain.Replace(all[i].Name)
		}
		if err == nil && len(all) > 0 && !slices.Equal(all, h.Choices) && s.tvs.home(h.ID) == h {
			h.Choices = all
			s.writeTVs()
		}
	}})
}

// tvWish is something that somebody wants of a TV, and what has become of it
type tvWish struct {
	done bool
	was  bool // it was so before
	why  string
}

func (w *tvWish) ends(h *tvHome) ends {
	h.touched = time.Time{} // this was the list itself
	return func(s *Screen) (bool, string) {
		if w.was {
			s.once.past("was off")
		}
		return w.done, w.why
	}
}

// wantsTV does one thing there and says on its page what went wrong
func (s *Screen) wantsTV(h *tvHome, j tvJob) *tvWish {
	w := &tvWish{}
	s.wishTV(h, w, j)
	return w
}

func (s *Screen) wishTV(h *tvHome, w *tvWish, j tvJob) {
	then := j.then
	j.then = func(s *Screen, err error) {
		if err != nil && s.tvs.home(h.ID) != h {
			err = errors.New(notHere)
		}
		if w.done = true; err != nil {
			w.why = err.Error()
		}
		if err != errLate {
			h.why = w.why
		}
		if then != nil {
			then(s, err)
		}
	}
	s.tellTV(h, j)
}

// powerTV switches it on or off. It is not done before the TV says so
func (s *Screen) powerTV(h *tvHome, on bool) *tvWish {
	if h.goes != "" { // it is on its way, and with one key for both a second press would turn it around
		return &tvWish{done: true, why: "it goes " + h.goes + " just now"}
	}
	h.line = slices.DeleteFunc(h.line, func(j tvJob) bool { // this counts more than keys that still wait
		if j.key.IsZero() {
			return false
		}
		j.then(s, errLate)
		return true
	})
	h.goes, h.why, h.touched = pick(on, "on", "off"), "", time.Now()
	calls := s.wakesTV()
	was := false
	w := &tvWish{}
	then := func(s *Screen, err error) {
		h.goes = ""
		switch {
		case err == nil:
			w.was, h.is, h.mute, h.seen, h.asked = was, tv.State{Known: true, On: on}, false, time.Now(), time.Now()
			return
		case errors.Is(err, tv.ErrMute):
			h.mute = true
		case errors.Is(err, tv.ErrAway) && !on:
			w.why = "it does not answer, so it may be off already"
		case errors.Is(err, tv.ErrAway) && len(h.Cards) == 0:
			w.why = "it does not answer, and I do not know the number of its network card to wake it"
		}
		h.is, h.why = tv.State{}, w.why
	}
	s.wishTV(h, w, tvJob{most: pick(on, goesOn, goesOff), do: func(ctx context.Context, t *tv.Talk) (err error) {
		if on {
			return t.On(ctx, calls)
		}
		was, err = t.Off(ctx)
		return
	}, then: then})
	return w
}

// wakesTV calls network cards, on whichever goroutine
func (s *Screen) wakesTV() func([]string) {
	root, cable := s.root, s.plug.Card
	return func(cards []string) { shout(root, cable, cards) }
}

// pressTV is a key, n times
func (s *Screen) pressTV(h *tvHome, key string, n int) *tvWish {
	if len(h.line) >= mostKeys {
		return &tvWish{done: true, why: "it is busy"}
	}
	return s.wantsTV(h, tvJob{most: 12 * time.Second, key: time.Now(), do: func(ctx context.Context, t *tv.Talk) error {
		for i := range n {
			if i > 0 {
				time.Sleep(150 * time.Millisecond)
			}
			if err := t.Press(ctx, key); err != nil {
				return err
			}
		}
		return nil
	}, then: func(s *Screen, err error) {
		if errors.Is(err, tv.ErrOff) {
			h.is, h.mute, h.seen, h.why = tv.State{Known: true}, false, time.Now(), ""
		}
	}})
}

// toggleTV is the one key of a TV that does not say whether it is on. Whoever presses it sees the TV
func (s *Screen) toggleTV(h *tvHome) {
	h.touched = time.Now()
	s.wantsTV(h, tvJob{most: 15 * time.Second, key: time.Now(), do: func(ctx context.Context, t *tv.Talk) error { return t.Toggle(ctx) }})
}

// startTV shows an app or an input there, and switches it on before that
func (s *Screen) startTV(h *tvHome, x tv.Choice) *tvWish {
	calls := s.wakesTV()
	h.touched = time.Now()
	return s.wantsTV(h, tvJob{most: goesOn + 10*time.Second, do: func(ctx context.Context, t *tv.Talk) error {
		if is, err := t.Look(ctx); errors.Is(err, tv.ErrAway) || err == nil && is.Known && !is.On {
			if err := t.On(ctx, calls); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		return t.Choose(ctx, x)
	}})
}

// ---- adding one

func nearTVs(ctx context.Context) []tv.Set {
	var all []tv.Seen
	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		all = tv.Search(ctx, 3*time.Second)
	}()
	some := view.Browse(ctx, 2*time.Second, tv.Service)
	wait.Wait()
	for _, v := range some {
		all = append(all, tv.Seen{Kind: "google", Name: v.Name, Address: v.At.Addr().String()})
	}
	return tv.Which(ctx, all)
}

// openTVs is the page on which they come. Opening it is the only thing that searches the network
func (s *Screen) openTVs() {
	l := &s.tvs
	l.say, l.good, l.found = "", false, nil
	s.open(visit{page: "tvadd"})
	s.seekTVs()
}

func (s *Screen) seekTVs() {
	l := &s.tvs
	if l.seeking {
		return
	}
	l.seeking, l.sought = true, true
	near, later := l.near, s.later()
	if near == nil {
		near = nearTVs
	}
	go func() {
		ctx, end := context.WithTimeout(context.Background(), 15*time.Second)
		defer end()
		all := near(ctx)
		later <- func(s *Screen) {
			l := &s.tvs
			l.seeking, l.found = false, nil
			moved := false
			for _, p := range all {
				if h := l.home(p.ID); h == nil {
					p.Name = plain.Replace(p.Name)
					l.found = append(l.found, p)
				} else if h.Address != p.Address && !h.busy && h.why != "" { // the router has given it another one. Its certificate still has to be the same
					h.restTV()
					h.Address, h.why, h.asked, moved = p.Address, "", time.Time{}, true
				}
			}
			if moved {
				s.writeTVs()
			}
		}
	}()
}

// tryTV finds out what is at an address that somebody has typed
func (s *Screen) tryTV(address string) {
	l, later := &s.tvs, s.later()
	if l.busy != "" {
		return
	}
	l.busy, l.say, l.good = "I ask what is at "+address+"…", "", false
	go func() {
		ctx, end := context.WithTimeout(context.Background(), 20*time.Second)
		defer end()
		p, err := tv.Who(ctx, address)
		later <- func(s *Screen) {
			l := &s.tvs
			switch l.busy = ""; {
			case err != nil:
				l.say = address + ": " + err.Error() + "."
			case s.at().page == "tvadd":
				p.Name = plain.Replace(p.Name)
				s.joinTV(p)
			}
		}
	}()
}

// joinTV asks the TV, and the TV asks a person
func (s *Screen) joinTV(p tv.Set) {
	l, later := &s.tvs, s.later()
	if l.home(p.ID) == nil && len(l.all) >= mostTVs {
		l.say, l.good = fmt.Sprintf("I cannot keep more than %d of these.", mostTVs), false
		return
	}
	if s.leaveJoin(); s.at().page != "tvyes" {
		s.open(visit{page: "tvyes"})
	}
	ctx, end := context.WithTimeout(context.Background(), sayYes)
	j := &tvJoin{set: p, until: time.Now().Add(sayYes), stop: end, busy: true}
	l.join = j
	go func() {
		var pair *tv.Pairing
		var err error
		if tv.ShowsCode(p.Kind) {
			pair, err = tv.Begin(ctx, p)
		} else {
			p, err = tv.Pair(ctx, p)
		}
		later <- func(s *Screen) {
			s.tendJoin()
			gone := s.tvs.join != j
			if err == nil && pair == nil && !s.tvs.same(p) {
				err = tv.ErrOther
			}
			j.busy = false
			switch {
			case err == nil && pair == nil: // also when somebody was quicker with going back than the TV with its answer
				if end(); !gone {
					s.tvs.join = nil
				}
				s.keepTV(p, !gone)
			case gone && pair != nil:
				go pair.Close()
			case gone:
			case err != nil:
				j.why, j.until = upper(err.Error())+".", time.Time{}
			default:
				j.pair = pair
				s.writeTV("code")
			}
		}
	}()
}

// codeTV is what somebody has read from the TV
func (s *Screen) codeTV(code string) {
	j, later := s.tvs.join, s.later()
	if j == nil || j.pair == nil || j.busy {
		return
	}
	j.busy, j.why = true, ""
	go func() {
		ctx, end := context.WithTimeout(context.Background(), 20*time.Second)
		p, err := j.pair.Finish(ctx, code)
		end()
		later <- func(s *Screen) {
			s.tendJoin()
			gone := s.tvs.join != j
			if err == nil && !s.tvs.same(p) {
				err = tv.ErrOther
			}
			switch j.busy = false; {
			case err == nil:
				if !gone {
					s.tvs.join = nil
				}
				s.keepTV(p, !gone)
			case errors.Is(err, tv.ErrCode):
				j.why = upper(err.Error()) + ". Look once more."
			default:
				j.why = upper(err.Error()) + "."
				go j.pair.Close()
				j.pair = nil
			}
		}
	}()
}

// works says whether somebody is adding one, or wants something of one
func (l *tvs) works() bool {
	return l.join != nil || l.seeking || l.busy != "" || slices.ContainsFunc(l.all, func(h *tvHome) bool { return h.busy || len(h.line) > 0 })
}

func (s *Screen) leaveJoin() {
	if j := s.tvs.join; j != nil {
		if j.stop(); j.pair != nil {
			go j.pair.Close()
		}
		s.tvs.join = nil
	}
}

// same says that this is not somebody else with the number of a TV that is here already. A new
// certificate counts only after its owner has taken the old one away
func (l *tvs) same(p tv.Set) bool {
	h := l.home(p.ID)
	return h == nil || h.Print == p.Print
}

// keepTV keeps it. here says that somebody still looks, and gets to the page on which it can have a name
func (s *Screen) keepTV(p tv.Set, here bool) {
	l := &s.tvs
	h := l.home(p.ID)
	if h != nil {
		h.restTV()
		p.Name = h.Name // as its owner calls it
		h.Set, h.why, h.asked, h.listed = p, "", time.Time{}, time.Time{}
	} else {
		h = &tvHome{Set: p}
		h.Name = l.free(p.Name, h)
		l.all = append(l.all, h)
	}
	l.found = slices.DeleteFunc(l.found, func(o tv.Set) bool { return o.ID == p.ID })
	s.writeTVs()
	s.newTVs()
	if l.say, l.good = h.Name+" is here now.", true; here {
		s.way = append(s.way[:1], visit{page: "tvs"}, visit{page: "tv", check: h.ID})
	}
	s.lookTV(h)
}

func (s *Screen) removeTV(id string) {
	l := &s.tvs
	if h := l.home(id); h != nil {
		if h.stop != nil { // also what is still at work there
			h.stop()
		}
		h.restTV()
	}
	l.all = slices.DeleteFunc(l.all, func(h *tvHome) bool { return h.ID == id })
	l.sure, l.say = "", ""
	s.writeTVs()
	s.newTVs()
}

// newTVs takes back what was offered about them: the same name can mean another one now
func (s *Screen) newTVs() {
	s.offers = slices.DeleteFunc(s.offers, func(do string) bool { return strings.HasPrefix(strings.ToLower(do), "tv") })
}

// writeTV opens the keys for an address, a code or a name
func (s *Screen) writeTV(what string) {
	s.typed, s.typing, s.signs, s.big, s.readable = "", true, false, what != "address", false
	s.open(visit{page: "words", group: "tv", check: what})
}

func (s *Screen) tvTyped() {
	what, said := s.at().check, strings.TrimSpace(s.typed)
	s.back()
	s.typed, s.typing = "", false
	l := &s.tvs
	switch {
	case said == "":
	case what == "code":
		s.codeTV(said)
	case what == "name":
		if h := l.home(s.at().check); h != nil && calledSo(said) != "" {
			h.Name, l.say = l.free(said, h), ""
			s.writeTVs()
			s.newTVs()
		}
	case !tv.Good(said):
		l.say, l.good = "It needs an address of this house, like 192.168.1.30.", false
	default:
		s.tryTV(said)
	}
}

// ---- in words, see can.go

func (l *tvs) names() (all []string) {
	for _, h := range l.all {
		all = append(all, h.Name)
	}
	return
}

// free makes a name that no other one has. A second TV with the name of the first is "TV 2", and stays
// it: buttons that somebody has kept know them by their names
func (l *tvs) free(name string, own *tvHome) string {
	name = cmp.Or(calledSo(name), "TV")
	for n, bare := 2, name; slices.ContainsFunc(l.all, func(h *tvHome) bool { return h != own && strings.EqualFold(h.Name, name) }); n++ {
		more := fmt.Sprint(" ", n)
		r := []rune(bare)
		name = strings.TrimSpace(string(r[:min(len(r), mostName-len(more))])) + more
	}
	return name
}

// tvWords are what somebody says about them, for a sentence in which a plug is named as well, see named.go
func (s *Screen) tvWords() (all []string) {
	if len(s.tvs.all) > 0 {
		all = append(s.tvs.names(), "TV television telly")
	}
	return
}

// canTV is what somebody can want from them. The model hears their names, and which are on when that is
// known just now. "Lights off" is nothing for them
func (s *Screen) canTV(acts *[]act, add func(do, title, small, why string, run func(*Screen)), each func(what, name, title, small, why string, run func(*Screen))) {
	all := s.tvs.all
	if len(all) == 0 {
		add("tvs", "Look for TVs", "In this network", "control a TV of the house: switch it off or on, louder, another app; none is known here yet, so this looks for them first", func(s *Screen) {
			s.open(visit{page: "tvs"})
			s.openTVs()
		})
		return
	}
	last := func() *act { return &(*acts)[len(*acts)-1] }
	names, now := s.tvs.names(), ""
	bare := bareNames(names)
	for i, h := range all {
		if h.is.Known && time.Since(h.seen) < time.Minute {
			now += "; " + names[i] + " is " + pick(h.is.On, "on", "off") + " now"
		}
	}
	for i, h := range all {
		name := names[i]
		show := func(s *Screen) { s.open(visit{page: "tv", check: h.ID}) }
		// one is an act that comes to its end by itself, so it can be in a list as well
		one := func(what, title, small, why string, do func(*Screen) *tvWish) {
			each(what, name, title, small, why, func(s *Screen) { show(s); do(s) })
			last().does = func(s *Screen) ends {
				if s.tvs.home(h.ID) != h {
					return endsNow(notHere)
				}
				if h.touched.After(s.once.began) {
					return endsNow(meanwhile)
				}
				return do(s).ends(h)
			}
		}
		each("tv open", name, "Control "+name, "Arrows, volume and apps", "show the keys of a remote control for one TV: arrows, pause, volume, apps, inputs"+now, show)
		one("tv off", "Switch off "+name, "The TV", "switch one TV off. Without a room the likeliest one", func(s *Screen) *tvWish { return s.powerTV(h, false) })
		last().or, last().tv = "switch off "+name+"\ntv off "+bare[i], h
		one("tv on", "Switch on "+name, "The TV. Some cannot be woken from here", "switch one TV on", func(s *Screen) *tvWish { return s.powerTV(h, true) })
		last().or, last().tv = "switch on "+name+"\ntv on "+bare[i], h
		one("tv louder", name+" louder", "Three steps", "make a TV louder", func(s *Screen) *tvWish { return s.pressTV(h, "louder", threeKeys) })
		one("tv quieter", name+" quieter", "Three steps", "make a TV quieter", func(s *Screen) *tvWish { return s.pressTV(h, "quieter", threeKeys) })
		one("tv mute", "Mute "+name, "Or its sound back, if it is mute", "switch the sound of a TV off, or on again", func(s *Screen) *tvWish { return s.pressTV(h, "mute", 1) })
	}
	add("tv start", "Your TVs", "", "start an app on a TV or choose an input there. APP is what the owner wants to see, like Netflix or HDMI 1, and NAME is one of the TVs. For example: tv start Netflix on "+names[0], func(s *Screen) { s.open(visit{page: "tvs"}) })
	last().of, last().fill = "tv start APP on NAME", func(said string) (act, bool) { return tvSaid(said, all, names, bare) }
}

// bareNames are what a model makes of them at times: "Bedroom" for the Bedroom TV. That counts while no
// other one can be meant, else the full name stands here as well
func bareNames(names []string) []string {
	bare := make([]string, len(names))
	for i, n := range names {
		bare[i] = n
		if w := strings.Fields(n); len(w) > 1 && strings.EqualFold(w[len(w)-1], "TV") {
			bare[i] = strings.Join(w[:len(w)-1], " ")
		}
	}
	out := slices.Clone(bare)
	for i, b := range bare {
		for j := range names {
			if j != i && (strings.EqualFold(b, names[j]) || strings.EqualFold(b, bare[j])) {
				out[i] = names[i]
			}
		}
	}
	return out
}

// tvSaid is an app or an input on one of them
func tvSaid(said string, all []*tvHome, names, bare []string) (act, bool) {
	for i, h := range all {
		n := len(said) - len(names[i]) - len(" on ")
		if n < 1 || !strings.EqualFold(said[n:], " on "+names[i]) {
			if n = len(said) - len(bare[i]) - len(" on "); n < 1 || !strings.EqualFold(said[n:], " on "+bare[i]) {
				continue
			}
		}
		show := func(s *Screen) { s.open(visit{page: "tv", check: h.ID}) }
		x, ok := findChoice(h.Choices, said[:n])
		if !ok { // its page is the next best thing, and the button says why
			small := "I do not find that app on its list"
			if len(h.Choices) == 0 {
				small = "It has not told me which apps it has"
			}
			return act{deed: deed{"tv start " + said, "Control " + names[i], small}, run: show}, true
		}
		do := func(s *Screen) *tvWish { return s.startTV(h, x) }
		return act{deed: deed{"tv start " + x.Name + " on " + names[i], x.Name + " on " + names[i], "If the TV is off, it goes on first"}, run: func(s *Screen) { show(s); do(s) },
			does: func(s *Screen) ends {
				if s.tvs.home(h.ID) != h {
					return endsNow(notHere)
				}
				if h.touched.After(s.once.began) {
					return endsNow(meanwhile)
				}
				return do(s).ends(h)
			}}, true
	}
	return act{}, false
}

// findChoice is the one that somebody means: "disney plus" is Disney+, and "prime video" may be Amazon's
func findChoice(all []tv.Choice, said string) (tv.Choice, bool) {
	bare := func(t string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				return r
			}
			return -1
		}, strings.ToLower(strings.ReplaceAll(t, "+", " plus ")))
	}
	want := bare(said)
	var some []tv.Choice
	for _, x := range all {
		n := bare(x.Name)
		if n == want && n != "" {
			return x, true
		}
		if len(want) >= 4 && strings.Contains(n, want) || len(n) >= 4 && strings.Contains(want, n) {
			some = append(some, x)
		}
	}
	if len(some) == 1 {
		return some[0], true
	}
	return tv.Choice{}, false
}
