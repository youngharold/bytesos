package main

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// called is the name of this computer, as its maker wrote it
func called(r Report) string {
	if strings.HasPrefix(strings.ToLower(r.Model), strings.ToLower(r.Maker)) {
		return strings.TrimSpace(r.Model)
	}
	return strings.TrimSpace(r.Maker + " " + r.Model)
}

// rows says in plain words what was found. The computer and the phone show the same.
func rows(r Report) (all [][2]string) {
	add := func(name, f string, a ...any) { all = append(all, [2]string{name, fmt.Sprintf(f, a...)}) }
	what := called(r)
	if what == "" {
		what = "does not say what it is"
	}
	if r.Year != "" {
		what += ", BIOS from " + r.Year
	}
	add("Computer", "%s", what)
	how := r.Start
	switch r.Way {
	case 2:
		how += ", in a careful way"
	case 3:
		how += ", with as little as possible"
	}
	if len(r.Without) > 0 {
		how += ", without " + strings.Join(r.Without, " and ") + ": it stands still there"
	}
	add("Started by", "%s", how)
	add("Processor", "%s, %s", r.CPU, many(r.Cores, "core", "cores"))
	mem := fmt.Sprintf("%.1f GB", float64(r.MemoryMB)/1024)
	if r.ReadGBs > 0 {
		mem += fmt.Sprintf(", reads %.1f GB in a second", r.ReadGBs)
	}
	add("Memory", "%s", mem)
	if r.Own != "" {
		which := "the first system"
		if r.Place != "" {
			which = "a system in its memory"
		}
		if r.Place == "1" || r.Place == "2" {
			which = "the system in place " + r.Place
		}
		can := "Its home can work on it over the network"
		if r.Alone {
			can = "It has no home yet, so nobody else can reach it"
		} else if r.Led {
			can = "The home it had can come in again when it starts from its own disk"
		}
		add("BytesOS", "is installed on %s, %s runs. %s", r.Own, which, can)
	}
	if len(r.Disks) == 0 {
		add("Disks", "none found")
	}
	for i, d := range r.Disks {
		s := fmt.Sprintf("%d GB %s", d.GB, d.Kind)
		if d.Model != "" {
			s += ", " + d.Model
		}
		if d.Contents != "" {
			s += ", with " + d.Contents
		}
		switch d.Health {
		case "good":
			s += ", healthy"
		case "unknown":
			s += ", health unknown"
		default:
			s += ", " + d.Health + ": " + d.Why
		}
		if !d.Locked {
			s += ", NOT LOCKED"
		}
		add([]string{"Disks", ""}[min(i, 1)], "%s", s)
	}
	var net []string
	for _, c := range r.Network {
		switch {
		case c.Kind == "plug":
			net = append(net, "the plug")
		case c.Kind == "Wi-Fi" && c.Name != "":
			net = append(net, "Wi-Fi ("+c.Driver+")"+map[bool]string{true: ", joined"}[c.Joined])
		case c.Kind == "Wi-Fi":
			net = append(net, "Wi-Fi, not used yet")
		default:
			net = append(net, "cable ("+c.Driver+")")
		}
	}
	if len(net) == 0 {
		net = []string{"nothing found"}
	}
	add("Network", "%s", strings.Join(net, ", "))
	var no []string
	for _, p := range r.Missing {
		no = append(no, p.say())
	}
	if len(no) > 0 {
		add("Not used yet", "%s", strings.Join(no, ", "))
	}
	if r.Battery != nil {
		add("Battery", "%d %%, holds %d %% of what it did when new", r.Battery.Percent, r.Battery.Health)
	}
	if gb, n := r.Fits(); gb == 0 {
		add("AI on it", "too little memory for a model of its own")
	} else {
		s := fmt.Sprintf("room for a model of %.1f GB", gb)
		if n >= 0.1 {
			s += fmt.Sprintf(", roughly %.1f word pieces a second (estimated)", n)
		}
		add("AI on it", "%s", s)
	}
	return
}

type remark struct {
	Text string `json:"text"`
	Loud bool   `json:"loud"`
}

// remarks are the sentences about what goes on
func remarks(r Report, met bool, code, doing string) (all []remark) {
	add := func(loud bool, f string, a ...any) { all = append(all, remark{fmt.Sprintf(f, a...), loud}) }
	switch {
	case doing != "":
		add(true, "BytesOS is being put on the disk %s. Please leave it switched on.", doing)
	case r.Writing:
		add(false, "Something for its home is being written to its own disk. Turn it off with O only.")
	case r.Locked && r.Changed != "" && r.Changed == r.Own && !r.Led: // it runs from there, and keeps its own books
		add(false, "BytesOS is on the disk %s. All disks are locked.", r.Own)
	case r.Locked && r.Changed != "":
		add(false, "The disk %s was changed. All disks are locked again.", r.Changed)
	case r.Locked:
		add(false, "All disks are locked. Nothing on them was changed.")
	default:
		add(true, "A DISK COULD NOT BE LOCKED. Nothing was written to it, but take care.")
	}
	switch r.Hidden {
	case hiddenRAID:
		add(true, "A fast disk is hidden by the setting RAID of its BIOS. I cannot see it.")
	case hiddenStrange:
		add(false, "It has a disk controller that I cannot use. If disks hang on it, I do not see them.")
	}
	if r.Made && doing == "" {
		off := "Take the stick or the phone off and restart with R."
		switch {
		case r.Goes:
			off = "The phone is gone, so I start from there in a moment. Any key stops that."
		case r.Cabled:
			off = "Restart with R, and it starts from there."
		case r.ByPhone:
			off = "Take the phone off, and I start from there by myself."
		}
		add(true, "BytesOS is on the disk %s. %s", r.Own, off)
	}
	if len(r.Works) > 0 {
		add(true, "It works for home: %s.", strings.Join(r.Works, ", "))
	}
	if r.In && doing == "" && len(r.Works) == 0 {
		add(true, "Its home has been let in.")
	}
	if code != "" && !met {
		add(true, "Its home is here and must show %s.", code)
	} else if r.Stick && !met && !r.In {
		add(false, "It waits for its home on the network. There: reach new")
	}
	if met && !r.Goes {
		add(false, "The phone on the cable shows the same.")
		if code != "" {
			add(true, "Its code must be %s.", code)
		}
	}
	return
}

// whole divides what a keyboard has sent into complete keys and the beginning of
// one whose end is still to come: an arrow is one key and three bytes. full says
// that there was no room for more.
func whole(b []byte, full bool) (now, rest []byte) {
	i := bytes.LastIndexByte(b, 0x1b)
	if i < 0 {
		return b, nil
	}
	switch end := b[i+1:]; {
	case len(end) == 0:
		if full {
			return b[:i], b[i:]
		}
	case end[0] == '[' && len(end) < 16:
		if end = bytes.TrimPrefix(end[1:], []byte("[")); !bytes.ContainsFunc(end, func(r rune) bool { return r >= '@' && r <= '~' }) {
			return b[:i], b[i:]
		}
	}
	return b, nil
}

// presses are the orders from the keyboard. While the first program is busy one of
// them waits for it, and that is the strongest: off before restart before look
// before setting something up.
type presses struct {
	mu sync.Mutex
	c  chan byte // has room for one
}

func (p *presses) add(k byte) {
	const all = "tabnmscfwkhilro" // of two keys the later one here counts
	if k |= 0x20; strings.IndexByte(all, k) < 0 {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	select {
	case was := <-p.c:
		if strings.IndexByte(all, was) > strings.IndexByte(all, k) {
			k = was
		}
	default:
	}
	p.c <- k // there is room: nobody else puts one in
}

// screenful is the same for the start screen, see ../start/pc.go
type screenful struct {
	Name  string      `json:"name"`
	Done  bool        `json:"done"`
	Rows  [][2]string `json:"rows"`
	Notes []remark    `json:"notes"`
	Code  string      `json:"code"`
	Who   string      `json:"who"`
	Doing string      `json:"doing"`
	Works []string    `json:"works"`
	Asks  bool        `json:"asks"`
	Spent string      `json:"spent"` // what the last answer has taken
	Own   bool        `json:"own"`
	Safe  bool        `json:"safe"`
	Clock bool        `json:"clock"`
	Ahead int64       `json:"ahead"`
	Room  bool        `json:"room"`
	Open  bool        `json:"open"`
	Air   bool        `json:"air"`
	Brain string      `json:"brain"`
	Wakes bool        `json:"wakes"`

	Strong  string `json:"strong"`
	Windows bool   `json:"windows"`
	Found   string `json:"found"`
	Tall    bool   `json:"tall"`
	Rises   bool   `json:"rises"`
	Gives   bool   `json:"gives"`

	Makes    bool     `json:"makes"`
	Programs []string `json:"programs"`
}

func lookOf(r Report, done, met bool, code, doing string) screenful {
	if !done {
		return screenful{}
	}
	l := screenful{Name: called(r), Done: true, Rows: rows(r), Notes: remarks(r, met, code, doing), Code: code, Who: "home", Doing: doing,
		Works: r.Works, Asks: r.Asks, Own: r.Own != "" && !r.Alone || r.In, Safe: r.Locked || r.Writing, Room: r.Room, Open: r.Open, Air: r.Air, Brain: r.Brain, Wakes: r.Wakes, Strong: r.Strong, Windows: r.Windows, Found: r.Found, Tall: r.Tall, Rises: r.Rises, Gives: r.Gives}
	if met {
		l.Who = "phone"
	}
	if r.Called != "" {
		l.Name = r.Called
	}
	if r.ahead != nil { // home has said it
		l.Clock, l.Ahead = true, int64(*r.ahead/time.Second)
	} else { // else only the clock of a Windows is on the time of the place where it stands
		l.Clock = hasWindows(r.Disks)
	}
	return l
}

func hasWindows(all []Disk) bool {
	return slices.ContainsFunc(all, func(d Disk) bool { return strings.Contains(d.Contents, "Windows") })
}

// page is what the computer's own screen shows, 80 letters wide
func page(r Report, done, met bool, code, doing string) string {
	var b strings.Builder
	b.WriteString("\n  \x1b[1;35mBytesOS\x1b[0m\n\n")
	if !done {
		b.WriteString("  Looking at this computer. Nothing on its disks is changed.\n")
		return b.String()
	}
	for _, l := range rows(r) {
		name, s := l[0], l[1]
		for first := true; first || s != ""; first = false {
			cut := s
			if len(cut) > 58 {
				k := strings.LastIndexByte(cut[:59], ' ')
				if k < 1 {
					k = 58
				}
				cut = cut[:k]
			}
			s = strings.TrimSpace(s[len(cut):])
			fmt.Fprintf(&b, "  %-17s %s\n", name, cut)
			name = ""
		}
	}
	b.WriteString("\n")
	for _, m := range remarks(r, met, code, doing) {
		for _, l := range wrap(m.Text, 76) {
			if m.Loud {
				fmt.Fprintf(&b, "  \x1b[1;35m%s\x1b[0m\n", l)
			} else {
				fmt.Fprintf(&b, "  %s\n", l)
			}
		}
	}
	b.WriteString("\n  O  switch off     R  restart     L  look again")
	if r.Windows {
		b.WriteString("     C  check its Windows")
	}
	b.WriteString("\n")
	if r.Windows {
		b.WriteString("  F  save its files onto a USB drive\n")
	}
	if r.Tall {
		b.WriteString("  T  turn the picture\n")
	}
	if r.Rises {
		b.WriteString("  B  set when it starts by itself\n")
	}
	if r.Gives {
		b.WriteString("  N  start another computer over its network cable\n")
	}
	var more []string
	if r.Room {
		more = append(more, "I  install BytesOS on a disk")
	}
	if r.Air {
		more = append(more, "W  join a Wi-Fi")
	}
	if r.Open {
		more = append(more, "H  let a home in")
	}
	if len(more) > 0 {
		b.WriteString("  " + strings.Join(more, "     ") + "\n")
	}
	if r.Strong == "" {
		b.WriteString("  K  use a stronger AI with your own key\n")
	} else {
		b.WriteString("  S  ask " + r.Strong + "     K  change it\n")
	}
	return b.String()
}

func many(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}
