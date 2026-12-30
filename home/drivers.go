package main

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"bytesos/door"
	"bytesos/drivers"
)

// The drive has the drivers that most old computers need. A computer with a rarer part says which one has
// none. Home keeps all others of the same kernel, out/drivers.zip, and gives that computer another BytesOS
// that also has the ones it lacks. It goes the way of every new system: first into its memory.

// lack is a part of a computer without a driver, as its report says it
type lack struct {
	Kind, Bus, ID, Alias string
	File                 bool // its driver is there and does not run
}

func (l lack) String() string { return l.Kind + " (" + l.ID + ")" }

type store struct {
	zip      *zip.ReadCloser
	text     map[string]string
	own, all drivers.Index // what the drive has, and with everything else
	firmware map[string]string
}

func openStore(file string) (*store, error) {
	z, err := zip.OpenReader(file)
	if err != nil {
		return nil, err
	}
	s := &store{zip: z, text: map[string]string{}, firmware: map[string]string{}}
	for _, n := range []string{"release", "drive.dep", "drive.alias", "all.dep", "all.alias", "firmware"} {
		b, err := s.read(n)
		if err != nil {
			z.Close()
			return nil, fmt.Errorf("%s is no store of drivers: %w", file, err)
		}
		s.text[n] = string(b)
	}
	s.own = drivers.Read(strings.NewReader(s.text["drive.dep"]), strings.NewReader(s.text["drive.alias"]))
	s.all = drivers.Read(strings.NewReader(s.text["all.dep"]), strings.NewReader(s.text["all.alias"]))
	for l := range strings.Lines(s.text["firmware"]) {
		n, files, _ := strings.Cut(strings.TrimSpace(l), ": ")
		s.firmware[n] = files
	}
	return s, nil
}

func (s *store) read(name string) ([]byte, error) {
	f, err := s.zip.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// need gives the files that the drive has not, for these drivers and all that they need
func (s *store) need(names []string) (files []string) {
	for todo := slices.Clone(names); len(todo) > 0; todo = todo[1:] {
		for _, f := range s.all.Order(todo[0]) {
			if n := drivers.Name(f); s.own.File[n] == "" && !slices.Contains(files, f) {
				files, todo = append(files, f), append(todo, n)
			}
		}
		for _, half := range drivers.Halves[todo[0]] {
			if s.all.File[half] != "" && !slices.Contains(files, s.all.File[half]) {
				todo = append(todo, half)
			}
		}
	}
	slices.Sort(files)
	return
}

// addition is what the kernel unpacks after the system, over what is there: these files, and lists that know them
func (s *store) addition(files []string) ([]byte, error) {
	base := "lib/modules/" + strings.TrimSpace(s.text["release"])
	var b []byte
	made := map[string]bool{base: true}
	for _, f := range files {
		var new []string
		for d := path.Dir(base + "/" + f); !made[d]; d = path.Dir(d) {
			new, made[d] = append(new, d), true
		}
		slices.Reverse(new)
		for _, d := range new {
			b = door.Put(b, 0, d, "", 0o40755)
		}
		data, err := s.read("modules/" + f)
		if err != nil {
			return nil, err
		}
		b = door.Put(b, 0, base+"/"+f, string(data), 0o100644)
	}
	dep, alias := s.text["drive.dep"], s.text["drive.alias"]
	for l := range strings.Lines(s.text["all.dep"]) {
		if f, _, _ := strings.Cut(l, ":"); slices.Contains(files, f) {
			dep += l
		}
	}
	for l := range strings.Lines(s.text["all.alias"]) {
		if f := strings.Fields(l); len(f) == 3 && slices.ContainsFunc(files, func(x string) bool { return drivers.Name(x) == strings.ReplaceAll(f[2], "-", "_") }) {
			alias += l
		}
	}
	b = door.Put(b, 0, base+"/modules.dep", dep, 0o100644)
	return door.End(door.Put(b, 0, base+"/modules.alias", alias, 0o100644), 0), nil
}

// there is a computer that home works on
type there struct {
	ask  func(method, what string, body io.Reader, size int64, w io.Writer) error
	send func(to string, v url.Values, files [][2]string, out io.Writer) error
	look func() // where it is now
	wait time.Duration
}

func (t there) lacks() (all []lack, err error) {
	var b strings.Builder
	if err := t.ask("GET", "/report", nil, 0, &b); err != nil {
		return nil, err
	}
	var r struct{ Missing []lack }
	err = json.Unmarshal([]byte(b.String()), &r)
	return r.Missing, err
}

// runs says how long it runs already
func (t there) runs() (time.Duration, error) {
	var b strings.Builder
	if err := t.ask("GET", "/file?path=/proc/uptime", nil, 0, &b); err != nil {
		return 0, err
	}
	first, _, _ := strings.Cut(b.String(), " ")
	s, err := strconv.ParseFloat(first, 64)
	return time.Duration(s * float64(time.Second)), err
}

// bring gives a computer the drivers that it lacks. With keep they stay on its disk
func bring(t there, file string, keep bool, out io.Writer) error {
	s, err := openStore(file)
	if err != nil {
		return err
	}
	defer s.zip.Close()
	lacks, err := t.lacks()
	if err != nil {
		return err
	}
	if len(lacks) == 0 {
		fmt.Fprintln(out, "Nothing is lacking there: every part that BytesOS can use has its driver.")
		return nil
	}
	var names []string
	var hope []lack
	for _, l := range lacks {
		its := s.all.For(l.Alias)
		switch files := s.need(its); {
		case l.Alias == "":
			fmt.Fprintf(out, "%s: the BytesOS there is too old to say more about it. Update that first.\n", l)
		case len(its) == 0:
			fmt.Fprintf(out, "%s: Linux has no driver for it that could help here.\n", l)
		case l.File && len(files) == 0:
			fmt.Fprintf(out, "%s: its driver %s is there already, so it needs something else.%s\n", l, its[0], s.hint(its))
		default:
			fmt.Fprintf(out, "%s: its driver is %s.\n", l, strings.Join(its, " or "))
			names, hope = append(names, its...), append(hope, l)
		}
	}
	if len(hope) == 0 {
		return errors.New("there is nothing that home could bring")
	}
	var modules strings.Builder // what home has brought before must not be gone afterwards
	if err := t.ask("GET", "/file?path=/proc/modules", nil, 0, &modules); err != nil {
		return err
	}
	for l := range strings.Lines(modules.String()) {
		if n, _, _ := strings.Cut(l, " "); s.own.File[n] == "" && s.all.File[n] != "" && !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	more, err := s.addition(s.need(names))
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp("", "bytesos")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, n := range []string{"kernel", "system"} {
		b, err := s.read(n)
		if err != nil {
			return err
		}
		if n == "system" { // each part of it begins at a multiple of four
			b = append(append(b, make([]byte, (4-len(b)%4)%4)...), more...)
		}
		if err := os.WriteFile(filepath.Join(dir, n), b, 0o600); err != nil {
			return err
		}
	}
	v := url.Values{}
	if keep {
		v.Set("keep", "1")
	}
	if err := t.send("/system", v, [][2]string{{"kernel", filepath.Join(dir, "kernel")}, {"system", filepath.Join(dir, "system")}}, io.Discard); err != nil {
		return err
	}
	sent := time.Now()
	fmt.Fprintf(out, "It has them, %d KB, and starts again.\n", len(more)>>10)
	again, end := false, sent.Add(100*t.wait)
	for time.Now().Before(end) {
		time.Sleep(t.wait)
		t.look()
		if up, err := t.runs(); err != nil || up > time.Since(sent) { // that is still the one before
			continue
		}
		if !again { // from now on it has a while to find its parts
			again, end = true, time.Now().Add(10*t.wait)
		}
		if lacks, err = t.lacks(); err != nil {
			continue
		}
		if !slices.ContainsFunc(hope, func(l lack) bool { return still(lacks, l) }) {
			break
		}
	}
	if !again {
		return errors.New("it does not answer. When it is switched off and on again, the BytesOS before starts")
	}
	bad := 0
	for _, l := range hope {
		if still(lacks, l) {
			bad++
			fmt.Fprintf(out, "%s: still not used.%s\n", l, s.hint(s.all.For(l.Alias)))
		} else {
			fmt.Fprintf(out, "%s: it works now.\n", l)
		}
	}
	if bad == len(hope) {
		return errors.New("what home brought has not helped")
	}
	if !keep {
		fmt.Fprintln(out, "That lasts until it is switched off. To keep it, when BytesOS is on its disk, say the same again with keep at the end.")
	}
	return nil
}

func still(lacks []lack, l lack) bool {
	return slices.ContainsFunc(lacks, func(x lack) bool { return x.Bus == l.Bus && x.ID == l.ID })
}

// hint is for drivers that also want a file of the maker of the chip
func (s *store) hint(names []string) string {
	for _, n := range append(slices.Clone(names), drivers.Halves[names[0]]...) {
		if f := strings.Fields(s.firmware[n]); len(f) > 0 {
			return fmt.Sprintf(" This driver can want a file of the maker, for example %s, which BytesOS does not have.", f[0])
		}
	}
	return ""
}
