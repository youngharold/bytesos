package windows

import (
	"bytes"
	"errors"
	"testing"
)

// The last unit of a packed file may take less room than the others, but its end may not
// be lost without a word
func TestLastUnit(t *testing.T) {
	const size = 9000
	disk := make([]byte, 64<<10)
	for i := range disk {
		disk[i] = byte(i*7 + i>>8*13) // letters that were never packed
	}
	words := bytes.Repeat([]byte{0x03, 0xb0, 0x02, 'A', 0xfc, 0x0f}, 3) // three times 4096 times an A
	clear(disk[4096:8192])
	copy(disk[4096:], words)
	clear(disk[8192:12288])
	copy(disk[8192:], words[:6]) // and only one time
	d := &Disk{r: bytes.NewReader(disk), cluster: 4096}
	for _, x := range []struct {
		what string
		runs []run
		ok   bool
	}{
		{"packed, with its hole", []run{{0, 1, 1}, {1, 15, -1}}, true},
		{"packed, without its hole", []run{{0, 1, 1}}, true},
		{"packed, and a part of it is lost", []run{{0, 1, 2}}, false},
		{"not packed, and only the first of three", []run{{0, 1, 0}}, false},
	} {
		s := &Stream{d: d, Size: size, valid: size, unit: 64 << 10, which: -1, runs: x.runs}
		b := make([]byte, size)
		_, err := s.ReadAt(b, 0)
		if x.ok && (err != nil || !bytes.Equal(b, bytes.Repeat([]byte("A"), size))) || !x.ok && !errors.Is(err, errBroken) {
			t.Errorf("%s: %v", x.what, err)
		}
	}
}
