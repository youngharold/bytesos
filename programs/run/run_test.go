// SPDX-License-Identifier: GPL-2.0-only
package run

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	. "bytesos/programs"
)

var noon = time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)

const list = `
def start():
    return {"all": [], "note": ""}

def show(s):
    page = [title("Shopping"), field("Add something", "add")]
    if s["note"]:
        page.append(text(s["note"]))
    for i, x in enumerate(s["all"]):
        page.append(row(x["what"], "done" if x["done"] else "", "x" + str(i)))
    return page

def tap(s, id, said):
    if id == "add":
        if not said:
            return {"all": s["all"], "note": "Nothing was typed"}
        s["all"].append({"what": said, "done": False})
        s["note"] = ""
    else:
        x = s["all"][int(id[1:])]
        x["done"] = not x["done"]
`

func example(t *testing.T) string {
	t.Helper()
	code, err := Code(Rules)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func TestExample(t *testing.T) {
	code := example(t)
	if err := Check(code, Do); err != nil {
		t.Fatal(err)
	}
	a := Do(Step{Text: code, Now: noon})
	if a.Error != "" || a.Page[1].Text != "5:00" || a.Every != 0 {
		t.Fatal(a)
	}
	a = Do(Step{Text: code, State: a.State, Do: "tap", ID: "go", Now: noon})
	a = Do(Step{Text: code, State: a.State, Do: "time", Now: noon.Add(90 * time.Second)})
	if a.Error != "" || a.Page[1].Text != "3:30" || a.Every != 1 {
		t.Fatal(a)
	}
	a = Do(Step{Text: code, State: a.State, Now: noon.Add(time.Hour)}) // it was closed meanwhile
	if a.Error != "" || a.Page[1].Text != "0:00" || a.Page[2].Text != "Your eggs are ready" {
		t.Fatal(a)
	}
}

func TestList(t *testing.T) {
	if err := Check(list, Do); err != nil {
		t.Fatal(err)
	}
	a := Do(Step{Text: list, Now: noon})
	for _, x := range []string{"milk", "", "two\nlines \x1b[31m"} {
		if a = Do(Step{Text: list, State: a.State, Do: "tap", ID: "add", Said: x, Now: noon}); a.Error != "" {
			t.Fatal(a.Error)
		}
	}
	a = Do(Step{Text: list, State: a.State, Do: "tap", ID: "x0", Now: noon})
	if len(a.Page) != 4 || a.Page[2].Side != "done" || a.Page[2].ID != "x0" || a.Page[3].Text != "two lines [31m" {
		t.Fatalf("%+v", a.Page)
	}
}

func TestStays(t *testing.T) {
	// What it remembers comes back as it was, and in the same order
	code := `
def start():
    return {"z": 1, "a": 2.0, "m": [None, True, "x", {"y": 1, "b": 0.5}], "big": 1 << 70, "neg": -3}
def show(s):
    return [text(",".join(s.keys())), text(",".join(s["m"][3].keys())), text(type(s["z"]) + type(s["a"]) + type(s["m"][3]["y"]))]
def tap(s, id, said):
    pass
`
	a := Do(Step{Text: code, Now: noon})
	b := Do(Step{Text: code, State: a.State, Now: noon})
	if a.Error+b.Error != "" || string(a.State) != string(b.State) && !strings.Contains(string(a.State), "1180591620717411303424") || b.Page[0].Text != "z,a,m,big,neg" || b.Page[1].Text != "y,b" || b.Page[2].Text != "intfloatint" {
		t.Fatalf("%s\n%s\n%+v %s", a.State, b.State, b.Page, a.Error+b.Error)
	}
}

// Whoever writes it gets to know what is wrong, and where
func TestSaysWhatIsWrong(t *testing.T) {
	ok := "def start():\n    return {}\n"
	for code, want := range map[string]string{
		"def start(:": "line 1:",
		ok:            "no def show(",
		ok + "def show(s):\n    return [text(s[\"x\"])]\n":       "line 4, in show: ",
		ok + "def show(s):\n    return 5\n":                      "must return a list of lines, not int",
		ok + "def show(s):\n    return []\n":                     "the page is empty",
		ok + "def show(s):\n    return [5]\n":                    "there is a int in the list",
		ok + "def show(s):\n    while True:\n        pass\n":     "in show: this takes too long, or never ends",
		ok + "def show(s):\n    return [text(\"x\")] * 1000\n":   "too many lines",
		ok + "def show(s):\n    return [grid(0, [])]\n":          "from 1 to 12",
		ok + "def show(s):\n    return [grid(2, [(1, 2, 3)])]\n": "each cell is a (text, id)",
		ok + "def show(s):\n    return [button(\"Go\")]\n":       "missing argument for id",
		ok + "import os\n": "line 3:",
		ok + "def show(s):\n    return [text(open(\"/etc/passwd\"))]\n":                                  "undefined: open",
		ok + "load(\"other\", \"x\")\n":                                                                  "load",
		"def start():\n    return [1]\ndef show(s):\n    return [text(1)]\n":                             "must be a dict, not list",
		"def start():\n    return {1: 2}\ndef show(s):\n    return [text(1)]\n":                          "names in a dict must be strings, not int",
		"def start():\n    return {\"a\": len}\ndef show(s):\n    return [text(1)]\n":                    "cannot be kept",
		"def start():\n    return {\"a\": \"x\" * 70000}\ndef show(s):\n    return 1\n":                  "that is too much",
		"def start():\n    d = {}\n    d[\"d\"] = d\n    return d\ndef show(s):\n    return [text(1)]\n": "too many things inside of each other",
		strings.Repeat("#", MostText+1):                                                                  "too long",
	} {
		if a := Do(Step{Text: code, Now: noon}); !strings.Contains(a.Error, want) {
			t.Errorf("%.120q: %q, want %q", code, a.Error, want)
		}
	}
	// And only when somebody presses it
	code := ok + "def show(s):\n    return [button(\"Go\", \"go\")]\ndef tap(s, id, said):\n    s[\"n\"] += 1\n"
	if err := Check(code, Do); err == nil || !strings.HasPrefix(err.Error(), "when somebody presses \"Go\": line 6, in tap: ") {
		t.Error(err)
	}
	code = ok + "def show(s):\n    return [field(\"How many\", \"n\")]\ndef tap(s, id, said):\n    s[\"n\"] = int(said)\n"
	if err := Check(code, Do); err == nil || !strings.HasPrefix(err.Error(), "when somebody types ") {
		t.Error(err)
	}
	code = ok + "def show(s):\n    return [text(\"x\"), every(1)]\n"
	if err := Check(code, Do); err == nil || !strings.HasPrefix(err.Error(), "when a moment has passed: the program has no def time(") {
		t.Error(err)
	}
}

func TestWords(t *testing.T) {
	code := `
def start():
    return {}
def show(s):
    n = now()
    return [text(fixed(2.5)), text(fixed(1.005, 1)), text(0.1 + 0.2), text(round(2.5)), text(round(2.345, 2)), text(clock(3725)), text(clock(-61)),
        text(number("12,50 €", 0)), text(number("x", 7)), text(sum([1, 2.5])), text(floor(-1.5)), text(sqrt(16)), text(n["weekday"]), text(n["hour"]),
        text(0 <= random(6) and random(6) < 6), text(10 / 4), text(10 // 4), text(number(None, "no")), text(type(number("3"))), text(type(number("3.5"))), text(two(7)), text(two(59))]
`
	a := Do(Step{Text: code, Now: noon, Seed: 5})
	got := []string{}
	for _, l := range a.Page {
		got = append(got, l.Text)
	}
	if g, want := strings.Join(got, "|"), "2.50|1.0|0.3|3|2.35|1:02:05|-1:01|12.5|7|3.5|-2|4|1|12|True|2.5|2|no|int|float|07|59"; g != want {
		t.Errorf("%s %s\nwant %s", a.Error, g, want)
	}
}

func TestCode(t *testing.T) {
	for a, want := range map[string]string{
		"Here it is:\n```python\ndef show(s):\n    pass\n```\nHave fun": "def show(s):\n    pass\n",
		"<think>```\nno\n```</think>```\nyes\n```":                      "yes\n",
		"def show(s):\n    pass":                                        "def show(s):\n    pass\n",
		"I cannot do that":                                              "",
	} {
		if c, err := Code(a); c != want || (err != nil) != (want == "") {
			t.Errorf("%q %v", c, err)
		}
	}
}

func FuzzDo(f *testing.F) {
	f.Add(list, `{"all": []}`)
	f.Add(example(&testing.T{}), `{"left": 3, "end": 0}`)
	f.Fuzz(func(t *testing.T, code, state string) {
		a := Do(Step{Text: code, State: json.RawMessage(state), Do: "tap", ID: "x", Now: noon})
		if _, err := json.Marshal(a); err != nil {
			t.Error(err)
		}
	})
}

func TestTyped(t *testing.T) {
	for in, want := range map[string]float64{"12.50": 12.5, "12,50": 12.5, "1,500": 1500, "$1,200": 1200, "1,234.50": 1234.5, "1.234,50": 1234.5, "1.500": 1.5, "1.234.567": 1234567, "1,234,567.8": 1234567.8,
		"0,125": 0.125, " 7 ": 7, "-3": -3, "-$3.50": -3.5, "15 %": 15, "1 234,5": 1234.5, "1'234.5": 1234.5, ".5": .5, "5.": 5, "€ 20": 20, "+4": 4} {
		if n, ok := typed(in); !ok || n != want {
			t.Errorf("%q: %v %v", in, n, ok)
		}
	}
	for _, in := range []string{"", "milk", "1,2,3", "1.2.3", "1e5", "0x10", "inf", "nan", "--3", "3 apples", ".", ",", "-", "1_000"} {
		if n, ok := typed(in); ok {
			t.Errorf("%q is %v", in, n)
		}
	}
}

func TestLimits(t *testing.T) {
	for text, want := range map[string]string{
		"def start():\n    return {}\ndef show(s):\n    fail('x' * 3000000)":                      "fail: xxx",
		"def start():\n    return {}\ndef show(s):\n    return [text('x' * 400)] * 60":            "too much text",
		"def start():\n    return {}\ndef show(s):\n    return [grid(12, ['x' * 400] * 144)] * 3": "too much text",
	} {
		if s := Do(Step{Text: text}); !strings.Contains(s.Error, want) || len(s.Error) > 310 {
			t.Errorf("%d letters: %.80q", len(s.Error), s.Error)
		}
	}
}

func TestChange(t *testing.T) {
	const text = "def start():\n    return {'a': 1, 'b': [2]}\ndef show(s):\n    return [big(str(s['a']) + str(s['b']))]"
	for state, want := range map[string]string{`{"a":5}`: "5[2]", `{"a":5,"b":null,"c":1}`: "5None", `{}`: "1[2]", ``: "1[2]"} {
		if s := Do(Step{Text: text, State: []byte(state), Do: "change"}); s.Error != "" || s.Page[0].Text != want {
			t.Errorf("%s: %+v", state, s)
		}
	}
	if s := Do(Step{Text: text, State: []byte(`{"a":5}`)}); s.Error == "" {
		t.Error("that is only for a change")
	}
}
