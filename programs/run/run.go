// SPDX-License-Identifier: GPL-2.0-only

// Package run runs one step of a small program, see package programs
package run

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"bytesos/programs"
	"go.starlark.net/starlark"
	"go.starlark.net/syntax"
)

const (
	mostState = 64 << 10 // bytes that it may remember
	mostSteps = 3_000_000
	mostLines = 200
	mostSaid  = 400 // letters in one place of the page
	mostPage  = 20_000
)

// made is a line that the program has made
type made programs.Line

func (l *made) String() string        { return l.Kind + "(...)" }
func (l *made) Type() string          { return "line" }
func (l *made) Freeze()               {}
func (l *made) Truth() starlark.Bool  { return true }
func (l *made) Hash() (uint32, error) { return 0, errors.New("a line is only good for the page") }

type every float64

func (e every) String() string        { return "every(...)" }
func (e every) Type() string          { return "line" }
func (e every) Freeze()               {}
func (e every) Truth() starlark.Bool  { return true }
func (e every) Hash() (uint32, error) { return 0, errors.New("this is only good for the page") }

var language = &syntax.FileOptions{Set: true, While: true, TopLevelControl: true, GlobalReassign: true, Recursion: true}

// Do does one step
func Do(s programs.Step) programs.Shown {
	out := do(s)
	out.Error = programs.Short(out.Error)
	return out
}

func do(s programs.Step) (out programs.Shown) {
	defer func() {
		if r := recover(); r != nil {
			out = programs.Shown{Error: "the program cannot run: " + fmt.Sprint(r)}
		}
	}()
	if len(s.Text) > programs.MostText {
		return programs.Shown{Error: "the program is too long"}
	}
	t := &starlark.Thread{Name: "program", Print: func(*starlark.Thread, string) {}}
	t.SetMaxExecutionSteps(mostSteps)
	g, err := starlark.ExecFileOptions(language, t, "program", s.Text, words(s))
	if err != nil {
		return programs.Shown{Error: say(err)}
	}
	call := func(name string, args ...starlark.Value) (starlark.Value, error) {
		f, ok := g[name].(*starlark.Function)
		if !ok {
			return nil, fmt.Errorf("the program has no def %s(...)", name)
		}
		if f.NumParams() < len(args) && !f.HasVarargs() {
			args = args[:f.NumParams()] // it does not want to know the rest
		}
		return starlark.Call(t, f, args, nil)
	}
	var state starlark.Value
	if len(s.State) == 0 {
		state, err = call("start")
	} else {
		state, err = fromJSON(s.State)
	}
	if old, ok := state.(*starlark.Dict); err == nil && s.Do == "change" && ok {
		// The program is another one now. What its start knows and the old one did not is new
		var begin starlark.Value
		if begin, err = call("start"); err == nil {
			if d, ok := begin.(*starlark.Dict); ok {
				for _, kv := range d.Items() {
					if _, there, _ := old.Get(kv[0]); !there {
						old.SetKey(kv[0], kv[1])
					}
				}
			}
		}
	} else if err == nil && s.Do != "" {
		var next starlark.Value
		switch s.Do {
		case "tap":
			next, err = call("tap", state, starlark.String(s.ID), starlark.String(s.Said))
		case "time":
			next, err = call("time", state)
		default:
			err = errors.New("nobody knows how to do that")
		}
		if next != nil && next != starlark.None { // or it has changed the one it got
			state = next
		}
	}
	if err != nil {
		return programs.Shown{Error: say(err)}
	}
	if _, ok := state.(*starlark.Dict); !ok {
		return programs.Shown{Error: "what the program remembers must be a dict, not " + state.Type()}
	}
	if out.State, err = toJSON(state); err != nil {
		return programs.Shown{Error: "what the program remembers: " + err.Error()}
	}
	v, err := call("show", state)
	if err != nil {
		return programs.Shown{Error: say(err)}
	}
	if out.Page, out.Every, err = page(v); err != nil {
		return programs.Shown{Error: "def show(...): " + err.Error()}
	}
	n := 0
	for _, l := range out.Page {
		n += len(l.Text) + len(l.Side) + len(l.ID)
		for _, c := range l.Cells {
			n += len(c.Text) + len(c.ID)
		}
	}
	if n > mostPage {
		return programs.Shown{Error: "def show(...): there is too much text on the page"}
	}
	return out
}

// say is an error in the words that help whoever writes the program
func say(err error) string {
	var e *starlark.EvalError
	if errors.As(err, &e) {
		where := ""
		for i := len(e.CallStack) - 1; i >= 0; i-- {
			if f := e.CallStack[i]; f.Pos.Filename() == "program" && f.Pos.Line > 0 {
				where = fmt.Sprintf("line %d, in %s: ", f.Pos.Line, f.Name)
				break
			}
		}
		if strings.Contains(e.Msg, "too many steps") {
			return where + "this takes too long, or never ends"
		}
		return where + e.Msg
	}
	return strings.ReplaceAll(err.Error(), "program:", "line ")
}

// page reads what show has returned
func page(v starlark.Value) (all []programs.Line, again float64, err error) {
	it, ok := v.(starlark.Iterable)
	if !ok {
		return nil, 0, fmt.Errorf("it must return a list of lines, not %s", v.Type())
	}
	i := it.Iterate()
	defer i.Done()
	for x := starlark.Value(nil); i.Next(&x); {
		switch l := x.(type) {
		case *made:
			all = append(all, programs.Line(*l))
		case every:
			again = max(float64(l), 0.2)
		case starlark.String:
			all = append(all, programs.Line{Kind: "text", Text: clean(string(l))})
		case starlark.NoneType:
		case starlark.Iterable: // a list in the list
			more, e, err := page(l)
			if err != nil {
				return nil, 0, err
			}
			if all = append(all, more...); e > 0 {
				again = e
			}
		default:
			return nil, 0, fmt.Errorf("there is a %s in the list. Only title, big, text, button, row, field, bar, grid and every go there", x.Type())
		}
		if len(all) > mostLines {
			return nil, 0, errors.New("the page has too many lines")
		}
	}
	if len(all) == 0 {
		return nil, 0, errors.New("the page is empty")
	}
	return all, again, nil
}

// clean leaves only what the screen can show
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if r == utf8.RuneError || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s)
	if r := []rune(s); len(r) > mostSaid {
		s = string(r[:mostSaid])
	}
	return strings.TrimSpace(s)
}

func plain(v starlark.Value) string {
	switch v := v.(type) {
	case starlark.String:
		return clean(string(v))
	case starlark.Float:
		return number(float64(v), -1)
	case nil, starlark.NoneType:
		return ""
	}
	return clean(v.String())
}

// number writes one as people do: 12.5 and not 12.500000000000002
func number(f float64, digits int) string {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "?"
	}
	if digits >= 0 {
		return strconv.FormatFloat(f, 'f', min(digits, 12), 64)
	}
	s := strconv.FormatFloat(f, 'f', 10, 64)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

var (
	thousands = regexp.MustCompile(`^[1-9]\d{0,2}(,\d{3})+$|^[1-9]\d{0,2}(\.\d{3}){2,}$`)
	digits    = regexp.MustCompile(`^[+-]?(\d+\.?\d*|\.\d+)$`)
)

// typed reads a number as people write it: 1,234.50 and 1.234,50 and 12,5 and $1,500
func typed(t string) (float64, bool) {
	t = strings.Trim(strings.Join(strings.Fields(strings.ReplaceAll(t, "'", "")), ""), "$€£%")
	sign := ""
	if strings.HasPrefix(t, "-") || strings.HasPrefix(t, "+") {
		sign, t = t[:1], strings.Trim(t[1:], "$€£")
	}
	dot, comma := strings.LastIndex(t, "."), strings.LastIndex(t, ",")
	switch {
	case dot >= 0 && comma >= 0: // the last sign is before the smaller part
		small, other := ".", ","
		if comma > dot {
			small, other = other, small
		}
		whole, part, _ := strings.Cut(strings.ReplaceAll(t, other, ""), small)
		t = whole + "." + part
	case thousands.MatchString(t):
		t = strings.NewReplacer(",", "", ".", "").Replace(t)
	default:
		t = strings.ReplaceAll(t, ",", ".")
	}
	if !digits.MatchString(sign + t) {
		return 0, false
	}
	n, err := strconv.ParseFloat(sign+t, 64)
	return n, err == nil && !math.IsInf(n, 0)
}

// count is a whole number if it is one, so that it can also say which one of a list
func count(f float64) starlark.Value {
	if f == math.Trunc(f) && math.Abs(f) < 1<<53 {
		return starlark.MakeInt64(int64(f))
	}
	return starlark.Float(f)
}

type builtin = func(*starlark.Thread, *starlark.Builtin, starlark.Tuple, []starlark.Tuple) (starlark.Value, error)

// words are what a program can say besides the language itself
func words(s programs.Step) starlark.StringDict {
	luck := rand.New(rand.NewPCG(s.Seed, 0))
	line := func(kind string, names ...string) builtin {
		return func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
			v := make([]starlark.Value, 3)
			want := []any{}
			for i, n := range names {
				want = append(want, n, &v[i])
			}
			if err := starlark.UnpackArgs(b.Name(), args, kw, want...); err != nil {
				return nil, err
			}
			l := &made{Kind: kind, Text: plain(v[0])}
			for i, n := range names[1:] {
				switch strings.TrimSuffix(n, "?") {
				case "side":
					l.Side = plain(v[i+1])
				case "id":
					l.ID = plain(v[i+1])
				}
			}
			return l, nil
		}
	}
	one := func(f func(x float64) starlark.Value) builtin {
		return func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
			var x starlark.Value
			if err := starlark.UnpackPositionalArgs(b.Name(), args, kw, 1, &x); err != nil {
				return nil, err
			}
			n, ok := starlark.AsFloat(x)
			if !ok {
				return nil, fmt.Errorf("%s: got %s, want a number", b.Name(), x.Type())
			}
			return f(n), nil
		}
	}
	whole := func(x float64) starlark.Value {
		if n, err := starlark.NumberToInt(starlark.Float(x)); err == nil {
			return n
		}
		return starlark.MakeInt(0)
	}
	d := starlark.StringDict{}
	add := func(name string, f builtin) { d[name] = starlark.NewBuiltin(name, f) }
	add("title", line("title", "text"))
	add("big", line("big", "text"))
	add("text", line("text", "text"))
	add("button", line("button", "text", "id"))
	add("row", line("row", "text", "side?", "id?"))
	add("field", line("field", "text", "id"))
	add("bar", one(func(x float64) starlark.Value { return &made{Kind: "bar", Part: min(max(x, 0), 1)} }))
	add("every", one(func(x float64) starlark.Value { return every(x) }))
	add("floor", one(func(x float64) starlark.Value { return whole(math.Floor(x)) }))
	add("ceil", one(func(x float64) starlark.Value { return whole(math.Ceil(x)) }))
	add("sqrt", one(func(x float64) starlark.Value { return starlark.Float(math.Sqrt(max(x, 0))) }))
	add("clock", one(func(x float64) starlark.Value {
		n, sign := int64(min(math.Abs(x), 1e9)), ""
		if x <= -1 {
			sign = "-"
		}
		if n >= 3600 {
			return starlark.String(fmt.Sprintf("%s%d:%02d:%02d", sign, n/3600, n/60%60, n%60))
		}
		return starlark.String(fmt.Sprintf("%s%d:%02d", sign, n/60, n%60))
	}))
	add("two", one(func(x float64) starlark.Value {
		return starlark.String(fmt.Sprintf("%02d", int64(min(max(x, -1e9), 1e9))))
	}))
	add("random", one(func(x float64) starlark.Value { return starlark.MakeInt64(luck.Int64N(int64(min(max(x, 1), 1e15)))) }))
	add("round", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		var x starlark.Value
		digits := -1
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kw, 1, &x, &digits); err != nil {
			return nil, err
		}
		n, ok := starlark.AsFloat(x)
		if !ok {
			return nil, fmt.Errorf("round: got %s, want a number", x.Type())
		}
		if digits < 0 {
			return whole(math.Round(n)), nil
		}
		p := math.Pow(10, float64(min(digits, 12)))
		return starlark.Float(math.Round(n*p) / p), nil
	})
	add("fixed", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		var x starlark.Value
		digits := 2
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kw, 1, &x, &digits); err != nil {
			return nil, err
		}
		n, ok := starlark.AsFloat(x)
		if !ok {
			return nil, fmt.Errorf("fixed: got %s, want a number", x.Type())
		}
		return starlark.String(number(n, max(digits, 0))), nil
	})
	add("number", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		var x, other starlark.Value = starlark.None, starlark.None
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kw, 1, &x, &other); err != nil {
			return nil, err
		}
		if n, ok := starlark.AsFloat(x); ok {
			return count(n), nil
		}
		t, _ := starlark.AsString(x)
		if n, ok := typed(t); ok {
			return count(n), nil
		}
		return other, nil
	})
	add("sum", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		var x starlark.Iterable
		if err := starlark.UnpackPositionalArgs(b.Name(), args, kw, 1, &x); err != nil {
			return nil, err
		}
		var all starlark.Value = starlark.MakeInt(0)
		i := x.Iterate()
		defer i.Done()
		for v := starlark.Value(nil); i.Next(&v); {
			var err error
			if all, err = starlark.Binary(syntax.PLUS, all, v); err != nil {
				return nil, err
			}
		}
		return all, nil
	})
	add("now", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		t := starlark.NewDict(8)
		for k, n := range map[string]int64{"year": int64(s.Now.Year()), "month": int64(s.Now.Month()), "day": int64(s.Now.Day()), "hour": int64(s.Now.Hour()),
			"minute": int64(s.Now.Minute()), "second": int64(s.Now.Second()), "weekday": (int64(s.Now.Weekday()) + 6) % 7, "seconds": s.Now.Unix()} {
			t.SetKey(starlark.String(k), starlark.MakeInt64(n))
		}
		return t, starlark.UnpackPositionalArgs(b.Name(), args, kw, 0)
	})
	add("grid", func(_ *starlark.Thread, b *starlark.Builtin, args starlark.Tuple, kw []starlark.Tuple) (starlark.Value, error) {
		var wide int
		var cells starlark.Iterable
		if err := starlark.UnpackArgs(b.Name(), args, kw, "columns", &wide, "cells", &cells); err != nil {
			return nil, err
		}
		if wide < 1 || wide > 12 {
			return nil, errors.New("grid: from 1 to 12 columns")
		}
		l := &made{Kind: "grid", Wide: wide}
		i := cells.Iterate()
		defer i.Done()
		for v := starlark.Value(nil); i.Next(&v); {
			c := programs.Cell{Text: plain(v)}
			if p, ok := v.(starlark.Indexable); ok && v.Type() != "string" {
				if p.Len() < 1 || p.Len() > 2 {
					return nil, errors.New("grid: each cell is a (text, id)")
				}
				c.Text = plain(p.Index(0))
				if p.Len() == 2 {
					c.ID = plain(p.Index(1))
				}
			}
			if l.Cells = append(l.Cells, c); len(l.Cells) > 144 {
				return nil, errors.New("grid: too many cells")
			}
		}
		return l, nil
	})
	return d
}

func toJSON(v starlark.Value) (json.RawMessage, error) {
	x, err := outside(v, 0)
	if err != nil {
		return nil, err
	}
	b, err := json.Marshal(x)
	if err == nil && len(b) > mostState {
		err = errors.New("that is too much")
	}
	return b, err
}

// real keeps 2.0 apart from 2
type real float64

func (r real) MarshalJSON() ([]byte, error) {
	b, err := json.Marshal(float64(r))
	if err == nil && !strings.ContainsAny(string(b), ".e") {
		b = append(b, ".0"...)
	}
	return b, err
}

// pairs is a dict in the order in which the program has filled it
type pairs []pair

type pair struct {
	name string
	is   any
}

func (p pairs) MarshalJSON() ([]byte, error) {
	b := []byte("{")
	for i, x := range p {
		k, _ := json.Marshal(x.name)
		v, err := json.Marshal(x.is)
		if err != nil {
			return nil, err
		}
		if i > 0 {
			b = append(b, ',')
		}
		b = append(append(append(b, k...), ':'), v...)
	}
	return append(b, '}'), nil
}

func outside(v starlark.Value, deep int) (any, error) {
	if deep > 20 {
		return nil, errors.New("there are too many things inside of each other")
	}
	switch v := v.(type) {
	case starlark.NoneType:
		return nil, nil
	case starlark.Bool:
		return bool(v), nil
	case starlark.String:
		return string(v), nil
	case starlark.Int:
		return json.Number(v.String()), nil
	case starlark.Float:
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return nil, errors.New("a number is infinite")
		}
		return real(v), nil
	case *starlark.Dict:
		m := pairs{}
		for _, kv := range v.Items() {
			k, ok := starlark.AsString(kv[0])
			if !ok {
				return nil, fmt.Errorf("the names in a dict must be strings, not %s. Use str(...)", kv[0].Type())
			}
			x, err := outside(kv[1], deep+1)
			if err != nil {
				return nil, err
			}
			m = append(m, pair{k, x})
		}
		return m, nil
	case starlark.Iterable: // a list, a tuple or a set
		l := []any{}
		i := v.Iterate()
		defer i.Done()
		for x := starlark.Value(nil); i.Next(&x); {
			y, err := outside(x, deep+1)
			if err != nil {
				return nil, err
			}
			l = append(l, y)
		}
		return l, nil
	}
	return nil, fmt.Errorf("a %s cannot be kept. Only text, numbers, True, False, None, lists and dicts can", v.Type())
}

func fromJSON(b []byte) (starlark.Value, error) {
	if len(b) > mostState {
		return nil, errors.New("that is too much")
	}
	d := json.NewDecoder(strings.NewReader(string(b)))
	d.UseNumber()
	return inside(d, 0)
}

// inside reads one value, and keeps the order of a dict
func inside(d *json.Decoder, deep int) (starlark.Value, error) {
	x, err := d.Token()
	if err != nil {
		return nil, err
	}
	if deep > 25 {
		return nil, errors.New("there are too many things inside of each other")
	}
	switch x := x.(type) {
	case bool:
		return starlark.Bool(x), nil
	case string:
		return starlark.String(x), nil
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return starlark.MakeInt64(n), nil
		}
		f, err := x.Float64()
		return starlark.Float(f), err
	case json.Delim:
		if x == '[' {
			l := []starlark.Value{}
			for d.More() {
				v, err := inside(d, deep+1)
				if err != nil {
					return nil, err
				}
				l = append(l, v)
			}
			_, err = d.Token()
			return starlark.NewList(l), err
		}
		m := starlark.NewDict(8)
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return nil, err
			}
			v, err := inside(d, deep+1)
			if err != nil {
				return nil, err
			}
			name, _ := k.(string)
			m.SetKey(starlark.String(name), v)
		}
		_, err = d.Token()
		return m, err
	}
	return starlark.None, nil
}
