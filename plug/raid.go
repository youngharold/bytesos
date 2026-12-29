package main

import (
	"bytes"
	"io"
)

// raidNotes is how many sectors at the end of a disk can hold such a note
const raidNotes = 256

// joined says whether a computer, or a card in it, has made one disk out of several. Then
// there is a note about that at the end of each of them, and each maker has its own. Whoever
// sees such a disk alone may take it for an empty one, or for one with a whole Windows.
func joined(d io.ReaderAt, size int64, block int) bool {
	if size < raidNotes*sector {
		return false
	}
	is := func(fromEnd int, what string) bool { // one by one, because the disk may be dying
		b := make([]byte, 4096) // a disk with larger sectors gives nothing smaller
		at := size - int64(fromEnd)
		if fromEnd < 1 || fromEnd > raidNotes*sector {
			return false
		}
		n, _ := d.ReadAt(b[:min(fromEnd, len(b))], at)
		return bytes.HasPrefix(b[:n], []byte(what))
	}
	const intel = "Intel Raid ISM Cfg Sig. "
	if is(2*512, intel) || is(2*block, intel) || is(2*512, "NVIDIA  ") || is(512, "\xde\x11\xde\x11") { // the last one is the standard of server cards
		return true
	}
	for _, n := range []int{16, 63, 255, 256} { // boards with a chip set of AMD
		if is(n*512, "Promise Technology, Inc.") {
			return true
		}
	}
	return false
}
