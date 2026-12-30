package main

import (
	"slices"
	"strings"
	"unicode"
)

// On a plug may hang a freezer. A model takes "everything off" for the freezer as well, or "the lamp in
// the kitchen" for the kitchen freezer. So a plug is in a list of several things only when its owner has
// said its whole name, in a sentence of which every word is known here: then there can be no "except",
// no "not", and nothing else that turns it around. A plug that does not pass is no loss. It stays a
// button of its own

// known are the words of such a sentence, besides the names and the rooms of things. A word that could
// leave something out, or that names another moment, does not belong here. They come from sentences that a
// model has invented, and were tried on others that it invented afterwards
var known = strings.Fields("a all along also am an and as at away battery bed both bye can charge charging close command computer computers could cut dark dim do down each every everything flip for full " +
	"get go good half hello hey hi i immediately in kill lamp lamps laptop light lights like m make me my night now of ok okay one pc percent please plug plugs plus power put rest right same screen screens second set shut " +
	"sleep socket sockets switch switches thank thanks the then this time to together too turn up want well with would you your")

// moments are known as well when the thing has a time of its own. Otherwise "the freezer off at ten" is none for now
var moments = strings.Fields("at am pm o clock noon midnight past quarter tonight tomorrow today once daily day days weekday weekdays weekend weekends nights morning mornings evening evenings " +
	"one two three four five six seven eight nine ten eleven twelve fifteen thirty")

// common are those that stand in the name of a plug and mean no certain one: "Night light", "Main switch"
var common = append([]string{"day", "home", "house", "main", "morning", "evening", "office", "off", "on", "one", "out", "outlet", "relay", "room", "work"}, known...)

func wordsOf(text string) []string {
	return strings.FieldsFunc(strings.ToLower(plain.Replace(text)), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// named says whether its owner has asked for this plug by its name, for now or for a moment
func (s *Screen) named(b *bulb, off, timed bool) bool {
	return mentions(s.asked, b, off, timed, s.lamps.bulbs(), s.otherNames()...)
}

func (s *Screen) otherNames() (names []string) {
	for _, m := range s.ours() {
		names = append(names, m.Label)
	}
	return append(names, s.tvWords()...)
}

// A TV has the same rule, because of "everything off but the TV". But people hardly say its whole name, so
// "the TV" will do when there is only one, and with others when its room stands right beside that. And
// because the word is in so many sentences ("TV time", "dark for the TV"), these are all that may stand
// before and after it
var (
	tvIs     = strings.Fields("tv telly television")
	beforeTV = strings.Fields("and but cut kill lamps lights off on out")
	wantsIt  = strings.Fields("put switch turn want") // then on or off comes after it: "everything off, I want the TV" is no off
	afterTV  = strings.Fields("all also and as every everything good in off on out plus the then too")
)

// namedTV says whether its owner has asked for this TV to go off or on
func (s *Screen) namedTV(h *tvHome, off bool) bool {
	names := s.tvs.names()
	bare := bareNames(names)
	all, one, room, calls := s.lamps.bulbs(), "", "", []string{h.Name}
	for i, o := range s.tvs.all {
		in := pick(bare[i] == names[i], "", bare[i])
		if o != h {
			all = append(all, &bulb{Name: o.Name, Room: in})
			continue
		}
		one, room = bare[i], in
	}
	for _, w := range tvIs {
		if calls = append(calls, one+" "+w, w+" in "+one, w+" in the "+one, w+" in my "+one); len(names) == 1 {
			calls = append(calls, w)
		}
	}
	said := wordsOf(s.asked)
	return slices.ContainsFunc(calls, func(name string) bool {
		return mentions(s.asked, &bulb{Name: name, Room: room}, off, false, all, s.otherNames()...) && besideTV(said, wordsOf(name), wordsOf(one), off)
	})
}

// besideTV looks at the words around its name
func besideTV(said, name, room []string, off bool) (ok bool) {
	if !slices.ContainsFunc(said, func(w string) bool {
		return w == "on" && !off || off && slices.Contains([]string{"cut", "kill", "off", "out"}, w)
	}) {
		return false
	}
	bare := func(w string) bool { return w != "the" && w != "my" }
	for i := 0; i+len(name) <= len(said); i++ {
		end := i + len(name)
		if !slices.Equal(said[i:end-1], name[:len(name)-1]) || strings.TrimSuffix(said[end-1], "s") != strings.TrimSuffix(name[len(name)-1], "s") {
			continue
		}
		before, after := slices.DeleteFunc(slices.Clone(said[:i]), func(w string) bool { return !bare(w) }), said[end:]
		if n := len(before); n > 0 && !slices.Contains(beforeTV, before[n-1]) &&
			!(slices.Contains(wantsIt, before[n-1]) && slices.ContainsFunc(after, func(w string) bool { return w == "on" || w == "off" })) {
			return false
		}
		if len(after) > 0 && !slices.Contains(afterTV, after[0]) {
			return false
		}
		if len(after) > 0 && after[0] == "in" { // in which room
			if n := slices.IndexFunc(after[1:], bare); n < 0 || !slices.Contains(room, after[1+n]) {
				return false
			}
		}
		ok = true
	}
	return
}

func mentions(asked string, b *bulb, off, timed bool, all []*bulb, others ...string) bool {
	said, name := wordsOf(asked), wordsOf(b.Name)
	var things, rooms []string
	for _, o := range append(slices.Clone(all), b) {
		things, rooms = append(things, wordsOf(o.Name)...), append(rooms, wordsOf(o.Room)...)
	}
	for _, o := range others { // but not the 2 of "Dell 2": in "the freezer off at 2" it is a time
		things = append(things, slices.DeleteFunc(wordsOf(o), func(w string) bool { return len(w) < 3 && strings.Trim(w, "0123456789") == "" })...)
	}
	for i, w := range said {
		digits := strings.Trim(w, "0123456789") == ""
		switch {
		case slices.Contains(known, w), slices.Contains(things, w), slices.Contains(things, strings.TrimSuffix(w, "s")), slices.Contains(rooms, w):
		case w == "on", w == "off", w == "out" && off, w == "but" && !off:
		case timed && (digits || slices.Contains(moments, w)):
		case digits && (i > 0 && said[i-1] == "to" || i+1 < len(said) && said[i+1] == "percent"): // so bright
		default:
			return false
		}
	}
	if !slices.ContainsFunc(name, func(w string) bool { return !slices.Contains(common, w) && !slices.Contains(rooms, w) }) {
		return false
	}
	for _, o := range all { // another one with that name, or a longer name that has this one in it
		if n := wordsOf(o.Name); o != b && len(n) >= len(name) && within(name, n) && within(n, said) {
			return false
		}
	}
	for i := 0; i+len(name) <= len(said); i++ {
		end := i + len(name)
		if said[end-1] = strings.TrimSuffix(said[end-1], "s"); said[end-1] != strings.TrimSuffix(name[len(name)-1], "s") || !slices.Equal(said[i:end-1], name[:len(name)-1]) {
			continue
		}
		if i > 0 && slices.Contains(rooms, said[i-1]) && !slices.Contains(wordsOf(b.Room), said[i-1]) { // the freezer of another room
			continue
		}
		if end < len(said) && slices.Contains([]string{"lamp", "lamps", "light", "lights"}, said[end]) { // the lamp in it
			continue
		}
		return !turned(said, i, end, off)
	}
	return false
}

// turned says whether the sentence wants the opposite of this one, or may want it: "everything off, the
// freezer on". What stands right after the name decides. Otherwise what comes before it and what comes
// after it have to agree, because of "lights off, the freezer and the fan on"
func turned(said []string, from, to int, off bool) bool {
	want, not := pick(off, "off", "on"), pick(off, "on", "off")
	if to < len(said) && (said[to] == want || said[to] == not) {
		return said[to] == not
	}
	near := func(w string) bool { return w == "on" || w == "off" }
	before, after := slices.Clone(said[:from]), said[to:]
	slices.Reverse(before)
	for _, side := range [][]string{before, after} {
		if i := slices.IndexFunc(side, near); i >= 0 && side[i] == not {
			return true
		}
	}
	return false
}

// within says whether all of these are among those
func within(these, those []string) bool {
	return !slices.ContainsFunc(these, func(w string) bool { return !slices.Contains(those, w) })
}
