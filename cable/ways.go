package cable

import (
	"bytes"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Way is how a computer starts BytesOS. Most need nothing special. When one stands still, the next
// start asks less of it: the second way leaves out what most often goes wrong on old boards, and
// the third one nearly everything that a kernel can do without. The kernel's words for them
// are in tools/make-plug.sh. Without names the drivers that nobody came back from.
//
// It stands in a small file on the drive that the start program reads. A phone writes it there before
// the next start, and an installation keeps it on the disk.
type Way struct {
	Number  int // 1 to Ways
	Without []string
}

const (
	Ways     = 3
	wayFile  = "way.cfg"
	wayRoom  = 512 // bytes, one sector
	mostLess = 8   // drivers. If more of them stand still, it is not their fault
)

// ADriver is how the kernel writes the name of one
var ADriver = regexp.MustCompile(`^[a-z0-9][a-z0-9_]{0,39}$`)

func (w Way) Is(o Way) bool { return w.Number == o.Number && slices.Equal(w.Without, o.Without) }

// Less leaves out one more driver
func (w Way) Less(driver string) Way {
	if !ADriver.MatchString(driver) || slices.Contains(w.Without, driver) || len(w.Without) >= mostLess {
		return w
	}
	return Way{w.Number, append(slices.Clone(w.Without), driver)}
}

func (w Way) sane() Way {
	is := Way{Number: 1}
	if w.Number > 1 && w.Number <= Ways {
		is.Number = w.Number
	}
	for _, d := range w.Without {
		is = is.Less(d)
	}
	return is
}

func (w Way) file() []byte {
	w = w.sane()
	b := fmt.Appendf(nil, "set way=%d\nset without=%s\n", w.Number, strings.Join(w.Without, ","))
	return append(b, bytes.Repeat([]byte("\n"), wayRoom-len(b))...)
}

// WayOf reads it from the line that the kernel was started with
func WayOf(line string) Way {
	w := Way{}
	for _, s := range strings.Fields(line) {
		if v, ok := strings.CutPrefix(s, "plug.way="); ok {
			w.Number, _ = strconv.Atoi(v)
		} else if v, ok := strings.CutPrefix(s, "plug.without="); ok {
			w.Without = strings.Split(v, ",")
		}
	}
	return w.sane()
}

// WayAt says where it stands on a drive, and what it says there
func WayAt(f io.ReaderAt) (at int64, w Way, err error) {
	all, err := Where(f, wayFile)
	if err != nil {
		return 0, w, err
	}
	b := make([]byte, wayRoom)
	if len(all) != 1 || all[0].To-all[0].From != wayRoom {
		return 0, w, fmt.Errorf("%s is not %d bytes long", wayFile, wayRoom)
	}
	if _, err := f.ReadAt(b, all[0].From); err != nil {
		return 0, w, err
	}
	for l := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "set way="); ok {
			w.Number, _ = strconv.Atoi(v)
		} else if v, ok := strings.CutPrefix(strings.TrimSpace(l), "set without="); ok {
			w.Without = strings.Split(v, ",")
		}
	}
	return all[0].From, w.sane(), nil
}

// Put writes it to its place, which WayAt has found
func (w Way) Put(f io.WriterAt, at int64) error {
	_, err := f.WriteAt(w.file(), at)
	return err
}
