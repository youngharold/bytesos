package windows

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf16"
)

// Hive is one file of the registry, where Windows and its programs keep their settings.
// It can have more than 100 MB, so only what is asked for gets read.
type Hive struct {
	Written time.Time
	Behind  bool // the newest changes are still in its logs, and are not read here
	r       io.ReaderAt
	size    int64
	top     int64
	left    int64 // so many bytes may still be read, or a circle would never end
}

func OpenHive(r io.ReaderAt, size int64) (h *Hive, err error) {
	defer sound(&err)
	b := make(raw, 512)
	if n, err := r.ReadAt(b, 0); n < len(b) {
		return nil, err
	}
	if string(b[:4]) != "regf" || b.u32(20) != 1 {
		return nil, fmt.Errorf("%w: no registry", errBroken)
	}
	return &Hive{r: r, size: size, top: b.u32(36), left: 64 << 20, Written: b.when(12), Behind: b.u32(4) != b.u32(8)}, nil
}

// cell reads one piece. Everything in there is a piece with its length in front, and
// points to others by their place.
func (h *Hive) cell(at int64) (raw, error) {
	b := make(raw, 256)
	if at < 32 || at+4096+8 > h.size {
		return nil, errBroken
	}
	n, err := h.r.ReadAt(b, at+4096)
	if n < 8 {
		return nil, err
	}
	size := -int64(int32(b.u32(0))) // one in use counts below zero
	wrong := size < 8 || size > 1<<20 || at+4096+size > h.size
	if wrong {
		size = 0
	}
	if h.left -= max(size, 256); h.left < 0 {
		return nil, errEndless
	}
	if wrong {
		return nil, errBroken
	}
	if size <= int64(n) {
		return b[4:size], nil
	}
	b = make(raw, size)
	if n, err := h.r.ReadAt(b, at+4096); n < len(b) {
		return nil, err
	}
	return b[4:], nil
}

// Key is like a folder: it has values and other keys
type Key struct {
	Name    string
	Written time.Time
	h       *Hive
	b       raw
}

func (h *Hive) key(at int64) (*Key, error) {
	b, err := h.cell(at)
	if err != nil {
		return nil, err
	}
	if string(b[:2]) != "nk" {
		return nil, errBroken
	}
	return &Key{Name: letters(b[76:76+b.u16(72)], b.u16(2)&0x20 != 0), Written: b.when(4), h: h, b: b}, nil
}

// letters: names of plain letters are kept with one byte each
func letters(b raw, plain bool) string {
	if !plain {
		return b.text(0, len(b)/2)
	}
	r := make([]rune, len(b))
	for i, c := range b {
		r[i] = rune(c)
	}
	return string(r)
}

// Key finds one, like `Microsoft\Windows NT\CurrentVersion`
func (h *Hive) Key(path string) (k *Key, err error) {
	defer sound(&err)
	if k, err = h.key(h.top); err != nil {
		return nil, err
	}
	for _, name := range strings.Split(path, `\`) {
		if name == "" {
			continue
		}
		var next *Key
		if err := k.each(func(o *Key) bool { next = o; return !strings.EqualFold(o.Name, name) }); err != nil {
			return nil, err
		}
		if next == nil || !strings.EqualFold(next.Name, name) {
			return nil, fmt.Errorf("%s: %w", path, ErrMissing)
		}
		k = next
	}
	return k, nil
}

// Keys are the keys in this one
func (k *Key) Keys() (all []*Key, err error) {
	defer sound(&err)
	err = k.each(func(o *Key) bool { all = append(all, o); return true })
	return
}

func (k *Key) each(on func(*Key) bool) error {
	if k.b.u32(20) == 0 {
		return nil
	}
	_, err := k.h.walk(k.b.u32(28), 0, on)
	return err
}

// walk goes through a list of keys, or through a list of such lists
func (h *Hive) walk(at int64, deep int, on func(*Key) bool) (more bool, err error) {
	b, err := h.cell(at)
	if err != nil {
		return false, err
	}
	step := 4
	switch string(b[:2]) {
	case "lf", "lh":
		step = 8
	case "ri":
		if deep > 1 {
			return false, errBroken
		}
	case "li":
	default:
		return false, errBroken
	}
	for i := range b.u16(2) {
		if at := b.u32(4 + i*step); b[0] == 'r' {
			more, err = h.walk(at, deep+1, on)
		} else if k, e := h.key(at); errors.Is(e, errEndless) {
			return false, e
		} else if e != nil {
			more, err = true, nil // a broken one does not hide the others
		} else {
			more = on(k)
		}
		if err != nil || !more {
			return
		}
	}
	return true, nil
}

// Value has a name and a content
type Value struct {
	Name string
	kind int64
	b    raw
}

func (k *Key) Values() (all []Value, err error) {
	defer sound(&err)
	n := int(k.b.u32(36))
	if n == 0 {
		return nil, nil
	}
	list, err := k.h.cell(k.b.u32(40))
	if err != nil {
		return nil, err
	}
	for i := range min(n, len(list)/4) {
		b, err := k.h.cell(list.u32(4 * i))
		if errors.Is(err, errEndless) {
			return all, err
		} else if err != nil || string(b[:2]) != "vk" {
			continue
		}
		v := Value{Name: letters(b[20:20+b.u16(2)], b.u16(16)&1 != 0), kind: b.u32(12)}
		if v.b, err = k.h.content(b); err == nil {
			all = append(all, v)
		}
	}
	return
}

func (h *Hive) content(b raw) (raw, error) {
	size := b.u32(4)
	if size&0x80000000 != 0 { // up to four bytes lie where otherwise the place stands
		return b[8 : 8+min(size&0x7fffffff, 4)], nil
	}
	if size > 16<<20 {
		return nil, errBroken
	}
	c, err := h.cell(b.u32(8))
	if err != nil || size <= int64(len(c)) {
		return c[:min(size, int64(len(c)))], err
	}
	if string(c[:2]) != "db" { // a large one lies in pieces
		return nil, errBroken
	}
	list, err := h.cell(c.u32(4))
	if err != nil {
		return nil, err
	}
	var all raw
	for i := range c.u16(2) {
		p, err := h.cell(list.u32(4 * i))
		if err != nil {
			return nil, err
		}
		if all = append(all, p[:min(len(p), 16344)]...); int64(len(all)) >= size {
			break
		}
	}
	return all[:size], nil
}

// Value finds one. Without a name it is the one that a key has for itself.
func (k *Key) Value(name string) (Value, error) {
	all, err := k.Values()
	if err != nil {
		return Value{}, err
	}
	if i := slices.IndexFunc(all, func(v Value) bool { return strings.EqualFold(v.Name, name) }); i >= 0 {
		return all[i], nil
	}
	return Value{}, fmt.Errorf("%s: %w", name, ErrMissing)
}

// Text is a value as words, "" if there is none
func (k *Key) Text(name string) string {
	v, err := k.Value(name)
	if err != nil {
		return ""
	}
	return v.Text()
}

func (v Value) Text() string {
	if v.kind != 1 && v.kind != 2 && v.kind != 7 {
		return ""
	}
	u := make([]uint16, len(v.b)/2)
	for i := range u { // of several (7), only the first one
		if u[i] = uint16(v.b.u16(2 * i)); u[i] == 0 {
			u = u[:i]
			break
		}
	}
	return string(utf16.Decode(u))
}

// Number is a value as a number
func (k *Key) Number(name string) (int64, error) {
	v, err := k.Value(name)
	switch {
	case err != nil:
		return 0, err
	case v.kind == 4 && len(v.b) == 4:
		return v.b.u32(0), nil
	case v.kind == 11 && len(v.b) == 8:
		return v.b.i64(0), nil
	}
	return 0, errors.New(name + " is no number")
}

// Raw is a value as it is
func (k *Key) Raw(name string) []byte {
	v, err := k.Value(name)
	if err != nil {
		return nil
	}
	return v.b
}
