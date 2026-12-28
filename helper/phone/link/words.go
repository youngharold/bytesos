package link

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode"
)

// Ask is what the phone sends. It holds names from fixed lists and nothing that
// the computer would carry out as it stands: no command, no path, no program.
type Ask struct {
	N    int               `json:"n"`
	Do   string            `json:"do"`             // "list", "look", "plan", "yes", "stop", "still there" or "end"
	Name string            `json:"name,omitempty"` // of the look or the repair
	With map[string]string `json:"with,omitempty"` // checked against what the repair allows
	Plan string            `json:"plan,omitempty"` // with "yes": which plan a person has agreed to
}

// Answer is what the helper sends. While a repair runs it sends steps, then one
// answer with the result.
type Answer struct {
	N       int      `json:"n"`
	Kind    string   `json:"kind"`          // "answer", "step" or "still there"
	Why     string   `json:"why,omitempty"` // it did not work, and why
	Percent int      `json:"percent,omitempty"`
	Line    string   `json:"line,omitempty"`
	Actions []Action `json:"actions,omitempty"`
	Found   *Found   `json:"found,omitempty"`
	Plan    *Plan    `json:"plan,omitempty"`
	Done    *Done    `json:"done,omitempty"`
}

// Action is one thing the helper can do. There is nothing else that it can do.
type Action struct {
	Name    string  `json:"name"`
	Fix     bool    `json:"fix"`               // false: it only looks. true: it changes something and needs a yes
	Does    string  `json:"does"`              // in a few words
	Reads   string  `json:"reads"`             // where it looks
	Changes string  `json:"changes,omitempty"` // what is different afterwards
	Back    string  `json:"back,omitempty"`    // the way back
	Values  []Value `json:"values,omitempty"`
}

// Value is something to choose for an action: one of a few words, or one of the
// things that a look has found.
type Value struct {
	Name string   `json:"name"`
	What string   `json:"what"`
	One  []string `json:"one_of,omitempty"`
	From string   `json:"from_look,omitempty"`
}

// How something is
const (
	Good    = "good"
	Careful = "careful" // worth a look
	Bad     = "bad"
	Unknown = "unknown"
)

// NotSent is the reason when something was done, but its result did not fit
const NotSent = "The answer could not be sent"

// Found is what a look has found.
type Found struct {
	What   string   `json:"what"`
	State  string   `json:"state"`
	Lines  []string `json:"lines"`
	Items  []Item   `json:"items,omitempty"`  // things that a repair can be about
	Fix    []string `json:"fix,omitempty"`    // repairs that may help
	Screen []string `json:"screen,omitempty"` // addresses, places of files: only for the phone's screen, never for a model or the record
}

type Item struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// Plan is what a repair would do. Nothing has been changed yet. It holds for a
// few minutes, for exactly this, and once.
type Plan struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Lines   []string `json:"lines"`
	Back    string   `json:"back"`
	Minutes int      `json:"minutes"`          // about
	Screen  []string `json:"screen,omitempty"` // names of files: only for the phone's screen, like in Found
}

// Done is how a repair ended.
type Done struct {
	Record  int      `json:"record"` // its number in this visit, for taking it back
	Name    string   `json:"name"`
	State   string   `json:"state"` // Good: it worked. Careful: in part. Bad: it did not
	Lines   []string `json:"lines"`
	Check   *Found   `json:"check,omitempty"` // the same look again, afterwards
	Undo    bool     `json:"undo"`            // the helper can take it back
	Back    string   `json:"back"`            // how a person does it
	Restart bool     `json:"restart,omitempty"`
}

// What one message may hold
const (
	MaxLines = 40
	MaxItems = 60
	MaxLine  = 240
)

// Read reads exactly one message of the form of v.
func Read(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return errors.New("a message of the wrong form")
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("a message with something behind it")
	}
	return nil
}

// Clean keeps what can be shown, on one line, and cuts it. Names on a computer
// are chosen by whoever wrote a program, and that can be a virus.
func Clean(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r == unicode.ReplacementChar:
			return -1
		case unicode.IsPrint(r):
			return r
		}
		return ' '
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > most {
		s = strings.TrimSpace(strings.ToValidUTF8(s[:most-3], "")) + "…"
	}
	return s
}

func lines(l []string) []string {
	l = l[:min(len(l), MaxLines)]
	for i := range l {
		l[i] = Clean(l[i], MaxLine)
	}
	return l
}

// Clean makes a finding fit to be shown and sent.
func (f *Found) Clean() {
	if f == nil {
		return
	}
	f.What, f.Lines, f.Screen, f.Fix = Clean(f.What, 40), lines(f.Lines), lines(f.Screen), lines(f.Fix)
	f.Items = f.Items[:min(len(f.Items), MaxItems)]
	for i := range f.Items {
		f.Items[i] = Item{Clean(f.Items[i].ID, 40), Clean(f.Items[i].Text, 120)}
	}
	switch f.State {
	case Good, Careful, Bad:
	default:
		f.State = Unknown
	}
}

// Clean is done on both ends: neither trusts the other.
func (a *Answer) Clean() {
	a.Why, a.Line, a.Percent = Clean(a.Why, MaxLine), Clean(a.Line, MaxLine), min(max(a.Percent, 0), 100)
	a.Actions = a.Actions[:min(len(a.Actions), MaxItems)]
	for i := range a.Actions {
		c := &a.Actions[i]
		c.Name, c.Does, c.Reads, c.Changes, c.Back = Clean(c.Name, 40), Clean(c.Does, MaxLine), Clean(c.Reads, MaxLine), Clean(c.Changes, MaxLine), Clean(c.Back, MaxLine)
		c.Values = c.Values[:min(len(c.Values), 4)]
		for k := range c.Values {
			v := &c.Values[k]
			v.Name, v.What, v.From, v.One = Clean(v.Name, 40), Clean(v.What, MaxLine), Clean(v.From, 40), lines(v.One)
		}
	}
	a.Found.Clean()
	if p := a.Plan; p != nil {
		p.ID, p.Name, p.Back, p.Lines, p.Screen = Clean(p.ID, 40), Clean(p.Name, 40), Clean(p.Back, MaxLine), lines(p.Lines), lines(p.Screen)
		p.Minutes = min(max(p.Minutes, 0), 24*60)
	}
	if d := a.Done; d != nil {
		d.Name, d.Back, d.Lines = Clean(d.Name, 40), Clean(d.Back, MaxLine), lines(d.Lines)
		d.Check.Clean()
		switch d.State {
		case Good, Careful, Bad:
		default:
			d.State = Unknown
		}
	}
}
