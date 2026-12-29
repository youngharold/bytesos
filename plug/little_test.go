package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bytesos/outside"
	"bytesos/programs"
	"bytesos/programs/keep"
)

const counts = `# Counter
def start():
    return {"n": 0}

def show(s):
    return [title("Counter"), big(s["n"]), button("More", "more"), button("Wrong", "wrong"), every(1)]

def tap(s, id, said):
    if id == "wrong":
        s["n"] = s["x"]
    s["n"] += 1

def time(s):
    s["n"] += 100
`

func TestLittlesOnDisk(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "disk"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	const size = 1200 << 20
	f.Truncate(size)
	d, place, me := paper{f}, int64(64<<20), Own{Key: "me"}
	if err := putOwn(d, place, me); err != nil {
		t.Fatal(err)
	}
	from, to := shelfOf(size, place)
	if from >= to || to+2*littleRoom > size-33*sector {
		t.Fatal(from, to)
	}
	if all, err := getLittles(d, size, place, me); err != nil || all != nil {
		t.Fatal(all, err)
	}
	many := []keep.Program{}
	for i := range keep.Most { // as large as they can be
		many = append(many, keep.Program{Name: strings.Repeat("n", i+1), Text: strings.Repeat("a = 1\n", programs.MostText/6), State: json.RawMessage(`{"a":"` + strings.Repeat("b", 64<<10-10) + `"}`)})
	}
	for _, all := range [][]keep.Program{{{Name: "One", Text: counts, By: "somebody", Wish: "count", State: json.RawMessage(`{"n":7}`)}}, many, {{Name: "Two"}}} {
		if err := putLittles(d, size, place, me, all); err != nil {
			t.Fatal(err)
		}
		got, err := getLittles(d, size, place, me)
		if err != nil || len(got) != len(all) || got[0].Text != all[0].Text || !bytes.Equal(got[0].State, all[0].State) || got[0].Name != all[0].Name {
			t.Fatal(len(got), err)
		}
	}
	// An older BytesOS may have put a job there
	lying := Kept{Jobs: map[string]Job{}, Parts: map[string]lies{"x": {At: to - 1<<20, Size: 1 << 20}}}
	if err := listAt(place).put(d, lying); err != nil {
		t.Fatal(err)
	} else if err := putLittles(d, size, place, me, many); err != nil {
		t.Error("it lies before them:", err)
	}
	lying.Parts["x"] = lies{At: to - 1<<20, Size: 1<<20 + 1}
	listAt(place).put(d, lying)
	if err := putLittles(d, size, place, me, nil); !errors.Is(err, errLies) {
		t.Error(err)
	}
	if all, err := getLittles(d, size, place, Own{Key: "you"}); err != nil || all != nil {
		t.Error("another installation takes them over", len(all), err)
	}
	if own, err := getOwn(d, place); err != nil || own != me {
		t.Error("they lie on something else", own, err)
	}
	if err := putLittles(d, 200<<20, place, me, many); !errors.Is(err, errSmall) {
		t.Error("a small disk:", err)
	}
	if all, err := getLittles(d, 200<<20, place, me); err != nil || all != nil {
		t.Error(all, err)
	}
}

func TestMayMake(t *testing.T) {
	m := outside.Model{Company: "openrouter", URL: "https://openrouter.ai/api/v1", Model: "large", Name: "OpenRouter", Secret: "sk-0123456789"}
	w := keep.Wish{Wish: "a timer for my tea"}
	seen, text := w.Order(keep.Program{})
	if plainAll(text) != strings.ReplaceAll(text, "`", "") {
		t.Error("somebody would read something else than what goes out")
	}
	for _, c := range []struct {
		say []string
		yes bool
	}{
		{[]string{"yes"}, true}, {[]string{"no", "maybe", escape}, false}, {[]string{"", "YES "}, true}, {[]string{escape}, false},
		{[]string{"all", escape}, false}, {[]string{"all", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "", "yes"}, true},
	} {
		n, pages := 0, ""
		yes := mayMake(func(q string) (string, bool) {
			pages += q
			for _, l := range strings.Split(q, "\n") {
				if len(l) > 90 {
					t.Error("too wide:", l)
				}
			}
			if n >= len(c.say) { // it is the last page now
				return "yes", false
			}
			n++
			return c.say[n-1], false
		}, seen, text, m.Name, m)
		if yes != c.yes {
			t.Errorf("%q: %v", c.say, yes)
		}
		if !strings.Contains(pages, "a timer for my tea") || !strings.Contains(pages, "openrouter.ai") || strings.Contains(pages, m.Secret) {
			t.Error(pages)
		}
		if c.say[0] == "all" && c.yes {
			for _, l := range strings.Fields(text) {
				if !strings.Contains(pages, l) {
					t.Errorf("%q was not shown", l)
				}
			}
		}
	}
	if mayMake(func(string) (string, bool) { return "", true }, seen, text, m.Name, m) {
		t.Error("nobody is there, and it goes out")
	}
	old := keep.Program{Name: "Tea", Wish: "a timer", Text: counts, State: json.RawMessage(`{"secret":"4711"}`), Fault: "in tap: line 9"}
	for _, w := range []keep.Wish{{Change: "Tea", Wish: "with a bell"}, {Change: "Tea", Repair: true}} {
		seen, text := w.Order(old)
		if strings.Contains(seen+text, "4711") || !strings.Contains(text, `s["n"] += 100`) || !strings.Contains(seen, "Tea") || w.Repair && !strings.Contains(text, "in tap: line 9") || !w.Repair && !strings.Contains(text, "with a bell") {
			t.Error(seen, text[:400])
		}
	}
}
