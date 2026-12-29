package windows

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// Event is one entry in a log of Windows
type Event struct {
	No     int64 // each one has a number, and counts one higher than the one before
	When   time.Time
	Source string // who wrote it
	ID     int
	Data   []Field
}

// Field is something that the event says, not every one has a name
type Field struct{ Name, Text string }

func (e Event) Get(name string) string {
	for _, f := range e.Data {
		if f.Name == name {
			return f.Text
		}
	}
	return ""
}

// Events reads a log (.evtx) and gives each entry to on. A log lies in pieces of 64 KB.
// Broken entries are left out and counted, and so are pieces that cannot be read. After
// this moment it stops.
func Events(r io.ReaderAt, size int64, until time.Time, on func(Event)) (broken int, err error) {
	head := make([]byte, 8)
	if _, err := r.ReadAt(head, 0); err != nil {
		return 0, err
	}
	if string(head) != "ElfFile\x00" {
		return 0, fmt.Errorf("%w: no log", errBroken)
	}
	b := make(raw, 64<<10)
	pains := 0
	for at := int64(4096); at+int64(len(b)) <= size; at += int64(len(b)) {
		if time.Now().After(until) {
			return broken, errEndless
		}
		if n, err := r.ReadAt(b, at); n < len(b) {
			if broken, pains = broken+1, pains+1; pains > 8 {
				return broken, err
			}
			continue
		}
		if string(b[:8]) != "ElfChnk\x00" {
			continue // not used yet
		}
		broken += b.chunk(on)
	}
	return broken, nil
}

func (b raw) chunk(on func(Event)) (broken int) {
	for o, end := 512, int(b.u32(48)); o+28 <= end && end <= len(b); {
		n := int(b.u32(o + 4))
		if b.u32(o) != 0x2a2a || n < 28 || o+n > end {
			return broken + 1
		}
		if e, err := b.event(o, n); err != nil {
			broken++
		} else {
			on(e)
		}
		o += n
	}
	return
}

func (b raw) event(o, n int) (e Event, err error) {
	defer sound(&err)
	e.No, e.When = b.i64(o+8), b.when(o+16)
	x := &xml{b: b[:o+n], left: 1 << 18}
	if err := x.fragment(o+24, nil, false); err != nil {
		return e, err
	}
	for _, f := range x.out {
		switch {
		case f.Name == "Event/System/Provider@Name":
			e.Source = f.Text
		case f.Name == "Event/System/EventID":
			if e.ID, err = strconv.Atoi(f.Text); err != nil {
				return e, err
			}
		case f.Name == "Event/EventData/Data":
			e.Data = append(e.Data, Field{"", f.Text})
		case strings.HasPrefix(f.Name, "Event/EventData/Data="):
			e.Data = append(e.Data, Field{strings.TrimPrefix(f.Name, "Event/EventData/Data="), f.Text})
		case strings.HasPrefix(f.Name, "Event/UserData/"):
			e.Data = append(e.Data, Field{f.Name[strings.LastIndex(f.Name, "/")+1:], f.Text})
		}
	}
	if e.ID == 0 && e.Source == "" {
		return e, errBroken
	}
	return e, nil
}

// xml goes through an entry. It is XML in a packed form: names lie somewhere in the
// piece and are pointed at, and most entries are a form with gaps and what belongs there.
type xml struct {
	b    raw
	out  []Field // the path of each text, and the text
	path []string
	deep int
	left int // so many steps and letters, so that a circle comes to an end
}

type gap struct {
	kind byte
	at   int
	n    int
}

var errXML = errors.New("this entry of the log makes no sense")

func (x *xml) name(o int) string {
	n := x.b.u16(o + 6)
	x.left -= n
	return x.b.text(o+8, n)
}

func (x *xml) say(text string) {
	p := strings.Join(x.path, "/")
	x.left -= len(p) + len(text)
	x.out = append(x.out, Field{p, text})
}

// fragment reads from o until its end. Gaps is what belongs into the gaps. One that lay
// in a gap itself is kept two bytes shorter.
func (x *xml) fragment(o int, gaps []gap, inGap bool) error {
	if x.deep++; x.deep > 8 {
		return errXML
	}
	defer func() { x.deep-- }()
	base, attribute := len(x.path), ""
	defer func() { x.path = x.path[:base] }()
	for {
		if x.left--; x.left < 0 {
			return errXML
		}
		t := x.b[o]
		switch t & 0xbf {
		case 0x00: // the end
			return nil
		case 0x0f: // a beginning
			o += 4
		case 0x0c: // a form, and after it what belongs into its gaps
			form := int(x.b.u32(o + 6))
			if o += 10; form == o { // it stands right here
				o += 24 + int(x.b.u32(o+20))
			}
			n := int(x.b.u32(o))
			if n > 1024 {
				return errXML
			}
			fill, at := make([]gap, n), o+4+4*n
			for i := range fill {
				fill[i] = gap{x.b[o+4+4*i+2], at, x.b.u16(o + 4 + 4*i)}
				at += fill[i].n
			}
			if err := x.fragment(form+24, fill, false); err != nil {
				return err
			}
			o = at
		case 0x01: // a new thing
			if inGap {
				o -= 2
			}
			name := int(x.b.u32(o + 7))
			start := o + 11
			if name == start {
				start += 10 + 2*x.b.u16(name+6)
			}
			if t&0x40 != 0 {
				start += 4
			}
			if len(x.path) > 32 {
				return errXML
			}
			x.path, o = append(x.path, x.name(name)), start
		case 0x06: // a property of it
			name := int(x.b.u32(o + 1))
			if o += 5; name == o {
				o += 10 + 2*x.b.u16(name+6)
			}
			attribute = x.name(name)
		case 0x05: // letters
			n := x.b.u16(o + 2)
			x.found(attribute, x.b.text(o+4, n))
			attribute, o = "", o+4+2*n
		case 0x0d, 0x0e: // a gap
			i := x.b.u16(o + 1)
			if o += 4; i >= len(gaps) {
				return errXML
			}
			if g := gaps[i]; g.kind == 0x21 { // with more of the same in it
				if g.n > 0 {
					if err := x.fragment(g.at, nil, true); err != nil {
						return err
					}
				}
			} else if g.kind != 0 {
				for _, text := range x.value(g) {
					if x.found(attribute, text); x.left < 0 {
						return errXML
					}
				}
			}
			attribute = ""
		case 0x02: // its properties are over
			attribute = ""
			o++
		case 0x03, 0x04: // it is over
			if o++; len(x.path) <= base {
				return errXML
			}
			x.path = x.path[:len(x.path)-1]
		default:
			return errXML
		}
	}
}

func (x *xml) found(attribute, text string) {
	switch {
	case attribute == "":
		x.say(text)
	case attribute == "Name" && len(x.path) > 0 && x.path[len(x.path)-1] == "Data":
		x.path[len(x.path)-1] = "Data=" + text
	default:
		last := len(x.path) - 1
		old := x.path[last]
		x.path[last] += "@" + attribute
		x.say(text)
		x.path[last] = old
	}
}

// value makes words of what lies in a gap. It can be several.
func (x *xml) value(g gap) []string {
	b := x.b[g.at : g.at+g.n]
	if x.left -= 4 * len(b); x.left < 0 {
		return nil
	}
	number := func(size int) (all []string) {
		for i := 0; i+size <= len(b); i += size {
			n := uint64(0)
			for k := range size {
				n |= uint64(b[i+k]) << (8 * k)
			}
			switch kind := g.kind & 0x7f; {
			case kind == 0x14 || kind == 0x15:
				all = append(all, "0x"+strconv.FormatUint(n, 16))
			case kind == 0x03 || kind == 0x05 || kind == 0x07 || kind == 0x09:
				all = append(all, strconv.FormatInt(int64(n<<(64-8*size))>>(64-8*size), 10))
			default:
				all = append(all, strconv.FormatUint(n, 10))
			}
		}
		return
	}
	switch g.kind & 0x7f {
	case 0x01: // letters
		text := b.text(0, len(b)/2)
		if g.kind&0x80 != 0 {
			return strings.Split(strings.TrimSuffix(text, "\x00"), "\x00")
		}
		return []string{strings.TrimRight(text, "\x00")}
	case 0x03, 0x04:
		return number(1)
	case 0x05, 0x06:
		return number(2)
	case 0x07, 0x08, 0x0d, 0x14:
		return number(4)
	case 0x09, 0x0a, 0x15:
		return number(8)
	case 0x10: // a place or a size, as wide as that computer counts
		if len(b) == 8 {
			return number(8)
		}
		return number(4)
	case 0x11: // a time
		if len(b) == 8 {
			return []string{b.when(0).Format(time.RFC3339)}
		}
	case 0x0e:
		return []string{hex.EncodeToString(b[:min(len(b), 256)])}
	}
	return []string{""}
}
