package windows

import "bytes"

// Mark is one bit with which Windows notes that this disk has to be checked. When it finds
// that at a start, it does so before anything else (autochk). The bit stands in the third
// description of the table of files, and once more in the copy of its beginning.
type Mark struct {
	At   []int64 // where that description lies on this part of the disk, and then its copy
	Size int     // of each of them
	Bit  int     // it is the lowest one of the byte there
}

// Mark finds the place, to set that bit from outside
func (d *Disk) Mark() (m Mark, err error) {
	defer sound(&err)
	const number = 3
	m.Size = d.record
	at, err := d.mft.place(number * int64(d.record))
	if err != nil {
		return m, err
	}
	b := make(raw, d.record)
	if _, err := d.r.ReadAt(b, at); err != nil {
		return m, err
	}
	was := bytes.Clone(b)
	if err := mend(b, "FILE"); err != nil {
		return m, err
	}
	for o := b.u16(0x14); ; {
		kind, n := b.u32(o), int(b.u32(o+4))
		if kind == 0xffffffff || n < 24 {
			return m, ErrMissing
		}
		if kind == 0x70 && b[o+8] == 0 && b.u32(o+0x10) >= 12 {
			m.Bit = o + b.u16(o+0x14) + 10
			break
		}
		o += n
	}
	if m.Bit >= len(b) || m.Bit%512 > 509 { // the last two bytes of each 512 stand elsewhere
		return m, errBroken
	}
	m.At = []int64{at}
	all, err := d.file(1)
	if err != nil {
		return m, nil
	}
	copied, err := d.stream(all, 0x80, "")
	if err != nil {
		return m, nil
	}
	if at, err = copied.place(number * int64(d.record)); err != nil {
		return m, nil
	}
	if _, err := d.r.ReadAt(b, at); err == nil && bytes.Equal(b, was) {
		m.At = append(m.At, at)
	}
	return m, nil
}

// place is where this byte of a file lies on the disk
func (s *Stream) place(off int64) (int64, error) {
	c := s.d.cluster
	for _, r := range s.runs {
		if r.at > 0 && off/c >= r.from && off/c < r.from+r.n && off+int64(s.d.record) <= (r.from+r.n)*c {
			return r.at*c + off - r.from*c, nil
		}
	}
	return 0, errBroken
}
