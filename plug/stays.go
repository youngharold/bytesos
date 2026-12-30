// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sync"
	"time"
)

// A large file of a job can stay on the disk of this computer. Its program sees it in its
// folder as always, and maps it: the kernel reads what it touches, and may give up again what it
// does not need any more. So a model may be larger than the memory.
//
// On the disk it lies as plain bytes, see shelf.go. The kernel shows only files of a file system
// to a program, so there is one for each of them, with nothing in it but this file. It is made
// up here, 4 KB in memory, and says "the bytes are over there". Both can only be read.

const (
	stayBlock = 4096      // of such a file system
	staySize  = 16 << 20  // smaller files go into the memory
	stayPiece = 8 << 20   // comes into the memory before the disk is opened for it
	stayName  = "it"      // of the file
	stayFor   = time.Hour // without a job, as for files in the memory
)

// stay is a file on the disk that programs can use
type stay struct {
	lies
	path string // where they find it. Empty as long as nobody has read it through and found it good
	hide func()
	rate int       // MB a second, when it was read through
	last time.Time // somebody asked for it
}

func wholeBlocks(n int64) int64 { return (n + stayBlock - 1) / stayBlock * stayBlock }

// stayImage is the beginning of an EROFS, see Documentation/filesystems/erofs.rst and
// fs/erofs/erofs_fs.h of Linux: one folder, and in it one file that lies on a second device
func stayImage(size int64) []byte {
	const (
		super = 1024
		slots = super + 128 // where the second device is described
		dir   = slots + 128 // the folder, its names behind it
		file  = dir + 128
		names = "..." + stayName // ".", ".." and the file
		ways  = 3
	)
	b, le := make([]byte, stayBlock), binary.LittleEndian
	s := b[super:]
	le.PutUint32(s, 0xe0f5e1e2)
	s[12] = 12                      // blocks of 1<<12 bytes
	le.PutUint16(s[14:], dir/32)    // the number of a file says where it is described
	le.PutUint64(s[16:], 2)         // that many of them
	le.PutUint32(s[36:], 1)         // blocks on this device
	le.PutUint32(s[80:], 4|8)       // a file may lie elsewhere, and there is a list of devices
	le.PutUint16(s[86:], 1)         // with one more
	le.PutUint16(s[88:], slots/128) // here
	blocks := uint32(wholeBlocks(size) / stayBlock)
	copy(b[slots:], "file")
	le.PutUint32(b[slots+64:], blocks)

	d := b[dir:]
	le.PutUint16(d, 2<<1) // its content follows at once
	le.PutUint16(d[4:], 0o40555)
	le.PutUint16(d[6:], 2)
	le.PutUint32(d[8:], 12*ways+uint32(len(names)))
	le.PutUint32(d[20:], 1)
	at := 12 * ways
	for i, one := range []struct {
		name string
		of   uint64
		kind byte
	}{{".", dir / 32, 2}, {"..", dir / 32, 2}, {stayName, file / 32, 1}} {
		e := d[32+12*i:]
		le.PutUint64(e, one.of)
		le.PutUint16(e[8:], uint16(at))
		e[10] = one.kind
		at += copy(d[32+at:], one.name)
	}

	f := b[file:]
	le.PutUint16(f, 1|4<<1) // a long description, and its content lies in chunks
	le.PutUint16(f[4:], 0o100444)
	le.PutUint64(f[8:], uint64(size))
	le.PutUint16(f[16:], 31|0x20) // so large that one is enough
	le.PutUint32(f[20:], 2)
	le.PutUint32(f[44:], 1)
	le.PutUint16(f[64+2:], 1) // it is on the second device, from its beginning on
	return b
}

// taken is the list on the disk with the places of all files that are in use or on their way, and
// of those that somebody may still want
func (s *workshop) taken(k Kept) Kept {
	s.mu.Lock()
	defer s.mu.Unlock()
	held := Kept{Parts: maps.Clone(k.Parts)}
	for sum, x := range s.stays {
		held.Parts[sum+" "] = x.lies // not instead of the other: it may be a second copy
	}
	return held
}

// place finds room for a file, and forgets others that no job has if there is none
func (s *workshop) place(k Kept, size, from, to int64) (int64, error) {
	at, err := s.taken(k).room(wholeBlocks(size), from, to)
	if err != nil {
		s.mu.Lock()
		s.letGo(0)
		s.mu.Unlock()
		at, err = s.taken(k).room(wholeBlocks(size), from, to)
	}
	return at, err
}

// staying is where programs find this file on the disk, if it is there and good
func (s *workshop) staying(sum string) *stay {
	if x := s.stays[sum]; x != nil && x.path != "" { // s.mu is locked
		x.last = time.Now()
		return x
	}
	return nil
}

// find says where a file for a job is. rather is for one that should not lie in the memory.
// s.mu is locked.
func (s *workshop) find(sum string, rather bool) (path string, onDisk int64, err error) {
	path = filepath.Join(s.dir, "parts", sum)
	x := s.staying(sum)
	if _, err = os.Stat(path); err == nil && (x == nil || !rather) || x == nil {
		return path, 0, err
	}
	return x.path, x.Size, nil
}

// file is where one of a job lies that runs now
func (s *workshop) file(sum string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	path, _, _ := s.find(sum, false)
	return path
}

// pages is how many MB of its files on the disk a job is promised to have in the memory. s.mu
// is locked, and all files are here.
func (s *workshop) pages(j Job) int {
	all := int64(0)
	for _, sum := range j.Files {
		_, n, _ := s.find(sum, j.FilesMB > 0)
		all += n
	}
	mb := int((all + 1<<20 - 1) >> 20)
	if j.FilesMB > 0 {
		mb = min(mb, j.FilesMB)
	}
	return mb
}

// show makes a file on the disk one that programs can use, when it is good. What was read for that
// stays in the memory for now, as far as nobody else wants the room.
//
// mine is the entry of the one that has just written it. Nobody else may show a file that is on its way.
func (s *workshop) show(sum string, p lies, mine *stay) error {
	if s.lay == nil {
		return errors.New("it has no disk of its own")
	}
	s.showing.Lock()
	defer s.showing.Unlock()
	s.mu.Lock()
	x, now := s.staying(sum), s.stays[sum]
	s.mu.Unlock()
	if x != nil {
		return nil
	}
	if now != nil && now != mine {
		return errComing
	}
	path, hide, err := s.lay(sum, p)
	if err != nil {
		return err
	}
	began := time.Now()
	if err := sumOf(path, p.Size, sum); err != nil {
		hide()
		return err
	}
	rate := int(float64(p.Size>>20) / max(0.001, time.Since(began).Seconds()))
	s.mu.Lock()
	if now := s.stays[sum]; now != nil && now != mine { // it has begun since then
		s.mu.Unlock()
		hide()
		return errComing
	}
	defer s.mu.Unlock()
	if s.stays == nil {
		s.stays = map[string]*stay{}
	}
	s.stays[sum] = &stay{lies: p, path: path, hide: sync.OnceFunc(hide), rate: rate, last: time.Now()}
	return nil
}

var errComing = errors.New("this file is on its way already, or has just come")

var errDamaged = errors.New("its disk gives back something else than what was written")

func sumOf(path string, size int64, sum string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.CopyBuffer(struct{ io.Writer }{h}, struct{ io.Reader }{f}, make([]byte, 1<<20))
	if err != nil {
		return err
	}
	if n != size || hex.EncodeToString(h.Sum(nil)) != sum {
		return errDamaged
	}
	return nil
}

// receive puts a file on the disk that need not fit into the memory. It comes in pieces, and the
// disk is open only while one of them is written, never while it waits for the network.
func (s *workshop) receive(sum string, size int64, from io.Reader) (err error) {
	if s.disk == nil || s.lay == nil {
		return errors.New("it has no disk of its own")
	}
	p := lies{Size: size}
	var mine *stay
	s.keeping.Lock()
	err = s.read(func(d io.ReaderAt, room, keep int64) error {
		k, err := s.keptBy(d, room, keep)
		if err != nil {
			return err
		}
		s.mu.Lock()
		twice := s.stays[sum] != nil
		s.mu.Unlock()
		if twice { // both would think that the place is theirs
			return errComing
		}
		begin, end := shelfOf(room, keep)
		if p.At, err = s.place(k, size, begin, end); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.stays == nil {
			s.stays = map[string]*stay{}
		}
		mine = &stay{lies: p, last: time.Now()}
		s.stays[sum] = mine
		return nil
	})
	s.keeping.Unlock()
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			s.leave(sum, mine)
		}
		debug.FreeOSMemory() // else what this took is missing for the job that comes next
	}()
	home, h := s.whose(), sha256.New()
	b := make([]byte, min(stayPiece, wholeBlocks(size)))
	for at := int64(0); at < size; at += int64(len(b)) {
		n := min(int64(len(b)), size-at)
		if _, err := io.ReadFull(from, b[:n]); err != nil {
			return err
		}
		h.Write(b[:n])
		whole := wholeBlocks(n)
		clear(b[n:whole]) // so that the program sees nothing of what was there before
		s.keeping.Lock()
		err := s.disk(func(d disk, _, _ int64) error {
			if s.whose() != home {
				return errMoved
			}
			if _, err := d.WriteAt(b[:whole], p.At+at); err != nil {
				return err
			}
			return errors.Join(d.Sync(), d.Forget())
		})
		s.keeping.Unlock()
		if err != nil {
			return err
		}
	}
	if hex.EncodeToString(h.Sum(nil)) != sum {
		return errors.New("it arrived damaged")
	}
	return s.show(sum, p, mine)
}

// cool gives the memory back that holds pages of these files only because somebody has read them
// once. The kernel would do that by itself, but until then it keeps some 80 MB more for bad times,
// and says that so much less is free. s.mu is locked.
func (s *workshop) cool() {
	for _, x := range s.stays {
		if x.path != "" && s.forgets != nil {
			s.forgets(x.path)
		}
	}
}

// leave forgets a file that did not come whole. Its place is free then, unless a kept job has it.
func (s *workshop) leave(sum string, mine *stay) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stays[sum] == mine {
		delete(s.stays, sum)
	}
}

// letGo forgets the files on the disk that no job has and nobody has asked for since then. Their
// places are free, unless a kept job has them. s.mu is locked.
func (s *workshop) letGo(most time.Duration) {
	for _, sum := range s.unused(most) {
		s.stays[sum].hide()
		delete(s.stays, sum)
	}
}

// unused are those files. s.mu is locked.
func (s *workshop) unused(most time.Duration) (all []string) {
	used := map[string]bool{}
	for _, w := range s.all {
		for _, sum := range w.job.Files {
			used[sum] = true
		}
	}
	for sum, x := range s.stays {
		if !used[sum] && x.path != "" && time.Since(x.last) >= most {
			all = append(all, sum)
		}
	}
	return
}

// settle is what home asks for before it sends a file that shall stay on the disk: the file may lie
// there for a kept job, or be in the memory
func (s *workshop) settle(sum string) error {
	s.mu.Lock()
	x := s.staying(sum)
	s.mu.Unlock()
	if x != nil {
		return nil
	}
	if s.read == nil {
		return errors.New("it has no disk of its own")
	}
	var p lies
	if err := s.read(func(d io.ReaderAt, size, keep int64) error {
		k, err := s.keptBy(d, size, keep)
		if q, ok := k.Parts[sum]; ok && err == nil && q.clean(d, size, keep) {
			p = q
		}
		return err
	}); err != nil {
		return err
	}
	if p.Size > 0 {
		if err := s.show(sum, p, nil); err == nil {
			return nil
		}
	}
	f, err := os.Open(filepath.Join(s.dir, "parts", sum))
	if err != nil {
		return errNotHere
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return err
	}
	return s.receive(sum, i.Size(), f)
}

var errNotHere = errors.New("not here")

// clean says whether nothing of another file is seen at the end of this one: older versions
// of this program left the rest of its last block as it was
func (p lies) clean(d io.ReaderAt, size, keep int64) bool {
	from, to := shelfOf(size, keep)
	if p.At < from || p.Size < 1 || p.At%stayBlock != 0 || p.Size > to-p.At {
		return false
	}
	b := make([]byte, wholeBlocks(p.Size)-p.Size)
	_, err := d.ReadAt(b, p.At+p.Size)
	return err == nil && !slices.ContainsFunc(b, func(c byte) bool { return c != 0 })
}

// spare is how much memory a job with this name could have, if it took the place of the one that is
// there now. What was promised to the others does not count, also when they do not use it yet
func (s *workshop) spare(job string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	mb := s.left() - spareMB
	if w := s.all[job]; w != nil {
		now, _ := s.used(job)
		mb += now
		if w.w.Runs || w.w.Starts == 0 || w.job.Again { // as in left
			mb += max(0, w.job.MemoryMB+w.in.pages-now)
		}
	}
	return max(0, mb)
}

// use is what a computer can do for a file of this size, for home before it decides
func (s *workshop) use(w http.ResponseWriter, sum, job string) error {
	if sum == "" {
		return json.NewEncoder(w).Encode(map[string]int{"memory_mb": s.spare(job)})
	}
	var a struct {
		RoomMB int  `json:"room_mb"` // on the disk, in one piece
		Here   bool `json:"here"`    // it lies there already
		Rate   int  `json:"rate_mb_s,omitempty"`
		Loaded bool `json:"loaded,omitempty"` // it is in the memory, for a job without files_mb
	}
	if s.read == nil || s.lay == nil {
		return errors.New("it has no disk of its own")
	}
	if err := s.read(func(d io.ReaderAt, size, keep int64) error {
		k, err := s.keptBy(d, size, keep)
		if err != nil {
			return err
		}
		from, to := shelfOf(size, keep)
		_, a.Here = k.Parts[sum]
		held := s.taken(k)
		s.mu.Lock()
		for _, sum := range s.unused(0) {
			delete(held.Parts, sum+" ") // they make room, see place
		}
		s.mu.Unlock()
		a.RoomMB = int(held.widest(from, to) >> 20)
		return nil
	}); err != nil {
		return err
	}
	s.mu.Lock()
	if x := s.staying(sum); x != nil {
		a.Here, a.Rate = true, x.rate
	}
	_, err := os.Stat(filepath.Join(s.dir, "parts", sum))
	a.Loaded = err == nil && goodSum.MatchString(sum)
	s.mu.Unlock()
	return json.NewEncoder(w).Encode(a)
}

// widest is the largest place where nothing lies
func (k Kept) widest(from, to int64) (most int64) {
	for _, p := range slices.SortedFunc(maps.Values(k.Parts), func(a, b lies) int { return cmp.Compare(a.At, b.At) }) {
		most = max(most, p.At-from)
		from = max(from, (p.At+p.Size+1<<20-1)>>20<<20)
	}
	return max(most, to-from)
}
