package main

import (
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Plug is this device as the drive from which an old computer starts BytesOS.
// See docs/plug.md.
type Plug struct {
	Ready bool   // there is a drive to start from
	Card  string // the network card towards the computer, empty when it is no plug
	Heard bool   // a computer has seen the phone on the cable
	Alone bool   // only a drive, for a computer that takes nothing else
	Off   bool   // it is no plug any more, but may still be on that computer
	Power bool   // something is on the cable
	Why   string // why it did not work
	Key   string // that opens its start menu, when we press it or have pressed it
	Tries int    // so often we have pressed it since the computer began to talk to us
	Taken int    // so often it has taken it
	Waits int    // for so many seconds it has taken nothing
	Dark  bool   // nobody has taken the phone since the key is pressed, or not any more
	Quiet bool   // we have pressed it long enough, and go on only when the computer starts anew

	Pressing bool // it goes on
}

// Computer is what the one on the cable says about itself.
type Computer struct {
	Rows    [][2]string `json:"rows"`
	Locked  bool        `json:"disks_locked"`
	Way     int         `json:"way,omitempty"` // how it has started, see ../cable/ways.go
	Without []string    `json:"without,omitempty"`
	AI      bool        `json:"ai,omitempty"` // a small one works there

	raw  []byte // the whole report, for the capsule
	from string // where it can be asked for more
	name string // of its capsule

	label string // what a person calls it
	fits  bool   // BytesOS can go on one of its disks now
	radio bool   // it has a Wi-Fi card that it can use
	cores int
	mb    int  // of memory
	led   bool // a drive has started it, and not its own disk
}

func readPlug(root string) (p Plug) {
	_, err := os.Stat(filepath.Join(root, "data/plug/plug.img"))
	p.Ready = err == nil
	b, _ := os.ReadFile(filepath.Join(root, "tmp/plug-on"))
	p.Card = strings.TrimSpace(string(b))
	_, err = os.Stat(filepath.Join(root, "tmp/plug-off"))
	p.Off = err == nil && p.Card == ""
	_, err = os.Stat(filepath.Join(root, "tmp/plug-alone"))
	p.Alone = err == nil && p.Card != ""
	b, _ = os.ReadFile(filepath.Join(root, "tmp/plug-why"))
	p.Why = strings.TrimSpace(string(b))
	any := func(pattern, want string) bool {
		all, _ := filepath.Glob(filepath.Join(root, pattern))
		for _, f := range all {
			if b, _ := os.ReadFile(f); strings.TrimSpace(string(b)) == want {
				return true
			}
		}
		return false
	}
	p.Heard = p.Card != "" && any("sys/class/udc/*/state", "configured")
	if b, err := os.ReadFile(filepath.Join(root, "tmp/keys-heard")); err == nil && p.Card != "" && !p.Alone {
		quiet := 0
		got, _ := fmt.Sscan(string(b), &p.Key, &p.Tries, &p.Taken, &p.Waits, &quiet)
		p.Dark, p.Quiet = got >= 4 && p.Tries == 0 && p.Waits == 0, quiet > 0
	}
	_, err = os.Stat(filepath.Join(root, "tmp/keys.pid"))
	p.Pressing = err == nil && p.Card != ""
	// While the phone uses up its battery on purpose, the cable counts as off
	p.Power = any("sys/class/power_supply/*/online", "1") || any("sys/class/power_supply/*/charge_behaviour", "auto inhibit-charge [force-discharge]")
	return
}

// The keys that open the start menu of a computer, by its maker. The same are in
// computers/computers.json.
var makers = [][2]string{{"Acer", "F12"}, {"ASUS", "Esc"}, {"Dell", "F12"}, {"HP", "F9"}, {"Lenovo", "F12"}, {"Toshiba", "F12"}}

const cablePort = "4242"

// findComputer asks who is on the cable and reads its report.
func findComputer(card string) (*Computer, error) {
	i, err := net.InterfaceByName(card)
	if err != nil {
		return nil, err
	}
	zone := strconv.Itoa(i.Index) // a name may still mean the card from before
	u, err := net.ListenUDP("udp6", &net.UDPAddr{Zone: zone})
	if err != nil {
		return nil, err
	}
	defer u.Close()
	u.SetDeadline(time.Now().Add(time.Second))
	if _, err := u.WriteToUDP([]byte("BytesOS?"), &net.UDPAddr{IP: net.ParseIP("ff02::1"), Zone: zone, Port: 4242}); err != nil {
		return nil, err
	}
	b := make([]byte, 64)
	var from *net.UDPAddr
	for {
		n, a, err := u.ReadFromUDP(b)
		if err != nil {
			return nil, err
		}
		if string(b[:n]) == "BytesOS" && a.IP.IsLinkLocalUnicast() {
			from = a
			break
		}
	}
	direct := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true, MaxResponseHeaderBytes: 4 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("the computer sends us elsewhere") }}
	at := "http://[" + from.IP.String() + "%25" + zone + "]:" + cablePort
	res, err := direct.Get(at + "/report")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	c, err := readComputer(io.LimitReader(res.Body, 64<<10))
	if err == nil {
		c.from = at
	}
	return c, err
}

const (
	mostOfOne = 32 << 20
	mostOfAll = 60
)

// describe keeps everything the computer's kernel knows about its hardware, so
// that a missing driver can be found later, when the computer is far away. It
// stays on this device. Which one of many it is does not stand in it.
func (c *Computer) describe(dir string) error {
	name := c.name
	if name == "" {
		name = "unknown"
	}
	file := filepath.Join(dir, name+".tgz")
	if _, err := os.Stat(file); err != nil {
		if all, _ := filepath.Glob(filepath.Join(dir, "*.tgz")); len(all) >= mostOfAll {
			return errors.New("there are descriptions enough")
		}
	}
	direct := &http.Client{Timeout: 3 * time.Minute, Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 4 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("the computer sends us elsewhere") }}
	res, err := direct.Get(c.from + "/machine")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New("the computer has no description: " + res.Status)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, name+".*.new") // two may be on their way
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	// Its own sum at the end says whether all of it came
	z, err := gzip.NewReader(io.TeeReader(io.LimitReader(res.Body, mostOfOne), f))
	if err != nil {
		return err
	}
	if n, err := io.Copy(io.Discard, io.LimitReader(z, 8*mostOfOne)); err != nil || n == 8*mostOfOne {
		return fmt.Errorf("half a description: %d bytes, %v", n, err)
	}
	if err := errors.Join(f.Sync(), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), file)
}

// readComputer does not trust what it reads: the other end is a strange computer.
func readComputer(r io.Reader) (*Computer, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	c := &Computer{raw: b, led: true} // until it says something else
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	if len(c.Rows) == 0 || len(c.Rows) > 24 {
		return nil, errors.New("that is no report")
	}
	var its struct {
		Maker, Model string
		Led          bool
		Cores        int
		MemoryMB     int `json:"memory_mb"`
		Disks        []aDisk
		Network      []struct{ Name, Kind string }
	}
	if json.Unmarshal(b, &its) == nil {
		c.fits = slices.ContainsFunc(its.Disks, func(d aDisk) bool { return d.Fits })
		c.label, c.led = calls(its.Maker, its.Model), its.Led
		c.cores, c.mb = its.Cores, its.MemoryMB
		for _, n := range its.Network {
			c.radio = c.radio || n.Kind == "Wi-Fi" && n.Name != "" // one with a driver
		}
	}
	for i := range c.Rows {
		for k := range c.Rows[i] {
			c.Rows[i][k] = printable(c.Rows[i][k])
		}
	}
	return c, nil
}

func printable(t string) string {
	t = strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, t)
	if len(t) > 300 {
		t = strings.ToValidUTF8(t[:300], "")
	}
	return t
}

// command starts one of the system's own programs, which goes on by itself.
var command = func(name string, arg ...string) {
	if b, err := exec.Command("/bin/"+name, arg...).CombinedOutput(); err != nil {
		log.Printf("%s: %v %s", name, err, b)
	}
}

// onCable is where the page for the house finds what the computer says.
const onCable = "/tmp/computer.json"

// learn keeps what worked with this computer, for the next one like it. The
// key counts only when its BIOS has taken it for this start.
func (s *Screen) learn(c *Computer) {
	k, err := newCapsule(c.raw, s.keys.took, time.Since(s.keys.at))
	s.keys.took = ""
	if err == nil {
		c.name = k.name()
		if !s.learned || k.name() != s.last { // else the same one was only silent for a while
			s.last = k.name()
			err = k.keep(filepath.Join(s.root, "data/learned"))
		}
	}
	if err != nil {
		log.Print("learned nothing: ", err)
	}
	s.learned = err == nil
	if d, _ := s.described.Load().(string); d != "" && d == c.name {
		return
	}
	go func(dir string) {
		if err := c.describe(dir); err != nil { // the next time it is found it is asked again
			log.Print("no description of the computer: ", err)
			return
		}
		s.described.Store(c.name)
	}(filepath.Join(s.root, "data/learned"))
}

// tell puts what the computer says where the page for the house shows it. Only
// the cleaned lines go on.
func (c *Computer) tell(file string) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file+".new", b, 0o644); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

// setPlug: on, off or home, see plug in Second Shift
func (s *Screen) setPlug(how string) {
	if how == "on" || how == "off" || how == "home" {
		s.door.again()
	}
	s.computer, s.keys, s.learned = nil, keying{}, false
	if how == "on" {
		s.changing = time.Time{}
	}
	if how == "off" || how == "home" {
		s.described.Store("")
	}
	if how != "alone" && how != "all" { // these two it does by itself, a moment later
		s.switching = s.now
	}
	go command("plug", how)
}

func (s *Screen) plugRow(c *canvas, r rect) {
	mid := r.y + r.h/2
	c.text("title", r.x+40, mid-16, white, "Start a computer")
	say, k := "", grey
	switch {
	case s.computer != nil:
		say, k = "runs BytesOS", paint["ok"]
	case s.howFar.stage >= farMenu:
		say = s.farSays()
	case s.plug.Card != "":
		say = "waiting"
	case s.plug.Off:
		say, k = "take me off the cable", paint["down"]
	}
	c.right("body", r.x+r.w-40, mid-20, k, say)
	c.text("small", r.x+40, mid+76, grey, c.cut("small", "Plug me into an old one", r.w-80))
}

func (s *Screen) plugPage(c *canvas) {
	wide := c.w - 2*margin
	y := 0
	write := func(k rgb, t string) {
		for _, l := range c.lines("body", t, wide, 4) {
			c.text("body", margin, y, k, l)
			y += 72
		}
		y += 24
	}
	button := func(say string, do func(*Screen)) {
		s.choice(c, rect{margin, c.h - 270, min(wide, 900), 150}, say, true, do)
	}
	moving := !s.switching.IsZero() && s.now.Sub(s.switching) < 6*time.Second
	switch {
	case s.computer != nil && s.reading != nil && s.door.asks() == s.reading:
		w := s.reading
		y = s.head(c, "Erase this disk?", "home asks", paint["down"]) + 120
		write(white, "Home wants to put BytesOS on this disk: "+w.Is+".")
		write(white, "On it now: "+w.On+".")
		write(paint["down"], "Everything on it will be gone for good.")
		button("No, leave it", func(*Screen) { w.say(false) })
		// Yes has a place where no other page has anything, and it does not
		// count in the first second
		s.choice(c, rect{margin, c.h - pick(c.w < c.h, 630, 450), min(wide, 900), 150}, "Yes, erase it", false, func(s *Screen) {
			if time.Since(s.readAt) > time.Second {
				w.say(true)
			}
		})
	case s.computer != nil:
		k, say := paint["ok"], "disks locked"
		if !s.computer.Locked {
			k, say = paint["down"], "a disk is not locked"
		}
		y = s.head(c, "It runs BytesOS", say, k) + 100
		for _, r := range s.computer.Rows {
			t := c.lines("body", r[1], wide-430, 2)
			if y+72*len(t) > c.h-pick(c.w < c.h, 920, 370)-pick(s.copies(), pick(c.w < c.h, 180, 120), 0) {
				break
			}
			c.text("body", margin, y, grey, c.cut("body", r[0], 400))
			for _, l := range t {
				c.text("body", margin+430, y, white, l)
				y += 72
			}
			y += 10
		}
		code, who, open := s.door.state()
		note := ""
		if s.learned {
			note = "Noted for the next one like it. Nothing is sent."
		}
		if open {
			note = "Home may work on it now. All of it is recorded."
		}
		if s.door.tired() {
			note = "Too many tries for a code. Stop being the plug and begin again."
		}
		if s.copies() {
			c.text("small", margin, c.h-pick(c.w < c.h, 1040, 340), grey, c.cut("small", note, pick(c.w < c.h, wide, 900)))
			s.copyButton(c)
		} else {
			c.text("small", margin, c.h-pick(c.w < c.h, 890, 340), grey, c.cut("small", note, wide))
		}
		if who != "" {
			r := rect{margin + 1848, c.h - 270, c.w - 2*margin - 1848, 150}
			if c.w < c.h {
				r = rect{margin, c.h - 820, min(wide, 900), 150}
			}
			s.choice(c, r, "Its screen", false, func(s *Screen) { s.open(visit{page: "view", check: theCable}) })
		}
		button("Stop being the plug", func(s *Screen) { s.setPlug("off") })
		switch {
		case s.door.asks() != nil:
			s.second(c, "Home asks about a disk", func(s *Screen) { s.reading, s.readAt = s.door.asks(), time.Now() })
		case open:
			s.second(c, "Close the door", func(s *Screen) { s.door.shut() })
		case code != "":
			say := "It shows " + code + " too: let home in"
			if s.door.knows(who) {
				say = "Let home in again"
			}
			s.second(c, say, func(s *Screen) {
				at, err := atHome(s.plug.Card)
				if err == nil {
					err = s.door.open(at, who)
				}
				if err != nil {
					log.Print("door: ", err)
				}
			})
		}
	case s.plug.Off && !moving:
		y = s.head(c, "Start a computer", "stopped", grey) + 120
		if s.plug.Why != "" {
			write(paint["down"], s.plug.Why)
		}
		// Its own USB shell comes back only now: that computer must not get it
		if s.plug.Power && !s.loose {
			write(white, "Now take me off that computer.")
			return
		}
		write(white, "Am I off that computer? Then I can be myself again.")
		button("Yes, you are", func(s *Screen) { s.setPlug("home") })
	case s.plug.Card == "" || moving:
		y = s.head(c, "Start a computer", "", grey) + 120
		write(white, "I become the drive an old computer starts from. It then runs BytesOS and shows what is in it. Its own disks are locked, so nothing on them is changed.")
		write(grey, "Only for computers that belong to you, or whose owner has asked you.")
		if moving {
			write(grey, "One moment…")
			return
		}
		if s.plug.Why != "" {
			write(paint["down"], s.plug.Why)
		}
		button("Be the plug", func(s *Screen) { s.setPlug("on") })
		if len(s.ours()) > 0 {
			s.second(c, "Your computers", func(s *Screen) { s.open(visit{page: "ours"}) })
		}
	case s.howFar.stage >= farMenu:
		y = s.head(c, "Start a computer", s.farSays(), grey) + 120
		asks := s.howFarPage(c, &y, write)
		s.choice(c, rect{margin, c.h - 270, min(wide, 900), 150}, "Stop being the plug", !asks, func(s *Screen) { s.setPlug("off") })
		if asks || s.farStopped() { // always in its own place: a late tap must not stop the plug
			s.choice(c, c.second(), "Once more", asks, func(s *Screen) { s.farOnceMore() })
		}
	case s.plug.Alone:
		y = s.head(c, "Start a computer", s.farSays(), grey) + 120
		write(white, "I am only a drive now, because some computers take nothing else.")
		write(white, "1. Switch the computer off, wait five seconds, switch it on.")
		write(white, "2. If its old system starts, do it once more and press the key for its start menu yourself: F12 on most, F9 on HP, Esc on ASUS. Choose BytesOS there.")
		if hint := s.farHint(); hint != "" {
			write(paint["slow"], hint)
		} else {
			write(grey, "When BytesOS runs, I am everything again by myself.")
		}
		button("Stop being the plug", func(s *Screen) { s.setPlug("off") })
		s.change(c, "Be everything again", "all")
	default:
		y = s.head(c, "Start a computer", s.farSays(), grey) + 120
		hears, deaf, presses := s.takesKeys(), s.keys.deaf && !s.keys.choose, s.presses() // then its menu may be there, and whoever has no keyboard chooses with ours
		six := make([]option, 0, 6)
		if hears {
			write(white, "It takes my keys. When its start menu shows, choose BytesOS with these.")
			for _, k := range []string{"Up", "Down", "Enter", "Esc"} {
				six = append(six, option{k, false, func(s *Screen) { s.keys.ended = true; sendKeys("press", k) }})
			}
			key := s.plug.Key
			six = append(six, option{key + " again", false, func(s *Screen) { s.pressAgain(key) }},
				option{"Its maker", false, (*Screen).otherMaker})
		} else if deaf {
			// Some BIOSes look only at the first part of a thing, and that is our drive
			write(paint["slow"], "It does not hear my keyboard. Press "+s.keys.key+" on its own keyboard, a few times, and choose BytesOS there. If its old system starts, switch it off and on and press "+s.keys.key+" at once.")
			six = append(six, option{s.keys.key + " again", false, func(s *Screen) { s.pressAgain(s.keys.key) }},
				option{"Its maker", false, (*Screen).otherMaker})
			if s.plug.Taken >= 2 { // its old system, or a BIOS that began late. Only a person sees which
				six = append(six, option{"A menu shows", false, func(s *Screen) { s.keys.deaf, s.keys.own = false, "" }})
			}
		} else {
			write(white, "1. Plug me into the computer while it is off.")
			write(white, "2. Tap its maker. I press the key that opens its start menu.")
			for _, m := range makers {
				six = append(six, option{m[0], presses && s.keys.maker == m[0], func(s *Screen) { s.pressKey(m[0], m[1]) }})
			}
		}
		n := pick(c.w < c.h, 3, 6)
		if deaf && !hears { // fewer, with more to say
			n = pick(c.w < c.h, 2, 4)
		}
		w := (wide - 24*(n-1)) / n
		y -= 20
		for i, o := range six {
			s.choice(c, rect{margin + i%n*(w+24), y + i/n*174, w, 150}, o.say, o.on, o.do)
		}
		y += (len(six)+n-1)/n*174 + 90
		if deaf {
			if presses && !s.plug.Quiet {
				write(grey, "I go on pressing it for a while, too.")
			}
		} else if hears {
			if hint := s.farHint(); hint != "" {
				write(paint["slow"], hint)
			} else if presses && s.keys.running {
				write(grey, "If its old system runs there, restart it: I press "+s.plug.Key+" then.")
			} else if presses && s.plug.Quiet {
				write(grey, "If no menu shows, restart it: I press "+s.plug.Key+" again then.")
			} else if presses {
				write(grey, "I still press "+s.plug.Key+". Your first key ends that.")
			}
		} else if presses {
			switch there := s.plug.Heard && !s.plug.Dark; {
			case there && s.keys.running:
				write(paint["slow"], "3. It is on already. Restart it: I press its key then.")
			case there && s.plug.Quiet:
				write(white, "3. If a menu shows, choose BytesOS. If not, restart it: I press its key again then.")
			case there:
				write(paint["ok"], "3. It hears me. I press its key now.")
			default:
				write(paint["ok"], "3. Switch it on now. I press its key as soon as it hears me.")
			}
		} else if s.keys.own != "" { // it was deaf, and now it is switched off
			write(paint["ok"], "3. Switch it on and press "+s.keys.own+" on its own keyboard at once, a few times. Choose BytesOS in its menu.")
		} else {
			write(white, "3. Switch it on. If a menu shows, choose BytesOS.")
			if hint := s.farHint(); hint != "" {
				write(paint["slow"], hint)
			}
		}
		button("Stop being the plug", func(s *Screen) { s.setPlug("off") })
		if _, _, open := s.door.state(); open { // it was here a moment ago
			s.second(c, "Close the door", func(s *Screen) { s.door.shut() })
			return
		}
		s.change(c, "I am not in its menu", "alone")
	}
}

// option is one of the buttons in a row.
type option struct {
	say string
	on  bool
	do  func(*Screen)
}

// change is the button between everything and only the drive. After a tap it is
// gone for a moment, because the change takes that long.
func (s *Screen) change(c *canvas, say, to string) {
	y := c.h - pick(c.w < c.h, 520, 340)
	switch {
	case !s.changing.IsZero() && s.now.Sub(s.changing) < 5*time.Second:
		c.text("small", margin, y, grey, "One moment…")
		return
	case s.plug.Why != "":
		c.text("small", margin, y, paint["down"], c.cut("small", s.plug.Why, c.w-2*margin))
	}
	s.second(c, say, func(s *Screen) { s.changing = s.now; s.setPlug(to) })
}

func pick[T any](first bool, a, b T) T {
	if first {
		return a
	}
	return b
}

// second is a button for what is needed less often, next to the first one or
// above it
func (s *Screen) second(c *canvas, say string, do func(*Screen)) {
	s.choice(c, c.second(), say, false, do)
}

func (c *canvas) second() rect {
	if c.w < c.h {
		return rect{margin, c.h - 450, min(c.w-2*margin, 900), 150}
	}
	return rect{margin + 924, c.h - 270, min(c.w-2*margin-924, 900), 150}
}
