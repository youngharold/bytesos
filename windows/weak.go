package windows

import (
	"errors"
	"io"
)

// Weak stands between a disk that may be dying and whoever reads from it. Such a disk can
// need half a minute for each place that it cannot read. So no place is asked for twice,
// and after two bad places close to each other all of that corner is given up. Alive
// hears after each answer of the disk that there was one.
func Weak(r io.ReaderAt, alive func()) io.ReaderAt {
	return &weak{r: r, alive: alive, bad: map[int64]bool{}, corners: map[int64]int{}}
}

type weak struct {
	r       io.ReaderAt
	alive   func()
	bad     map[int64]bool
	corners map[int64]int
}

const (
	place  = 4096
	corner = 64 << 10
)

var errDead = errors.New("the disk cannot read this place")

func (w *weak) ReadAt(p []byte, off int64) (int, error) {
	if len(w.bad) > 0 {
		for at := off / place; at*place < off+int64(len(p)); at++ {
			if w.bad[at] || w.corners[at*place/corner] > 1 {
				return 0, errDead
			}
		}
	}
	n, err := w.r.ReadAt(p, off)
	w.alive()
	if err != nil && err != io.EOF {
		at := (off + int64(n)) / place
		w.bad[at] = true
		w.corners[at*place/corner]++
	}
	return n, err
}
