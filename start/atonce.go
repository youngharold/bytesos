// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
)

// "Lights off, the coffee machine off, and switch off the computer in the living room": several things
// with one press. Only what comes to its end by itself can be in such a list. A person sees all of it
// before the press, and afterwards how each of them went. A list can stay as a button: then it is only
// the names of these things, and each is looked up again at the press.

const (
	mostAtOnce = 8 // more than that nobody reads
	mostKept   = 8
	mostName   = 24 // letters
	ownButtons = kept + "/buttons.json"
	theRest    = "rest"          // it comes last, because nobody sees anything after it
	wentFor    = 3 * time.Minute // so long the page of a button says how it went
	notHere    = "not here any more, so I leave it out"
	stillHere  = "somebody is at the screen, so I leave it on"
	startsNow  = "it is just starting, so I leave it on"
	meanwhile  = "somebody has switched it since, so I leave it"
	takesLong  = "it takes too long, so I go on without it"
)

var mostOne = 75 * time.Second // then the next one comes, whatever has become of this one

// ends says whether a thing has come to its end, and if it did not work, why
type ends func(*Screen) (over bool, why string)

// endsNow is for what is done at once
func endsNow(why string) ends { return func(*Screen) (bool, string) { return true, why } }

type step struct {
	act
	since time.Time
	ends  ends
	how   int
	why   string
}

const (
	isNext = iota
	isAtWork
	isDone
	isNot
	isMissing
)

// atOnce is a list that somebody has pressed
type atOnce struct {
	of    string // the button that it belongs to. Without one it is on the page "ask"
	page  string // where it was pressed
	left  bool   // another question stands there now
	steps []step
	began time.Time
	ended time.Time
	apart []*bulb // the lamps with a line of their own
	named string  // it is a button now
}

func (o *atOnce) busy() bool { return o != nil && o.ended.IsZero() }

// here says whether the page "ask" shows it
func (o *atOnce) here() bool { return o != nil && o.of == "" && !o.left }

// leave: the page "ask" has another question now
func (o *atOnce) leave() {
	if o != nil {
		o.left = true
	}
}

// seeks says that it is at a computer, which has to be looked for in the network
func (o *atOnce) seeks() bool {
	return o.busy() && slices.ContainsFunc(o.steps, func(t step) bool { return t.how == isAtWork && t.seeks })
}

func (o *atOnce) names() (all []string) {
	for _, t := range o.steps {
		all = append(all, t.do)
	}
	return
}

func (o *atOnce) kept() (all []string) {
	for _, t := range o.steps {
		all = append(all, t.kept())
	}
	return
}

// together is what of the offers goes into one list, what is too much for it, and what stays a button of its own
func (s *Screen) together() (list, over []act, alone []deed) {
	all := s.can()
	var each []deed
	for _, do := range s.offers {
		if a, ok := match(all, do); ok {
			if each = append(each, a.deed); a.does != nil && (a.plug == nil || s.named(a.plug, strings.Contains(a.do, " off "), strings.HasPrefix(a.do, "lamp time "))) && (a.tv == nil || s.namedTV(a.tv, strings.HasPrefix(a.do, "tv off "))) {
				list = append(list, a)
			} else {
				alone = append(alone, a.deed)
			}
		}
	}
	if len(list) < 2 {
		return nil, nil, each[:min(len(each), mostOffers)]
	}
	restLast(list)
	n := min(len(list), mostAtOnce)
	return list[:n], list[n:], alone[:min(len(alone), mostOffers)]
}

func restLast(all []act) {
	slices.SortStableFunc(all, func(a, b act) int { return pick(a.do == theRest, 1, 0) - pick(b.do == theRest, 1, 0) })
}

// lookUp is what these names mean now
func (s *Screen) lookUp(names []string) (list []act, there int) { return pickOut(s.every(), names) }

// pickOut takes them out of all that can be done. One that means nothing any more has only its name
func pickOut(all []act, names []string) (list []act, there int) {
	for _, do := range names {
		a, ok := match(all, do)
		if ok = ok && a.does != nil; ok {
			there++
		} else {
			_, say, _ := ofOurs(do)
			a = act{deed: deed{do: do, title: upper(say)}}
		}
		list = append(list, a)
	}
	restLast(list)
	return
}

// doAll is the press on such a list. One after the other
func (s *Screen) doAll(of string, names []string) {
	list, there := s.lookUp(names)
	if s.once.busy() || there == 0 {
		return
	}
	o := &atOnce{of: of, page: s.at().page, began: time.Now()}
	for _, a := range list {
		t := step{act: a}
		if a.does == nil {
			t.how, t.why = isMissing, notHere
		}
		if a.lamp != nil {
			o.apart = append(o.apart, a.lamp)
		}
		o.steps = append(o.steps, t)
	}
	s.once, s.calm = o, time.Now().Add(700*time.Millisecond) // the second of two quick taps
	s.tendOnce()
}

// tendOnce goes on with it. It never waits here: whatever takes its time comes back over later
func (s *Screen) tendOnce() {
	o := s.once
	if !o.busy() {
		return
	}
	for i := range o.steps {
		t := &o.steps[i]
		if t.how > isAtWork {
			continue
		}
		if t.how == isNext {
			t.how, t.since = isAtWork, time.Now()
			t.ends = t.does(s)
		}
		over, why := t.ends(s)
		if !over && time.Since(t.since) >= mostOne {
			over, why = true, takesLong
		}
		if !over {
			return
		}
		if t.how, t.why = isDone, why; why != "" {
			t.how = isNot
		}
	}
	o.ended, s.calm = time.Now(), time.Now().Add(700*time.Millisecond) // there are other buttons now
}

// went says in one sentence how it went
func (o *atOnce) went() (string, rgb) {
	n, bad := 0, 0
	for _, t := range o.steps {
		if t.how != isMissing {
			n++
		}
		if t.how == isNot {
			bad++
		}
	}
	switch {
	case bad == 0 && n == 1:
		return "It is done.", paint["ok"]
	case bad == 0 && n == 2:
		return "Both are done.", paint["ok"]
	case bad == 0:
		return fmt.Sprintf("All %d are done.", n), paint["ok"]
	case bad == n && n == 1:
		return "It did not work.", paint["down"]
	case bad == n:
		return "None of it worked.", paint["down"]
	case bad == n-1:
		return fmt.Sprintf("%d of %d did not work, the other one is done.", bad, n), paint["down"]
	}
	return fmt.Sprintf("%d of %d did not work, the others are done.", bad, n), paint["down"]
}

// past is what stands at the end of the line of the thing at work, when it goes well
func (o *atOnce) past(say string) {
	for i := range o.steps {
		if o.steps[i].how == isAtWork {
			o.steps[i].past = say
		}
	}
}

// ---- the lamps

// switches is one lamp or plug
func (s *Screen) switches(b *bulb, on bool, level int) ends {
	if s.lamps.bulb(b.at.Place.ID, b.ID) != b {
		return endsNow(notHere)
	}
	if b.touched.After(s.once.began) {
		return endsNow(meanwhile)
	}
	s.setBulb(b, on, level)
	return came(b)
}

// goDark is all of them but those that stand in the list by themselves: a lamp that stays on does not blink.
// The same goes for one that a finger has touched since
func (s *Screen) goDark() ends {
	but, all := slices.Clone(s.once.apart), s.lamps.bulbs()
	if !slices.ContainsFunc(all, func(b *bulb) bool { return !b.Plug }) {
		return endsNow("there is nothing but plugs")
	}
	for _, b := range all {
		if b.touched.After(s.once.began) {
			but = append(but, b)
		}
	}
	return came(s.darkness(but...)...)
}

// came says when all of these have done it, and which have not
func came(all ...*bulb) ends {
	for _, b := range all {
		b.touched = time.Time{} // this was the list itself
	}
	return func(*Screen) (bool, string) {
		var names, whys []string
		for _, b := range all {
			bad := b.bad
			switch {
			case b.touched.IsZero() && b.sends:
				return false, ""
			case !b.touched.IsZero():
				bad = pick(len(all) == 1, meanwhile, "")
			case bad == "" && b.is.Gone:
				bad = "it has no power"
			}
			if bad != "" {
				if names = append(names, b.Name); !slices.Contains(whys, bad) {
					whys = append(whys, bad)
				}
			}
		}
		why := strings.Join(whys, ", ")
		if len(all) > 1 && why != "" {
			why = "not " + strings.Join(names, ", ") + ": " + why
		}
		return true, why
	}
}

// sets keeps a time for a lamp, without the page for it: the list has shown it already
func (s *Screen) sets(d lampTime) ends {
	l := &s.lamps
	d.begins(time.Now())
	i := slices.IndexFunc(l.times, func(t *lampTime) bool {
		return t.At == d.At && t.Days == d.Days && t.Place == d.Place && t.Lamp == d.Lamp && t.On == d.On
	})
	switch {
	case d.Place != "" && l.bulb(d.Place, d.Lamp) == nil:
		return endsNow(notHere)
	case i >= 0:
		l.times[i].Last = d.Last
	case len(l.times) >= mostSet:
		return endsNow("there is no room for more set times")
	default:
		l.times = append(l.times, &d)
	}
	if s.writeTimes(); l.timesLost {
		return endsNow("it is set, but I could not write it down")
	}
	return endsNow("")
}

// ---- the own computers

// switchesOff looks first how that computer is now, because nobody may have looked for hours
func (s *Screen) switchesOff(name string) ends {
	from, looks, told := time.Now(), 0, false
	s.fleet.asked = time.Time{}
	return func(s *Screen) (bool, string) {
		f := &s.fleet
		m := s.our(name)
		switch {
		case m == nil:
			return true, notHere
		case told && m.Off:
			return true, ""
		case !told && time.Since(f.called[name]) < mostCalling: // before this, or since then on its page
			return true, startsNow
		case !f.goes[name].IsZero(): // also when somebody has pressed it on its page
			told = true
			return false, ""
		case told:
			return true, cmp.Or(strings.TrimPrefix(strings.TrimRight(f.says(name).say, "."), "It says: "), "only its button could start it again, so I left it on")
		case f.asking || f.asked.Before(from):
			return false, ""
		}
		_, on := f.seen[name] // only what obeys this device has answered it
		why := ""
		switch {
		case !on && m.Off:
			s.once.past("was off")
			return true, ""
		case !on && looks == 0: // a call in the network can get lost
			looks, from, f.asked = 1, time.Now(), time.Time{}
			return false, ""
		case !on:
			return true, "it does not answer, so it may be off already"
		case f.hands[name]:
			why = "it goes over to your home just now"
		case s.thinks != nil && s.whom == name:
			why = "its AI answers you just now"
		case s.giving.busy && s.giving.to == name:
			why = "it gets a program just now"
		case s.copy.busy && s.copy.who == name:
			why = "it gets BytesOS just now"
		}
		if why != "" { // its own page says so as well
			f.tell(name, upper(why)+".", false)
			return true, why
		}
		s.switchOurs(name, "/off")
		told = true
		return false, ""
	}
}

// wakes calls one three times, because a call in the network can get lost. Nobody waits here until it has started
func (s *Screen) wakes(name string) ends {
	if m := s.our(name); m == nil || len(m.Cards) == 0 {
		return endsNow(notHere)
	}
	s.callOurs(name)
	calls, last := 1, time.Now()
	return func(s *Screen) (bool, string) {
		if calls < 3 && time.Since(last) >= time.Second {
			s.shoutFor(name)
			calls, last = calls+1, time.Now()
		}
		return calls == 3, ""
	}
}

// ---- the page

// line is one thing of a list
type line struct {
	title, small, say string
	k                 rgb
}

func (s *Screen) lineOf(a act, alone bool) line {
	l := line{title: a.title, small: cmp.Or(a.brief, a.small), k: grey}
	switch {
	case a.does == nil:
		l.small = upper(notHere)
	case a.do == theRest:
		l.small = "This comes last"
	case a.do == "lights off" && !alone:
		l.small = "Not those named here, and no plugs"
	}
	return l
}

func (s *Screen) linesOf(list []act) (all []line) {
	alone := !slices.ContainsFunc(list, func(a act) bool { return a.lamp != nil && a.plug == nil })
	for _, a := range list {
		all = append(all, s.lineOf(a, alone))
	}
	return
}

func (s *Screen) linesNow(o *atOnce) []line {
	var list []act
	for _, t := range o.steps {
		list = append(list, t.act)
	}
	all := s.linesOf(list)
	for i, t := range o.steps {
		l := &all[i]
		switch t.how {
		case isAtWork:
			l.say, l.k = "at work", accent
		case isDone:
			l.say, l.k = cmp.Or(t.past, "done"), paint["ok"]
		case isNot:
			l.say, l.k, l.small = "not done", paint["down"], upper(t.why)
		}
	}
	return all
}

// lines draws them down to end at most, and says where it has ended. need is the room for what comes below
func (s *Screen) lines(c *canvas, y, end, need int, all []line) int {
	columns, gap := 1, 60
	if c.w > c.h && len(all) > 4 {
		columns = 2
	}
	rows := (len(all) + columns - 1) / columns
	high := min(pick(c.w < c.h, 170, 140), (end-y-need)/max(1, rows))
	w := (c.w - 2*margin - (columns-1)*gap) / columns
	for i, l := range all {
		r := rect{margin + i/rows*(w+gap), y + i%rows*high, w, high}
		ink, small := white, grey
		if l.say == "" && l.small == upper(notHere) {
			ink = grey
		} else if l.k == paint["down"] {
			small = l.k
		}
		c.dot(r.x+30, r.y+high/2-20, 14, pick(l.say == "", faint, l.k))
		c.right("body", r.x+r.w-10, r.y+high/2-6, l.k, l.say)
		style, room := "body", r.w-120-c.width("body", l.say)
		if c.width(style, l.title) > room { // a long name shall be there to its end
			style = "small"
		}
		c.text(style, r.x+80, r.y+high/2-6, ink, c.cut(style, l.title, room))
		c.text("small", r.x+80, r.y+min(high/2+50, high-18), small, c.cut("small", l.small, r.w-90))
		c.fill(rect{r.x, r.y + high - 2, r.w, 2}, faint)
	}
	return y + rows*high
}

// allOf is what stands on the button
func allOf(n, of int) string {
	switch {
	case n < of && n == 1:
		return "Do the other one"
	case n < of:
		return fmt.Sprintf("Do the other %d", n)
	case n == 1:
		return "Do it"
	case n == 2:
		return "Do both"
	}
	return fmt.Sprintf("Do all %d", n)
}

// askList is the page "ask" when the model has named several things, before the press and after it
func (s *Screen) askList(c *canvas, y int, list, over []act, alone []deed) {
	o := s.once
	if !o.here() {
		o = nil
	}
	if o != nil { // a thing can have gone since, and then the others would not be a list any more
		alone = slices.DeleteFunc(alone, func(d deed) bool { return slices.Contains(o.names(), d.do) })
	}
	upright := c.w < c.h
	end := c.h - 230
	if upright && s.conf.Outside != nil {
		end = c.h - 400 // see stronger
	}
	need := 180
	var more []string
	if len(over) > 0 {
		say := fmt.Sprintf("More than %d at once is too much for me. Ask for the rest once more: ", mostAtOnce)
		for i, a := range over {
			say += pick(i > 0, ", ", "") + a.title
		}
		more = c.lines("small", say, c.w-2*margin, 2)
		need += 54*len(more) + 12
	}
	if upright {
		need += 170 * len(alone)
	}
	all := s.linesOf(list)
	say, k, style := "One press does all of this:", grey, "small"
	if o.busy() {
		say = "One after the other. You can leave this page."
	} else if o != nil {
		style = "body"
		say, k = o.went()
	}
	if o != nil {
		all = s.linesNow(o)
	}
	c.text(style, margin, y-56, k, c.cut(style, say, c.w-2*margin))
	y = s.lines(c, y-30, end, need, all) + 26
	for _, t := range more {
		c.text("small", margin, y+34, paint["slow"], t)
		y += 54
	}
	if len(more) > 0 {
		y += 12
	}
	main := rect{margin, y, 700, 150}
	switch {
	case o.busy():
	case o != nil && o.named != "":
		c.text("body", margin, y+60, white, c.cut("body", o.named, main.w))
		c.text("small", margin, y+118, grey, "is a button on the start page now")
	case o != nil && len(s.buttons.all) >= mostKept:
		for i, t := range c.lines("small", fmt.Sprintf("You have %d buttons already. Take one away, and this can be one.", mostKept), main.w, 3) {
			c.text("small", margin, y+34+i*54, grey, t)
		}
	case o != nil:
		s.choice(c, main, "Keep it as a button", false, func(s *Screen) { s.nameButton() })
	case s.once.busy():
		c.text("body", margin, y+95, grey, "I am still at another list.")
	default:
		var names []string
		for _, a := range list {
			names = append(names, a.kept())
		}
		s.choice(c, main, allOf(len(list), len(list)), true, func(s *Screen) { s.doAll("", names) })
		s.places[len(s.places)-1].id = strings.Join(names, "\n")
	}
	if len(alone) > 0 {
		r := rect{main.x + main.w + 60, y, (c.w - 2*margin - main.w - 2*60) / 2, 150}
		if y += 170; upright {
			r = rect{margin, y, c.w - 2*margin, 150} // one below the other
			y += 170 * len(alone)
		}
		for _, d := range alone {
			s.touchable(c, r, func(s *Screen) { s.do(d.do) })
			s.places[len(s.places)-1].say = d.title
			style := "body"
			if c.width(style, d.title) > r.w-60 {
				style = "small"
			}
			c.text(style, r.x+10, r.y+68, accent, c.cut(style, d.title, r.w-60))
			c.right("body", r.x+r.w-10, r.y+68, accent, "›")
			c.text("small", r.x+10, r.y+120, grey, c.cut("small", d.small, r.w-20))
			if upright {
				r.y += 170
			} else {
				r.x += r.w + 60
			}
		}
	} else {
		y += 170
	}
	if o == nil && s.answer != "" && end-y >= 86 {
		s.says(c, y+60, s.answer, true)
	}
}

// ---- what somebody has kept

type keptButton struct {
	Name string   `json:"name"`
	Do   []string `json:"do"`
}

type buttons struct {
	all  []*keptButton
	read bool   // the storage can be there later than the screen
	lost bool   // the last change is not in it
	sure string // the one that somebody wants to take away
	say  string // why a name does not do
}

// keptAs is the one that is called so
func (s *Screen) keptAs(name string) *keptButton {
	for _, b := range s.buttons.all {
		if strings.EqualFold(b.Name, name) {
			return b
		}
	}
	return nil
}

// calledSo makes a name of what somebody has typed or said
func calledSo(said string) string {
	said = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, plain.Replace(said))
	r := []rune(strings.TrimRight(strings.Join(strings.Fields(said), " "), ". "))
	return strings.TrimRight(string(r[:min(len(r), mostName)]), ". ")
}

func (b *keptButton) good() bool {
	return b != nil && b.Name != "" && b.Name == calledSo(b.Name) && len(b.Do) > 0 && len(b.Do) <= mostAtOnce
}

func (s *Screen) readButtons() {
	k := &s.buttons
	if k.read || s.pc != nil {
		return
	}
	name := filepath.Join(s.root, ownButtons)
	if _, err := os.Stat(filepath.Dir(name)); err != nil {
		return
	}
	b, err := os.ReadFile(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Print("the buttons: ", err)
		return // it is there and cannot be read just now, so nobody may write over it
	}
	var all []*keptButton
	if err == nil && json.Unmarshal(b, &all) != nil {
		log.Print("the buttons are damaged")
		os.Rename(name, name+".damaged")
		all = nil
	}
	changed := false
	if s.ours(); s.fleet.read {
		for _, b := range slices.DeleteFunc(slices.Clone(all), func(b *keptButton) bool { return b == nil }) {
			for i, do := range b.Do {
				b.Do[i] = s.tied(do)
				changed = changed || b.Do[i] != do
			}
		}
	}
	k.read = true
	mine := k.all
	k.all = nil
	for _, b := range append(all, mine...) {
		if b.good() && s.keptAs(b.Name) == nil && len(k.all) < mostKept {
			k.all = append(k.all, b)
		}
	}
	if len(mine) > 0 || changed {
		s.writeButtons()
	}
}

func (s *Screen) writeButtons() {
	k := &s.buttons
	k.lost = true
	if s.readButtons(); !k.read {
		return
	}
	b, err := json.MarshalIndent(k.all, "", " ")
	if err == nil {
		err = writeSafely(filepath.Join(s.root, ownButtons), append(b, '\n'))
	}
	if k.lost = err != nil; err != nil {
		log.Print("the buttons: ", err)
	}
}

// nameButton opens the keys for its name
func (s *Screen) nameButton() {
	s.typed, s.typing, s.signs, s.big, s.buttons.say = "", true, false, true, ""
	s.open(visit{page: "words", group: "button"})
}

// names says whether somebody is writing that
func (s *Screen) names() bool { return s.at().page == "words" && s.at().group == "button" }

func (s *Screen) buttonTyped(said string) {
	k, name := &s.buttons, calledSo(said)
	if name != "" && s.keptAs(name) != nil {
		s.typed, k.say = "", "There is a button with this name already. Take another name."
		return
	}
	s.back()
	if o := s.once; name != "" && o.here() && !o.busy() && len(k.all) < mostKept {
		k.all = append(k.all, &keptButton{name, o.kept()})
		o.named = name
		s.writeButtons()
	}
}

// titles are these things in our words
func titles(all []act, names []string) string {
	var say []string
	list, _ := pickOut(all, names)
	for _, a := range list {
		say = append(say, a.title)
	}
	return strings.Join(say, "  ·  ")
}

// buttonsRow is their line on the start page. One alone has its name there
func (s *Screen) buttonsRow(c *canvas, r rect) {
	s.buttons.sure = ""
	all, mid := s.buttons.all, r.y+r.h/2
	title, small := all[0].Name, titles(s.every(), all[0].Do)
	if len(all) > 1 {
		var names []string
		for _, b := range all {
			names = append(names, b.Name)
		}
		title, small = "Buttons", strings.Join(names, "  ·  ")
	}
	say := ""
	if s.once.busy() && s.keptAs(s.once.of) != nil {
		say = "at work"
	}
	c.right("body", r.x+r.w-40, mid-20, accent, say)
	style, room := "title", r.w-120-c.width("body", say)
	if c.width(style, title) > room { // a long name beside another row
		style = "body"
	}
	c.text(style, r.x+40, mid-16, white, c.cut(style, title, room))
	c.text("small", r.x+40, mid+76, grey, c.cut("small", small, r.w-80))
}

// theButtons is where that line leads
func (s *Screen) theButtons() visit {
	if all := s.buttons.all; len(all) == 1 {
		return visit{page: "button", check: all[0].Name}
	}
	return visit{page: "buttons"}
}

func (s *Screen) buttonList(c *canvas) {
	s.buttons.sure = ""
	y := s.head(c, "Your buttons", "", grey) + 24
	var rows []listed
	all := s.every()
	for _, b := range s.buttons.all {
		rows = append(rows, listed{b.Name, titles(all, b.Do), white, func(s *Screen) { s.open(visit{page: "button", check: b.Name}) }})
	}
	if len(rows) == 0 {
		c.text("body", margin, y+80, grey, "There is none any more.")
		return
	}
	s.list(c, y, rows)
}

// buttonPage shows all that is in one, so a press on it needs no second question
func (s *Screen) buttonPage(c *canvas, v *visit) {
	b := s.keptAs(v.check)
	y := s.head(c, v.check, "", grey) + 80
	if b == nil {
		c.text("body", margin, y+30, grey, "This button is not here any more.")
		return
	}
	o := s.once
	if o != nil && (o.of != b.Name || !o.busy() && time.Since(o.ended) >= wentFor) {
		o = nil
	}
	list, there := s.lookUp(b.Do)
	all := s.linesOf(list)
	say, k, style := "One press does all of this:", grey, "small"
	switch {
	case o.busy():
		say = "One after the other. You can leave this page."
	case o != nil:
		style = "body"
		say, k = o.went()
	case there == 0:
		say = "Nothing of this is here any more."
	}
	if o != nil {
		all = s.linesNow(o)
	}
	c.text(style, margin, y, k, say)
	end := c.h - pick(c.w < c.h, 500, 320)
	need := 0
	if s.buttons.lost {
		need = 160
	}
	if y = s.lines(c, y+26, end, need, all) + 30; s.buttons.lost {
		for _, t := range c.lines("body", "I could not write my buttons down. The last change is gone after the next start.", c.w-2*margin, 2) {
			y += 66
			c.text("body", margin, y, paint["slow"], t)
		}
	}
	if o.busy() {
		return
	}
	if main := (rect{margin, c.h - 270, min(c.w-2*margin, 900), 150}); s.once.busy() {
		c.text("body", margin, main.y+95, grey, "I am still at another list.")
	} else if there > 0 {
		s.choice(c, main, allOf(there, len(list)), true, func(s *Screen) { s.doAll(b.Name, b.Do) })
		s.places[len(s.places)-1].id = strings.Join(b.Do, "\n")
	}
	take := "Take it away"
	if s.buttons.sure == b.Name {
		take = "Yes, take it away"
	}
	s.second(c, take, func(s *Screen) {
		k := &s.buttons
		if k.sure != b.Name {
			k.sure = b.Name
			s.calm = time.Now().Add(700 * time.Millisecond) // "Yes" lies at the same place
			return
		}
		k.sure = ""
		k.all = slices.DeleteFunc(k.all, func(o *keptButton) bool { return o == b })
		s.writeButtons()
		s.back()
	})
}
