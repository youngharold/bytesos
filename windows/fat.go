package windows

import (
	"errors"
	"io"
	"strings"
	"unicode/utf16"
)

// The part of a disk from which a computer starts the new way (UEFI) is a FAT. Here is just
// enough of it to see which files are there. It reads through the same careful bytes as the
// rest: whatever lies on a disk is a stranger.

type fat struct {
	r       io.ReaderAt
	size    int64
	cluster int64
	data    int64 // where the second cluster lies
	table   int64
	wide    int64 // bytes of the table for each cluster: 4 or 2
	count   int64 // of clusters
	root    int64 // the first cluster of the top folder, or 0 when it has a place of its own
	rootAt  int64
	rootLen int64
}

// openFAT is for FAT32 and FAT16. The small FAT12 is not used for this.
func openFAT(r io.ReaderAt, size int64) (f *fat, err error) {
	defer sound(&err)
	b := make(raw, 512)
	if _, err := r.ReadAt(b, 0); err != nil {
		return nil, err
	}
	sector, per, kept, tables := int64(b.u16(11)), int64(b[13]), int64(b.u16(14)), int64(b[16])
	long, all := int64(b.u16(22)), int64(b.u16(19))
	if long == 0 {
		long = int64(b.u32(36))
	}
	if all == 0 {
		all = int64(b.u32(32))
	}
	if b[510] != 0x55 || b[511] != 0xaa || sector != 512 && sector != 4096 || per == 0 || per&(per-1) != 0 || kept == 0 || tables < 1 || tables > 2 || long == 0 || all == 0 || all*sector > size {
		return nil, ErrOther
	}
	f = &fat{r: r, size: size, cluster: per * sector, table: kept * sector, wide: 2}
	f.rootAt, f.rootLen = (kept+tables*long)*sector, int64(b.u16(17))*32
	f.data = f.rootAt + (f.rootLen+sector-1)/sector*sector
	f.count = (all*sector - f.data) / f.cluster
	if f.count >= 65525 {
		if f.wide, f.root = 4, int64(b.u32(44)); f.rootLen != 0 || f.root < 2 {
			return nil, ErrOther
		}
	} else if f.count < 4085 || f.rootLen == 0 {
		return nil, ErrOther
	}
	return f, nil
}

func (f *fat) next(n int64) (int64, error) {
	b := make(raw, f.wide)
	if _, err := f.r.ReadAt(b, f.table+n*f.wide); err != nil {
		return 0, err
	}
	if f.wide == 4 {
		return int64(b.u32(0) & 0x0fffffff), nil
	}
	return int64(b.u16(0)), nil
}

const mostFolder = 4 << 20 // nobody keeps more names beside the start files

// folder reads all of one folder
func (f *fat) folder(n int64) (all raw, err error) {
	if n == 0 {
		all = make(raw, f.rootLen)
		_, err = f.r.ReadAt(all, f.rootAt)
		return
	}
	for n >= 2 && n < f.count+2 {
		if len(all) >= mostFolder {
			return nil, errors.New("a folder that does not end")
		}
		b := make(raw, f.cluster)
		if _, err := f.r.ReadAt(b, f.data+(n-2)*f.cluster); err != nil {
			return nil, err
		}
		all = append(all, b...)
		if n, err = f.next(n); err != nil {
			return nil, err
		}
	}
	return all, nil
}

// find looks for one name. FAT keeps a short one for each, and a long one before it when
// that is not enough.
func (f *fat) find(in int64, name string) (at, size int64, folder, ok bool, err error) {
	all, err := f.folder(in)
	if err != nil {
		return 0, 0, false, false, err
	}
	var long []uint16
	for ; len(all) >= 32 && all[0] != 0; all = all[32:] {
		e := all[:32]
		if e[0] == 0xe5 {
			long = nil
			continue
		}
		if e[11]&0x3f == 0x0f { // a piece of a long name, the last one first
			var p []uint16
			for _, i := range []int{1, 3, 5, 7, 9, 14, 16, 18, 20, 22, 24, 28, 30} {
				if c := e.u16(i); c == 0 {
					break
				} else {
					p = append(p, uint16(c))
				}
			}
			if long = append(p, long...); len(long) > 300 {
				long = nil
			}
			continue
		}
		short := strings.TrimRight(string(e[:8]), " ")
		if x := strings.TrimRight(string(e[8:11]), " "); x != "" {
			short += "." + x
		}
		if e[11]&8 == 0 && (strings.EqualFold(short, name) || strings.EqualFold(string(utf16.Decode(long)), name)) {
			at = int64(e.u16(26))
			if f.wide == 4 {
				at |= int64(e.u16(20)) << 16
			}
			return at, int64(e.u32(28)), e[11]&0x10 != 0, true, nil
		}
		long = nil
	}
	return 0, 0, false, false, nil
}

// Starts says which of these files are there and not empty. Their names have / between the
// folders, and large and small letters are the same.
func Starts(r io.ReaderAt, size int64, names ...string) (there []bool, err error) {
	defer sound(&err)
	f, err := openFAT(r, size)
	if err != nil {
		return nil, err
	}
	there = make([]bool, len(names))
	for i, name := range names {
		in, parts := f.root, strings.Split(name, "/")
		for k, p := range parts {
			at, long, folder, ok, err := f.find(in, p)
			if err != nil {
				return nil, err
			}
			last := k == len(parts)-1
			if !ok || folder == last || at < 2 {
				break
			}
			if in = at; last {
				there[i] = long > 0
			}
		}
	}
	return there, nil
}
