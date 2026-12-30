package main

import (
	"errors"
	"io"
	"net/netip"
	"path/filepath"
	"slices"
	"strings"

	"bytesos/cable"
)

// A computer on which BytesOS is installed can start the next one over the network cable,
// see ../cable. What it gives away is the drive that it was installed from, and the files
// of the small AI that works on it. Nothing of its own is in there: its key, its home and its
// Wi-Fi lie behind that part of the disk.

// driveOn makes the drive again out of a disk with BytesOS on it
func driveOn(d io.ReaderAt, most int64) ([]byte, error) {
	first := make([]byte, sector)
	if _, err := d.ReadAt(first, 0); err != nil {
		return nil, err
	}
	parts, err := partitions(first)
	if err != nil || len(parts) != 2 || parts[0].from != firstPart || parts[0].sectors < 1 {
		return nil, errNotOurs
	}
	clear(first[tableAt+16 : tableAt+32])
	length := (parts[0].from + parts[0].sectors) * sector
	if length > mostSystem || length > most {
		return nil, errors.New("this computer has not enough memory for that")
	}
	b := make([]byte, length)
	if _, err := d.ReadAt(b, 0); err != nil {
		return nil, err
	}
	copy(b, first)
	if err := forDisk(b); err != nil { // it has been one for a disk since it was installed. Here nobody has to trust in that
		return nil, err
	}
	return b, setWay(b, cable.Way{Number: 1}) // the other computer may need nothing special
}

// wired are the network cards for a cable. plugged: only those that have one
func wired(sys string, plugged bool) (names []string) {
	for _, c := range cards(sys) {
		if c.Kind == "cable" && c.Name != "" && (!plugged || text(filepath.Join(sys, "class/net"), c.Name, "carrier") == "1") {
			names = append(names, c.Name)
		}
	}
	return
}

// ownNets finds a small network for each of these cards that this computer has nowhere else
func ownNets(cards []string, used []netip.Prefix) map[string]netip.Prefix {
	all := map[string]netip.Prefix{}
	n := 0
	for _, c := range cards {
		for ; n < 512; n++ {
			ip := [4]byte{10, 77, byte(n), 1}
			if n >= 256 { // some networks take all that begins with 10
				ip = [4]byte{172, 30, byte(n), 1}
			}
			p := netip.PrefixFrom(netip.AddrFrom4(ip), 24)
			if !slices.ContainsFunc(used, p.Overlaps) {
				all[c] = p
				n++
				break
			}
		}
	}
	return all
}

// isStraight asks a person, because a computer cannot see where a cable ends
func isStraight(why string) string {
	return sheet("Where does the cable go?", sentence(why),
		"1  Straight to the other computer, or with only a small switch\n   in between. This computer then does what a router would do.\n2  Into a router or a network. Then look whether both cables\n   sit well, and try again.",
		"Type the number and press Enter. Esc goes back.")
}

// startWord is what stands behind this word in the start line
func startWord(line, word string) string {
	for _, w := range strings.Fields(line) {
		if s, ok := strings.CutPrefix(w, word); ok {
			return s
		}
	}
	return ""
}

// given is what the helper says while it gives: one line for a person, or that the other
// one has all it needs, or why it has ended
type given struct {
	Say   string `json:"say,omitempty"`
	Done  bool   `json:"done,omitempty"`
	Whole bool   `json:"whole,omitempty"` // and it can fetch the drive for its disk
	AI    bool   `json:"ai,omitempty"`    // and its AI
	Error string `json:"error,omitempty"`
}

// giving is the page meanwhile
func giving(said []string, done, whole, clever, alone bool) string {
	runs := slices.Contains(said, cable.ItRuns)
	said = slices.DeleteFunc(slices.Clone(said), func(s string) bool { return s == cable.ItRuns })
	if done {
		said = said[max(0, len(said)-2):] // an old screen has 25 lines
	}
	news := strings.Join(said, "\n")
	if done {
		title, still := "BytesOS starts on the other computer", "If it stands still, switch it off and on, and choose the network again. Then it starts in another way."
		if strings.Contains(news, cable.NothingMore) {
			title, still = "BytesOS did not start on the other computer", ""
		}
		if runs {
			title, still = "BytesOS runs on the other computer", ""
		}
		keep := "To keep it there, choose Install BytesOS on its own screen. For that, leave this page open. It closes by itself after half an hour."
		if clever {
			keep = "The AI of this computer can go there too. Wake it there, or choose Install BytesOS on its own screen. For that, leave this page open. It closes by itself after half an hour."
		}
		if !whole {
			keep, still = "It cannot be installed from here at its own screen. Its home can do it.", ""
		}
		if alone {
			keep += " A home can reach it only when it is on a router or in a Wi-Fi later."
		}
		l := []string{"All its disks are locked, and nothing on them was changed. It is there only until it is switched off.", keep, still, news, "Esc ends this."}
		return sheet(title, slices.DeleteFunc(l, func(s string) bool { return s == "" })...)
	}
	l := []string{"Put the other one on a network cable of the same router. Switch it on, open its start menu, often with F12, and choose the network.",
		"The next computer that asks gets BytesOS, and no other one. Nothing on its disks is changed."}
	if alone {
		l[0] = "Switch the other one on, open its start menu, often with F12, and choose the network."
	}
	if news != "" {
		l = append(l, news)
	}
	return sheet("Start another computer", append(l, "Esc ends this.")...)
}
