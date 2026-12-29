package windows

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
)

// The disk that the driver of the kernel has filled, see tools/windows-test.sh
func TestOwned(t *testing.T) {
	from, said := os.Getenv("FILLED"), os.Getenv("SAID")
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
	b, _ := os.ReadFile(said)
	want := map[string]string{} // name: its sum
	for _, l := range strings.Split(string(b), "\n") {
		if p := strings.SplitN(strings.TrimSpace(l), " ", 4); len(p) == 4 && p[0] == "F" {
			want[strings.Trim(p[3], `"/`)] = p[1]
		}
	}
	n, order := 0, []string{}
	err = d.Owned(func(o Own) error {
		if o.Why == errLeft {
			return nil
		}
		if !strings.Contains(o.Path, "/Many/") {
			order = append(order, o.Path)
		}
		if o.Why != nil {
			t.Errorf("%s: %v", o.Path, o.Why)
			return nil
		}
		h := sha256.New()
		if _, err := io.Copy(h, io.NewSectionReader(o.Content, 0, o.Content.Size)); err != nil {
			t.Errorf("%s: %v", o.Path, err)
		}
		if s, ok := want[o.Path]; !ok {
			t.Errorf("%s: nobody has written that", o.Path)
		} else if s != hex.EncodeToString(h.Sum(nil)) {
			t.Errorf("%s: its content is another one", o.Path)
		}
		n++
		delete(want, o.Path)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for p := range want {
		if !strings.HasPrefix(p, "Windows/") && !strings.Contains(p, "leave") {
			t.Errorf("%s was left out", p)
		}
	}
	if slices.ContainsFunc(order, func(p string) bool { return strings.Contains(p, "leave") }) {
		t.Error("it takes what belongs to Windows:", order)
	}
	// A damaged folder of all people is told, although each of them may still come
	all, _ := d.Find("Users")
	d.hurt[all.ref], d.hurt[5] = true, true
	var hurt []string
	d.Owned(func(o Own) error {
		if o.Why == errPart {
			hurt = append(hurt, o.Path)
		}
		return nil
	})
	if delete(d.hurt, all.ref); len(hurt) != 2 || hurt[0] != "Users/" || hurt[1] != "/" {
		t.Error("nobody hears that a part of a folder is missing:", hurt)
	}
	delete(d.hurt, 5)
	t.Logf("%d files, first %q", n, order[:min(len(order), 6)])
	if stop := errors.New("enough"); !errors.Is(d.Owned(func(Own) error { return stop }), stop) {
		t.Error("it goes on when it should not")
	}
}
