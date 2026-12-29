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
// the computer would carry out as it stands: no command, no path, no program. The
// one exception is Script, which has rules of its own.
type Ask struct {
	N      int               `json:"n"`
	Do     string            `json:"do"`               // see docs/helper.md
	Name   string            `json:"name,omitempty"`   // of the look or the repair
	With   map[string]string `json:"with,omitempty"`   // checked against what the repair allows
	Plan   string            `json:"plan,omitempty"`   // with "yes": which plan a person has agreed to
	Steps  []Step            `json:"steps,omitempty"`  // with "steps": several known actions, one after the other
	Script *Script           `json:"script,omitempty"` // with "script". See there: off until somebody at the computer allows it
}

// Step is one of the known actions in a list of several.
type Step struct {
	Do   string            `json:"do"` // "look" or "fix"
	Name string            `json:"name"`
	With map[string]string `json:"with,omitempty"`
}

// Answer is what the helper sends. While a repair runs it sends steps, then one
// answer with the result.
type Answer struct {
	N       int      `json:"n"`
	Kind    string   `json:"kind"`          // "answer", "step", "part" for one of several things that is done, or "still there"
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
	More   []string `json:"more,omitempty"`   // exact numbers and versions, for whoever has to think further. Only with "everything"
}

type Item struct {
	ID   string `json:"id"`
	Text string `json:"text"`
	Off  bool   `json:"off,omitempty"` // it is switched off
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
	Steps   []Plan   `json:"steps,omitempty"`  // of a list: each one with its own way back
	Look    bool     `json:"look,omitempty"`   // a step that only looks. Some looks and repairs have the same name
	Script  *Script  `json:"script,omitempty"` // word for word what would run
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
	Output  string   `json:"output,omitempty"` // what a script has said, without names and places as far as the helper knows them
	Ran     bool     `json:"ran,omitempty"`    // of a script: it was begun
	Script  string   `json:"-"`                // word for word. Both sides know it already
}

// What one message may hold
const (
	MaxLines = 40
	MaxItems = 60
	MaxLine  = 240
	MaxSteps = 8
	MaxShort = 12    // lines of one step in a list
	MaxOut   = 12000 // of the output of a script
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

// CleanText does the same for several lines. When it is too long the middle goes:
// what a program says first and last matters most.
func CleanText(s string, most int) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	var b strings.Builder
	empty := false
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimRight(strings.Map(func(r rune) rune {
			if r == unicode.ReplacementChar {
				return -1
			} else if !unicode.IsPrint(r) {
				return ' '
			}
			return r
		}, l), " ")
		if l == "" && (empty || b.Len() == 0) {
			continue
		}
		empty = l == ""
		b.WriteString(l + "\n")
	}
	s = strings.TrimRight(b.String(), "\n")
	if len(s) <= most {
		return s
	}
	const gap = "\n[… the middle is left out …]\n"
	first := (most - len(gap)) / 3
	return strings.ToValidUTF8(s[:first], "") + gap + strings.ToValidUTF8(s[len(s)-(most-len(gap)-first):], "")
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
	f.What, f.Lines, f.Screen, f.Fix, f.More = Clean(f.What, 40), lines(f.Lines), lines(f.Screen), lines(f.Fix), lines(f.More)
	f.Items = f.Items[:min(len(f.Items), MaxItems)]
	for i := range f.Items {
		f.Items[i] = Item{Clean(f.Items[i].ID, 40), Clean(f.Items[i].Text, 120), f.Items[i].Off}
	}
	switch f.State {
	case Good, Careful, Bad:
	default:
		f.State = Unknown
	}
}

// A script in a plan stays as it is: the phone compares it, letter by letter, with
// the one that it has sent.
func (p *Plan) clean() {
	p.ID, p.Name, p.Back, p.Lines, p.Screen = Clean(p.ID, 40), Clean(p.Name, 40), Clean(p.Back, MaxLine), lines(p.Lines), lines(p.Screen)
	p.Minutes = min(max(p.Minutes, 0), 24*60)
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
		p.clean()
		p.Steps = p.Steps[:min(len(p.Steps), MaxSteps)]
		for i := range p.Steps {
			s := &p.Steps[i]
			s.clean()
			s.Lines, s.Screen = s.Lines[:min(len(s.Lines), MaxShort)], s.Screen[:min(len(s.Screen), MaxShort)]
			s.Steps, s.Script = nil, nil
		}
	}
	if d := a.Done; d != nil {
		d.Name, d.Back, d.Lines, d.Output = Clean(d.Name, 40), Clean(d.Back, MaxLine), lines(d.Lines), CleanText(d.Output, MaxOut)
		d.Check.Clean()
		switch d.State {
		case Good, Careful, Bad:
		default:
			d.State = Unknown
		}
	}
}
