package main

import (
	"errors"
	"io"
	"path/filepath"
	"strings"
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
	return b, forDisk(b) // it has been one for a disk since it was installed. Here nobody has to trust in that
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
func giving(said []string, done, whole, clever bool) string {
	news := strings.Join(said, "\n")
	if done {
		keep := "To keep it there, choose Install BytesOS on its own screen. For that, leave this page open. It closes by itself after half an hour."
		if clever {
			keep = "The AI of this computer can go there too. Wake it there, or choose Install BytesOS on its own screen. For that, leave this page open. It closes by itself after half an hour."
		}
		if !whole {
			keep = "It cannot be installed from here at its own screen. Its home can do it."
		}
		return sheet("BytesOS starts on the other computer", "All its disks are locked, and nothing on them was changed. It is there only until it is switched off.", keep, news, "Esc ends this.")
	}
	l := []string{"Put the other one on a network cable of the same router. Switch it on, open its start menu, often with F12, and choose the network.",
		"The next computer that asks gets BytesOS, and no other one. Nothing on its disks is changed."}
	if news != "" {
		l = append(l, news)
	}
	return sheet("Start another computer", append(l, "Esc ends this.")...)
}
