// SPDX-License-Identifier: GPL-2.0-only

package ready_test

import (
	"encoding/json"
	"math/big"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/programs"
	"bytesos/programs/ready"
	"bytesos/programs/run"
)

// user presses what there is, for months, and types strange things
type user struct {
	t     *testing.T
	text  string
	state json.RawMessage
	now   time.Time
	r     *rand.Rand
	page  programs.Shown
	last  string
}

func (u *user) step(do, id, said string) {
	u.t.Helper()
	u.last = do + " " + id + " " + said
	u.page = run.Do(programs.Step{Text: u.text, State: u.state, Do: do, ID: id, Said: said, Now: u.now, Seed: u.r.Uint64()})
	if u.page.Error != "" {
		u.t.Fatalf("after %q: %s\nit remembers %s", u.last, u.page.Error, u.state)
	}
	if u.page.State != nil {
		u.state = u.page.State
	}
}

func words(p []programs.Line) string {
	b, _ := json.Marshal(p)
	return string(b)
}

func begin(t *testing.T, name string) *user {
	all := ready.All()
	i := slices.IndexFunc(all, func(o ready.One) bool { return o.Name == name })
	if i < 0 {
		t.Fatal("there is no ", name)
	}
	u := &user{t: t, text: all[i].Text, now: time.Date(2027, 2, 27, 23, 58, 0, 0, time.UTC), r: rand.New(rand.NewPCG(1, 2))}
	u.step("", "", "")
	return u
}

func TestAll(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range ready.All() {
		t.Run(o.Name, func(t *testing.T) {
			if n := len(strings.Fields(o.Name)); n < 1 || n > 4 || seen[o.Name] || len(o.Wish) < 10 || len(o.Text) > programs.MostText {
				t.Errorf("name %q, wish %q, %d bytes", o.Name, o.Wish, len(o.Text))
			}
			seen[o.Name] = true
			u := begin(t, o.Name)
			said := []string{"", " ", "0", "-5", "12,50", "1e999", "milk, eggs", "12/24", "2/29", "2/30", "a b c", strings.Repeat("very long ", 40), "\"'\\{}", "ü€"}
			for range 1500 {
				u.now = u.now.Add(time.Duration(u.r.IntN(100000)) * time.Millisecond)
				if u.r.IntN(50) == 0 {
					u.now = u.now.Add(time.Duration(u.r.IntN(90*24)) * time.Hour)
				}
				var can []func()
				if u.page.Every > 0 {
					can = append(can, func() { u.step("time", "", "") })
				}
				for _, l := range u.page.Page {
					switch {
					case l.Kind == "field":
						can = append(can, func() { u.step("tap", l.ID, said[u.r.IntN(len(said))]) })
					case l.ID != "":
						can = append(can, func() { u.step("tap", l.ID, "") })
					}
					for _, k := range l.Cells {
						if k.ID != "" {
							can = append(can, func() { u.step("tap", k.ID, "") })
						}
					}
				}
				if len(can) == 0 {
					t.Fatalf("nothing can be pressed any more after %q: %s", u.last, words(u.page.Page))
				}
				can[u.r.IntN(len(can))]()
			}
			if len(u.state) > 20<<10 {
				t.Errorf("it remembers %d bytes", len(u.state))
			}
		})
	}
	if len(seen) < 10 {
		t.Error(len(seen))
	}
}

func (u *user) shows(want ...string) {
	u.t.Helper()
	for _, w := range want {
		if s := words(u.page.Page); !strings.Contains(s, `"`+w+`"`) {
			u.t.Errorf("no %q after %q: %s", w, u.last, s)
		}
	}
}

func (u *user) press(ids ...string) {
	u.t.Helper()
	for _, id := range ids {
		u.step("tap", id, "")
	}
}

func TestCalculator(t *testing.T) {
	for _, c := range [][2]string{{"1 2 + 3 =", "15"}, {"2 + 3 x 4 =", "20"}, {". 1 + . 2 =", "0.3"}, {"7 : 0 =", "Error"}, {"7 : 0 = 5", "5"}, {"5 +/- x 3 =", "-15"},
		{"9 : 3 = + 1 =", "4"}, {"1 2 3 Del", "12"}, {"5 + - 3 =", "2"}, {"1 : 3 =", "0.333333333"}, {"0 0 7", "7"}, {"3 = 4", "4"}, {"5 +/- Del", "0"}, {"8 - 8 =", "0"}, {"7 : 0 = + 2", "2"},
		{"1 2 3 4 5 6 7 8 9 . 1 x 3 =", "370370367.3"}, {". 0 0 0 1 x . 0 0 0 0 1 =", "0.000000001"}, {"0 . +/- Del 5", "5"}, {"1 : 3 = x 3 =", "1"}, {"1 : 3 = +/- x 3 =", "-1"},
		{"5 x +/- 3 =", "-15"}, {"2 : 3 =", "0.666666667"}, {"9 9 9 9 9 9 9 9 9 9 9 9 + 1 =", "Too large"}, {"9 9 9 9 9 9 9 9 9 9 9 9 + 0 =", "999999999999"}, {"1 . 5 0", "1.50"},
		{". 0 0 0 0 1 x . 0 0 0 0 0 1 =", "Too small"}, {"1 0 0 : 8 =", "12.5"}, {"7 +/- : 2 =", "-3.5"}, {"2 - 5 =", "-3"}, {"1 . 5 - 1 . 5 =", "0"}, {"6 : 4 = Del", "0"}, {"5 = +/- + 2 =", "-3"}, {"5 + Del - 3 =", "2"}, {"5 + Del", "5"}} {
		u := begin(t, "Calculator")
		u.press(strings.Fields(c[0])...)
		if u.shows(c[1]); t.Failed() {
			t.Fatal(c)
		}
	}
	// against numbers that are exact too
	r := rand.New(rand.NewPCG(3, 4))
	for range 700 {
		x, y, k, l := r.Int64N(1e6)-5e5, r.Int64N(1e6)-5e5, r.IntN(4), r.IntN(4)
		op := "+-x:"[r.IntN(4):][:1]
		u := begin(t, "Calculator")
		for i, n := range []string{big.NewRat(x, tens[k]).FloatString(k), big.NewRat(y, tens[l]).FloatString(l)} {
			for _, c := range strings.TrimPrefix(n, "-") {
				u.press(string(c))
			}
			if n[0] == '-' {
				u.press("+/-")
			}
			u.press([]string{op, "="}[i])
		}
		a, b, z := big.NewRat(x, tens[k]), big.NewRat(y, tens[l]), new(big.Rat)
		switch {
		case op == "+":
			z.Add(a, b)
		case op == "-":
			z.Sub(a, b)
		case op == "x":
			z.Mul(a, b)
		case y == 0:
			continue
		default:
			z.Quo(a, b)
		}
		whole := len(new(big.Int).Quo(new(big.Int).Abs(z.Num()), z.Denom()).String())
		want := z.FloatString(max(10-whole, 0))
		if strings.Contains(want, ".") {
			want = strings.TrimRight(strings.TrimRight(want, "0"), ".")
		}
		if (want == "0" || want == "-0") && z.Sign() != 0 {
			want = "Too small"
		}
		if u.shows(want); t.Failed() {
			t.Fatal(a, op, b)
		}
	}
}

var tens = []int64{1, 10, 100, 1000}

func TestDays(t *testing.T) {
	u := begin(t, "Days until")
	u.step("tap", "add", "A leap")
	u.step("tap", "when", "2/29")
	u.shows("367") // from February 27, 2027 to February 29, 2028
	u.step("tap", "add", "Lena")
	u.step("tap", "when", "3.1")
	u.shows("2", "Lena")
	old := u.first()
	u.now = u.now.Add(48 * time.Hour)
	u.step("time", "", "")
	u.shows("Today")
	u.now = u.now.Add(24 * time.Hour) // the page is still the one from yesterday
	u.press(old, old)
	u.shows("364", "A leap")
	u = begin(t, "Days until")
	for said, want := range map[string]string{"12/24": "300", "24/12": "300", "24.12.": "300", "Dec 24": "300", "24 december": "300", "12 / 24": "300", "12/24/2028": "666", "December 24, 2028": "666", "2/27": "Today",
		"2/26/2027": "Over", "2/29/2028": "367"} {
		u.step("tap", "add", "x")
		u.step("tap", "when", said)
		if u.shows(want); t.Failed() {
			t.Fatal(said)
		}
		u.press(u.first())
		u.shows("Nothing is on the list")
	}
	for _, said := range []string{"2/20/2027", "2/21/2027", "5/5"} {
		u.step("tap", "add", said)
		u.step("tap", "when", said)
	}
	u.press("over")
	if s := string(u.state); strings.Contains(s, "2/20") || strings.Contains(s, "2/21") || !strings.Contains(s, "5/5") {
		t.Error(s)
	}
	u.step("tap", "add", "x")
	for _, said := range []string{"", "24", "2/30", "2/29/2027", "13/13", "soon", "1/2/3/4", "0/5"} {
		u.step("tap", "when", said)
		u.shows("I do not know such a day.")
	}
}

// first is the button that takes something away
func (u *user) first() string {
	for _, l := range u.page.Page {
		if strings.HasPrefix(l.ID, "away ") {
			return l.ID
		}
	}
	u.t.Fatal("nothing can be taken away")
	return ""
}

func TestList(t *testing.T) {
	u := begin(t, "List")
	u.step("tap", "add", "milk, eggs,, bread ")
	u.step("tap", "add", "1,5 kg potatoes, 2 apples,3 pears")
	u.shows("1,5 kg potatoes", "2 apples", "3 pears")
	u.press("do 4", "do 5", "do 6", "clear")
	first, second := u.page.Page[2].ID, u.page.Page[3].ID
	u.press(first, second, first) // faster than the page comes
	if s := string(u.state); !strings.Contains(s, `"all":[["bread",3]]`) || !strings.Contains(s, `"done":[["milk",1],["eggs",2]]`) {
		t.Error(s)
	}
	for range 60 { // some weeks, and nobody clears it
		u.step("tap", "add", "a,b,c,d,e,f,g,h")
		for _, l := range slices.Clone(u.page.Page) {
			if strings.HasPrefix(l.ID, "do ") {
				u.press(l.ID)
			}
		}
	}
	u.step("tap", "add", strings.Repeat("x,", 100))
	u.shows("It is full. Tick something off first")
	if n := len(u.page.Page); n != 1+1+60+30+1 {
		t.Error(n)
	}
}

func TestTip(t *testing.T) {
	u := begin(t, "Tip")
	u.step("tap", "bill", "50")
	u.shows("59.00", "Each of 2 pays 29.50", "Tip, 18%")
	u.press("more")
	u.shows("Each of 3 pays 19.67")
	u.press("tip 10", "more", "more")
	u.step("tap", "bill", "10,00")
	u.shows("11.00", "Each of 5 pays 2.20")
	u = begin(t, "Tip")
	u.step("tap", "bill", "12.34")
	u.shows("14.56", "Each of 2 pays 7.28")
	u.step("tap", "bill", "EUR 12")
	u.shows("Write it like 23.50.", "14.56")
	u.step("tap", "bill", "0")
	if s := words(u.page.Page); strings.Contains(s, "The bill\",\"side") || strings.Contains(s, "Write it") {
		t.Error(s)
	}
}

func TestKitchen(t *testing.T) {
	u := begin(t, "Kitchen units")
	u.step("tap", "n", "2")
	u.shows("473 ml")
	u.press("back")
	u.shows("473 ml is", "2 cup")
	u.press("back")
	u.step("tap", "n", "1 1/2")
	u.shows("1.5 cup is", "355 ml")
	for said, want := range map[string]string{"2 500": "2500 cup is", "1/2": "0.5 cup is", "37.5": "37.5 cup is", "1,5": "1.5 cup is", "1 000 000": "100000 cup is"} {
		u.step("tap", "n", said)
		u.shows(want)
	}
	for _, said := range []string{"", "1 2", "a lot", "1/2/3", "/", "1/2 1"} {
		u.step("tap", "n", said)
		u.shows("Write it like 2, 0.5 or 1 1/2.")
	}
	u.step("tap", "n", "1.5")
	u.step("tap", "n", "1/0")
	u.shows("Write it like 2, 0.5 or 1 1/2.", "355 ml")
	u.press("u6")
	u.step("tap", "n", "350")
	u.shows("177 C")
	u.press("back", "back")
	u.shows("350 F is", "177 C")
	u.press("back")
	u.shows("177 C is", "350 F")
	u.step("tap", "n", "180")
	u.shows("356 F")
	u.press("u0")
	u.step("tap", "n", "1")
	u.shows("0.0042 cup")
}

func TestTimers(t *testing.T) {
	u := begin(t, "Timer")
	u.press("-300", "60", "go")
	u.shows("2:00")
	u.now = u.now.Add(119 * time.Second)
	u.step("time", "", "")
	u.shows("0:01")
	u.now = u.now.Add(6 * time.Second)
	u.step("time", "", "")
	u.shows("Done", "It is over since 0:05")
	u.press("stop")
	u.shows("2:00")
	u = begin(t, "Stopwatch")
	u.press("go")
	u.now = u.now.Add(65 * time.Second)
	u.press("round")
	u.now = u.now.Add(10 * time.Second)
	u.press("round", "stop")
	u.now = u.now.Add(time.Hour)
	u.step("", "", "")
	u.shows("1:15", "1:05", "0:10")
	u.press("new", "go", "round", "stop")
	u.shows("New")
	u.press("new", "go")
	for range 152 {
		u.now = u.now.Add(10 * time.Second)
		u.press("round")
	}
	u.shows("Round 152", "0:10")
	if s := words(u.page.Page); strings.Count(s, "Round 1") != 5 || strings.Contains(s, "0:20") {
		t.Error(s)
	}
}

// It never loses, whoever begins
func TestThreeInARow(t *testing.T) {
	u := begin(t, "Three in a row")
	for range 3000 {
		var free []string
		for _, l := range u.page.Page {
			for _, k := range l.Cells {
				if k.ID != "" {
					free = append(free, k.ID)
				}
			}
		}
		if len(free) == 0 {
			u.press("new")
			continue
		}
		if u.press(free[u.r.IntN(len(free))]); strings.Contains(words(u.page.Page), "You have won") {
			t.Fatalf("somebody has won: %s", words(u.page.Page))
		}
	}
}

func TestCounter(t *testing.T) {
	u := begin(t, "Counter")
	u.press("1", "10", "-1")
	u.shows("10")
	u.now = u.now.Add(5 * time.Minute) // midnight
	u.step("time", "", "")
	u.shows("0", "2/27", "10")
}
