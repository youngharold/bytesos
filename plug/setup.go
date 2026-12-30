package main

import (
	"bytes"
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"bytesos/wifi"
	"bytesos/windows"
)

const wide = 60 // letters in a line of a question, see letters.go

// sheet is a page with a question, or with something that takes a moment
func sheet(title string, lines ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "\n  \x1b[1;35mBytesOS\x1b[0m\n\n  \x1b[1m%s\x1b[0m\n", title)
	for _, l := range lines {
		b.WriteString("\n")
		for _, s := range wrap(l, wide) {
			b.WriteString("  " + s + "\n")
		}
	}
	return b.String()
}

// wrap breaks lines at their spaces
func wrap(s string, wide int) (all []string) {
	for _, l := range strings.Split(s, "\n") {
		for utf8.RuneCountInString(l) > wide {
			r := []rune(l)
			k := wide
			for k > 0 && r[k] != ' ' {
				k--
			}
			if k == 0 {
				k = wide
			}
			all, l = append(all, string(r[:k])), strings.TrimLeft(string(r[k:]), " ")
		}
		all = append(all, l)
	}
	return
}

// fitting are the disks on which BytesOS can go
func fitting(all []Disk, built func(name string) bool) (out []Disk) {
	for _, d := range all {
		if d.GB >= 1 && d.ID != "" && built(d.Name) {
			out = append(out, d)
		}
	}
	return
}

// is says which disk it is, so that a person knows it, and what is on it
func (d Disk) is() []string {
	s := fmt.Sprintf("%d GB %s", d.GB, d.Kind)
	if d.Model != "" {
		s += ", " + d.Model
	}
	on := "nothing known is on it"
	if d.Contents != "" {
		on = "with " + d.Contents
	}
	on += ", " + d.Name
	if d.End != "" {
		on += ", its number ends with " + d.End
	}
	all := []string{s, on}
	if d.Health == "failing" || d.Health == "worn" {
		all = append(all, "IT IS "+strings.ToUpper(d.Health)+": "+d.Why)
	}
	if d.Raid {
		all = append(all, "IT IS A PART OF A RAID, together with other disks")
	}
	return all
}

func whichDisk(all []Disk) string {
	l := []string{}
	for i, d := range all {
		l = append(l, fmt.Sprintf("%d   %s", i+1, strings.Join(d.is(), "\n    ")))
	}
	others := "Nothing is written to the others."
	if slices.ContainsFunc(all, func(d Disk) bool { return d.Raid }) {
		others = "Disks of a RAID belong together. Without one of them the files on the others may be lost, too."
	}
	return sheet("On which disk should BytesOS go?", strings.Join(l, "\n"), "Everything on that disk will be erased. "+others,
		"Type its number and press Enter. Esc goes back, and nothing is changed.")
}

// maySheet asks for the word. again: BytesOS is on this disk already
func maySheet(d Disk, again bool) string {
	is := strings.Join(d.is(), "\n")
	if again {
		is += "\n\nA computer can have BytesOS only once, so it goes there again."
	}
	return sheet("Everything on this disk will be erased", is, "All that lies on it is gone then, also Windows, pictures and documents. Nobody can bring it back. "+
		"The computer starts with BytesOS from then on.", "Type the word erase and press Enter to do it. Esc goes back, and nothing is changed.")
}

// homeInstalls is for a computer that has no drive from which it could take the system
func homeInstalls(all []Disk) string {
	l := []string{}
	for _, d := range all {
		l = append(l, d.Name)
	}
	return sheet("Home can put it on this computer", "It was started over its network cable, so the drive with BytesOS is at home. There, say:",
		"    reach new\n    reach -on NAME install DISK out/plug.img", "DISK is "+strings.Join(l, " or ")+".", "Nothing was changed. Press Enter to go on.")
}

// whatName asks how this computer is called. was: it has a name already
func whatName(was string) string {
	none := "Press Enter alone, and its maker and its model stay its name."
	if was != "" {
		none = fmt.Sprintf("Press Enter alone, and it stays %q.", was)
	}
	return sheet("What do you call this computer?", "When you have more than one, a name helps to tell them apart, for example: Kitchen laptop. It stands on its screen, and your home knows it too.",
		"Type a name and press Enter. "+none+" Esc goes back.")
}

func chosen(answer string, of int) (n int, ok bool) {
	n, err := strconv.Atoi(strings.TrimSpace(answer))
	return n - 1, err == nil && n >= 1 && n <= of
}

func isYes(answer, word string) bool { return strings.EqualFold(strings.TrimSpace(answer), word) }

func capital(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(r)) + s[n:]
}

// sorted gives the names of the networks that a computer could join, the strongest
// first, and how many others there are. Strangers have chosen these names.
func sorted(all []wifi.Near) (fits []string, others int) {
	slices.SortStableFunc(all, func(a, b wifi.Near) int { return cmp.Or(b.DBm-a.DBm, bytes.Compare(a.Name, b.Name)) })
	for _, n := range all {
		if !n.Fits || (network{Name: string(n.Name), Key: strings.Repeat("0", 64)}).check() != nil {
			others++
		} else if len(fits) < 10 {
			fits = append(fits, string(n.Name))
		}
	}
	return
}

// shown is such a name without anything that could disturb the page
func shown(name string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, name)
}

func whichWifi(fits []string, others int) string {
	l := []string{}
	for i, n := range fits {
		l = append(l, fmt.Sprintf("%2d   %s", i+1, shown(n)))
	}
	if len(l) == 0 {
		l = []string{"I hear no network that I could join."}
	}
	s := "Type its number and press Enter, or its name if it is not in the list. Esc goes back."
	if others > 0 {
		s += fmt.Sprintf(" I hear %s with a protection that I do not know yet: I can do WPA2 with a password.", many(others, "other one", "other ones"))
	}
	return sheet("Which Wi-Fi?", strings.Join(l, "\n"), s)
}

func whichPassword(name, why string) string {
	l := []string{"Type the password of " + shown(name) + " and press Enter. Esc goes back.",
		"You can see what you type. The keyboard counts as an American one, so look whether each letter is right."}
	if why != "" {
		l = append([]string{why}, l...)
	}
	return sheet("Its password", l...)
}

func comeIn(how string, sentAway bool) string {
	last := "This window is open for ten minutes. Esc closes it."
	if sentAway {
		last += " Whoever was sent away cannot come back in it. If that was your home, press Esc and then H."
	}
	return sheet("Your home may come in now", "The other computer that shall work on this one is its home. There, type:", "    reach new", how, last)
}

func isItYours(code string) string {
	return sheet("Is this your home?", "Your other computer must show the same six digits:", "    \x1b[1;35m"+code+"\x1b[0m",
		"That computer can then do everything here: look at this one, start programs, put another system on it, and erase its disks.",
		"If it is yours and shows the same, type yes and press Enter. If not, type no.")
}

const escape = "\x1b" // the answer of somebody who wants to go back

// line is what somebody types under a question
type line struct {
	text string // the question
	in   []rune
	done chan string // nil when there is nothing to answer
	open bool        // nothing else has the screen any more
	taps bool        // there is a touch screen
}

func (l *line) page() string {
	if l.done == nil {
		return l.text
	}
	in := []string{}
	for r := l.in; ; r = r[wide-2:] { // a key is longer than a line
		if len(r) < wide-2 {
			in = append(in, string(r))
			break
		}
		in = append(in, string(r[:wide-2]))
	}
	return l.text + "\n  > " + strings.Join(in, "\n    ") + "\x1b[1;35m_\x1b[0m\n"
}

// title is the first thing that a page says
func (l *line) title() string {
	_, s, _ := strings.Cut(l.text, "\n\n")
	s, _, _ = strings.Cut(s, "\n")
	return s
}

// typed takes what the keyboard sent, and says whether the page is another one now
func (l *line) typed(b []byte) bool {
	if l.done == nil || !l.open {
		return false
	}
	end := func(s string) bool {
		select {
		case l.done <- s:
		default: // it has one
		}
		return false
	}
	if len(b) > 0 && b[0] == 0x1b {
		if len(b) == 1 {
			return end(escape)
		}
		return false // an arrow or another key without a letter
	}
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		b = b[n:]
		switch {
		case r == '\r' || r == '\n':
			return end(string(l.in))
		case r == 0x7f || r == '\b':
			l.in = l.in[:max(0, len(l.in)-1)]
		case r >= ' ' && r != utf8.RuneError && len(l.in) < mostAsked:
			l.in = append(l.in, r)
		}
	}
	return true
}

// endOf gives the last letters of the number that is also printed on the disk, so that
// a person can tell two equal ones apart
func endOf(device string) string {
	for _, f := range []string{"serial", "vpd_pg80", "wwid"} {
		s := strings.TrimSpace(strings.Map(func(r rune) rune {
			if r > ' ' && r < 0x7f {
				return r
			}
			return -1
		}, text(device, f)))
		if len(s) >= 4 {
			return s[len(s)-4:]
		}
	}
	return ""
}

// withEnds are these disks with the last letters of their numbers, for a page that asks which one
func withEnds(sys string, all []Disk) []Disk {
	all = slices.Clone(all)
	for i, d := range all {
		all[i].End = endOf(filepath.Join(sys, "block", d.Name, "device"))
	}
	return all
}

// sentence ends with one mark, whatever it came with
func sentence(s string) string {
	if s = strings.TrimSpace(s); s == "" {
		return s
	}
	if s = capital(s); strings.HasSuffix(s, ".") || strings.HasSuffix(s, "?") {
		return s
	}
	return s + "."
}

// The pages for a copy onto a USB drive, see usb_linux.go
func noDrive(others []string) string {
	s := "I see no USB drive that I can write to. Put one in that is formatted with exFAT or FAT32. Most sticks are."
	if len(others) > 0 {
		s = "This one I cannot write to: " + strings.Join(others, "; ") + ". Take one that is formatted with exFAT or FAT32, as most sticks are."
	}
	return sheet("On which USB drive should the files go?", s, "Press Enter when it is in. Esc goes back.")
}

func whichTarget(names []string) string {
	l := []string{}
	for i, n := range names {
		l = append(l, fmt.Sprintf("%d   %s", i+1, n))
	}
	return sheet("On which USB drive should the files go?", strings.Join(l, "\n"), "Type its number and press Enter. Esc goes back.")
}

func maySave(is string) string {
	return sheet("Save the files on this USB drive?", is, "The letters, pictures and other files of all people who use this computer go into a new folder on it. What is on the drive already stays, and nothing on the disks of this computer is changed. "+
		"Whoever has the drive can read the files.", "Type yes and press Enter to do it. Esc goes back.")
}

func saving(p progress) string {
	if p.Again {
		return sheet("Is everything right?", fmt.Sprintf("All files are on the drive. Now I read them again, to see that they are the same. %s so far. Leave the drive in.", amount(p.Bytes)), "Esc stops it.")
	}
	return sheet("The files go to the drive", fmt.Sprintf("%s, %s so far. Leave the drive in and this computer switched on.", many(p.Files, "file", "files"), amount(p.Bytes)), "Esc stops it.")
}

// saved is the last page. Nobody may read there that all is well when it is not.
func saved(p progress) string {
	const bye = "You can take the drive out now. Press Enter to go on."
	about := fmt.Sprintf("The file %q in the folder %q", windows.About, p.Folder)
	there := fmt.Sprintf("%s with %s on the drive now, in the folder %q. I have read them again, and they are the same.", many(p.Files, "file", "files"), amount(p.Bytes)+map[bool]string{true: " is", false: " are"}[p.Files == 1], p.Folder)
	switch {
	case p.Files == 0 && p.Whole:
		return sheet("There is nothing to save", "The people who use this computer have no files on its disk. "+about+" says where I have looked.", bye)
	case p.Files == 0:
		return sheet("Nothing could be saved", "Not one file could be read. "+about+" says why. Do not erase anything here.", bye)
	case !p.Whole:
		return sheet("Not everything could be saved", there, "Something is missing. "+about+" says what, and why. Read it before you erase anything here.", bye)
	}
	return sheet("Your files are saved", there, "Nothing is missing.", bye)
}

// progress is what the helper that writes says about its work
type progress struct {
	Files  int    `json:"files"`
	Bytes  int64  `json:"bytes"`
	Again  bool   `json:"again"` // it reads everything once more
	Whole  bool   `json:"whole"` // nothing at all is missing
	Folder string `json:"folder"`
	Done   bool   `json:"done"`
	Error  string `json:"error"`
}
