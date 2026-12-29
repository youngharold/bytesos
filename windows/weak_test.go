package windows

import (
	"bytes"
	"io"
	"testing"
)

type counted struct {
	hurt
	n int
}

func (c *counted) ReadAt(p []byte, off int64) (int, error) {
	c.n++
	for i := range p { // like a real one, it gives what comes before the bad place
		if at := off + int64(i); at >= c.from && at < c.to {
			return i, io.ErrUnexpectedEOF
		}
	}
	return c.r.ReadAt(p, off)
}

func TestWeak(t *testing.T) {
	all := bytes.Repeat([]byte("0123456789abcdef"), 1<<16) // 1 MB
	c, alive := &counted{hurt: hurt{bytes.NewReader(all), 5 * place, 9 * place}}, 0
	w := Weak(c, func() { alive++ })
	b := make([]byte, place)
	read := func(at int64) error { _, err := w.ReadAt(b, at*place); return err }
	if read(4) != nil || read(5) == nil || read(5) == nil || c.n != 2 || alive != 2 {
		t.Error("a bad place is asked for twice:", c.n)
	}
	if read(10) != nil || read(6) == nil || read(10) == nil || read(15) == nil || c.n != 4 {
		t.Error("two bad places, and it goes on in the same corner:", c.n)
	}
	if read(16) != nil || !bytes.Equal(b, all[:place]) {
		t.Error("the corner behind it is a good one")
	}
	// A whole file over it: the disk is asked once for the large piece, and then only for good ones
	c = &counted{hurt: hurt{bytes.NewReader(all), 5 * place, 9 * place}}
	bad, err := pour(io.Discard, Weak(c, func() {}), int64(len(all)))
	if err != nil || bad != piece || c.n != 16 {
		t.Error(bad, err, c.n)
	}
}
