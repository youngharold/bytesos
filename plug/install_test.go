package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// platter is a disk whose power can go at any moment. What was written since
// the last Sync may then be there or not, sector by sector.
type platter struct {
	b, safe []byte
	left    int // sectors until the power goes, -1 for never
	r       *rand.Rand
	lies    int64 // this byte does not keep what is written, 0 for none
}

var errPower = errors.New("the power is gone")

func (p *platter) ReadAt(b []byte, at int64) (int, error) { return copy(b, p.b[at:]), nil }
func (p *platter) WriteAt(b []byte, at int64) (int, error) {
	if len(b)%sector != 0 || at%sector != 0 || at+int64(len(b)) > int64(len(p.b)) {
		return 0, errors.New("no whole sectors, or behind the end")
	}
	for i := 0; i < len(b); i += sector {
		if p.left == 0 {
			return i, errPower
		}
		p.left--
		copy(p.b[at+int64(i):], b[i:i+sector])
	}
	if p.lies >= at && p.lies < at+int64(len(b)) && p.lies != 0 {
		p.b[p.lies] ^= 1
	}
	return len(b), nil
}
func (p *platter) Sync() error {
	if p.left == 0 {
		return errPower
	}
	copy(p.safe, p.b)
	return nil
}
func (p *platter) Forget() error { return nil }

// off is what is on the disk when the power comes back
func (p *platter) off() {
	for i := 0; i < len(p.b); i += sector {
		if p.r.Intn(2) == 0 {
			copy(p.b[i:i+sector], p.safe[i:])
		}
	}
	copy(p.safe, p.b)
	p.left = -1
}

func readerAt(b []byte) *bytes.Reader { return bytes.NewReader(b) }

func drive(sectors int) []byte {
	b := make([]byte, (firstPart+sectors)*sector)
	rand.New(rand.NewSource(1)).Read(b)
	copy(b[markAt:], append(append([]byte(nil), mark...), 0, 0))
	clear(b[tableAt:510])
	b[tableAt], b[tableAt+4] = 0x80, 0x0c
	binary.LittleEndian.PutUint32(b[tableAt+8:], firstPart)
	binary.LittleEndian.PutUint32(b[tableAt+12:], uint32(sectors))
	b[510], b[511] = 0x55, 0xaa
	return b
}

func TestInstall(t *testing.T) {
	image := drive(3000)
	own := Own{Key: "me", Home: "home"}
	const real = 5 << 20 // the disk says that it is larger than what is pretended here
	old := bytes.Repeat([]byte("WINDOWS."), real/8)
	fresh := func(seed int64) *platter {
		return &platter{b: bytes.Clone(old), safe: bytes.Clone(old), left: -1, r: rand.New(rand.NewSource(seed))}
	}
	size := int64(real)
	do := func(p *platter) error {
		return install(bigEnough{p}, size+smallest, bytes.NewReader(image), int64(len(image)), own)
	}
	whole := func(p *platter) bool {
		got, err := ownOf(p)
		return err == nil && got == own && bytes.Equal(p.b[sector:len(image)], image[sector:]) && bytes.Equal(p.b[:markAt], image[:markAt])
	}
	p := fresh(1)
	p.left = 1 << 30
	if err := do(p); err != nil {
		t.Fatal(err)
	}
	all := 1<<30 - p.left
	if !whole(p) {
		t.Fatal("not what was meant")
	}
	parts, err := partitions(p.b[:sector])
	if err != nil || parts[0].kind != 0xef || parts[1].from*sector < int64(len(image)) || p.b[tableAt] != 0x80 {
		t.Errorf("%v %+v", err, parts)
	}
	// The power goes at 400 moments: it is never half a system, and the next try works
	r := rand.New(rand.NewSource(2))
	started, dark := 0, 0
	for i := range 400 {
		p := fresh(int64(i))
		switch {
		case i < 40:
			p.left = i
		case i < 80:
			p.left = all - (i-40)/8 // around the last sector, several times
		default:
			p.left = r.Intn(all)
		}
		err := do(p)
		p.off()
		first := p.b[:sector]
		switch {
		case bytes.Equal(first, old[:sector]):
			if err == nil {
				t.Fatal("says that it is done, and the old one is there")
			}
		case bytes.Equal(first, make([]byte, sector)):
			dark++
		case whole(p):
			started++
		default:
			t.Fatalf("half a system after %d of %d sectors", p.left, all)
		}
		if err == nil && !whole(p) {
			t.Fatal("done, and yet not whole")
		}
		if err := do(p); err != nil || !whole(p) {
			t.Fatal("the second try does not repair it: ", err)
		}
	}
	if started == 0 || dark < 300 {
		t.Errorf("the test does not reach everything: %d started, %d dark", started, dark)
	}
	// A disk that does not keep what it gets never becomes one that starts
	for _, at := range []int64{700, 1 << 20, int64(len(image)) - 5} {
		p := fresh(3)
		p.lies = at
		if err := do(p); err == nil {
			t.Errorf("a bad disk at byte %d was not noticed", at)
		}
		if p.b[510] == 0x55 {
			t.Error("and it would start")
		}
	}
	// What is no drive of ours changes nothing
	for _, bad := range [][]byte{image[:len(image)-sector], bytes.Repeat([]byte("x"), len(image))} {
		p := fresh(4)
		if err := install(bigEnough{p}, size+smallest, bytes.NewReader(bad), int64(len(bad)), own); err == nil || !bytes.Equal(p.b, old) {
			t.Error("took it: ", err)
		}
	}
	p = fresh(5)
	if err := install(p, size, bytes.NewReader(image), int64(len(image)), own); err == nil || !bytes.Equal(p.b, old) {
		t.Error("a disk that is too small: ", err)
	}
	if _, err := ownOf(fresh(6)); err == nil {
		t.Error("took Windows for its own")
	}
}

// bigEnough takes what goes to the end of the large disk to the end of the small one
type bigEnough struct{ *platter }

func (d bigEnough) WriteAt(b []byte, at int64) (int, error) {
	if at >= smallest {
		at -= smallest
	} else if at >= int64(len(d.b)) && len(bytes.Trim(b, "\x00")) == 0 {
		return len(b), nil // the room for jobs is cleared, see TestNewOwner
	}
	return d.platter.WriteAt(b, at)
}

func TestOwn(t *testing.T) {
	p := &platter{b: make([]byte, 1<<20), safe: make([]byte, 1<<20), left: -1, r: rand.New(rand.NewSource(1))}
	if _, err := getOwn(p, 0); err == nil {
		t.Error("something out of nothing")
	}
	want := Own{}
	for i := range 60 {
		next := Own{Key: string(rune('a' + i%26)), Home: "h"}
		if i%3 == 2 {
			p.left = 0 // the power goes while it writes
		}
		if err := putOwn(p, 0, next); err == nil {
			want = next
		}
		p.off()
		if got, err := getOwn(p, 0); err != nil || got != want {
			t.Fatalf("round %d: %+v, want %+v, %v", i, got, want, err)
		}
	}
	p.b[place+40] ^= 1 // one of the two goes bad
	p.b[40] ^= 1
	if _, err := getOwn(p, 0); err == nil {
		t.Error("took a damaged one")
	}
}

// Whoever looks at this disk from another drive has to see what it is before they erase it,
// and everything else that is on it as well
func TestHasOwn(t *testing.T) {
	const real = 5 << 20
	image := drive(3000)
	copy(image[firstPart*sector+82:], "FAT32   ")
	p := &platter{b: make([]byte, real), safe: make([]byte, real), left: -1, r: rand.New(rand.NewSource(1))}
	if err := install(bigEnough{p}, real+smallest, bytes.NewReader(image), int64(len(image)), Own{Key: "me"}); err != nil {
		t.Fatal(err)
	}
	at, err := keepsAt(p)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		change func(b []byte)
		parts  int
		want   string
	}{
		"as it was put there": {func([]byte) {}, 2, "BytesOS"},
		"only the first record": {func(b []byte) {
			copy(b[at:], recordMark)
			clear(b[at+place : at+2*place])
		}, 2, "BytesOS"},
		"only the second record": {func(b []byte) {
			copy(b[at+place:], recordMark)
			clear(b[at : at+place])
		}, 2, "BytesOS"},
		"no record":               {func(b []byte) { clear(b[at : at+2*place]) }, 2, "start area or FAT"},
		"not our number":          {func(b []byte) { b[markAt]++ }, 2, "start area or FAT"},
		"files of somebody":       {func(b []byte) { copy(b[firstPart*sector:], "\xeb\x52\x90NTFS    ") }, 2, "BytesOS, Windows"},
		"files in a third one":    {func(b []byte) { copy(b[:], "\xeb\x52\x90NTFS    ") }, 3, "start area or FAT, Windows"},
		"the table leads nowhere": {func(b []byte) { copy(b[tableAt+16+8:], "\xff\xff\xff\xff") }, 2, "start area or FAT"},
	} {
		dir := t.TempDir()
		b := bytes.Clone(p.b)
		c.change(b)
		for i, what := range [][]byte{b, b[firstPart*sector : len(image)], b[at:], b}[:c.parts+1] {
			n := "sda" + string("\x00123"[i])
			if i == 0 {
				n = "sda"
			} else if err := os.MkdirAll(filepath.Join(dir, "sys", n), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, n), what, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if got := contents(dir, "sda", filepath.Join(dir, "sys")); got != c.want {
			t.Errorf("%s: %q and not %q", name, got, c.want)
		}
	}
}
