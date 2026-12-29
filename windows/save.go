package windows

import (
	"archive/tar"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// About is the last file of a copy. Without it the copy is not complete.
const About = "About this copy.txt"

// How many things are missing stands beside that file as well, where no name of a file
// can say something else.
const missing = "BYTESOS.missing"

const (
	piece     = 64 << 10        // when a place cannot be read, only so much around it is lost
	mostPains = 64              // so many bad pieces, then the rest of this file is given up
	mostPain  = 2 * time.Minute // the same after so much waiting for bad pieces
	mostNames = 20000
)

// Copy writes files into one archive, and remembers what went wrong
type Copy struct {
	out         *tar.Writer
	files       int
	bytes, most int64
	lost        []string
	more        int
	left        []string
}

func NewCopy(w io.Writer) *Copy { return &Copy{out: tar.NewWriter(w)} }

// Add puts everything there that belongs to the people of this disk. Top stands in front
// of their names. An error means that nobody takes the copy any more.
func (c *Copy) Add(d *Disk, top string) error {
	c.most += 4*d.Size + 1<<30 // packed files and holes make it larger than the disk, but not without end
	return d.Owned(func(o Own) error {
		o.Path = top + o.Path
		if o.Why == errLeft {
			if len(c.left) < 200 {
				c.left = append(c.left, o.Path)
			}
			return nil
		}
		if name, _, _ := strings.Cut(o.Path, "/"); strings.EqualFold(Safe(name), About) { // large and small letters are the same on many systems
			o.Path = "_" + o.Path
		}
		if o.Why == nil && o.Content.Size > c.most-c.bytes {
			o.Why = errEndless
		}
		if o.Why != nil {
			c.not(o.Path, o.Why.Error())
			return nil
		}
		at := o.Changed
		if y := at.Year(); y < 1980 || y > 2100 {
			at = time.Unix(0, 0)
		}
		if err := c.out.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: o.Path, Size: o.Content.Size, Mode: 0o644, ModTime: at.Truncate(time.Second), Format: tar.FormatPAX}); err != nil {
			if e := c.out.Flush(); e != nil {
				return e
			}
			c.not(o.Path, "its name cannot be written down")
			return nil
		}
		bad, err := pour(c.out, o.Content, o.Content.Size)
		if err != nil {
			return err
		}
		if c.files++; bad > 0 {
			c.not(o.Path, fmt.Sprintf("it is damaged, %d of its %d bytes could not be read and are empty now", bad, o.Content.Size))
		}
		c.bytes += o.Content.Size
		return nil
	})
}

// Not notes that a whole disk could not be read
func (c *Copy) Not(what string, err error) { c.not(what, err.Error()) }

func (c *Copy) not(name, why string) {
	if len(c.lost) < mostNames {
		c.lost = append(c.lost, oneLine(name+": "+why))
	} else {
		c.more++
	}
}

// oneLine: a name on a disk of others can hold everything, also the end of a line
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '_'
		}
		return r
	}, s)
}

// Close writes the last file
func (c *Copy) Close() error {
	var b strings.Builder
	fmt.Fprintf(&b, "%d files with %s were copied from this computer. Nothing on its disk was changed.\n", c.files, size(c.bytes))
	b.WriteString("Windows itself, the programs and their settings (AppData) were left out, and so was the trash. Letters are here if Outlook, Windows Mail or Thunderbird have kept them in their usual place.\n")
	if len(c.left) > 0 {
		b.WriteString("These folders were left out: " + oneLine(strings.Join(c.left, ", ")) + "\n")
	}
	if len(c.lost) == 0 {
		b.WriteString("Everything could be read.\n")
	} else {
		fmt.Fprintf(&b, "\nNot copied, or not completely (%d):\n\n", len(c.lost)+c.more)
		sort.Strings(c.lost)
		for _, l := range c.lost {
			b.WriteString(l + "\n")
		}
		if c.more > 0 {
			fmt.Fprintf(&b, "and %d more\n", c.more)
		}
	}
	if err := c.out.WriteHeader(&tar.Header{Typeflag: tar.TypeReg, Name: About, Size: int64(b.Len()), Mode: 0o644, ModTime: time.Unix(0, 0), Format: tar.FormatPAX,
		PAXRecords: map[string]string{missing: strconv.Itoa(len(c.lost) + c.more)}}); err != nil {
		return err
	}
	if _, err := io.WriteString(c.out, b.String()); err != nil {
		return err
	}
	return c.out.Close()
}

// pour copies a file. What cannot be read is empty in the copy, so that the rest stands
// where it belongs.
func pour(w io.Writer, r io.ReaderAt, size int64) (bad int64, err error) {
	b, pains, pain := make([]byte, 1<<20), 0, time.Duration(0)
	read := func(p []byte, at int64) bool {
		if pains >= mostPains || pain > mostPain {
			return false
		}
		began := time.Now()
		n, err := r.ReadAt(p, at)
		if n == len(p) && (err == nil || err == io.EOF) {
			return true
		}
		pain += time.Since(began)
		return false
	}
	for at := int64(0); at < size; {
		p := b[:min(int64(len(b)), size-at)]
		if !read(p, at) {
			for o := 0; o < len(p); o += piece {
				if q := p[o:min(o+piece, len(p))]; !read(q, at+int64(o)) {
					clear(q)
					bad += int64(len(q))
					pains++
				}
			}
		}
		if _, err := w.Write(p); err != nil {
			return bad, err
		}
		at += int64(len(p))
	}
	return bad, nil
}
