// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"time"

	"bytesos/cable"
)

// signPages are the pages that a computer reads to say this
func signPages(signs ...int) []byte {
	in := make([]byte, cable.Signs*cable.SignStep/aPage)
	for _, s := range signs {
		in[s*cable.SignStep/aPage] = 1
	}
	return in
}

// says: a second later it has said this
func (r *reader) says(signs ...int) *reader {
	r.now = r.now.Add(time.Second)
	r.of.look(make([]byte, len(r.of.seen)), r.now)
	r.of.signs(signPages(signs...), r.now)
	return r
}

// thinker is a reader that decides how the next start goes, second after second
type thinker struct {
	*reader
	g     guide
	is    *cable.Way
	cut   int
	uefi  bool
	ahead int           // how its reads look from here
	looks time.Duration // so long after its first look at the drive it starts from it
}

func newThinker(t *testing.T) *thinker {
	r := &thinker{reader: newReader(t), looks: 2 * time.Second}
	r.anew()
	if len(r.of.drivers) != 3 {
		t.Fatal(r.of.drivers)
	}
	return r
}

// anew: another computer, of which nothing is known
func (r *thinker) anew() {
	r.of.fresh(howFar{now: cable.Way{Number: 1}, next: cable.Way{Number: 1}})
	clear(r.of.seen)
	r.g = guide{of: r.of, was: r.of.far}
}

func (r *thinker) step(in, signs []byte) *thinker {
	r.now = r.now.Add(time.Second)
	r.g.step(in, signs, false, true, true, r.is, r.now)
	return r
}

func (r *thinker) reads(from, to float64, parts ...string) *thinker {
	return r.step(r.pages(from, to, parts...), signPages())
}

func (r *thinker) hears(signs ...int) *thinker {
	return r.step(make([]byte, len(r.of.seen)), signPages(signs...))
}

func (r *thinker) waits(d time.Duration) *thinker {
	for range int(d / time.Second) {
		r.hears()
	}
	return r
}

func join(all ...[]byte) []byte {
	in := make([]byte, len(all[0]))
	for _, b := range all {
		for i := range b {
			in[i] |= b[i]
		}
	}
	return in
}

// starts reads all of it, as after switching on. The computer itself looks at the first sector before that
func (r *thinker) starts() *thinker {
	r.waits(6 * time.Second)
	if r.looks > 0 {
		if r.reads(0, 1, "top"); r.uefi {
			r.reads(0, .01, "partition")
		}
		r.waits(r.looks)
	}
	first := []string{"core"}
	if r.uefi {
		first = []string{"shim", "grub"}
	}
	switch r.ahead {
	case 0:
		r.reads(0, 1, first...).reads(0, 1, "menu").reads(0, 1, "kernel", "system")
	case 1: // the memory fetches what lies beside it, and it reads the beginning twice
		r.step(join(r.pages(0, 1, "core", "shim", "grub", "menu"), r.pages(0, .4, "kernel", "system")), signPages())
		r.step(join(r.pages(0, 1, "core"), r.pages(.4, 1, "kernel", "system")), signPages())
	case 2: // all that takes one look, or a little of it comes later
		r.step(join(r.pages(0, .8, first...), r.pages(0, 1, "menu"), r.pages(0, .7, "kernel", "system")), signPages())
		r.step(join(r.pages(.7, 1, first...), r.pages(.6, 1, "kernel", "system")), signPages())
	}
	return r
}

func (r *thinker) next(number int, without ...string) *thinker {
	r.t.Helper()
	if want := (cable.Way{Number: number, Without: without}); !r.of.far.next.Is(want) {
		r.t.Errorf("the next way is %v and not %v. It %v", r.of.far.next, want, r.of.far)
	}
	return r
}

const (
	ehci = iota // the drivers on the pretended drive
	ahci
	aic
)

func begins(n int) int { return cable.SignBegins(n) }
func done(n int) int   { return cable.SignDone(n) }

func TestWays(t *testing.T) {
	const s = time.Second
	well := []int{cable.SignAwake, cable.SignSeen}
	silent := func(r *thinker) { r.starts().waits(155 * s) }
	for name, does := range map[string]func(r *thinker){
		"it never says anything: each new start asks less of it, and after the last way all begins again": func(r *thinker) {
			r.starts().next(1).waits(140 * s).next(1).waits(15 * s).next(2)
			silent(r)
			r.next(3)
			silent(r)
			r.next(1)
			r.starts().next(1).waits(155 * s).next(2)
		},
		"the second way helps, and stays": func(r *thinker) {
			silent(r)
			r.starts().hears(cable.SignRuns).next(2).waits(5 * s).hears(well...).waits(5 * time.Minute).next(2)
			r.starts().hears(cable.SignRuns).hears(well...).next(2)
		},
		"it was only slow": func(r *thinker) {
			silent(r)
			r.next(2).hears(cable.SignRuns).next(1)
		},
		"a driver stands still, and everything with it": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(ehci), done(ehci), begins(ahci))
			if r.of.far.part != "ahci" {
				t.Errorf("it is at %q", r.of.far.part)
			}
			r.hears(done(ahci), begins(aic)).waits(95*s).next(1).waits(10*s).next(1, "aic7xxx")
			r.reads(0, 0.2, "core") // somebody has switched it off and on. That is no sign of life
			r.next(1, "aic7xxx")
			r.starts().hears(cable.SignRuns, begins(ehci), done(ehci), begins(ahci), done(ahci)).hears(well...).next(1, "aic7xxx")
		},
		"each start looks different from here": func(r *thinker) {
			for i, ahead := range []int{1, 0, 2, 1, 2, 0, 0, 1} {
				was, n := r.of.far.anew, r.g.w.fails
				r.ahead, r.uefi = ahead, i%3 == 2
				if r.starts().hears(cable.SignRuns).hears(begins(ahci), done(ahci)); r.of.far.anew.Equal(was) == (i > 0) {
					t.Errorf("start %d: nobody has seen it", i)
				}
				if i > 0 && i < 3 && r.g.w.fails != n+1 {
					t.Errorf("start %d counts as %d", i, r.g.w.fails-n)
				}
				if r.of.far.came != 1 || r.of.far.stage != farRuns {
					t.Error("start", i, r.of.far)
				}
			}
		},
		"this device was too busy to look, and then all of a start came at once": func(r *thinker) {
			for range 2 {
				r.starts().hears(cable.SignRuns).hears(begins(ahci)).waits(3 * s)
			}
			r.waits(6*s).next(1, "ahci").step(r.pages(0, 1, "core", "menu", "kernel", "system"), signPages(cable.SignRuns, begins(ehci), done(ehci)))
			if r.next(1, "ahci"); !r.of.far.now.Is(cable.Way{Number: 1, Without: []string{"ahci"}}) || r.of.far.came != 1 {
				t.Error("it has started the way", r.of.far.now)
			}
			r.hears(well...).waits(101*s).next(1, "ahci")
		},
		"the menu was gone before anybody looked": func(r *thinker) {
			silent(r)
			r.waits(6*s).next(2).reads(0, 1, "core").reads(.2, .9, "kernel") // on this small drive the menu lies in the first page of it
			if r.of.far.stage != farLoads || r.of.far.now.Number != 2 {
				t.Error(r.of.far, r.of.far.now)
			}
		},
		"it reads this and that while it stands still": func(r *thinker) {
			r.starts().waits(100*s).reads(0, 1, "top", "partition").waits(40 * s).next(1).waits(12 * s).next(2)
		},
		"it falls over again and again after it has looked at itself": func(r *thinker) {
			for range 2 {
				r.starts().hears(cable.SignRuns).hears(well...).waits(10 * s).next(1)
			}
			r.starts().hears(cable.SignRuns).hears(well...).next(2).waits(98 * s).next(2).waits(3 * s).next(1) // else it is well after all
		},
		"all that comes within the same second": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(aic), done(aic), begins(ehci), done(ehci), begins(ahci))
			if r.of.far.part != "ahci" || r.of.far.came != 2 {
				t.Errorf("it is at %q after %d", r.of.far.part, r.of.far.came)
			}
			r.starts().hears(cable.SignRuns, begins(aic), done(aic), begins(ehci), done(ehci), begins(ahci)).next(1, "ahci")
		},
		"it goes on without the driver, and the next start does not wait for it again": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(aic)).waits(62*s).next(1).hears(begins(ahci)).next(1, "aic7xxx")
			r.hears(done(ahci)).hears(well...).next(1, "aic7xxx")
		},
		"the driver was the last one": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(aic)).waits(62*s).hears(well...).next(1, "aic7xxx")
			r = newThinker(r.t)
			r.starts().hears(cable.SignRuns, begins(aic)).waits(62*s).hears(cable.SignSeen).next(1, "aic7xxx")
		},
		"after that one, another stands still": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(aic)).waits(62*s).hears(begins(ahci)).waits(102*s).next(1, "aic7xxx", "ahci")
		},
		"the driver comes back late: it is only slow, and stays": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(aic)).waits(62*s).hears(begins(ahci)).hears(done(ahci)).next(1, "aic7xxx")
			r.hears(done(aic)).next(1).hears(well...).next(1)
		},
		"while one hangs the others wait for it, and are not to blame": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(aic)).waits(60 * s).hears(begins(ahci)).waits(10 * s).hears(begins(ehci)).waits(10 * s)
			r.hears(well...).next(1, "aic7xxx")
		},
		"a word was lost: that a driver came back": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(ehci)).hears(begins(ahci)).hears(done(ahci), begins(aic)).waits(5 * s).hears(well...).next(1)
			r.waits(5 * time.Minute).next(1)
			if len(r.of.far.behind) > 0 || r.of.far.part != "" {
				t.Error(r.of.far)
			}
		},
		"a word was lost: that the last driver came back": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(aic)).hears(cable.SignAwake).waits(95 * s).next(1).waits(10 * s).next(2) // and not without the driver
		},
		"a word came late: that it had begun": func(r *thinker) {
			r.starts().hears(cable.SignRuns, done(ehci)).hears(begins(ehci)).waits(50 * s).next(1).hears(well...).next(1)
		},
		"a word that nobody knows": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(900)).waits(5 * s).hears(done(900)).hears(well...).next(1)
		},
		"it stands still between two signs": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(ehci), done(ehci)).waits(95 * s).next(1).waits(10 * s).next(2)
			r.reads(0, 0.2, "core")
			r.next(2)
		},
		"it falls over before it says anything, faster than anybody looks": func(r *thinker) {
			r.starts().next(1).starts().next(1).starts().next(2)                  // what this one needs is there before it falls
			r.starts().next(2).starts().next(2).starts().next(3).starts().next(3) // and so on
		},
		"it falls over at a driver, again and again": func(r *thinker) {
			fall := func() *thinker {
				return r.starts().hears(cable.SignRuns, begins(ehci), done(ehci), begins(ahci)).waits(30 * s)
			}
			fall().next(1)
			fall().next(1, "ahci")
			r.starts().hears(cable.SignRuns, begins(ehci), done(ehci)).hears(well...).next(1, "ahci")
		},
		"it is slow, and then falls over at a driver": func(r *thinker) {
			for i := range 2 {
				silent(r)
				r.next(2).hears(cable.SignRuns).next(1).hears(begins(ahci)).next(1, []string{"ahci"}[:i]...)
			}
			r.starts().waits(155*s).hears(cable.SignRuns, begins(ehci)).next(1, "ahci")
		},
		"it falls over between two signs": func(r *thinker) {
			fall := func() *thinker { return r.starts().hears(cable.SignRuns, begins(ehci), done(ehci)).waits(33 * s) }
			fall().next(1)
			fall().next(1)
			fall().next(2)
		},
		"it falls over here and there": func(r *thinker) {
			for i, at := range []int{ehci, ahci, aic} {
				r.starts().hears(cable.SignRuns, begins(at)).waits(time.Duration(i) * s).next(1)
			}
			r.starts().next(2).hears(cable.SignRuns, begins(ehci)).next(2)
		},
		"it is switched off twice, not at the same place, and all is well there": func(r *thinker) {
			r.starts().waits(10 * s).next(1)
			r.starts().hears(cable.SignRuns, begins(ahci)).waits(9 * s).next(1)
			r.starts().hears(cable.SignRuns, begins(ahci)).hears(done(ahci)).hears(well...).next(1)
			r.waits(101 * s).starts().waits(10 * s).starts().waits(10 * s).next(1) // the count begins again
		},
		"it is switched off while a driver works, and nobody comes back for an hour": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(ahci)).waits(5 * s).off(time.Hour).next(1)
			if r.of.far.off.IsZero() {
				t.Error("nobody sees that it is off")
			}
			r.starts().hears(cable.SignRuns, begins(ahci)).waits(5 * s).hears(done(ahci)).hears(well...).next(1)
		},
		"a faster port took over for a moment, and then the driver hangs": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(ehci)).off(2*s).hears(done(ehci), begins(ahci)).waits(102*s).next(1, "ahci")
		},
		"the computer is without power": func(r *thinker) {
			r.starts().waits(5 * s)
			r.of.port(false, false, r.now)
			r.waits(155 * s).next(1)
		},
		"the port sleeps while it unpacks, but it has power": func(r *thinker) {
			r.starts()
			for range 155 {
				r.of.port(false, true, r.now)
				r.hears()
			}
			r.next(2)
		},
		"somebody switches it off while it loads, again and again": func(r *thinker) {
			for range 6 {
				r.waits(6 * s)
				r.reads(0, 1, "core")
				r.reads(0, 1, "menu")
				r.reads(0, 0.6, "kernel", "system")
				r.next(1)
			}
			r.starts().next(1)
		},
		"it was well once, and hangs at the next start": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(ehci), done(ehci)).hears(well...).next(1)
			r.starts().hears(cable.SignRuns, begins(ehci)).waits(105*s).next(1, "ehci_pci")
		},
		"what one start has left behind does not count for the next": func(r *thinker) {
			r.starts().hears(cable.SignRuns, begins(aic)).waits(62 * s).hears(begins(ahci)).hears(done(ahci)).hears(well...)
			if r.starts().hears(cable.SignRuns).next(1, "aic7xxx"); len(r.of.far.behind) > 0 || r.of.far.came > 0 {
				t.Error(r.of.far.behind)
			}
		},
		"it talks over the cable, whatever its signs say": func(r *thinker) {
			silent(r)
			r.next(2).is = &cable.Way{Number: 1}
			r.waits(3 * time.Minute).next(1)
			if !r.of.far.well {
				t.Error("it is not well")
			}
			// Reading the whole drive for an installation is no start that went wrong
			r.is = nil
			r.starts().waits(3 * time.Minute).next(1)
		},
		"it knows better how it has started": func(r *thinker) {
			r.is = &cable.Way{Number: 2, Without: []string{"ahci"}} // it has read nothing here, so it starts from its own disk
			r.waits(s).next(2, "ahci")
			r.starts().next(2, "ahci")
		},
		"it does not know how it has started": func(r *thinker) {
			silent(r)
			r.starts().next(2).is = &cable.Way{}
			r.waits(10 * s).next(2)
		},
		"it was well, and then silent once: somebody installs it there": func(r *thinker) {
			r.starts().hears(cable.SignRuns).hears(well...).waits(101 * s)
			r.starts().waits(3 * time.Minute).next(1)
			r.starts().waits(155 * s).next(2)
		},
		"many drivers stand still: then it is not their fault": func(r *thinker) {
			w := cable.Way{Number: 1, Without: []string{"a", "b", "c", "d", "e", "f", "g", "h"}}
			r.of.far.now, r.of.far.next = w, w
			r.starts().hears(cable.SignRuns, begins(aic)).waits(105*s).next(2, w.Without...)
		},
	} {
		t.Run(name, func(t *testing.T) { r := newThinker(t); does(r) })
	}
}

// off is a computer that somebody has switched off. Its port still has power
func (r *thinker) off(d time.Duration) *thinker {
	for range int(min(d, 5*time.Minute) / time.Second) {
		r.of.port(false, true, r.now)
		r.hears()
	}
	r.now = r.now.Add(max(0, d-5*time.Minute))
	r.of.port(true, true, r.now)
	return r.hears()
}

// Many computers, each with a fault of its own or none, and people who are patient or not. Whoever can
// start at all does so after some starts, and nothing is left out of one that has no fault
func TestWaysAtRandom(t *testing.T) {
	const second = time.Second
	for _, one := range []struct {
		name           string
		hangs, falls   bool
		at             int // the driver of the fault, -1 is before it says anything, 9 is after all drivers
		offs           int // somebody switches it off so many times, whenever
		lost           int // so many of 1000 words
		bare, last     bool
		away           int // seconds that it stays off, at most
		starts, spoilt int // no more than so many starts, and so many of 200 that go another way without need
	}{
		{name: "nothing is wrong", at: 5, starts: 1},
		{name: "some words are lost", at: 5, lost: 20, starts: 1, spoilt: 4},
		{name: "switched off once", at: 5, offs: 1, starts: 2, spoilt: 5},
		{name: "switched off once, and the port does not sleep", at: 5, offs: 1, bare: true, starts: 2, spoilt: 5},
		// A computer that is off and one that hangs before its first word look the same, if the port has power
		{name: "switched off once, for some minutes", at: 5, offs: 1, away: 300, starts: 2, spoilt: 110},
		{name: "switched off three times", at: 5, offs: 3, starts: 4, spoilt: 90},
		{name: "hangs at the start", hangs: true, at: -1, starts: 2},
		{name: "falls at the start", falls: true, at: -1, starts: 4},
		{name: "hangs at a driver", hangs: true, at: ahci, starts: 2},
		{name: "falls at a driver", falls: true, at: ahci, starts: 3},
		{name: "falls at a driver, and words are lost", falls: true, at: ahci, lost: 20, starts: 5},
		{name: "hangs between", hangs: true, at: 9, starts: 2},
		{name: "falls between", falls: true, at: 9, starts: 4},
		{name: "falls after it has looked at itself", falls: true, at: 8, starts: 4},
		{name: "hangs at the start, and only the last way helps", hangs: true, at: -1, last: true, starts: 3},
		{name: "falls at the start, and only the last way helps", falls: true, at: -1, last: true, starts: 7},
	} {
		t.Run(one.name, func(t *testing.T) {
			spoilt, without, most := 0, 0, 0
			r := newThinker(t)
			for seed := range uint64(200) {
				rnd := rand.New(rand.NewPCG(seed, 7))
				r.now = r.now.Add(time.Hour) // another computer
				r.anew()
				r.uefi, r.looks = seed%2 == 1, time.Duration(rnd.IntN(10))*second
				say := func(signs ...int) {
					var all []int
					for _, s := range signs {
						if rnd.IntN(1000) >= one.lost {
							all = append(all, s)
						}
					}
					r.hears(all...)
				}
				silent, offs, began := 5+rnd.IntN(115), one.offs, r.now
				wait := func(n int) bool { // false: somebody has switched it off
					for range n {
						if r.hears(); offs > 0 && r.now.Sub(began) > time.Duration(5+r.cut)*second {
							if offs--; one.bare {
								r.waits(time.Duration(5+rnd.IntN(16)) * second)
							} else {
								r.off(time.Duration(5+rnd.IntN(max(16, one.away))) * second)
							}
							r.waits(time.Duration(rnd.IntN(35)) * second)
							return false
						}
					}
					return true
				}
				bad := func(at int) bool { // the fault is there, and this way does not go around it
					w := r.of.far.now
					return one.at == at && (one.hangs || one.falls) && (w.Number == 1 || one.last && w.Number < cable.Ways) && (at < 0 || at > aic || !slices.Contains(w.Without, r.of.drivers[at]))
				}
				start := func() bool {
					began, r.cut, r.ahead = r.now, rnd.IntN(silent+40), rnd.IntN(3)
					r.starts()
					if !bad(-1) && !wait(silent) {
						return false
					}
					if !bad(-1) {
						say(cable.SignRuns)
						for _, d := range []int{ehci, aic, ahci} {
							if slices.Contains(r.of.far.now.Without, r.of.drivers[d]) {
								continue
							}
							if say(begins(d)); bad(d) {
								break
							}
							if n := rnd.IntN(4); !wait(n * n * n) { // most are fast, and some take half a minute
								return false
							}
							say(done(d))
						}
					}
					if bad(-1) || bad(ahci) || bad(9) {
						if one.falls {
							r.waits(time.Duration(rnd.IntN(40)) * second)
						} else {
							r.waits(time.Duration(160+rnd.IntN(200)) * second)
							r.off(time.Duration(5+rnd.IntN(60)) * second)
						}
						return false
					}
					say(cable.SignAwake)
					if say(cable.SignSeen); bad(8) {
						r.waits(time.Duration(rnd.IntN(30)) * second)
						return false
					}
					if rnd.IntN(2) == 0 { // over the cable, and not every computer can do that
						now := r.of.far.now
						r.is = &now
						r.hears()
						r.is = nil
					} else {
						r.waits(101 * second)
					}
					return true
				}
				n := 1
				for ; n < 14 && !start(); n++ {
				}
				most = max(most, n)
				if r.starts(); one.at == 5 && !r.of.far.now.Is(cable.Way{Number: 1}) {
					if len(r.of.far.now.Without) > 0 {
						without++
					}
					if spoilt++; spoilt == one.spoilt+1 {
						t.Errorf("computer %d ends with the way %v", seed, r.of.far.now)
					}
				}
			}
			if t.Logf("%d starts at most, %d of 200 go another way, %d of them without a driver", most, spoilt, without); most > one.starts {
				t.Errorf("one needs %d starts", most)
			}
		})
	}
}

// What the computer says about itself reaches the one who decides
func TestFollowerIsTold(t *testing.T) {
	s := sample(false)
	s.plug, s.follower = Plug{Card: "plug0", Power: true}, &follower{}
	if s.tendHowFar(); s.follower.is.Load() != nil || s.follower.out.Load() {
		t.Error("nobody has said anything, and the cable is in")
	}
	c := &Computer{}
	if err := json.Unmarshal([]byte(`{"way":2,"without":["ahci"]}`), c); err != nil {
		t.Fatal(err)
	}
	s.computer, s.plug.Power = c, false
	if s.tendHowFar(); s.follower.is.Load() == nil || !s.follower.is.Load().Is(cable.Way{Number: 2, Without: []string{"ahci"}}) || !s.follower.out.Load() {
		t.Error(s.follower.is.Load(), s.follower.out.Load())
	}
	s.computer, s.plug.Heard = &Computer{}, true
	if s.tendHowFar(); !s.follower.is.Load().Is(cable.Way{}) || s.follower.out.Load() {
		t.Error(s.follower.is.Load(), s.follower.out.Load())
	}
}

// One look after the other, as the follower does it
func TestGuide(t *testing.T) {
	r := newReader(t)
	g := guide{of: r.of}
	r.of.far.now, r.of.far.next = cable.Way{Number: 1}, cable.Way{Number: 1}
	none, silent := make([]byte, len(r.of.seen)), make([]byte, cable.Signs*cable.SignStep/aPage)
	var is *cable.Way
	power, awake := true, true
	next := func(what string, number int, without ...string) {
		t.Helper()
		if want := (cable.Way{Number: number, Without: without}); !r.of.far.next.Is(want) {
			t.Errorf("%s: the next way is %v and not %v", what, r.of.far.next, want)
		}
	}
	waits := func(d time.Duration) {
		for range int(d / time.Second) {
			r.now = r.now.Add(time.Second)
			g.step(none, silent, false, awake, power, is, r.now)
		}
	}
	reads := func(parts ...[]stretch) {
		in := make([]byte, len(none))
		for _, p := range parts {
			for _, a := range p {
				for i := a.from; i < a.to; i++ {
					in[i] = 1
				}
			}
		}
		r.now = r.now.Add(time.Second)
		g.step(in, silent, false, awake, power, is, r.now)
	}
	hears := func(signs ...int) {
		in := make([]byte, len(silent))
		for _, s := range signs {
			in[s*cable.SignStep/aPage] = 1
		}
		r.now = r.now.Add(time.Second)
		g.step(none, in, false, awake, power, is, r.now)
	}
	starts := func() {
		waits(6 * time.Second)
		reads(r.of.first[0])
		reads(r.of.menu)
		reads(r.of.big)
	}
	more := func() {
		r.now = r.now.Add(time.Second)
		if g.step(none, silent, true, awake, power, is, r.now); r.of.far.stage != farNothing {
			t.Error("it does not begin again:", r.of.far)
		}
	}

	starts()
	hears(cable.SignRuns)
	hears(cable.SignAwake)
	hears(cable.SignSeen)
	waits(101 * time.Second)
	next("all is well", 1)

	// The same computer says nothing any more, and a person taps "Once more" each time, before they switch it on
	for range 4 {
		more()
		starts()
		waits(60 * time.Second)
	}
	next("a person taps", 2)
	more()
	starts()
	if r.of.far.now.Number != 2 {
		t.Error("and it takes the way", r.of.far.now)
	}
	// Tapping while it only takes long: it has started the old way, whatever is ready for the next time
	waits(155 * time.Second)
	next("it takes long", 3)
	more()
	hears(cable.SignRuns)
	if r.of.far.now.Number != 2 {
		t.Error("and it has taken the way", r.of.far.now)
	}
	next("after all", 2)
	// Tapping after it has begun is no start more
	n := g.w.row
	waits(6 * time.Second)
	reads(r.of.first[0])
	more()
	if g.w.row != n+1 {
		t.Error("it counts", g.w.row-n, "starts")
	}
	reads(r.of.menu)
	reads(r.of.big)

	// The cable leads nowhere
	power = false
	waits(4 * time.Minute)
	next("not long", 2)
	waits(2 * time.Minute)
	next("another computer", 1)
	if g.w.row != 0 || r.of.far.stage != farNothing {
		t.Error("the last one still counts:", g.w, r.of.far)
	}
	power = true
	starts()
	if r.of.far.now.Number != 1 {
		t.Error("another computer takes the way", r.of.far.now)
	}
	// After one that was well it is shorter, and there silence counts too
	is = &cable.Way{Number: 1}
	waits(time.Second)
	is, power = nil, false
	waits(61 * time.Second)
	power = true
	starts()
	waits(155 * time.Second)
	next("a silent one after a good one", 2)
	hears(cable.SignRuns, cable.SignBegins(1))
	awake = false
	waits(10 * time.Minute)
	next("it is switched off", 1)
}

func TestPort(t *testing.T) {
	root := t.TempDir()
	if !port(root) {
		t.Error("nothing tells, so it is awake")
	}
	d := root + "/sys/class/udc/a600000.usb/"
	os.MkdirAll(d+"device/gadget.0", 0o755)
	for _, one := range []struct {
		state, suspended string
		want             bool
	}{{"configured", "0", true}, {"configured", "1", false}, {"not attached", "0", false}, {"addressed", "0", true}} {
		os.WriteFile(d+"state", []byte(one.state+"\n"), 0o644)
		os.WriteFile(d+"device/gadget.0/suspended", []byte(one.suspended+"\n"), 0o644)
		if port(root) != one.want {
			t.Error(one)
		}
	}
}

// The cable leads nowhere for a while: then it is most likely another computer
func TestOtherComputer(t *testing.T) {
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	for _, trust := range []bool{true, false} {
		w, most := ways{trust: trust}, pick(trust, 60, 300)
		for i := range most {
			if w.other(false, at.Add(time.Duration(i)*time.Second)) {
				t.Fatal(trust, "after", i)
			}
		}
		w.row, w.menu = 2, true
		if !w.other(false, at.Add(time.Duration(most)*time.Second)) || w.row > 0 || w.trust || w.menu {
			t.Error(trust, "it is still the same", w)
		}
		if w.other(false, at.Add(time.Hour)) {
			t.Error(trust, "once is enough")
		}
		if w.other(true, at.Add(time.Hour)) || w.other(false, at.Add(time.Hour+time.Second)) {
			t.Error(trust, "the cable was in again")
		}
	}
}

func TestWayFile(t *testing.T) {
	b, _ := pretendDrive(t)
	at, w, err := cable.WayAt(bytes.NewReader(b))
	if err != nil || !w.Is(cable.Way{Number: 1}) {
		t.Fatal(at, w, err)
	}
	for _, want := range []cable.Way{{Number: 2}, {Number: 3, Without: []string{"aic7xxx", "e1000e"}}, {Number: 1, Without: []string{"ahci"}}, {Number: 1}} {
		if err := want.Put(inPlace(b), at); err != nil {
			t.Fatal(err)
		}
		if _, is, err := cable.WayAt(bytes.NewReader(b)); err != nil || !is.Is(want) {
			t.Errorf("%v became %v, %v", want, is, err)
		}
	}
	if w := cable.WayOf("quiet plug.way=2 acpi=off plug.without=ahci,Bad;name,e1000e,ahci x"); !w.Is(cable.Way{Number: 2, Without: []string{"ahci", "e1000e"}}) {
		t.Error(w)
	}
	if w := cable.WayOf("plug.way=9"); w.Number != 1 {
		t.Error(w)
	}
	long := "a234567890123456789012345678901234567890" // 40 letters, eight times
	w = cable.Way{Number: 3}
	for i := range 12 {
		w = w.Less(string(rune('a'+i)) + long[1:])
	}
	if len(w.Without) != 8 {
		t.Error(len(w.Without), "drivers are left out")
	}
	before := bytes.Clone(b)
	if err := w.Put(inPlace(b), at); err != nil {
		t.Fatal(err)
	}
	if _, is, err := cable.WayAt(bytes.NewReader(b)); err != nil || !is.Is(w) || !bytes.Equal(b[:at], before[:at]) || !bytes.Equal(b[at+512:], before[at+512:]) {
		t.Error(is, err, "or it has changed more than its own sector")
	}
}

type inPlace []byte

func (m inPlace) WriteAt(b []byte, at int64) (int, error) { return copy(m[at:], b), nil }
