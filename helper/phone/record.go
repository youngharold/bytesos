package phone

import (
	"bufio"
	"cmp"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"bytesos/phone/link"
)

// Record is what the phone writes down about one visit: every look, every plan,
// every yes and what came of it, one line each. Whoever uses this package can
// only add to it. While the visit lasts each line goes to the storage at once.
// Afterwards the file is packed. Addresses and places of files are not in it, and
// names only where nobody could know them for one: see Hide. The output of a script
// can hold more.
type Record struct {
	mu   sync.Mutex
	f    *os.File
	size int
	err  error // it could not be written. It stays so: a line may be cut in the middle
}

var writing sync.Map // the records of visits that go on now, by their files

type entry struct {
	Time   string   `json:"t"`
	What   string   `json:"what"` // "met", "look", "plan", "yes", "no", "done", "everything", "sent", "scripts" or "end"
	Name   string   `json:"name,omitempty"`
	State  string   `json:"state,omitempty"`
	Number int      `json:"number,omitempty"`
	Lines  []string `json:"lines,omitempty"`
	Back   string   `json:"back,omitempty"`
	Script string   `json:"script,omitempty"` // word for word
	Output string   `json:"output,omitempty"`
	Why    string   `json:"why,omitempty"`
}

const (
	open       = ".jsonl"
	packed     = ".jsonl.gz"
	mostSize   = 1 << 20  // of one visit, before packing
	mostUndo   = 3 << 19  // so far there is room for taking back what was done
	mostAll    = 16 << 20 // of all visits together, packed. The oldest go first
	mostVisits = 1000
)

// NewRecord begins the record of a visit in dir. What an interrupted visit has
// left open is packed first.
func NewRecord(dir string) (*Record, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	Tidy(dir)
	name := time.Now().UTC().Format("2006-01-02-150405.000")
	f, err := os.OpenFile(filepath.Join(dir, name+open), os.O_CREATE|os.O_EXCL|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	writing.Store(f.Name(), true)
	return &Record{f: f}, nil
}

// note writes one line down. An error means that nothing new may be begun. What
// was begun before the record was full is still written to its end.
func (r *Record) note(e entry) error {
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	most := mostSize
	if e.Name == "undo" {
		most = mostUndo
	}
	switch {
	case r.f == nil:
		return os.ErrClosed
	case r.err != nil:
		return r.err
	case r.size > most && e.What != "done" && e.What != "end":
		return errors.New("the record is full")
	}
	e.Time = time.Now().UTC().Format(time.RFC3339)
	e.Why = link.Clean(e.Why, link.MaxLine)
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	r.size += len(b) + 1
	if _, r.err = r.f.Write(append(b, '\n')); r.err == nil {
		r.err = r.f.Sync()
	}
	return r.err
}

// Close ends the record and packs it.
func (r *Record) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.f == nil {
		return nil
	}
	name := r.f.Name()
	defer writing.Delete(name)
	err := r.f.Close()
	r.f = nil
	if err != nil {
		return err
	}
	return pack(name)
}

func pack(name string) error {
	in, err := os.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	to := strings.TrimSuffix(name, open) + packed
	out, err := os.OpenFile(to+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	z, _ := gzip.NewWriterLevel(out, gzip.BestCompression)
	_, err = io.Copy(z, io.LimitReader(in, 2*mostSize))
	err = errors.Join(err, z.Close(), out.Sync(), out.Close())
	if err == nil {
		err = os.Rename(to+".new", to)
	}
	if err != nil {
		os.Remove(to + ".new")
		return err
	}
	return os.Remove(name)
}

// Tidy packs what was left open and throws the oldest visits away when there
// are too many.
func Tidy(dir string) {
	left, _ := filepath.Glob(filepath.Join(dir, "*"+open))
	for _, f := range left {
		if _, now := writing.Load(f); !now {
			pack(f)
		}
	}
	all, _ := filepath.Glob(filepath.Join(dir, "*"+packed))
	slices.SortFunc(all, func(a, b string) int { return cmp.Compare(b, a) }) // newest first, by their names
	sum := int64(0)
	for i, f := range all {
		s, err := os.Stat(f)
		if err != nil {
			continue
		}
		if sum += s.Size(); sum > mostAll || i >= mostVisits {
			os.Remove(f)
		}
	}
}

// ReadRecord reads a record, packed or not, as lines of JSON.
func ReadRecord(file string) (lines []string, err error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(file, packed) {
		z, err := gzip.NewReader(f)
		if err != nil {
			return nil, err
		}
		r = z
	}
	s := bufio.NewScanner(io.LimitReader(r, 2*mostSize))
	s.Buffer(nil, link.MaxMessage*2)
	for s.Scan() {
		lines = append(lines, s.Text())
	}
	return lines, s.Err()
}
