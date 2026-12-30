package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	wire "bytesos/cable"
)

// An installed computer always starts the system that the phone put on its disk.
// That one is never changed from afar. It is small and knows two more places on
// the disk, each for a newer system that came over the network. If one of them
// is to run, the first system starts it from memory, as the door does. So an
// update that does not work can never leave a computer that does not start: the
// first system is still there, and so is the last one that was fine.

const (
	placeRoom  = 384 << 20 // for each of the two
	mostStarts = 3         // of one that was fine before, until it is given up
)

// byHome is the place of a system in the memory that came from the home of an
// installed computer. One from the phone or a stick is only in "memory".
const byHome = "memory-home"

var placeMark = []byte("BytesOS place 1\n")

// next says which system runs now: 0 is the first one, the one that decides.
// It gives back what has to be written down before the other one starts.
func (o Own) next() (int, Own) {
	if o.Use != 0 && o.Use != o.Fine { // it was tried once, and nobody said that it is fine
		o.Use, o.Starts = o.Fine, 0
	}
	if o.Use != 0 && o.Starts >= mostStarts {
		o.Use, o.Fine, o.Starts = 0, 0, 0
	}
	if o.Use != 0 {
		o.Starts++
	}
	return o.Use, o
}

// try is written down before a new system in this place starts for the first time
func (o Own) try(place int) Own { o.Use, o.Starts = place, 1; return o }

// fine is written down when home has reached it, or it has run for a while
func (o Own) fine(place int) Own { o.Use, o.Fine, o.Starts = place, place, 0; return o }

// spare is the place for the next new system
func (o Own) spare() int {
	if o.Fine == 1 {
		return 2
	}
	return 1
}

func placeAt(keep int64, n int) int64 { return keep + recordRoom + int64(n-1)*placeRoom }

// putPlace writes a system into a place. Its first sector comes last.
func putPlace(d disk, size, keep int64, n int, files ...string) error {
	at := placeAt(keep, n)
	if n < 1 || n > 2 || size < placeAt(keep, 3) {
		return errors.New("the disk is too small for a second system")
	}
	if _, err := d.WriteAt(make([]byte, sector), at); err != nil {
		return err
	}
	if err := d.Sync(); err != nil {
		return err
	}
	head := append([]byte(nil), placeMark...)
	to := at + sector
	for _, name := range files {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		h := sha256.New()
		b := make([]byte, 1<<20)
		all := int64(0)
		for {
			k, err := io.ReadFull(f, b)
			if k > 0 {
				h.Write(b[:k])
				all += int64(k)
				whole := (k + sector - 1) / sector * sector
				clear(b[k:whole])
				if to+int64(whole) > at+placeRoom {
					err = errors.New("the system is too large")
				} else if _, e := d.WriteAt(b[:whole], to); e != nil {
					err = e
				} else {
					to += int64(whole)
				}
			}
			if err == io.EOF || err == io.ErrUnexpectedEOF {
				break
			}
			if err != nil {
				f.Close()
				return err
			}
		}
		f.Close()
		head = binary.LittleEndian.AppendUint64(head, uint64(all))
		head = h.Sum(head)
	}
	s := sha256.Sum256(head)
	head = append(head, s[:]...)
	head = append(head, make([]byte, sector-len(head))...)
	if err := errors.Join(d.Sync(), d.Forget()); err != nil {
		return err
	}
	if err := readPlace(d, at, head, nil); err != nil {
		return err
	}
	_, err := d.WriteAt(head, at)
	return errors.Join(err, d.Sync(), d.Forget())
}

// getPlace brings the kernel and the system of a place into two files. They are
// good only when every byte is the one that was written.
func getPlace(d io.ReaderAt, keep int64, n int, dir string) (kernel, system string, err error) {
	head := make([]byte, sector)
	at := placeAt(keep, n)
	if _, err := d.ReadAt(head, at); err != nil {
		return "", "", err
	}
	kernel, system = filepath.Join(dir, "kernel"), filepath.Join(dir, "system")
	return kernel, system, readPlace(d, at, head, []string{kernel, system})
}

func readPlace(d io.ReaderAt, at int64, head []byte, to []string) error {
	h := len(placeMark)
	const each = 8 + sha256.Size
	s := sha256.Sum256(head[:h+2*each])
	if !bytes.HasPrefix(head, placeMark) || !bytes.Equal(s[:], head[h+2*each:h+2*each+len(s)]) {
		return errors.New("there is no system in this place")
	}
	from := at + sector
	for i := range 2 {
		e := head[h+i*each:]
		n := int64(binary.LittleEndian.Uint64(e))
		if n < 1 || from+n > at+placeRoom {
			return errors.New("there is no system in this place")
		}
		sum := sha256.New()
		w := io.Writer(sum)
		if to != nil {
			f, err := os.OpenFile(to[i], os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return err
			}
			defer f.Close()
			w = io.MultiWriter(sum, f)
		}
		if _, err := io.CopyBuffer(struct{ io.Writer }{w}, io.NewSectionReader(d, from, n), make([]byte, 1<<20)); err != nil {
			return err
		}
		if !bytes.Equal(sum.Sum(nil), e[8:each]) {
			return fmt.Errorf("file %d of it is damaged", i+1)
		}
		from += (n + sector - 1) / sector * sector
	}
	return nil
}

// nextLine is the start line of the next system. When the kernel has a fault, it
// must not stand there and wait for a person: it starts the computer again, and
// then the system before this one comes back.
//
// Whose stick it was counts only for a system that came through the door of the
// stick. One that its own home sends listens to its own home.
//
// guest is a home that somebody has let in at the keyboard. The next system runs in the
// same start, so it is the home of that one as well.
func nextLine(now, place, guest string) string {
	if guest != "" && place == "memory" && guestOf(now) == nil {
		now += " plug.home=" + guest
	}
	words := slices.DeleteFunc(strings.Fields(now), func(w string) bool {
		return (strings.HasPrefix(w, "plug.home=") || strings.HasPrefix(w, loadMark) || w == carried || w == overCable || strings.HasPrefix(w, wire.From) || strings.HasPrefix(w, wire.Mark)) && place != "memory" || strings.HasPrefix(w, "plug.place=") || strings.HasPrefix(w, "panic=") || strings.HasPrefix(w, "oops=")
	})
	return strings.Join(append(words, "plug.place="+place, "panic=20", "oops=panic"), " ")
}
