// Package windows reads what a Windows on a disk tells about itself, while that Windows
// does not run. It never writes. It does not use the driver of the kernel either: a disk
// from somebody else can hold anything, and a mistake in here ends a small program
// without rights, not the whole system.
package windows

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

var (
	ErrOther     = errors.New("this is no Windows file system")
	ErrMissing   = errors.New("it is not there")
	ErrHurt      = errors.New("a part of its folder is damaged")
	ErrElsewhere = errors.New("its content is packed or kept in a way that is not read here")
	errBroken    = errors.New("this place on the disk makes no sense")
	errEndless   = errors.New("this would take forever")
)

// raw is what came from the disk. Nobody has checked it. Whoever reads past its end
// stops there, and sound makes an error of that.
type raw []byte

func (b raw) u16(o int) int   { return int(binary.LittleEndian.Uint16(b[o:])) }
func (b raw) u32(o int) int64 { return int64(binary.LittleEndian.Uint32(b[o:])) }
func (b raw) i64(o int) int64 { return int64(binary.LittleEndian.Uint64(b[o:])) }

func (b raw) text(o, letters int) string {
	u := make([]uint16, letters)
	for i := range u {
		u[i] = uint16(b.u16(o + 2*i))
	}
	return string(utf16.Decode(u))
}

// when: Windows counts tenths of a millionth of a second since 1601
func (b raw) when(o int) time.Time {
	t := b.i64(o)
	if t <= 0 || t > 1<<59 {
		return time.Time{}
	}
	return time.Unix(t/1e7-11644473600, t%1e7*100).UTC()
}

func sound(err *error) {
	switch e := recover().(type) {
	case nil:
	case runtime.Error:
		*err = fmt.Errorf("%w (%v)", errBroken, e)
	default:
		panic(e)
	}
}

// Disk is a part of a disk that Windows has made (NTFS)
type Disk struct {
	Size    int64
	r       io.ReaderAt
	cluster int64
	record  int
	mft     *Stream // the list of all files
	seen    map[int64][]Entry
	hurt    map[int64]bool // folders of which a part is damaged
	blind   bool           // and a part of one could not even be read
	spared  bool           // its first sector is gone, and the spare one has served
}

// spareOf is the copy of the first sector that Windows keeps at the very end
func spareOf(r io.ReaderAt, size int64) raw {
	b := make(raw, 4096) // all of it at once, because a dying disk takes its time for each question
	if n := int64(len(b)); size < 1<<20 {
		return nil
	} else if got, _ := r.ReadAt(b, size-n); got < len(b) {
		return nil
	}
	for _, sector := range []int64{512, 4096} {
		s := b[len(b)-int(sector):][:512]
		if string(s[3:11]) == "NTFS    " && s[510] == 0x55 && int64(s.u16(0x0b)) == sector && s.i64(0x28) == size/sector-1 {
			return s
		}
	}
	return nil
}

// HasSpare says whether this part of a disk is one of Windows, although its beginning
// does not say so any more
func HasSpare(r io.ReaderAt, size int64) bool { return spareOf(r, size) != nil }

// First gives the whole first sector back out of the spare one, when the table of files
// lies where this says. Both are looked at in fixed places, so the first program may ask.
func First(r io.ReaderAt, size int64) (all []byte, err error) {
	defer sound(&err)
	s := spareOf(r, size)
	if s == nil {
		return nil, ErrOther
	}
	sector, per := int64(s.u16(0x0b)), int64(s[0x0d])
	if per > 0x80 {
		per = 1 << (256 - per)
	}
	for _, at := range []int64{s.i64(0x30), s.i64(0x38)} { // the table, and the copy of its beginning
		b := make([]byte, 4096)
		if at <= 0 || at >= size/(sector*per) {
			return nil, ErrOther
		} else if _, err := r.ReadAt(b, at*sector*per); err != nil {
			return nil, err
		} else if string(b[:4]) != "FILE" {
			return nil, ErrOther
		}
	}
	all = make([]byte, sector)
	_, err = r.ReadAt(all, size-sector)
	return all, err
}

func Open(r io.ReaderAt, size int64) (d *Disk, err error) {
	defer sound(&err)
	b := make(raw, 512)
	spared := false
	if _, err := r.ReadAt(b, 0); err != nil || string(b[3:11]) != "NTFS    " {
		if b = spareOf(r, size); b == nil && err != nil {
			return nil, err
		} else if b == nil {
			return nil, ErrOther
		}
		spared = true
	}
	sector, per := int64(b.u16(0x0b)), int64(b[0x0d])
	if per > 0x80 {
		per = 1 << (256 - per)
	}
	d = &Disk{r: r, cluster: sector * per, Size: b.i64(0x28) * sector, seen: map[int64][]Entry{}, hurt: map[int64]bool{}, spared: spared}
	d.record = int(b[0x40]) * int(d.cluster)
	if b[0x40] > 0x80 {
		d.record = 1 << (256 - int(b[0x40]))
	}
	switch {
	case sector < 512 || sector > 4096 || sector&(sector-1) != 0, d.cluster == 0 || d.cluster > 2<<20 || d.cluster&(d.cluster-1) != 0,
		d.record < 1024 || d.record > 64<<10 || d.record&(d.record-1) != 0:
		return nil, fmt.Errorf("%w: its measures", errBroken)
	case d.Size <= 0 || d.Size > size:
		return nil, fmt.Errorf("%w: it says %d bytes, but there are %d", errBroken, d.Size, size)
	}
	// Record 0 describes the list itself, also where its other pieces are
	first := make(raw, d.record)
	at := b.i64(0x30)
	if at < 0 || at > d.Size/d.cluster {
		return nil, errBroken
	}
	if _, err := r.ReadAt(first, at*d.cluster); err != nil {
		return nil, err
	}
	if err := mend(first, "FILE"); err != nil {
		return nil, err
	}
	if d.mft, err = d.stream(attrs(first), 0x80, ""); err != nil {
		return nil, err
	}
	_, err = d.file(0)
	return d, err
}

// mend puts the last two bytes of each 512 back. Windows keeps them at the beginning, so
// that a block of which only a part was written can be told.
func mend(b raw, magic string) error {
	if string(b[:4]) != magic {
		return fmt.Errorf("%w: no %s", errBroken, magic)
	}
	at, n := b.u16(4), b.u16(6)
	if n-1 != len(b)/512 {
		return errBroken
	}
	for i := 1; i < n; i++ {
		if end := i*512 - 2; b.u16(end) != b.u16(at) {
			return fmt.Errorf("%w: only a part of it was written", errBroken)
		} else {
			copy(b[end:end+2], b[at+2*i:at+2*i+2])
		}
	}
	return nil
}

// attr is one property of a file: its name, its content, its list of names
type attr struct {
	kind int64
	name string
	b    raw
}

func attrs(record raw) (all []attr) {
	for o := record.u16(0x14); record.u32(o) != 0xffffffff; {
		n := int(record.u32(o + 4))
		if n < 24 {
			n = len(record) // no more sense from here on, so stop as at its end
		}
		b := record[o : o+n]
		all = append(all, attr{b.u32(0), b.text(b.u16(10), int(b[9])), b})
		o += n
	}
	return
}

// file reads all properties of a file. If they do not fit into its own record, it has a
// list of others.
func (d *Disk) file(ref int64) (all []attr, err error) {
	defer sound(&err)
	b, err := d.read(ref, 0)
	if err != nil {
		return nil, err
	}
	all = attrs(b)
	l, err := d.stream(all, 0x20, "")
	if errors.Is(err, ErrMissing) {
		return all, nil
	} else if err != nil {
		return nil, err
	}
	if l.Size > 4<<20 {
		return nil, errBroken
	}
	list := make(raw, l.Size)
	if _, err := l.ReadAt(list, 0); err != nil && err != io.EOF {
		return nil, err
	}
	known := map[int64]bool{number(ref): true}
	for o := 0; o+26 <= len(list); {
		if other := list.i64(o + 16); !known[number(other)] {
			if len(known) > 10000 {
				return nil, errEndless
			}
			known[number(other)] = true
			b, err := d.read(other, number(ref))
			if err != nil {
				return nil, err
			}
			all = append(all, attrs(b)...)
			if number(ref) == 0 { // the next piece of the list may be described in this one
				if d.mft, err = d.stream(all, 0x80, ""); err != nil {
					return nil, err
				}
			}
		}
		n := list.u16(o + 4)
		if n < 26 {
			break
		}
		o += n
	}
	return all, nil
}

// number: a file has a number, and above it how often that number was given away
func number(ref int64) int64 { return ref & (1<<48 - 1) }

// read reads one record. Of is the file that it belongs to, if it is not the first one.
func (d *Disk) read(ref, of int64) (raw, error) {
	b := make(raw, d.record)
	if n, err := d.mft.ReadAt(b, number(ref)*int64(d.record)); n < len(b) {
		return nil, fmt.Errorf("the place that describes it cannot be read (number %d, %w)", number(ref), err)
	}
	if err := mend(b, "FILE"); err != nil {
		return nil, fmt.Errorf("file %d: %w", number(ref), err)
	}
	if given := int(uint64(ref) >> 48); b.u16(0x16)&1 == 0 || given != 0 && given != b.u16(0x10) || number(b.i64(0x20)) != of {
		return nil, fmt.Errorf("file %d: %w", number(ref), ErrMissing)
	}
	return b, nil
}

// Stream is the content of a file
type Stream struct {
	Size  int64
	d     *Disk
	here  raw   // a small one lies in the record itself
	runs  []run // a large one lies somewhere on the disk
	valid int64 // from here on nothing was ever written
	unit  int64 // so many bytes are packed together, 0: none
	open  []byte
	which int64
}

type run struct{ from, n, at int64 } // in clusters, at -1: a hole

func (d *Disk) stream(all []attr, kind int64, name string) (*Stream, error) {
	var parts []attr
	for _, a := range all {
		if a.kind == kind && a.name == name {
			parts = append(parts, a)
		}
	}
	if len(parts) == 0 {
		return nil, ErrMissing
	}
	b := parts[0].b
	if b[8] == 0 {
		o, n := b.u16(20), int(b.u32(16))
		return &Stream{d: d, here: b[o : o+n], Size: int64(n)}, nil
	}
	slices.SortFunc(parts, func(x, y attr) int { return cmp.Compare(x.b.i64(16), y.b.i64(16)) })
	b = parts[0].b
	s := &Stream{d: d, Size: b.i64(48), valid: b.i64(56), which: -1}
	if s.Size < 0 || s.valid < 0 {
		return nil, errBroken
	}
	if b.u16(12)&0x4000 != 0 {
		return nil, ErrElsewhere // locked by the user with a password
	}
	if n := b.u16(34); b.u16(12)&0xff != 0 && n != 0 {
		if s.unit = d.cluster << n; n > 4 || s.unit > 1<<20 {
			return nil, errBroken
		}
	}
	next := int64(0)
	for _, p := range parts {
		if p.b.i64(16) != next {
			return nil, fmt.Errorf("%w: a piece of the file is missing", errBroken)
		}
		at := int64(0)
		for o := p.b.u16(32); p.b[o] != 0; {
			n, m := int(p.b[o]&15), int(p.b[o]>>4)
			length, step := signed(p.b[o+1:o+1+n]), signed(p.b[o+1+n:o+1+n+m])
			r := run{next, length, -1}
			if m > 0 {
				at += step
				r.at = at
			}
			if length <= 0 || length > 1<<48 || m > 0 && (at < 0 || at+length > d.Size/d.cluster+1) {
				return nil, errBroken
			}
			s.runs, next, o = append(s.runs, r), next+length, o+1+n+m
		}
	}
	return s, nil
}

func signed(b []byte) (n int64) {
	for i, v := range b {
		n |= int64(v) << (8 * i)
	}
	if len(b) > 0 && len(b) < 8 && b[len(b)-1] > 0x7f {
		n -= 1 << (8 * len(b))
	}
	return
}

func (s *Stream) ReadAt(p []byte, off int64) (n int, err error) {
	defer sound(&err)
	if off < 0 || off >= s.Size {
		return 0, io.EOF
	}
	if most := s.Size - off; int64(len(p)) > most {
		p, err = p[:most], io.EOF
	}
	if s.here != nil {
		return copy(p, s.here[off:]), err
	}
	for n < len(p) {
		some := s.plain
		if s.unit > 0 {
			some = s.packed
		}
		k, e := some(p[n:], off+int64(n))
		if n += k; e != nil {
			return n, e
		}
	}
	return n, err
}

// plain reads at most to the end of one run
func (s *Stream) plain(p []byte, off int64) (int, error) {
	c := s.d.cluster
	i, found := slices.BinarySearchFunc(s.runs, off/c, func(r run, at int64) int {
		if r.from+r.n <= at {
			return -1
		} else if r.from > at {
			return 1
		}
		return 0
	})
	if !found {
		return 0, fmt.Errorf("%w: a piece of the file is missing", errBroken)
	}
	r := s.runs[i]
	p = p[:min(int64(len(p)), (r.from+r.n)*c-off)]
	if r.at < 0 || off >= s.valid {
		clear(p)
		return len(p), nil
	}
	if s.valid-off < int64(len(p)) {
		p = p[:s.valid-off]
	}
	return s.d.r.ReadAt(p, r.at*c+off-r.from*c)
}

// packed: each unit was packed for itself. If it became smaller, a hole follows it.
func (s *Stream) packed(p []byte, off int64) (int, error) {
	if which := off / s.unit; which != s.which {
		c, from := s.d.cluster, which*s.unit
		whole, full, known := make([]byte, s.unit), int64(0), int64(0)
		for _, r := range s.runs {
			a, b := max(r.from*c, from), min((r.from+r.n)*c, from+s.unit)
			known += max(b-a, 0)
			if a < b && r.at >= 0 {
				if _, err := s.d.r.ReadAt(whole[full:full+b-a], r.at*c+a-r.from*c); err != nil {
					return 0, err
				}
				full += b - a
			}
		}
		// Only the last unit may be shorter, and then all of its letters have to come out of it
		if from < s.valid && (known == 0 || known < s.unit && from+s.unit < s.Size) {
			return 0, fmt.Errorf("%w: a piece of the file is missing", errBroken)
		}
		if full > 0 && full < s.unit {
			in := whole[:full]
			whole = make([]byte, s.unit)
			if n, err := unpack(in, whole); err != nil {
				return 0, err
			} else if known < s.unit && int64(n) < min(s.unit, s.valid-from) {
				return 0, fmt.Errorf("%w: the end of the file is missing", errBroken)
			}
		}
		if v := s.valid - from; v < s.unit {
			clear(whole[max(v, 0):])
		}
		s.open, s.which = whole, which
	}
	return copy(p, s.open[off%s.unit:]), nil
}

// unpack: pieces of 4096 bytes. In each, eight signs tell which of the next eight
// things are letters and which point back to something that was there before (LZNT1).
// It says how far they went.
func unpack(in raw, out []byte) (far int, err error) {
	for i, start := 0, 0; i+2 <= len(in) && start < len(out); start += 4096 {
		head := in.u16(i)
		if head == 0 {
			break
		}
		i += 2
		end := min(i+head&0xfff+1, len(in))
		if head&0x8000 == 0 {
			far = start + copy(out[start:], in[i:end])
			i = end
			continue
		}
		for o := start; i < end; far = o {
			signs := in[i]
			i++
			for n := 0; n < 8 && i < end; n++ {
				if signs>>n&1 == 0 {
					out[o] = in[i]
					o, i = o+1, i+1
					continue
				}
				pair, size := in.u16(i), 12
				i += 2
				for k := o - start - 1; k >= 16; k >>= 1 {
					size--
				}
				back, length := pair>>size+1, pair&(1<<size-1)+3
				if back > o-start || o+length > start+4096 {
					return far, fmt.Errorf("%w: it cannot be unpacked", errBroken)
				}
				for ; length > 0; length-- {
					out[o] = out[o-back]
					o++
				}
			}
		}
	}
	return far, nil
}

// Entry is one name in a folder
type Entry struct {
	Name    string
	Size    int64 // can be old, the file itself knows better
	Changed time.Time
	Folder  bool
	ref     int64
}

// List names what is in a folder, like "Windows/Minidump". "" is the topmost one.
func (d *Disk) List(folder string) ([]Entry, error) {
	e, err := d.Find(folder)
	if err != nil {
		return nil, err
	}
	return d.list(e.ref)
}

// Find does not care about large and small letters, as Windows does not
func (d *Disk) Find(path string) (Entry, error) {
	is := Entry{Folder: true, ref: 5}
	for _, name := range strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '\\' }) {
		all, err := d.list(is.ref)
		if err != nil {
			return is, err
		}
		i := slices.IndexFunc(all, func(e Entry) bool { return strings.EqualFold(e.Name, name) })
		if i < 0 && d.hurt[is.ref] { // it may be there
			return is, fmt.Errorf("%s: %w", path, ErrHurt)
		} else if i < 0 {
			return is, fmt.Errorf("%s: %w", path, ErrMissing)
		}
		is = all[i]
	}
	return is, nil
}

// Content of a file
func (d *Disk) Content(path string) (s *Stream, err error) {
	defer sound(&err)
	e, err := d.Find(path)
	if err != nil {
		return nil, err
	}
	all, err := d.file(e.ref)
	if err != nil {
		return nil, err
	}
	for _, a := range all { // packed by a newer method, the ordinary content is empty then
		if a.kind == 0x80 && a.name == "WofCompressedData" {
			return nil, ErrElsewhere
		}
	}
	return d.stream(all, 0x80, "")
}

func (d *Disk) list(ref int64) ([]Entry, error) {
	if known, ok := d.seen[ref]; ok {
		return known, nil
	}
	names, err := d.names(ref)
	if err == nil {
		d.seen[ref] = names
	}
	return names, err
}

// names reads a folder
func (d *Disk) names(ref int64) (names []Entry, err error) {
	defer sound(&err)
	all, err := d.file(ref)
	if err != nil {
		return nil, err
	}
	root, err := d.stream(all, 0x90, "$I30")
	if err != nil {
		return nil, err
	}
	names, err = entries(root.here[16:], names)
	if err != nil {
		d.hurt[ref] = true
	}
	block := int(root.here.u32(8))
	rest, err := d.stream(all, 0xa0, "$I30")
	if errors.Is(err, ErrMissing) {
		return names, nil
	} else if err != nil {
		return nil, err
	}
	used, err := d.stream(all, 0xb0, "$I30")
	if err != nil {
		return nil, err
	}
	if block < 512 || block > 64<<10 || block%512 != 0 || rest.Size > 64<<20 {
		return nil, errBroken
	}
	sign, bad := make([]byte, 1), 0
	for i := int64(0); (i+1)*int64(block) <= rest.Size; i++ {
		if n, err := used.ReadAt(sign, i/8); err != nil && err != io.EOF { // nobody knows whether this one counts
			d.hurt[ref], d.blind = true, true
			continue
		} else if n == 0 || sign[0]>>(i%8)&1 == 0 {
			continue
		}
		b := make(raw, block)
		_, err := rest.ReadAt(b, i*int64(block))
		if err == nil || err == io.EOF {
			err = mend(b, "INDX")
		} else {
			d.blind = true
		}
		if err == nil {
			names, err = entries(b[24:], names)
		}
		if err != nil { // one bad block does not hide the others
			d.hurt[ref] = true
			if bad++; bad > 64 { // a dying disk needs long for each
				break
			}
		}
	}
	return names, nil
}

// entries adds the names in one block. With an error these are only the ones before the
// damaged place.
func entries(b raw, names []Entry) (all []Entry, err error) {
	all = names
	defer sound(&err)
	for o, end := int(b.u32(0)), int(b.u32(4)); ; {
		n := b.u16(o + 8)
		if b.u16(o+12)&2 != 0 { // the last one has no name
			return all, nil
		} else if n < 16 || o+n > end {
			return all, errBroken
		}
		if k := b[o+16 : o+n]; k[65] != 2 { // 2: the short name for programs from before 1995
			all = append(all, Entry{Name: k.text(66, int(k[64])), Size: k.i64(48), Changed: k.when(16), Folder: k.u32(56)&0x10000000 != 0, ref: b.i64(o)})
		}
		o += n
	}
}

// Free counts what no file uses
func (d *Disk) Free() (n int64, err error) {
	defer sound(&err)
	all, err := d.file(6)
	if err != nil {
		return 0, err
	}
	s, err := d.stream(all, 0x80, "")
	if err != nil {
		return 0, err
	}
	free, left := int64(0), d.Size/d.cluster
	b := make([]byte, 1<<20)
	for off := int64(0); left > 0; off += int64(len(b)) {
		n, err := s.ReadAt(b, off)
		if n == 0 {
			return 0, err
		}
		for _, v := range b[:n] {
			if left < 8 {
				v |= 0xff << left
			}
			free += int64(8 - bits.OnesCount8(v))
			if left -= 8; left <= 0 {
				break
			}
		}
	}
	return free * d.cluster, nil
}

// Check tells whether Windows itself wants to check this disk at its next start
func (d *Disk) Check() (is bool, err error) {
	defer sound(&err)
	all, err := d.file(3)
	if err != nil {
		return false, err
	}
	s, err := d.stream(all, 0x70, "")
	if err != nil {
		return false, err
	}
	return s.here.u16(10)&1 != 0, nil
}
