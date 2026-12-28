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
}

// Computer is what the one on the cable says about itself.
type Computer struct {
	Rows   [][2]string `json:"rows"`
	Locked bool        `json:"disks_locked"`

	raw  []byte // the whole report, for the capsule
	from string // where it can be asked for more
	name string // of its capsule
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
	c := &Computer{raw: b}
	if err := json.Unmarshal(b, c); err != nil {
		return nil, err
	}
	if len(c.Rows) == 0 || len(c.Rows) > 24 {
		return nil, errors.New("that is no report")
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

// disk says what the computer itself told about the disk that home asks for.
func (c *Computer) disk(w *Wish) (is, on string) {
	var r struct {
		Disks []struct {
			Name, Model, Kind, Contents string
			GB                          int
		}
	}
	json.Unmarshal(c.raw, &r)
	for _, d := range r.Disks {
		if d.Name == w.Disk && d.Model == w.Model && d.GB == w.GB {
			is, on = printable(fmt.Sprintf("%d GB %s, %s (%s)", d.GB, d.Kind, d.Model, d.Name)), printable(d.Contents)
			if on == "" {
				on = "nothing that I know"
			}
			return
		}
	}
	return "", ""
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
// key counts only when it was pressed for this start.
func (s *Screen) learn(c *Computer) {
	key := ""
	for _, m := range makers {
		if m[0] == s.pressing {
			key = m[1]
		}
	}
	k, err := newCapsule(c.raw, key, time.Since(s.pressAt))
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
	if how == "off" || how == "home" {
		s.door.forget()
	}
	s.computer, s.pressing, s.learned = nil, "", false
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
	pressing := s.pressing // for as long as keys does it
	if s.now.Sub(s.pressAt) > 30*time.Second {
		pressing = ""
	}
	moving := !s.switching.IsZero() && s.now.Sub(s.switching) < 6*time.Second
	switch {
	case s.computer != nil && s.door.asks() != nil && s.door.asks() == s.reading:
		w := s.reading
		y = s.head(c, "Erase this disk?", "home asks", paint["down"]) + 120
		is, on := s.computer.disk(w)
		if is == "" {
			write(white, "Home asks for a disk that this computer does not have.")
			s.second(c, "Close", func(*Screen) { w.say(false) })
			return
		}
		write(white, "Home wants to put BytesOS on "+is+".")
		write(white, "On it now: "+on+".")
		write(paint["down"], "Everything on this disk will be gone for good.")
		// Not where the finger was that opened this page
		button("Yes, erase it", func(*Screen) { w.say(true) })
		s.second(c, "No, leave it", func(*Screen) { w.say(false) })
	case s.computer != nil:
		k, say := paint["ok"], "disks locked"
		if !s.computer.Locked {
			k, say = paint["down"], "a disk is not locked"
		}
		y = s.head(c, "It runs BytesOS", say, k) + 100
		for _, r := range s.computer.Rows {
			t := c.lines("body", r[1], wide-430, 2)
			if y+72*len(t) > c.h-pick(c.w < c.h, 550, 370) {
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
		c.text("small", margin, c.h-pick(c.w < c.h, 520, 340), grey, c.cut("small", note, wide))
		button("Stop being the plug", func(s *Screen) { s.setPlug("off") })
		switch {
		case s.door.asks() != nil:
			s.second(c, "Home asks about a disk", func(s *Screen) { s.reading = s.door.asks() })
		case open:
			s.second(c, "Close the door", func(s *Screen) { s.door.forget() })
		case code != "":
			s.second(c, "It shows "+code+" too: let home in", func(s *Screen) {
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
	case s.plug.Alone:
		say := "nobody on the cable"
		if s.plug.Heard {
			say = "a computer sees me"
		}
		y = s.head(c, "Start a computer", say, grey) + 120
		write(white, "I am only a drive now, because some computers take nothing else.")
		write(white, "1. Switch the computer off, wait five seconds, switch it on.")
		write(white, "2. If its old system starts, do it once more and press the key for its start menu yourself: F12 on most, F9 on HP, Esc on ASUS. Choose BytesOS there.")
		write(grey, "When BytesOS runs, I am everything again by myself.")
		button("Stop being the plug", func(s *Screen) { s.setPlug("off") })
		s.change(c, "Be everything again", "all")
	default:
		say := "nobody on the cable"
		if s.plug.Heard {
			say = "a computer sees me"
		}
		y = s.head(c, "Start a computer", say, grey) + 120
		write(white, "1. Plug me into the computer while it is off.")
		write(white, "2. Tap its maker. I press the key that opens its start menu.")
		n := 6
		if c.w < c.h {
			n = 3
		}
		w := (wide - 24*(n-1)) / n
		y -= 20
		for i, m := range makers {
			s.choice(c, rect{margin + i%n*(w+24), y + i/n*174, w, 150}, m[0], pressing == m[0], func(s *Screen) {
				s.pressing, s.pressAt = m[0], s.now
				go command("keys", "start", m[1], "30")
			})
		}
		y += (len(makers)+n-1)/n*174 + 90
		if pressing != "" {
			write(paint["ok"], "3. Switch it on now. I am pressing its key for 30 seconds.")
		} else {
			write(white, "3. Switch it on. If a menu shows, choose BytesOS.")
		}
		button("Stop being the plug", func(s *Screen) { s.setPlug("off") })
		if _, _, open := s.door.state(); open { // it was here a moment ago
			s.second(c, "Close the door", func(s *Screen) { s.door.forget() })
			return
		}
		s.change(c, "I am not in its menu", "alone")
	}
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

func pick(first bool, a, b int) int {
	if first {
		return a
	}
	return b
}

// second is a button for what is needed less often, next to the first one or
// above it
func (s *Screen) second(c *canvas, say string, do func(*Screen)) {
	r := rect{margin + 924, c.h - 270, min(c.w-2*margin-924, 900), 150}
	if c.w < c.h {
		r = rect{margin, c.h - 450, min(c.w-2*margin, 900), 150}
	}
	s.choice(c, r, say, false, do)
}
