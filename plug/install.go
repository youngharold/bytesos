package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"bytesos/programs/keep"
)

// Installing puts the same bytes on a disk from which the plug starts a
// computer, so whatever started from the plug starts from the disk as well.
// Behind them is a part for what this computer keeps for itself.
//
// The first sector of the disk is the switch. It is cleared before anything
// else and written last, when everything behind it was read back and is right.
// A power cut in between leaves a disk that does not start at all, and the plug
// can do the job again. It never leaves half a system.

const (
	sector     = 512
	firstPart  = 2048 // where the part with the system begins, as on the plug
	recordRoom = 1 << 20
	smallest   = 1 << 30
	markAt     = 0x1b8
	tableAt    = 0x1be
)

var mark = []byte("BYTS")

type disk interface {
	io.ReaderAt
	io.WriterAt
	Sync() error
	// Forget makes the next reading come from the disk and not from memory
	Forget() error
}

// Own is what an installed computer keeps: who it is, and whom it obeys.
type Own struct {
	Key  string `json:"key"`
	Home string `json:"home"`
	// The phone that put BytesOS there, when it is not the home itself. See friends in lasting.go
	Phone string `json:"phone,omitempty"`
	// Which system runs, see places.go
	Use    int `json:"use,omitempty"`
	Fine   int `json:"fine,omitempty"`
	Starts int `json:"starts,omitempty"`
}

// install writes our system on a disk and makes it start from there. also writes
// down what else it should keep, before it starts from this disk.
func install(d disk, size int64, image io.ReaderAt, length int64, own Own, also ...func(d disk, keep int64) error) error {
	first := make([]byte, sector)
	if _, err := image.ReadAt(first, 0); err != nil {
		return err
	}
	parts, err := partitions(first)
	if err != nil || len(parts) != 1 || parts[0].from != firstPart || (parts[0].from+parts[0].sectors)*sector != length {
		return errors.New("that is no drive of BytesOS")
	}
	if size < smallest {
		return errors.New("the disk is too small")
	}
	clearAt := func(at, n int64) error { _, err := d.WriteAt(make([]byte, n), at); return err }
	before, was := keepsAt(d) // an earlier installation may have kept its things elsewhere
	// The old table has a copy at the end of the disk, and so has the note of a RAID
	for _, step := range []func() error{
		func() error { return clearAt(0, sector) },
		d.Sync, // from here on it does not start any more, so the rest may go
		func() error { return clearAt(sector, 33*sector) },
		func() error { return clearAt(size-raidNotes*sector, raidNotes*sector) },
		func() error {
			if was != nil || before+recordRoom > size {
				return nil
			}
			return clearAt(before, recordRoom)
		},
	} {
		if err := step(); err != nil {
			return err
		}
	}
	b := make([]byte, 1<<20)
	each := func(do func(at int64, b []byte) error) error {
		for at := int64(sector); at < length; at += int64(len(b)) {
			c := b[:min(int64(len(b)), length-at)]
			if _, err := image.ReadAt(c, at); err != nil && err != io.EOF {
				return err
			}
			if err := do(at, c); err != nil {
				return err
			}
		}
		return nil
	}
	if err := each(func(at int64, b []byte) error { _, err := d.WriteAt(b, at); return err }); err != nil {
		return err
	}
	keep := (length + 1<<20 - 1) >> 20 << 20
	if err := clearAt(keep, recordRoom); err != nil {
		return err
	}
	// The jobs of whoever had this computer before are not ours
	if from, to := shelfOf(size, keep); from < to {
		if err := clearAt(from-2*listRoom, 2*listRoom); err != nil {
			return err
		}
		if err := clearAt(to, 2*littleRoom); err != nil {
			return err
		}
	}
	for range 2 { // into both places
		if err := putOwn(d, keep, own); err != nil {
			return err
		}
	}
	for _, do := range also {
		if err := do(d, keep); err != nil {
			return err
		}
	}
	if err := errors.Join(d.Sync(), d.Forget()); err != nil {
		return err
	}
	c := make([]byte, len(b))
	if err := each(func(at int64, b []byte) error {
		if _, err := d.ReadAt(c[:len(b)], at); err != nil {
			return err
		}
		if !bytes.Equal(b, c[:len(b)]) {
			return fmt.Errorf("the disk gives back something else near byte %d", at)
		}
		return nil
	}); err != nil {
		return err
	}
	if got, err := getOwn(d, keep); err != nil || got != own {
		return fmt.Errorf("the disk does not keep the key: %v", err)
	}
	// 0xef: a disk that starts a computer the new way needs this type
	first[tableAt+4] = 0xef
	rest := min((size-keep)/sector, 1<<32-1-keep/sector)
	p := first[tableAt+16:]
	copy(p, []byte{0, 0xfe, 0xff, 0xff, 0xda, 0xfe, 0xff, 0xff})
	binary.LittleEndian.PutUint32(p[8:], uint32(keep/sector))
	binary.LittleEndian.PutUint32(p[12:], uint32(rest))
	if _, err := d.WriteAt(first, 0); err != nil {
		return err
	}
	if err := errors.Join(d.Sync(), d.Forget()); err != nil {
		return err
	}
	if _, err := d.ReadAt(c[:sector], 0); err != nil || !bytes.Equal(c[:sector], first) {
		return fmt.Errorf("the disk does not keep its first sector: %v", err)
	}
	return nil
}

type part struct {
	kind          byte
	from, sectors int64
}

// partitions reads the table in the first sector of a disk of ours
func partitions(first []byte) (all []part, err error) {
	if len(first) != sector || first[510] != 0x55 || first[511] != 0xaa || !bytes.Equal(first[markAt:markAt+4], mark) {
		return nil, errors.New("not one of ours")
	}
	for i := range 4 {
		e := first[tableAt+16*i:]
		if e[4] != 0 {
			all = append(all, part{e[4], int64(binary.LittleEndian.Uint32(e[8:])), int64(binary.LittleEndian.Uint32(e[12:]))})
		}
	}
	return all, nil
}

// ownOf says who this computer is, when BytesOS is installed on the disk.
func ownOf(d io.ReaderAt) (Own, error) {
	at, err := keepsAt(d)
	if err != nil {
		return Own{}, err
	}
	return getOwn(d, at)
}

// hasOwn says whether BytesOS is on the disk, and looks at nothing but two marks for that
func hasOwn(d io.ReaderAt) bool {
	at, err := keepsAt(d)
	if err != nil {
		return false
	}
	b := make([]byte, sector)
	for i := range int64(2) {
		if _, err := d.ReadAt(b, at+i*place); err == nil && bytes.HasPrefix(b, recordMark) {
			return true
		}
	}
	return false
}

// keepsAt is the place on the disk for what this computer keeps
func keepsAt(d io.ReaderAt) (int64, error) {
	first := make([]byte, sector)
	if _, err := d.ReadAt(first, 0); err != nil {
		return 0, err
	}
	parts, err := partitions(first)
	if err != nil {
		return 0, err
	}
	if len(parts) != 2 || parts[1].kind != 0xda {
		return 0, errors.New("nothing is installed there")
	}
	return parts[1].from * sector, nil
}

// What a computer keeps is written into one of two places, in turns. A power cut
// can only hit the one that is not in use.
const place = 64 << 10

var recordMark = []byte("BytesOS own 1\n\x00\x00")

// record is something that is written there, each time into the other place
type record struct {
	at, room int64 // of the first one, and for each of the two
	mark     []byte
}

func ownRecord(at int64) record { return record{at, place, recordMark} }

func putOwn(d disk, at int64, own Own) error { return ownRecord(at).put(d, own) }

func getOwn(d io.ReaderAt, at int64) (own Own, err error) {
	found, err := ownRecord(at).get(d, &own)
	if err == nil && !found {
		err = errors.New("nothing is kept there")
	}
	return own, err
}

// forget leaves nothing of it on the disk, also not what it said before
func (r record) forget(d disk) error {
	if _, err := d.WriteAt(make([]byte, 2*r.room), r.at); err != nil {
		return err
	}
	return d.Sync()
}

func (r record) put(d disk, v any) error {
	_, turn, _ := r.latest(d)
	turn++
	j, err := keep.Written(v)
	if err != nil {
		return err
	}
	b := append([]byte(nil), r.mark...)
	b = binary.LittleEndian.AppendUint64(b, turn)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(j)))
	b = append(b, j...)
	s := sha256.Sum256(b)
	b = append(b, s[:]...)
	b = append(b, make([]byte, (sector-len(b)%sector)%sector)...)
	if int64(len(b)) > r.room {
		return errors.New("too much to keep")
	}
	if _, err := d.WriteAt(b, r.at+int64(turn%2)*r.room); err != nil {
		return err
	}
	return d.Sync()
}

func (r record) get(d io.ReaderAt, v any) (found bool, err error) {
	j, turn, err := r.latest(d)
	if err != nil || turn == 0 {
		return false, err
	}
	return true, json.Unmarshal(j, v)
}

func (r record) latest(d io.ReaderAt) (j []byte, turn uint64, err error) {
	for i := range int64(2) {
		b := make([]byte, r.room)
		if _, e := d.ReadAt(b, r.at+i*r.room); e != nil {
			err = e
			continue
		}
		h := len(r.mark)
		n := int(binary.LittleEndian.Uint32(b[h+8:]))
		if !bytes.HasPrefix(b, r.mark) || n < 0 || h+12+n+32 > len(b) {
			continue
		}
		if s := sha256.Sum256(b[:h+12+n]); !bytes.Equal(s[:], b[h+12+n:h+12+n+32]) {
			continue
		}
		if t := binary.LittleEndian.Uint64(b[h:]); t > turn {
			j, turn = b[h+12:h+12+n], t
		}
	}
	if turn != 0 { // one good copy is enough
		err = nil
	}
	return
}

// paper is a disk that is only a file, for tests
type paper struct{ *os.File }

func (paper) Forget() error { return nil }
