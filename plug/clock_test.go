package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAhead(t *testing.T) {
	home := time.Date(2027, 1, 4, 20, 15, 30, 0, time.FixedZone("", -6*3600))
	said := home.Format(time.RFC3339)
	for what, inside := range map[string]time.Time{
		"on the time of the place": time.Date(2027, 1, 4, 20, 15, 30, 0, time.UTC),
		"on the time of Greenwich": home.UTC(),
		"a few minutes behind":     home.UTC().Add(-7 * time.Minute),
		"with an empty battery":    time.Date(2002, 1, 1, 0, 0, 9, 0, time.UTC),
		"far in the future":        time.Date(2090, 1, 1, 0, 0, 0, 0, time.UTC),
	} {
		a, err := ahead(said, inside)
		if err != nil {
			t.Errorf("%s: %v", what, err)
			continue
		}
		back, err := time.ParseDuration(a.String()) // the way it goes onto the disk
		if wall := inside.Add(back); err != nil || wall.Format("2006-01-02 15:04:05") != "2027-01-04 20:15:30" {
			t.Errorf("%s: %v, %v", what, wall, err)
		}
	}
	for _, bad := range []string{"", "now", "1999-01-01T00:00:00Z", "2126-01-01T00:00:00Z", "2027-01-04T20:15:30+23:00", strings.Repeat("9", 5000)} {
		if a, err := ahead(bad, home); err == nil {
			t.Errorf("%.40q: %v", bad, a)
		}
	}
	if farApart(time.Minute, 0) || !farApart(-time.Hour, time.Hour) || !farApart(0, 3*time.Minute) {
		t.Error("what is far apart?")
	}
}

func TestLabel(t *testing.T) {
	for in, want := range map[string]string{
		"  Kitchen   laptop ": "Kitchen laptop", "Zoë's\tPC\n": "Zoë's PC", "a\x1b[2Jb\x00c": "a[2Jbc", "\xff\xfeok": "ok", "\u202egnp": "gnp", " \n": "",
		strings.Repeat("ä", 60): strings.Repeat("ä", 40),
	} {
		if got := aLabel(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

func TestTurns(t *testing.T) {
	for from, want := range []int{1, 3, 0, 2} {
		if got := nextTurn(from); got != want {
			t.Error(from, got)
		}
	}
	for _, tall := range []bool{true, false} {
		r := Report{Tall: tall}
		if strings.Contains(page(r, true, false, "", ""), "T  turn the picture") != tall || lookOf(r, true, false, "", "").Tall != tall {
			t.Error(tall)
		}
	}
	p := presses{c: make(chan byte, 1)}
	p.add('t')
	if k := <-p.c; k != 't' {
		t.Error(k)
	}
}

// An older system on the same disk writes its own record at every start and knows nothing of this one
func TestTag(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "disk"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Truncate(recordRoom)
	p, own, is := paper{f}, Own{Key: "a"}, tag{"Kitchen laptop", "-6h0m3s", 2}
	if got, err := getTag(f, 0, own); err != nil || got != (tag{}) {
		t.Error("an empty place:", got, err)
	}
	if err := putTag(p, 0, own, is); err != nil {
		t.Fatal(err)
	}
	if err := putAir(p, 0, own, network{"home", strings.Repeat("ab", 32)}); err != nil {
		t.Fatal(err)
	}
	if err := putFar(p, 0, own, strong{Model: "m"}); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		own.Starts++
		if err := putOwn(p, 0, own); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := getTag(f, 0, own); err != nil || got != is {
		t.Error(got, err)
	}
	if o, err := getOwn(f, 0); err != nil || o != own {
		t.Error("it lies on top of another record:", o, err)
	}
	if got, err := getTag(f, 0, Own{Key: "b"}); err != nil || got != (tag{}) {
		t.Error("another installation has this name:", got, err)
	}
	if a, ok := is.ahead(born().AddDate(0, 1, 0)); !ok || a != -6*time.Hour-3*time.Second {
		t.Error(a, ok)
	}
	if _, ok := is.ahead(time.Date(2009, 1, 1, 0, 0, 0, 0, time.UTC)); ok {
		t.Error("a clock with an empty battery is believed")
	}
	if b := unnamed([]byte(`{"called":"Kitchen","maker":"Dell"}`)); bytes.Contains(b, []byte("Kitchen")) || !bytes.Contains(b, []byte("Dell")) {
		t.Errorf("%s", b)
	}
}
