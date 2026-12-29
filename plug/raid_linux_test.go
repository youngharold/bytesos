package main

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestJoined(t *testing.T) {
	const size = 1 << 20
	for _, c := range []struct {
		fromEnd, block int
		what           string
		want           bool
	}{
		{1024, 512, "Intel Raid ISM Cfg Sig. 1.0.00", true}, {8192, 4096, "Intel Raid ISM Cfg Sig. 1.3.00", true}, {8192, 512, "Intel Raid ISM Cfg Sig. ", false},
		{1024, 512, "NVIDIA  ", true}, {512, 512, "\xde\x11\xde\x11", true}, {255 * 512, 512, "Promise Technology, Inc.", true}, {254 * 512, 512, "Promise Technology, Inc.", false},
		{512, 512, "EFI PART", false}, {1024, 0, "Intel Raid ISM", false}, {1024, 1 << 40, "", false}, {1024, -5, "", false},
	} {
		b := make([]byte, size)
		copy(b[size-c.fromEnd:], c.what)
		if joined(bytes.NewReader(b), size, c.block) != c.want {
			t.Errorf("%+v", c)
		}
	}
	if joined(bytes.NewReader(nil), size, 512) || joined(bytes.NewReader(nil), 0, 512) {
		t.Error("nothing")
	}
	one := Disk{Name: "nvme0n1", ID: "1", GB: 512, Kind: "NVMe SSD", Contents: "a part of a RAID", Raid: true}
	fits := []Disk{one, {Name: "sda", ID: "2", GB: 500, Kind: "SSD"}}
	flat := func(p string) string { return strings.Join(strings.Fields(p), " ") }
	if p := flat(whichDisk(fits)); !strings.Contains(p, "with a part of a RAID, nvme0n1 IT IS A PART OF A RAID, together with other disks 2 ") || strings.Contains(p, "written to the others") {
		t.Error(p)
	}
	if p := flat(maySheet(one, false)); !strings.Contains(p, "IT IS A PART OF A RAID") {
		t.Error(p)
	}
	if p := flat(whichDisk(fits[1:])); strings.Contains(p, "RAID") || !strings.Contains(p, "written to the others") {
		t.Error(p)
	}
}

// Everything on the page of text stays inside of its 80 letters
func TestLongRemarks(t *testing.T) {
	for _, how := range []string{hiddenRAID, hiddenStrange} {
		r := Report{Locked: true, Hidden: how, Disks: []Disk{{Name: "nvme0n1", GB: 512, Kind: "NVMe SSD", Model: strings.Repeat("x", 40), Contents: "Windows, a part of a RAID", Raid: true}}}
		p := strings.NewReplacer("\x1b[1;35m", "", "\x1b[0m", "").Replace(page(r, true, false, "", ""))
		for _, l := range strings.Split(p, "\n") {
			if len(l) > 80 {
				t.Errorf("wider than 80: %q", l)
			}
		}
		if !strings.Contains(strings.Join(strings.Fields(p), " "), "a part of a RAID") {
			t.Error(p)
		}
	}
}

// A dead sector beside the note does not hide it
func TestJoinedOnADyingDisk(t *testing.T) {
	d := &tray{b: make([]byte, 1<<20)}
	copy(d.b[1<<20-1024:], "Intel Raid ISM Cfg Sig. ")
	d.dead = 1<<20 - 63*512
	if !joined(d, 1<<20, 512) {
		t.Error("it is not seen")
	}
}

// A long touch can leave a page with a question, a short one cannot, and nobody loses a word
func TestLongTouchGoesBack(t *testing.T) {
	f := &face{texts: make(chan leaf, 1), news: make(chan struct{}, 1)}
	lie := func(long time.Duration, end string) {
		f.touch(touch{Kind: "down"})
		f.since = f.since.Add(-long)
		f.touch(touch{Kind: end})
	}
	f.touch(touch{Kind: "here"})
	var l *line
	show := func(title, text string) func() {
		l = &line{text: sheet(title, "Something", text), done: make(chan string, 1)}
		return f.take(l)
	}
	left := func() bool {
		select {
		case s := <-l.done:
			return s == escape
		default:
			return false
		}
	}
	end := show("Which one?", "Esc goes back.")
	flat := func(p string) string { return strings.Join(strings.Fields(p), " ") }
	if !strings.Contains(flat(l.page()), "for two seconds does the same as Esc.") {
		t.Error(l.page())
	}
	f.touch(touch{Kind: "up"}) // it began on the page before
	lie(100*time.Millisecond, "up")
	lie(5*time.Second, "lost")
	f.touch(touch{Kind: "up"})
	f.typed([]byte("a"))
	lie(5*time.Second, "up")
	if left() {
		t.Error("a short touch, or one in the middle of a word")
	}
	f.typed([]byte("\b"))
	if lie(2*time.Second, "up"); !left() {
		t.Error("it stays")
	}
	f.touch(touch{Kind: "down"})
	f.since = f.since.Add(-2 * time.Second)
	end()
	end = show("Which one?", "Esc goes back.") // the same page, with another number on it
	if f.touch(touch{Kind: "up"}); !left() {
		t.Error("a page that comes again and again")
	}
	f.touch(touch{Kind: "down"})
	f.since = f.since.Add(-2 * time.Second)
	end()
	end = show("Something else", "Press Enter to go on.")
	if f.touch(touch{Kind: "up"}); left() {
		t.Error("that was for the page before")
	}
	if !strings.Contains(flat(l.page()), "for two seconds goes on, too.") {
		t.Error(l.page())
	}
	end()
	defer f.take(&line{text: "Only to read\n"})()
	lie(2*time.Second, "up")
	if l := (&line{text: "x\n", done: make(chan string, 1)}); strings.Contains(l.page(), "finger") {
		t.Error("nobody can touch here")
	}
}
