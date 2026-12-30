package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// An installed computer can keep jobs of its home, so that they go on after a
// restart. They lie on its disk behind the two places for systems: a list,
// written in turns into two places as in install.go, and behind it the files as
// plain bytes. A file is good only when its sum is right, and the new list is
// written last, so a power cut leaves the old jobs or the new ones.

const (
	listRoom  = 1 << 20         // for each of the two
	mostTries = 2               // starts in a row that did not last. Fewer than mostStarts: a bad job must not cost a good system its place
	lasts     = 5 * time.Minute // a start that was good
)

var listMark = []byte("BytesOS jobs 1\n\x00")

type lies struct {
	At   int64 `json:"at"` // in bytes, from the beginning of the disk
	Size int64 `json:"size"`
}

type Kept struct {
	Home  string          `json:"home"` // whose they are
	Jobs  map[string]Job  `json:"jobs"`
	Parts map[string]lies `json:"parts"` // by their sum
	Tries int             `json:"tries,omitempty"`
}

func listAt(keep int64) record { return record{placeAt(keep, 3), listRoom, listMark} }

// shelfOf is the room for the files on a disk of this size. Behind it are the small
// programs, see little.go
func shelfOf(size, keep int64) (from, to int64) {
	return placeAt(keep, 3) + 2*listRoom, (size-33*sector)>>20<<20 - 2*littleRoom
}

func keptOn(d io.ReaderAt, size, keep int64) (k Kept, err error) {
	if from, to := shelfOf(size, keep); from >= to {
		return k, errors.New("its disk is too small to keep a job")
	}
	_, err = listAt(keep).get(d, &k)
	if k.Jobs == nil {
		k.Jobs = map[string]Job{}
	}
	if k.Parts == nil {
		k.Parts = map[string]lies{}
	}
	return k, err
}

// room finds a place for n bytes where nothing lies
func (k Kept) room(n, from, to int64) (int64, error) {
	for _, p := range slices.SortedFunc(maps.Values(k.Parts), func(a, b lies) int { return cmp.Compare(a.At, b.At) }) {
		if p.At-from >= n {
			break
		}
		from = max(from, (p.At+p.Size+1<<20-1)>>20<<20)
	}
	if to-from < n {
		return 0, fmt.Errorf("its disk has no room for %d MB more", n>>20+1)
	}
	return from, nil
}

// tidy forgets the files that no job uses
func (k Kept) tidy() {
	used := map[string]bool{}
	for _, j := range k.Jobs {
		for _, sum := range j.Files {
			used[sum] = true
		}
	}
	maps.DeleteFunc(k.Parts, func(sum string, _ lies) bool { return !used[sum] })
}

func (p lies) good(d io.ReaderAt, sum string) bool {
	h := sha256.New()
	_, err := io.CopyBuffer(h, struct{ io.Reader }{io.NewSectionReader(d, p.At, p.Size)}, make([]byte, 1<<20))
	return err == nil && hex.EncodeToString(h.Sum(nil)) == sum
}

func putPart(d disk, p lies, sum, file string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	b := make([]byte, 1<<20)
	for at := int64(0); at < p.Size; at += int64(len(b)) { // whole blocks, see stays.go
		n := min(int64(len(b)), p.Size-at)
		if _, err := io.ReadFull(f, b[:n]); err != nil {
			return err
		}
		whole := wholeBlocks(n)
		clear(b[n:whole])
		if _, err := d.WriteAt(b[:whole], p.At+at); err != nil {
			return err
		}
	}
	if err := errors.Join(d.Sync(), d.Forget()); err != nil {
		return err
	}
	if !p.good(d, sum) {
		return errors.New("its disk gives back something else than what was written")
	}
	return nil
}

// change changes the list, when do has done its part. The disk is open for one
// change at a time, so two of them never mix.
func (s *workshop) change(do func(d disk, k Kept, from, to int64) (Kept, error)) error {
	if s.disk == nil {
		return errors.New("it has no disk of its own")
	}
	return s.disk(func(d disk, size, keep int64) error {
		k, err := s.keptBy(d, size, keep)
		if err != nil {
			return err
		}
		before, _ := json.Marshal(k)
		from, to := shelfOf(size, keep)
		if k, err = do(d, k, from, to); err != nil {
			return err
		}
		if now, _ := json.Marshal(k); string(now) == string(before) {
			return nil
		}
		// Twice, so that both copies say the same. Otherwise one bad spot on the disk
		// could bring back a job that has been ended
		if err := listAt(keep).put(d, k); err != nil {
			return err
		}
		return listAt(keep).put(d, k)
	})
}

// keptBy is the list, as far as it is from this computer's home
func (s *workshop) keptBy(d io.ReaderAt, size, keep int64) (Kept, error) {
	k, err := keptOn(d, size, keep)
	home := s.whose()
	if err == nil && k.Home != home {
		k = Kept{Jobs: map[string]Job{}, Parts: map[string]lies{}}
	}
	k.Home = home
	return k, err
}

// store puts a job and its files on the disk, one file at a time, so that
// others get their turn in between
func (s *workshop) store(name string, w *work) error {
	j := w.job
	s.keeping.Lock()
	defer s.keeping.Unlock()
	mine := map[string]lies{}
	for _, sum := range j.Files {
		if _, ok := mine[sum]; ok {
			continue
		}
		if err := s.change(func(d disk, k Kept, from, to int64) (Kept, error) {
			k.Tries = 0 // home is here, so this start is a good one
			s.mu.Lock()
			x := s.staying(sum)
			s.mu.Unlock()
			if x != nil { // it was read through already
				mine[sum] = x.lies
				return k, nil
			}
			if p, ok := k.Parts[sum]; ok && p.good(d, sum) {
				mine[sum] = p
				return k, nil
			}
			file := filepath.Join(s.dir, "parts", sum)
			i, err := os.Stat(file)
			if err != nil {
				return k, err
			}
			// What the list on the disk uses is not touched before the new one is written
			held := s.taken(k)
			maps.Copy(held.Parts, mine)
			p := lies{Size: i.Size()}
			if p.At, err = held.room(wholeBlocks(p.Size), from, to); err != nil {
				return k, err
			}
			if err := putPart(d, p, sum, file); err != nil {
				return k, err
			}
			mine[sum] = p
			return k, nil
		}); err != nil {
			return err
		}
	}
	begun := false
	err := s.change(func(_ disk, k Kept, _, _ int64) (Kept, error) {
		// From here on whoever ends it also takes it off the disk
		s.mu.Lock()
		here := s.all[name] == w
		if here {
			if s.kept == nil {
				s.kept = map[string]string{}
			}
			s.kept[name] = ""
		}
		s.mu.Unlock()
		if !here {
			return k, errors.New("it was ended meanwhile")
		}
		maps.Copy(k.Parts, mine)
		k.Jobs[name] = j
		k.tidy()
		begun = true
		return k, nil
	})
	if err != nil && begun { // so that ending it also takes it off the disk
		s.why(name, "it is not certain that it comes back: "+err.Error())
	}
	return err
}

// forget takes a job off the disk
func (s *workshop) forget(name string) error {
	if !s.isKept(name) {
		return nil
	}
	err := s.change(func(_ disk, k Kept, _, _ int64) (Kept, error) {
		delete(k.Jobs, name)
		k.tidy()
		return k, nil
	})
	if err == nil {
		s.mu.Lock()
		delete(s.kept, name)
		s.mu.Unlock()
	}
	return err
}

const soon = "it begins again in a moment"

// waits says whether a job still is to begin again. Home may have ended it
// meanwhile, or sent another one with its name.
func (s *workshop) waits(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.kept[name] == soon
}

// startNew starts what home has sent just now. It comes before an older one
// with this name that is still on its way from the disk.
func (s *workshop) startNew(name string, j Job) (*work, error) {
	s.starting.Lock()
	defer s.starting.Unlock()
	if err := s.start(name, j); err != nil {
		return nil, err
	}
	if s.waits(name) {
		s.why(name, "")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.all[name]; w != nil {
		return w, nil
	}
	return nil, errors.New("it was ended meanwhile")
}

// why notes that a job lies on the disk, and the reason when it does not run
func (s *workshop) why(name, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kept == nil {
		s.kept = map[string]string{}
	}
	s.kept[name] = reason
}

// running is the job with this name, if there is one
func (s *workshop) running(name string) *work {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.all[name]
}

func (s *workshop) isKept(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.kept[name]
	return ok
}

// goOn begins the jobs on the disk again after a start, unless there is a
// reason to wait. If a job is what stops this computer, it must not do so for
// ever: after two starts in a row that did not last, the jobs wait for one.
func (s *workshop) goOn(wait string) {
	if s.read == nil || s.disk == nil {
		return
	}
	defer s.news()
	var k Kept
	// Only to look, so that the disk stays locked when there is nothing to do
	if err := s.read(func(d io.ReaderAt, size, keep int64) (err error) {
		s.knowHub(d, keep)
		k, err = s.keptBy(d, size, keep)
		return
	}); err != nil {
		s.tell("the jobs on the disk cannot be read: %v", err)
		s.mu.Lock()
		s.unread = err.Error()
		s.mu.Unlock()
		return
	}
	if len(k.Jobs) == 0 {
		return
	}
	if wait == "" {
		if err := s.change(func(_ disk, now Kept, _, _ int64) (Kept, error) {
			if now.Tries++; now.Tries > mostTries {
				wait, now.Tries = "this computer has stopped soon after its last two starts. Send it again, or start the computer again", 0
			}
			k = now
			return now, nil
		}); err != nil { // nobody would count
			wait = "its disk cannot be written: " + err.Error()
		}
	}
	names := slices.Sorted(maps.Keys(k.Jobs))
	for _, name := range names {
		s.why(name, cmp.Or(wait, soon))
	}
	if wait != "" {
		return
	}
	// Right after a start less memory is free than a minute later. What had room before must not
	// stay away for that, so whoever finds none is asked again for two minutes
	for round := 1; len(names) > 0; round++ {
		var later []string
		for _, name := range names {
			if !s.waits(name) {
				continue
			}
			err := s.back(k, name)
			if none := noRoom(""); errors.As(err, &none) && round < 40 && s.waits(name) {
				later = append(later, name)
				continue
			}
			reason := ""
			if err != nil {
				reason = err.Error()
				s.tell("%s does not go on: %v", name, err)
			}
			if s.waits(name) {
				s.why(name, reason)
			}
		}
		if names = later; len(names) > 0 {
			time.Sleep(3 * cmp.Or(s.pause, time.Second))
		}
	}
	time.AfterFunc(lasts, s.settled)
}

// back brings the files of a job into the memory and starts it
func (s *workshop) back(k Kept, name string) error {
	j := k.Jobs[name]
	err := s.read(func(d io.ReaderAt, size, keep int64) error {
		from, to := shelfOf(size, keep)
		for _, sum := range j.Files {
			p, ok := k.Parts[sum]
			if !ok || p.At < from || p.Size < 1 || p.Size > to-p.At {
				return errors.New("a file is missing on its disk")
			}
			if s.has(sum) {
				continue
			}
			// A large one stays where it is, if this kernel can show it from there
			if p.Size >= staySize && sum != j.Files[j.Run[0]] && p.clean(d, size, keep) {
				if err := s.show(sum, p, nil); err == nil {
					continue
				} else if j.FilesMB > 0 || err == errDamaged {
					return fmt.Errorf("a file on its disk: %w", err)
				} else if s.lay != nil {
					s.tell("%v", err)
				}
			}
			if err := s.take(sum, p.Size, struct{ io.Reader }{io.NewSectionReader(d, p.At, p.Size)}); err != nil {
				return fmt.Errorf("a file on its disk: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	s.starting.Lock()
	defer s.starting.Unlock()
	if !s.waits(name) {
		return nil
	}
	return s.start(name, j)
}

// settled says that this start was a good one, or that it ends on purpose
func (s *workshop) settled() {
	s.mu.Lock()
	none := len(s.kept) == 0
	s.mu.Unlock()
	if none {
		return
	}
	if err := s.change(func(_ disk, k Kept, _, _ int64) (Kept, error) { k.Tries = 0; return k, nil }); err != nil {
		s.tell("the jobs on the disk: %v", err)
	}
}

func (s *workshop) tell(format string, a ...any) {
	if s.say != nil {
		s.say(format, a...)
	}
}
