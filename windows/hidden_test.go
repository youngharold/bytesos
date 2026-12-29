package windows

import (
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

// Letters lie deep inside of what belongs to programs. When a folder on the way there is
// damaged, the owner has to hear of it, and only once.
func TestHidden(t *testing.T) {
	from := os.Getenv("FILLED")
	if from == "" {
		t.Skip("tools/windows-test.sh runs this one")
	}
	f, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	i, _ := f.Stat()
	well, err := Open(f, i.Size())
	if err != nil {
		t.Fatal(err)
	}
	lost := func(d *Disk) (all []string) {
		if err := d.Owned(func(o Own) error {
			if o.Why != nil && o.Why != errLeft {
				all = append(all, o.Path)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return
	}
	if l := lost(well); len(l) > 0 {
		t.Error("nothing is wrong with this disk:", l)
	}
	for _, name := range []string{"Users/Zoë", "Users/Zoë/AppData", "Users/Zoë/AppData/Local/Microsoft", "Users/Zoë/AppData/Roaming/Thunderbird/Profiles/ab.default", "Documents and Settings/All Users/Documents"} {
		e, err := well.Find(name)
		if err != nil {
			t.Fatal(name, err)
		}
		at := number(e.ref) * int64(well.record)
		n := slices.IndexFunc(well.mft.runs, func(r run) bool { return at >= r.from*well.cluster && at < (r.from+r.n)*well.cluster })
		at += (well.mft.runs[n].at - well.mft.runs[n].from) * well.cluster
		d, err := Open(hurt{f, at, at + 1}, i.Size())
		if err != nil {
			t.Fatal(name, err)
		}
		if l := lost(d); len(l) != 1 || l[0] != name {
			t.Errorf("%s cannot be read, and the owner hears of %q", name, l)
		}
		well.hurt[e.ref] = true
		if l := lost(well); len(l) != 1 || l[0] != name+"/" {
			t.Errorf("a part of %s is missing, and the owner hears of %q", name, l)
		}
		delete(well.hurt, e.ref)
	}
	var order []string
	well.Owned(func(o Own) error { order = append(order, o.Path); return nil })
	if !slices.ContainsFunc(order, func(s string) bool { return strings.HasSuffix(s, "All Users/Documents/family.doc") }) {
		t.Error("the documents that everybody shares are not there")
	}
}

// When the disk has forgotten where the end of a file lies, that end is missing, and not
// full of zeros
func TestForgotten(t *testing.T) {
	from := os.Getenv("FILLED")
	if from == "" {
		t.Skip("tools/windows-test.sh runs this one")
	}
	f, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	i, _ := f.Stat()
	d, err := Open(f, i.Size())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"packed-words", "packed-mixed", "packed-noise", "pieces-a"} {
		e, err := d.Find(name)
		if err != nil {
			t.Fatal(name, err)
		}
		for _, cut := range []bool{false, true} {
			o := d.own(e, name)
			if o.Why != nil {
				t.Fatal(name, o.Why)
			}
			if cut {
				o.Content.runs = o.Content.runs[:(len(o.Content.runs)+1)/2]
				if len(o.Content.runs) == 1 {
					o.Content.runs = []run{{0, o.Content.runs[0].n / 2, o.Content.runs[0].at}}
				}
			}
			if bad, err := pour(io.Discard, o.Content, o.Content.Size); err != nil || bad > 0 != cut {
				t.Errorf("%s, end forgotten: %v. %d bytes are missing, %v", name, cut, bad, err)
			}
		}
	}
}
