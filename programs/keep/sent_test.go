package keep

import (
	"encoding/json"
	"strings"
	"testing"

	"bytesos/programs"
)

func TestSent(t *testing.T) {
	l := Program{Name: "Tea timer 2", Wish: "a timer for tea", By: "AI on the shelf", Text: "# Tea\ndef show(s):\n    return [title(\"<Tea>\")]\n", State: json.RawMessage(`{"secret":1}`), Fault: "secret"}
	b, err := l.Sent()
	if err != nil || strings.Contains(string(b), "secret") {
		t.Fatalf("%s %v", b, err)
	}
	if string(l.State) != `{"secret":1}` {
		t.Error("it has forgotten something here")
	}
	got, err := Received(b)
	if err != nil || got.Name != l.Name || got.Wish != l.Wish || got.By != l.By || got.Text != l.Text || got.State != nil {
		t.Errorf("%+v %v", got, err)
	}
	longest := Program{Text: strings.Repeat("<", programs.MostText), Wish: strings.Repeat("\x01", 1000), Name: "x"}
	if b, _ := longest.Sent(); len(b) > MostSent {
		t.Error("the longest one is too long on its way:", len(b))
	}
}

func TestReceived(t *testing.T) {
	for _, bad := range []string{"", "x", "null", "[]", `{}`, `{"text":" \n"}`, `{"text":3}`, `{"text":"` + strings.Repeat("x", programs.MostText+1) + `"}`} {
		if l, err := Received([]byte(bad)); err == nil {
			t.Errorf("%.30q is a program: %+v", bad, l)
		}
	}
	for in, want := range map[string]Program{
		`{"text":"# Tips for two\nx"}`:         {Name: "Tips for two", Wish: "Tips for two"},
		`{"text":"x","wish":"count my steps"}`: {Name: "Count my steps", Wish: "count my steps"},
		`{"text":"x"}`:                         {Name: "Program", Wish: "Program"},
		`{"text":"# A\nx","name":"\u001b[2J\"Tea\"\n","by":"a\u0000b\nc"}`: {Name: "[2JTea", Wish: "[2JTea", By: "ab c"},
		`{"text":"x","name":"\u001b","state":{"a":1}}`:                     {Name: "Program", Wish: "Program"},
	} {
		l, err := Received([]byte(in))
		l.Text = ""
		if err != nil || l.Name != want.Name || l.Wish != want.Wish || l.By != want.By || l.State != nil {
			t.Errorf("%s: %+v %v", in, l, err)
		}
	}
	l, err := Received([]byte(`{"text":"x","wish":"` + strings.Repeat("é", 5000) + `","by":"` + strings.Repeat("y", 500) + `"}`))
	if err != nil || len([]rune(l.Wish)) != 1000 || len(l.By) != 60 || len(l.Name) > 28 {
		t.Errorf("%d %d %q %v", len(l.Wish), len(l.By), l.Name, err)
	}
}

func TestSame(t *testing.T) {
	p := New(nil, func([]Program) error { return nil }, t.Logf)
	p.Load("", []Program{{Name: "Tea", Text: "x"}})
	if n, ok := p.Same("x"); !ok || n != "Tea" {
		t.Error(n, ok)
	}
	if n, ok := p.Same("y"); ok {
		t.Error(n)
	}
}
