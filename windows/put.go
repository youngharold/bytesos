package windows

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

// Put takes a copy in and writes its files below one folder. What comes in is not
// trusted: no name in it leads out of the folder.
type Put struct {
	Top   *os.Root
	Say   func(files int, bytes int64) // every five seconds, also within a large file
	Flush func() error                 // brings all to the drive. Often, so that not all of the work is left for the end
	Room  func() int64                 // so many bytes are free
	Sums  bool                         // remember what was written, for Check
	Most  int64                        // no file can be larger here, 0: any size
	Files int
	Bytes int64

	about   []byte
	missing string // so many things, as the copy says it
	lost    []string
	sums    sums
	begun   string            // the file that says that this copy has no end yet
	full    map[string]string // a folder that takes no more names, and the one that goes on

	moved, waits int64
	reading      bool
	told         time.Time
}

// Begun is there until everything is
const Begun = "This copy is not complete.txt"

const begunText = "This copy was begun and has not come to its end. Files are missing, and nobody can say which. Do not erase anything on the computer that they come from.\n"

// Begin leaves a sign for whoever finds half a copy. From does that as well.
func (p *Put) Begin() error {
	if p.begun != "" {
		return nil
	}
	f, name, _, err := create(p.Top, Begun)
	if err != nil {
		return err
	}
	p.begun = name
	_, err = f.WriteString(begunText)
	if err = errors.Join(err, f.Close()); err == nil && p.Flush != nil {
		err = p.Flush()
	}
	return err
}

// Forget takes the sign away again if nothing else has come
func (p *Put) Forget() {
	if all, err := fs.ReadDir(p.Top.FS(), "."); err == nil && len(all) == 1 && all[0].Name() == p.begun {
		p.Top.Remove(p.begun)
	}
}

// meter hears of every byte that is written or read again
type meter struct{ p *Put }

func (m meter) Write(b []byte) (int, error) {
	p := m.p
	p.moved += int64(len(b))
	if p.Say != nil && time.Since(p.told) > 5*time.Second {
		p.told = time.Now()
		p.Say(p.Files, p.moved)
	}
	return len(b), p.wait(int64(len(b)))
}

// wait counts what is in memory only, and brings it to the drive before that is too much
func (p *Put) wait(n int64) error {
	if p.waits += n; p.reading || p.Flush == nil || p.waits < 64<<20 {
		return nil
	}
	p.waits = 0
	return p.Flush()
}

const (
	mostAbout = 64 << 20
	mostName  = 32 << 10
	perFile   = 6 << 10 // a small file fills a page of memory, and its name needs room too
)

// From reads the whole copy. Only Finish writes its last file, the one that says that all
// is there.
func (p *Put) From(in io.Reader) error {
	r := tar.NewReader(in)
	p.told = time.Now()
	for {
		h, err := r.Next()
		if err != nil {
			if err == io.EOF {
				err = errors.New("its end is missing")
			}
			return err
		}
		if h.Typeflag != tar.TypeReg {
			return errors.New("there is something else than files in it")
		}
		if err := p.Begin(); err != nil {
			return err
		}
		if h.Name == About {
			p.missing = h.PAXRecords[missing]
			if p.about, err = io.ReadAll(io.LimitReader(r, mostAbout)); err != nil {
				return err
			}
			_, err = io.Copy(io.Discard, in)
			return err
		}
		if err := p.one(h, r); err != nil {
			return err
		}
	}
}

func (p *Put) one(h *tar.Header, r io.Reader) error {
	if len(h.Name) > mostName {
		p.lost = append(p.lost, Safe(h.Name[:200])+"...: this name is too long")
		return nil
	}
	name := Safe(h.Name)
	large := fmt.Sprintf("%s: with %s it is too large for a drive that is formatted with FAT32", name, size(h.Size))
	if p.Most > 0 && h.Size > p.Most {
		p.lost = append(p.lost, large)
		return nil
	}
	f, name, err := p.create(name)
	if err != nil {
		if onlyThis(err) {
			p.lost = append(p.lost, name+": this name cannot be written here")
			return nil // the reader leaves out what nobody has read
		}
		return err
	}
	w := io.MultiWriter(f, meter{p})
	var s hash.Hash
	if p.Sums {
		s = sha256.New()
		w = io.MultiWriter(f, s, meter{p})
	}
	n, err := io.Copy(w, r)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		p.Top.Remove(name) // a part of a file looks like all of it
		if errors.Is(err, syscall.EFBIG) {
			p.lost = append(p.lost, large)
			return nil
		}
		return fmt.Errorf("%s: %w", name, err)
	}
	os.Chtimes(f.Name(), h.ModTime, h.ModTime)
	p.Files, p.Bytes = p.Files+1, p.Bytes+n
	if p.Sums {
		p.sums.add(name, [16]byte(s.Sum(nil)))
	}
	return p.wait(perFile)
}

// create makes a new file. A folder on FAT32 takes only so many names. When one is full
// although the drive is not, another one beside it goes on.
func (p *Put) create(name string) (*os.File, string, error) {
	for range 1000 {
		at := ""
		for _, n := range strings.Split(name, "/") {
			for p.full[at] != "" {
				at = p.full[at]
			}
			at = path.Join(at, n)
		}
		f, is, where, err := create(p.Top, at)
		if !errors.Is(err, syscall.ENOSPC) || p.Room == nil || p.Room() < 1<<20 {
			return f, is, err
		}
		if p.full == nil {
			p.full = map[string]string{}
		}
		if p.full[where] = where + " (2)"; where == "" {
			p.full[where] = "More files"
		}
	}
	return nil, name, syscall.ENOSPC
}

// onlyThis: something is wrong with this name, and not with the drive
func onlyThis(err error) bool {
	return errors.Is(err, syscall.EINVAL) || errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.ENOTDIR)
}

// Check reads everything again. Fresh makes sure that a file comes from the drive itself
// and not from memory. An error means that the drive has not kept what it was given.
func (p *Put) Check(fresh func(*os.File)) error {
	files := p.Files
	defer func() { p.Files, p.reading = files, false }()
	p.told, p.moved, p.reading, p.Files = time.Now(), 0, true, -1
	return p.sums.each(func(name string, is [16]byte) error {
		p.Files++
		f, err := p.Top.Open(name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		fresh(f)
		h := sha256.New()
		_, err = io.Copy(io.MultiWriter(h, meter{p}), f)
		f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		} else if [16]byte(h.Sum(nil)) != is {
			return fmt.Errorf("%s is not the same when I read it again", name)
		}
		return nil
	})
}

// Finish writes the last file, and says its name. Then it takes the sign away.
func (p *Put) Finish() (string, error) {
	if len(p.lost) > 0 {
		p.about = append(p.about, "\nThese could be read, but not written here:\n\n"+strings.Join(p.lost, "\n")+"\n"...)
	}
	f, name, _, err := create(p.Top, About)
	if err != nil {
		return "", err
	}
	if _, err = f.Write(p.about); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil && p.Flush != nil {
		err = p.Flush()
	}
	if err != nil {
		p.Top.Remove(name)
		return name, err
	}
	if p.begun != "" {
		err = p.Top.Remove(p.begun)
	}
	if err == nil && p.Flush != nil {
		err = p.Flush()
	}
	return name, err
}

// Whole: nothing is missing, neither there nor here
func (p *Put) Whole() bool { return len(p.lost) == 0 && p.missing == "0" }

// sums remembers what was in each file. One after the other the names are almost the
// same, so each says only what is new in it: a million files have to fit into the
// little memory of an old computer.
type sums struct {
	all  [][]byte // each up to 1 MB
	last string
}

func (s *sums) add(name string, is [16]byte) {
	same := 0
	for same < min(len(name), len(s.last)) && name[same] == s.last[same] {
		same++
	}
	n := len(s.all) - 1
	if n < 0 || len(s.all[n])+4+len(name)-same+len(is) > cap(s.all[n]) {
		s.all, n = append(s.all, make([]byte, 0, 1<<20)), n+1
	}
	b := binary.LittleEndian.AppendUint16(s.all[n], uint16(same))
	b = binary.LittleEndian.AppendUint16(b, uint16(len(name)-same))
	s.all[n], s.last = append(append(b, name[same:]...), is[:]...), name
}

func (s *sums) each(on func(name string, is [16]byte) error) error {
	name := ""
	for _, b := range s.all {
		for len(b) > 0 {
			same, more := binary.LittleEndian.Uint16(b), 4+int(binary.LittleEndian.Uint16(b[2:]))
			name = name[:same] + string(b[4:more])
			if err := on(name, [16]byte(b[more:])); err != nil {
				return err
			}
			b = b[more+16:]
		}
	}
	return nil
}

// create makes the folders and the file. When that fails, in is the folder that has not
// taken a new name.
func create(top *os.Root, name string) (f *os.File, is, in string, err error) {
	above := func(s string) string { return strings.TrimPrefix(path.Dir("/"+s), "/") }
	for i := 0; i < len(name); i++ {
		if name[i] == '/' {
			if err := top.Mkdir(name[:i], 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
				return nil, name, above(name[:i]), err
			}
		}
	}
	const how = os.O_WRONLY | os.O_CREATE | os.O_EXCL
	f, err = top.OpenFile(name, how, 0o600)
	// Two names there can be one here, where large and small letters are the same
	is = name
	for i, end := 2, path.Ext(name); errors.Is(err, fs.ErrExist) && i < 100; i++ {
		is = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(name, end), i, end)
		f, err = top.OpenFile(is, how, 0o600)
	}
	return f, is, above(name), err
}

// Safe makes of a name one that every system and every drive can keep
func Safe(name string) string {
	var all []string
	for _, p := range strings.Split(name, "/") {
		p = strings.Map(func(r rune) rune {
			if !unicode.IsPrint(r) || r == utf8.RuneError || strings.ContainsRune(`\"*:<>?|`, r) {
				return '_'
			}
			return r
		}, p)
		if len(p) > 240 { // many systems allow only 255 bytes
			end := path.Ext(p)
			if len(end) > 20 {
				end = ""
			}
			p = strings.ToValidUTF8(p[:240-len(end)], "") + end
		}
		if q := strings.TrimRight(p, ". "); q != p { // Windows itself cannot open such a name
			p = q + "_"
		}
		if p == "" {
			p = "_"
		}
		all = append(all, p)
	}
	return strings.Join(all, "/")
}
