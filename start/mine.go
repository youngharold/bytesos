// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"bytesos/door"
)

// The computers that this device has put BytesOS on answer it in the network of the house. It
// sees how they are, asks the AI of one, gives one a small program, switches one off and calls one
// that is off. All the rest is for the home
// that they obey, see friends in ../plug/lasting.go.

// mine is one of them
type mine struct {
	Name  string   `json:"name"`            // its key
	Label string   `json:"label"`           // what people call it
	Since int64    `json:"since"`           // the day when it got BytesOS
	Cards []string `json:"cards,omitempty"` // its network cards, to call it when it is off
	Off   bool     `json:"off,omitempty"`   // it was switched off from here
	Moved bool     `json:"moved,omitempty"` // its last network card belongs to another one now

	Kind   string `json:"kind,omitempty"`   // its model, when there is more than one of it
	Number int    `json:"number,omitempty"` // and which one it is then
}

// sight is what one of them has just said
type sight struct {
	at   string
	is   *Computer
	mine bool // it obeys this device and no other home
}

type fleet struct {
	all    []mine
	read   bool
	seen   map[string]sight
	asking bool
	asked  time.Time
	called map[string]time.Time // when this device began to call it
	goes   map[string]time.Time // when it was told to go off
	sure   string               // "off", "anyway", "give" or "forget": the question that is on the page
	words  map[string]word      // what came of the last thing that somebody wanted from one of them
	hands  map[string]bool      // these go over to home just now
	unsure map[string]time.Time // since then nobody knows whether they have
	gave   map[string]time.Time // and these did then
}

type word struct {
	say  string
	good bool // it is no complaint
	at   time.Time
}

const wordFor = 3 * time.Minute

// tell puts it on the page of that computer, and on no other one
func (f *fleet) tell(name, say string, good bool) {
	if f.words == nil {
		f.words = map[string]word{}
	}
	f.words[name] = word{say, good, time.Now()}
}

// ask puts a question on its page, and what was there before goes
func (f *fleet) ask(name, sure string) {
	f.sure = sure
	delete(f.words, name)
}

func (f *fleet) says(name string) word {
	if w := f.words[name]; time.Since(w.at) < wordFor {
		return w
	}
	return word{}
}

const (
	mostMine    = 200
	mostCards   = 4  // of one computer
	mostPlaces  = 16 // where one answers
	seekMine    = 6 * time.Second
	mostCalling = 4 * time.Minute
	mostGoing   = time.Minute
)

func (s *Screen) mineFile() string { return filepath.Join(s.root, "data/settings/computers.json") }

func (s *Screen) readMine() (all []mine, err error) {
	b, err := os.ReadFile(s.mineFile())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &all)
	}
	for i := range all {
		all[i].Label = printable(all[i].Label)
	}
	return slices.DeleteFunc(all, func(m mine) bool { return !door.Good(m.Name) }), err
}

// ours are all of them. They are read from the storage once.
func (s *Screen) ours() []mine {
	if f := &s.fleet; !f.read {
		if _, err := os.Stat(filepath.Dir(s.mineFile())); err != nil {
			return nil // the storage can be there later than the screen, and until then this is no empty list
		}
		all, err := s.readMine()
		if err != nil {
			log.Print("computers: ", err)
			return nil
		}
		f.all, f.read = all, true
	}
	return s.fleet.all
}

func (s *Screen) our(name string) *mine {
	all := s.ours()
	if i := slices.IndexFunc(all, func(m mine) bool { return m.Name == name }); i >= 0 {
		return &all[i]
	}
	return nil
}

func (s *Screen) writeMine(all []mine) error {
	b, err := json.MarshalIndent(all, "", " ")
	if err == nil {
		err = writeSafely(s.mineFile(), append(b, '\n'))
	}
	if err != nil {
		log.Print("computers: ", err)
		return err
	}
	s.fleet.all, s.fleet.read = all, true
	return nil
}

// remember adds one, or writes down what is new about it. A network card belongs to the one that
// was seen with it last. The one before stays in the list: either it has got BytesOS once more and
// nobody answers to its old name, or an adapter has moved from one computer to another. Only a
// person knows that.
func (s *Screen) remember(m mine) error {
	s.ours()
	if !s.fleet.read { // the list is there and cannot be read, so it is not written over
		return errors.New("the list cannot be read")
	}
	if len(m.Cards) > mostCards {
		m.Cards = m.Cards[len(m.Cards)-mostCards:]
	}
	var all []mine
	at := -1
	for _, o := range s.fleet.all {
		if o.Name == m.Name {
			at = len(all)
		} else if its := func(c string) bool { return slices.Contains(m.Cards, c) }; slices.ContainsFunc(o.Cards, its) {
			o.Cards = slices.DeleteFunc(slices.Clone(o.Cards), its)
			o.Moved = len(o.Cards) == 0
		}
		all = append(all, o)
	}
	if at >= 0 {
		all[at] = m
	} else if len(all) >= mostMine {
		return errors.New("the list is full")
	} else {
		all = append(all, m)
	}
	return s.writeMine(all)
}

func (m mine) kind() string { return cmp.Or(m.Kind, strings.TrimSpace(m.Label)) }

// apart gives a new one a name that means no other. As soon as there are two of one model, all of them
// get a number and keep it: "the Dell" must not be the first one when there is a second
func apart(m mine, all []mine) (mine, []mine) {
	kind, n, same := m.kind(), 0, false
	for _, o := range all {
		if strings.EqualFold(o.kind(), kind) {
			same, n = true, max(n, o.Number)
		}
		same = same || strings.EqualFold(o.Label, kind) // a model that is really called "ProBook 2"
	}
	if !same || kind == "" {
		return m, all
	}
	r := []rune(kind)
	next := func(m *mine) {
		for m.Kind = kind; ; {
			n++ // see labelled, which takes no more than 40 letters
			l := fmt.Sprintf("%s %d", strings.TrimSpace(string(r[:min(len(r), 36)])), n)
			if !slices.ContainsFunc(all, func(o mine) bool { return strings.EqualFold(o.Label, l) }) {
				m.Label, m.Number = l, n
				return
			}
		}
	}
	all = slices.Clone(all)
	for i := range all {
		if o := &all[i]; o.Number == 0 && strings.EqualFold(o.kind(), kind) {
			next(o)
		}
	}
	next(&m)
	return m, all
}

// adds writes down a new one. It says what that one is called, and the one before it, when that has
// got a new name as well
func (s *Screen) adds(m mine) (called, other string, err error) {
	before := s.ours()
	if !s.fleet.read {
		return "", "", errors.New("the list cannot be read")
	}
	all := before
	if o := s.our(m.Name); o != nil { // the same one again keeps its name
		m.Label, m.Kind, m.Number, m.Cards = o.Label, o.Kind, o.Number, o.Cards
	} else {
		m, all = apart(m, before)
	}
	if s.fleet.all = all; s.remember(m) != nil {
		s.fleet.all = before
		return "", "", errors.New("it is not on the list")
	}
	for i, l := range labelled(all) {
		if l != labelled(before)[i] {
			other = l
		}
	}
	return m.Label, other, nil
}

// ---- what a button of the owner remembers of a computer

// A name can change, and it can go over to another one. So a button keeps the key of the computer, and
// the name behind it only says what it was when that one has gone: "stop KEY Dell 2"

// nobody is for buttons from before, whose computer was not in the list any more
var nobody = strings.Repeat("A", 43)

func ofOurs(do string) (keep, name string, ok bool) {
	f := strings.SplitN(do, " ", 3)
	if len(f) < 2 || f[0] != "stop" && f[0] != "wake" || !door.Good(f[1]) {
		return "", do, false
	}
	return f[0] + " " + f[1], f[0] + " " + strings.Join(f[2:], " "), true
}

// kept is how a button remembers it
func (a act) kept() string {
	if a.keep == "" {
		return a.do
	}
	_, name, _ := strings.Cut(a.do, " ")
	return a.keep + " " + name
}

// tied makes that of a step that says only the name
func (s *Screen) tied(do string) string {
	what, name, _ := strings.Cut(do, " ")
	if _, _, ok := ofOurs(do); ok || what != "stop" && what != "wake" {
		return do
	}
	all := s.ours()
	if i := slices.IndexFunc(labelled(all), func(l string) bool { return strings.EqualFold(l, name) }); i >= 0 {
		return what + " " + all[i].Name + " " + name
	}
	return what + " " + nobody + " " + name
}

func (s *Screen) forgetMine(name string) {
	s.offers = nil // they go by names, and the next one can get this name
	s.writeMine(slices.DeleteFunc(slices.Clone(s.ours()), func(m mine) bool { return m.Name == name }))
	delete(s.fleet.seen, name)
}

// houseCards are the network cards that lead into the house. A device of this kind does without
// IPv6 everywhere else, and here it is only for finding its computers and lamps: the kernel takes no
// address, no way out and no advice from anybody. What a lamp needs, roads.go asks for.
func houseCards(root, cable string) (all []net.Interface) {
	some, _ := net.Interfaces()
	for _, i := range some {
		if i.Flags&net.FlagLoopback != 0 || i.Flags&net.FlagUp == 0 || i.Flags&net.FlagMulticast == 0 || i.Name == cable || strings.HasPrefix(i.Name, "plug") {
			continue
		}
		house, ready, refused := false, false, false
		look := func() {
			as, _ := i.Addrs()
			tried := tryouts(root, i.Name)
			for _, a := range as {
				if n, ok := a.(*net.IPNet); ok {
					house = house || n.IP.To4() != nil && n.IP.IsPrivate()
					if n.IP.To4() == nil && n.IP.IsLinkLocalUnicast() {
						is := tried[hex.EncodeToString(n.IP)]
						ready, refused = ready || is&(onTrial|isRefused) == 0, refused || is&isRefused != 0
					}
				}
			}
		}
		if look(); !house {
			continue
		}
		conf := filepath.Join(root, "proc/sys/net/ipv6/conf", i.Name)
		if b, err := os.ReadFile(conf + "/disable_ipv6"); err == nil && strings.TrimSpace(string(b)) == "1" {
			err := errors.Join(os.WriteFile(conf+"/accept_ra", []byte("0"), 0o644), os.WriteFile(conf+"/accept_redirects", []byte("0"), 0o644))
			if err == nil {
				err = os.WriteFile(conf+"/disable_ipv6", []byte("0"), 0o644)
			}
			if err != nil {
				log.Print("computers: ", err)
				continue
			}
		}
		// A new address is tried out for a moment first. A card that gets none does not hold up everything
		// else each time
		tries := 30
		if was, is := inVain.Load(i.Name); is && time.Since(was.(time.Time)) < time.Minute {
			tries = 1
		}
		for n := range tries {
			if n > 0 {
				time.Sleep(100 * time.Millisecond)
			}
			if look(); ready || refused {
				break
			}
		}
		if ready {
			all = append(all, i)
		} else if tries > 1 {
			inVain.Store(i.Name, time.Now())
		}
	}
	return
}

var inVain sync.Map // cards that did not get an address, and when

const (
	onTrial   = 0x40 // the kernel still asks whether another one has this address, for about a second
	isRefused = 0x08 // another one has it, so nothing goes out from it, ever
)

// tryouts has the IPv6 addresses of a card, and what the kernel says about each. One that is being tried out
// stands in the list already
func tryouts(root, card string) map[string]uint64 {
	all := map[string]uint64{}
	b, _ := os.ReadFile(filepath.Join(root, "proc/net/if_inet6"))
	for l := range strings.Lines(string(b)) {
		if w := strings.Fields(l); len(w) == 6 && w[5] == card {
			flags, _ := strconv.ParseUint(w[4], 16, 32)
			all[w[0]] = flags
		}
	}
	return all
}

// seekOurs asks in the house who knows this device, and says where each one of names answers. That is
// no proof yet: it comes with the key, when one is spoken to. So somebody else may answer with the name
// of one, and some more places are tried.
var seekOurs = func(root, cable, question string, names []string, wait time.Duration) map[string][]string {
	found := map[string][]string{}
	u, err := net.ListenUDP("udp6", nil)
	if err != nil {
		return found
	}
	defer u.Close()
	cards := houseCards(root, cable)
	b := make([]byte, 128)
	for end := time.Now().Add(wait); time.Now().Before(end) && len(cards) > 0; {
		for _, c := range cards {
			u.WriteToUDP([]byte(question), &net.UDPAddr{IP: net.ParseIP("ff02::1"), Zone: c.Name, Port: 4242})
		}
		u.SetReadDeadline(time.Now().Add(time.Second))
		for {
			n, from, err := u.ReadFromUDP(b)
			if err != nil {
				break
			}
			name, ok := strings.CutPrefix(string(b[:n]), "BytesOS ")
			at := net.JoinHostPort(from.IP.String()+"%"+from.Zone, strconv.Itoa(door.Port))
			if ok && slices.Contains(names, name) && len(found[name]) < mostPlaces && !slices.Contains(found[name], at) && from.IP.IsLinkLocalUnicast() {
				found[name] = append(found[name], at)
			}
		}
	}
	return found
}

// cardOf takes the number of the network card out of an address
func cardOf(at string) string {
	host, _, err := net.SplitHostPort(at)
	if err != nil {
		return ""
	}
	host, _, _ = strings.Cut(host, "%")
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLinkLocalUnicast() || ip.To4() != nil || ip[11] != 0xff || ip[12] != 0xfe {
		return ""
	}
	return net.HardwareAddr{ip[8] ^ 2, ip[9], ip[10], ip[13], ip[14], ip[15]}.String()
}

// errOnlyButton: a computer says no when nothing but its button could start it again
var errOnlyButton = errors.New("only its button could start it again")

// visit asks one of them how it is
func (w *Way) visit(ctx context.Context, name, at, method, what string) (string, error) {
	said, _, err := w.visitAs(ctx, name, at, method, what)
	return said, err
}

// visitAs says also whether that one obeys this device
func (w *Way) visitAs(ctx context.Context, name, at, method, what string) (said string, obeys bool, err error) {
	c, err := w.to(func() string { return at }, door.Known(name))
	if err != nil {
		return "", false, err
	}
	defer c.CloseIdleConnections()
	q, err := http.NewRequestWithContext(ctx, method, "https://plug"+what, nil)
	if err != nil {
		return "", false, err
	}
	res, err := c.Do(q)
	if err != nil {
		return "", false, err
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	if err != nil {
		return "", false, err
	}
	if res.StatusCode == http.StatusPreconditionRequired {
		return "", false, errOnlyButton
	}
	if res.StatusCode != http.StatusOK {
		return "", false, errors.New("it says: " + strings.TrimSpace(printable(string(b))))
	}
	return string(b), res.Header.Get(door.Obeys) != "", nil
}

// looksForOurs says whether somebody wants to know now how they are
func (s *Screen) looksForOurs() bool {
	p := s.at().page
	return s.once.seeks() || !s.resting && !s.shut() && (p == "ours" || p == "our" || p == "to" || p == "copy" && s.copy.done)
}

func (s *Screen) tendOurs() {
	f := &s.fleet
	s.leaveTheirs()
	if s.door == nil || f.asking || !s.looksForOurs() || time.Since(f.asked) < seekMine || len(s.ours()) == 0 {
		return
	}
	f.asking = true
	var names []string
	for _, m := range f.all {
		names = append(names, m.Name)
	}
	w, later, root, cable, began := s.door, s.later(), s.root, s.plug.Card, time.Now()
	go func() {
		found := seekOurs(root, cable, door.Question(door.Public(w.key)), names, 2*time.Second)
		ctx, end := context.WithTimeout(context.Background(), 10*time.Second)
		defer end()
		seen := map[string]sight{}
		var mu sync.Mutex
		var all sync.WaitGroup
		few := make(chan bool, 8)
		visit := func(n, at string) {
			defer all.Done()
			few <- true
			defer func() { <-few }()
			b, obeys, err := w.visitAs(ctx, n, at, http.MethodGet, "/report")
			if err != nil {
				log.Print("computers: ", err)
				return
			}
			c, err := readComputer(strings.NewReader(b))
			if err != nil {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			seen[n] = sight{at, c, obeys}
		}
		for i := range mostPlaces { // the first place of each one before the second of any
			for _, n := range names {
				if i < len(found[n]) {
					all.Add(1)
					go visit(n, found[n][i])
				}
			}
		}
		all.Wait()
		later <- func(s *Screen) { s.sawOurs(seen, began) }
	}()
}

func (s *Screen) sawOurs(seen map[string]sight, began time.Time) {
	f := &s.fleet
	f.asking, f.asked, f.seen = false, time.Now(), seen
	for n := range f.goes {
		if _, on := seen[n]; !on || time.Since(f.goes[n]) > mostGoing {
			delete(f.goes, n)
		}
	}
	for n, since := range f.called {
		if _, on := seen[n]; !on && time.Since(since) < mostCalling {
			s.shoutFor(n)
		}
	}
	for n, v := range seen {
		delete(f.called, n)
		if began.Before(f.gave[n]) { // it has said this before it went over to home
			v.mine = false
			seen[n] = v
		}
		if at, open := f.unsure[n]; open && began.After(at) {
			s.handed(n, !v.mine)
		}
		m := s.our(n)
		if m == nil {
			continue
		}
		o := *m
		o.Cards = slices.Clone(o.Cards)
		if c := cardOf(v.at); c != "" && !slices.Contains(o.Cards, c) {
			o.Cards, o.Moved = append(o.Cards, c), false
		}
		if _, goes := f.goes[n]; !goes {
			o.Off = false
		}
		if len(o.Cards) != len(m.Cards) || o.Off != m.Off {
			s.remember(o)
		}
	}
}

// giveHome hands one of them over to the home of this device, which may still do the little that
// friends in ../plug/lasting.go lists
func (s *Screen) giveHome(name string) {
	f := &s.fleet
	v, on := f.seen[name]
	m := s.our(name)
	if !on || m == nil || !s.givesHome() || f.hands[name] {
		return
	}
	if f.hands == nil {
		f.hands, f.unsure, f.gave = map[string]bool{}, map[string]time.Time{}, map[string]time.Time{}
	}
	f.hands[name] = true
	delete(f.words, name)
	delete(f.unsure, name)
	w, later, label := s.door, s.later(), m.Label
	go func() {
		ctx, end := context.WithTimeout(context.Background(), 30*time.Second)
		defer end()
		if err := w.note("a person here hands " + label + ", " + name + ", over to home, " + w.home); err != nil {
			later <- func(s *Screen) {
				delete(s.fleet.hands, name)
				s.fleet.tell(name, "I cannot write down what I do, so I do not do it.", false)
			}
			return
		}
		_, err := w.visit(ctx, name, v.at, http.MethodPut, "/owner?"+url.Values{"home": {w.home}, "phone": {door.Name(door.Public(w.key))}}.Encode())
		still := false
		if err != nil { // the answer may have been lost, and not the question. So it is asked whom it obeys
			log.Print("computers: ", err)
			ctx, end := context.WithTimeout(context.Background(), 10*time.Second)
			defer end()
			_, still, err = w.visitAs(ctx, name, v.at, http.MethodGet, "/report")
		}
		later <- func(s *Screen) {
			if err != nil {
				log.Print("computers: ", err)
				s.fleet.unsure[name] = time.Now()
				delete(s.fleet.hands, name)
				return
			}
			s.handed(name, !still)
		}
	}()
}

// handed is where it becomes known whether home has got that one
func (s *Screen) handed(name string, has bool) {
	f := &s.fleet
	delete(f.hands, name)
	delete(f.unsure, name)
	if !has {
		f.tell(name, "My home has not got it. Is its BytesOS a new one?", false)
		return
	}
	f.gave[name] = time.Now()
	f.tell(name, "My home has it now. There it is a new one: \"reach find\" shows it, and \"reach add\" gives it a name.", true)
	if v, on := f.seen[name]; on {
		v.mine = false
		f.seen[name] = v
	}
}

// givesHome says whether this device has a home that a computer could go over to
func (s *Screen) givesHome() bool {
	return s.door != nil && door.Good(s.door.home) && s.door.home != door.Name(door.Public(s.door.key))
}

func (s *Screen) switchOurs(name, how string) {
	f := &s.fleet
	v, on := f.seen[name]
	m := s.our(name)
	if !on || m == nil {
		return
	}
	if f.goes == nil {
		f.goes = map[string]time.Time{}
	}
	f.goes[name] = time.Now()
	delete(f.words, name)
	w, later, label := s.door, s.later(), m.Label
	go func() {
		ctx, end := context.WithTimeout(context.Background(), 30*time.Second)
		defer end()
		err := w.note("a person here switches off " + label + ", " + name)
		b := ""
		if err != nil {
			err = errors.New("I cannot write down what I do, so I do not do it")
		} else {
			b, err = w.visit(ctx, name, v.at, http.MethodPut, how)
		}
		later <- func(s *Screen) {
			if err != nil {
				log.Print("computers: ", err)
				delete(s.fleet.goes, name)
				if errors.Is(err, errOnlyButton) {
					if v := s.at(); v.page == "our" && v.check == name && s.fleet.sure == "" {
						s.fleet.sure = "anyway"
					}
					return
				}
				say := "It did not go off."
				if t := err.Error(); strings.HasPrefix(t, "it says: ") {
					say = upper(strings.TrimRight(t, ". ")) + "."
				}
				s.fleet.tell(name, say, false)
				return
			}
			if m := s.our(name); m != nil { // these listen while it is off
				o := *m
				o.Off, o.Cards = true, slices.Clone(o.Cards)
				for _, l := range strings.Fields(b) {
					if c, err := net.ParseMAC(l); err == nil && len(c) == 6 && !slices.Contains(o.Cards, c.String()) {
						o.Cards = append(o.Cards, c.String())
					}
				}
				s.remember(o)
			}
			s.fleet.asked = time.Now() // it takes a moment
		}
	}()
}

// shout calls every one of these cards: that is six times 255 and sixteen times its number
var shout = func(root, cable string, cards []string) (sent int) {
	for _, i := range houseCards(root, cable) {
		to := []*net.UDPAddr{{IP: net.ParseIP("ff02::1"), Zone: i.Name, Port: 9}}
		as, _ := i.Addrs()
		for _, a := range as {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && len(n.Mask) >= 4 {
				ip, mask := slices.Clone(n.IP.To4()), n.Mask[len(n.Mask)-4:]
				for k := range ip {
					ip[k] |= ^mask[k]
				}
				to = append(to, &net.UDPAddr{IP: ip, Port: 9})
			}
		}
		for _, a := range to {
			how := "udp6"
			if a.IP.To4() != nil {
				how = "udp4"
			}
			u, err := net.ListenUDP(how, nil)
			if err != nil {
				continue
			}
			for _, c := range cards {
				if m, err := net.ParseMAC(c); err == nil && len(m) == 6 {
					if _, err := u.WriteToUDP(append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat(m, 16)...), a); err == nil {
						sent++
					}
				}
			}
			u.Close()
		}
	}
	return
}

func (s *Screen) callOurs(name string) {
	m := s.our(name)
	if m == nil || len(m.Cards) == 0 {
		return
	}
	f := &s.fleet
	if f.called == nil {
		f.called = map[string]time.Time{}
	}
	f.called[name] = time.Now()
	delete(f.words, name)
	s.shoutFor(name)
}

func (s *Screen) shoutFor(name string) {
	if m := s.our(name); m != nil {
		go shout(s.root, s.plug.Card, slices.Clone(m.Cards))
	}
}

// labelled are names that mean one of them each
func labelled(all []mine) []string {
	out, many := make([]string, len(all)), map[string]int{}
	for i, m := range all {
		l := []rune(m.Label)
		out[i] = strings.TrimSpace(string(l[:min(len(l), 40)]))
		many[strings.ToLower(out[i])]++
	}
	for i, m := range all {
		if many[strings.ToLower(out[i])] > 1 || out[i] == "" {
			out[i] = strings.TrimSpace(out[i] + " (" + m.Name[:10] + ")")
		}
	}
	return out
}

const mostCalled = 12 // of which the model hears

// canOurs is what can be done with one of them without its page, see can.go. There is nothing for all of them
func (s *Screen) canOurs(acts *[]act, each func(what, name, title, small, why string, run func(*Screen))) {
	if s.door == nil {
		return
	}
	all := s.ours()
	for i, name := range labelled(all) {
		m := all[i]
		// Alone it does the same, and shows the page of that computer meanwhile
		one := func(do string) func(*Screen) {
			return func(s *Screen) {
				s.fleet.sure = ""
				if s.open(visit{page: "our", check: m.Name}); s.once.busy() {
					s.fleet.tell(m.Name, "I am still at another list, so I did nothing here.", false)
					return
				}
				s.doAll(m.Name, []string{do + " " + m.Name})
			}
		}
		last := func() *act {
			a := &(*acts)[len(*acts)-1]
			a.quiet = i < len(all)-mostCalled // the newest ones are the last
			return a
		}
		each("stop", name, "Switch off "+name, "Its programs end", "switch off one of the owner's computers that run BytesOS, only when the owner means this computer", one("stop"))
		a := last()
		a.or, a.does, a.past, a.seeks = "switch off "+name, func(s *Screen) ends { return s.switchesOff(m.Name) }, "goes off", true
		a.keep = "stop " + m.Name
		if len(m.Cards) > 0 {
			each("wake", name, "Call "+name+" awake", "It takes a minute or two to start", "switch on one of these computers that is off", one("wake"))
			a := last()
			a.or, a.does, a.past = "switch on "+name, func(s *Screen) ends { return s.wakes(m.Name) }, "called"
			a.keep = "wake " + m.Name
		}
	}
}

// how says how one of them is, in one word or two
func (s *Screen) how(m mine) (string, rgb) {
	f := &s.fleet
	_, on := f.seen[m.Name]
	switch {
	case !f.goes[m.Name].IsZero():
		return "goes off", paint["slow"]
	case on:
		return "here", paint["ok"]
	case !f.called[m.Name].IsZero() && s.now.Sub(f.called[m.Name]) < mostCalling:
		return "I call it", paint["slow"]
	case f.asked.IsZero():
		return "…", grey
	case m.Off:
		return "off", grey
	}
	return "does not answer", grey
}

func (s *Screen) ourList(c *canvas, v *visit) {
	all := s.ours()
	y := s.head(c, "Your computers", "", grey) + 24
	if len(all) == 0 {
		for _, l := range c.lines("body", "Here are the computers that I have put BytesOS on. There is none yet.", c.w-2*margin, 3) {
			y += 80
			c.text("body", margin, y, grey, l)
		}
		return
	}
	const high = 170
	most := (c.h - margin/2 - y) / high
	if len(all) > most {
		most--
	}
	if v.shift >= len(all) {
		v.shift = 0
	}
	to := min(len(all), v.shift+most)
	for i := v.shift; i < to; i++ {
		m := all[len(all)-1-i] // the newest one first
		r := rect{margin, y + (i-v.shift)*high, c.w - 2*margin, high}
		s.touchable(c, r, func(s *Screen) {
			s.fleet.sure = ""
			s.open(visit{page: "our", check: m.Name})
		})
		s.places[len(s.places)-1].say = m.Label
		say, k := s.how(m)
		c.right("body", r.x+r.w-20, r.y+84, k, say)
		c.text("body", r.x+20, r.y+84, white, c.cut("body", m.Label, r.w-90-c.width("body", say)))
		c.text("small", r.x+20, r.y+138, grey, "BytesOS since "+time.Unix(m.Since, 0).Format("Jan 2, 2006"))
		c.fill(rect{r.x, r.y + r.h - 2, r.w, 2}, faint)
	}
	if to < len(all) || v.shift > 0 {
		r := rect{margin, y + most*high, c.w - 2*margin, high}
		s.touchable(c, r, func(s *Screen) { s.turnPage(to, len(all)) })
		s.places[len(s.places)-1].say = "More"
		c.text("body", r.x+20, r.y+95, accent, fmt.Sprintf("More (%d of %d)", to, len(all)))
	}
}

// turnPage goes on in a list, and from its end back to its beginning
func (s *Screen) turnPage(to, all int) {
	if v := &s.way[len(s.way)-1]; to < all {
		v.shift = to
	} else {
		v.shift = 0
	}
}

func (s *Screen) ourPage(c *canvas, v *visit) {
	f, wide := &s.fleet, c.w-2*margin
	m := s.our(v.check)
	if m == nil {
		s.head(c, "Your computers", "", grey)
		c.text("body", margin, 360, grey, "It is not on the list any more.")
		return
	}
	name, label := m.Name, m.Label
	main := rect{margin, c.h - 270, min(wide, 900), 150}
	say, k := s.how(*m)
	y := s.head(c, label, say, k) + 100
	write := func(k rgb, t string) {
		for _, l := range c.lines("body", t, wide, 4) {
			c.text("body", margin, y, k, l)
			y += 72
		}
		y += 24
	}
	now, on := f.seen[name]
	if f.sure != "" {
		text, yes := "I can find it again only when I put BytesOS on it once more. Nothing on it changes.", "Yes, take it off"
		switch f.sure {
		case "give":
			text, yes = "Your home, "+s.door.home[:10]+", can do everything on it then, and can also shut me out. Until it does, I can still see how it is, ask its AI, send it a program and switch it off.", "Yes, my home gets it"
		case "off":
			text, yes = "Its programs end. I can try to call it again later. Whether it hears that is up to its BIOS.", "Yes, switch it off"
		case "anyway":
			text, yes = "It is still on. It says that its network card cannot listen while it is off, so somebody has to press its button to start it again.", "Switch it off anyway"
		}
		write(white, text)
		s.choice(c, main, "No, leave it", true, func(s *Screen) { s.fleet.sure = "" })
		s.choice(c, rect{margin, c.h - pick(c.w < c.h, 630, 450), min(wide, 900), 150}, yes, false, func(s *Screen) {
			sure := s.fleet.sure
			s.fleet.sure = ""
			switch sure {
			case "give":
				s.giveHome(name)
			case "off":
				s.switchOurs(name, "/off")
			case "anyway":
				s.switchOurs(name, "/off?anyway=yes")
			default:
				s.forgetMine(name)
				s.back()
			}
		})
		return
	}
	_, unsure := f.unsure[name]
	switch w := f.says(name); {
	case f.hands[name]:
		write(grey, "I hand it over to my home…")
	case unsure:
		write(paint["slow"], "It has not answered. I do not know yet whether my home has it, and look again as soon as it is here.")
	case w.good:
		write(paint["ok"], w.say)
	case w.say != "":
		write(paint["down"], w.say)
	}
	gives := on && now.mine && s.givesHome() && f.goes[name].IsZero() && !f.hands[name] && !unsure
	low := pick(c.w < c.h, 520, 340)
	if gives {
		low += 180
	}
	if !on {
		write(grey, "It got BytesOS from me on "+time.Unix(m.Since, 0).Format("Jan 2, 2006")+".")
		calls := !f.called[name].IsZero()
		late := calls && s.now.Sub(f.called[name]) >= mostCalling
		switch {
		case late:
			write(white, "I called it, and it does not answer. Is it on the network cable, and does it have power? Its BIOS must allow this too: key B at its own screen, if it has that.")
		case calls:
			write(white, "I call it. An old computer takes a minute or two to start.")
		case f.asked.IsZero():
			write(grey, "I look for it in this network…")
		default:
			write(white, "It is off, or in another network than I am.")
		}
		if m.Moved {
			write(grey, "Another one of your computers has its network card now. Is that the same computer, with BytesOS put on it once more? Then take this one off the list.")
		}
		if len(m.Cards) > 0 && (!calls || late) {
			s.choice(c, main, "Call it awake", true, func(s *Screen) { s.callOurs(name) })
		}
		s.second(c, "Take it off the list", func(s *Screen) { s.fleet.sure = "forget" })
		return
	}
	for _, r := range append(slices.Clone(now.is.Rows), [2]string{"Key", name[:10] + ", as home shows it"}) {
		t := c.lines("body", r[1], wide-430, 2)
		if y+72*len(t) > c.h-low {
			break
		}
		c.text("body", margin, y, grey, c.cut("body", r[0], 400))
		for _, l := range t {
			c.text("body", margin+430, y, white, l)
			y += 72
		}
		y += 10
	}
	if gives {
		s.choice(c, rect{margin, c.h - pick(c.w < c.h, 630, 450), min(wide, 900), 150}, "Give it to my home", false, func(s *Screen) { s.fleet.ask(name, "give") })
	}
	if f.goes[name].IsZero() {
		s.choice(c, main, "Switch it off", false, func(s *Screen) { s.fleet.ask(name, "off") })
		if now.is.AI && s.asking.IsZero() {
			s.second(c, "Ask its AI", func(s *Screen) { s.open(visit{page: "ask", check: name}) })
		}
	}
}
