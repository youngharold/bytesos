package windows

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// hive builds a registry the way its format is described. No real one has been read yet.
type hive struct{ b []byte }

func (h *hive) add(c []byte) uint32 {
	at := len(h.b)
	n := (len(c) + 4 + 7) &^ 7
	h.b = le.AppendUint32(h.b, uint32(-int32(n)))
	h.b = append(append(h.b, c...), make([]byte, n-4-len(c))...)
	return uint32(at)
}

type folder struct {
	name   string
	keys   []folder
	values []Value
}

func (h *hive) key(f folder) uint32 {
	var at []uint32
	for _, k := range f.keys {
		at = append(at, h.key(k))
	}
	b := make([]byte, 76)
	copy(b, "nk")
	b[2] = 0x20
	le.PutUint64(b[4:], 133000000000000000)
	le.PutUint32(b[20:], uint32(len(at)))
	le.PutUint16(b[72:], uint16(len(f.name)))
	list := func(at []uint32) uint32 {
		l := le.AppendUint16([]byte("lh"), uint16(len(at)))
		for _, a := range at {
			l = le.AppendUint32(le.AppendUint32(l, a), 0)
		}
		return h.add(l)
	}
	if len(at) > 100 { // then Windows makes a list of lists
		l := le.AppendUint16([]byte("ri"), 2)
		l = le.AppendUint32(l, list(at[:60]))
		l = le.AppendUint32(l, list(at[60:]))
		le.PutUint32(b[28:], h.add(l))
	} else if len(at) > 0 {
		le.PutUint32(b[28:], list(at))
	}
	var values []byte
	for _, v := range f.values {
		c := make([]byte, 20)
		copy(c, "vk")
		le.PutUint16(c[2:], uint16(len(v.Name)))
		le.PutUint32(c[12:], uint32(v.kind))
		c[16] = 1
		switch {
		case len(v.b) <= 4:
			le.PutUint32(c[4:], uint32(len(v.b))|0x80000000)
			copy(c[8:], v.b)
		case len(v.b) > 16344:
			var pieces []byte
			n := 0
			for p := range slices.Chunk(v.b, 16344) {
				pieces, n = le.AppendUint32(pieces, h.add(p)), n+1
			}
			d := le.AppendUint32(le.AppendUint16([]byte("db"), uint16(n)), h.add(pieces))
			le.PutUint32(c[4:], uint32(len(v.b)))
			le.PutUint32(c[8:], h.add(append(d, 0, 0, 0, 0)))
		default:
			le.PutUint32(c[4:], uint32(len(v.b)))
			le.PutUint32(c[8:], h.add(v.b))
		}
		values = le.AppendUint32(values, h.add(append(c, v.Name...)))
	}
	if len(values) > 0 {
		le.PutUint32(b[36:], uint32(len(f.values)))
		le.PutUint32(b[40:], h.add(values))
	}
	return h.add(append(b, f.name...))
}

func registry(f folder) []byte {
	h := &hive{b: make([]byte, 32)}
	copy(h.b, "hbin")
	top := h.key(f)
	head := make([]byte, 4096)
	copy(head, "regf")
	le.PutUint32(head[4:], 7)
	le.PutUint32(head[8:], 7)
	le.PutUint64(head[12:], 133000000000000000)
	le.PutUint32(head[20:], 1)
	le.PutUint32(head[24:], 5)
	le.PutUint32(head[36:], top)
	return append(append(head, h.b...), make([]byte, 64)...)
}

func words(name, text string) Value { return Value{name, 1, wide(text + "\x00")} }
func number32(name string, n uint32) Value {
	return Value{name, 4, le.AppendUint32(nil, n)}
}

func software() folder {
	many := folder{name: "Many"}
	for i := range 150 {
		many.keys = append(many.keys, folder{name: fmt.Sprintf("Key%03d", i)})
	}
	return folder{name: "ROOT", keys: []folder{many, {name: "Microsoft", keys: []folder{
		{name: "Windows", keys: []folder{{name: "CurrentVersion", keys: []folder{{name: "Run", values: []Value{words("Updater", `C:\x.exe`), words("Tray\x07\x1b[2J", "y"), words("Old Helper", "z"), words(`C:\Users\Ann\x.exe`, "z")}},
			{name: "Explorer", keys: []folder{{name: "StartupApproved", keys: []folder{{name: "Run", values: []Value{{"Updater", 3, []byte{2, 0, 0, 0}}, {"Old Helper", 3, []byte{3, 0, 0, 0}}}}}}}}}}}},
		{name: "Windows NT", keys: []folder{{name: "CurrentVersion", values: []Value{words("SystemRoot", `C:\Windows`), words("ProductName", "Windows 10 Pro"), words("EditionID", "Professional"), words("CurrentBuildNumber", "22631"), words("DisplayVersion", "23H2"),
			number32("UBR", 4602), number32("InstallDate", 1700000000), {"Large", 3, bytes.Repeat([]byte("0123456789"), 5000)}, {"Eight", 11, le.AppendUint64(nil, 1<<40)}}}}},
	}}}}
}

func TestHive(t *testing.T) {
	b := registry(software())
	h, err := OpenHive(bytes.NewReader(b), int64(len(b)))
	if err != nil || h.Behind || h.Written.Year() != 2022 {
		t.Fatal(h, err)
	}
	k, err := h.Key(`microsoft\WINDOWS NT\CurrentVersion`)
	if err != nil {
		t.Fatal(err)
	}
	if s := k.Text("productname"); s != "Windows 10 Pro" {
		t.Errorf("%q", s)
	}
	if n, err := k.Number("UBR"); n != 4602 || err != nil {
		t.Error(n, err)
	}
	if n, err := k.Number("Eight"); n != 1<<40 || err != nil {
		t.Error(n, err)
	}
	if b := k.Raw("Large"); len(b) != 50000 || string(b[49990:]) != "0123456789" || string(b[16340:16350]) != "0123456789" {
		t.Error(len(b))
	}
	if k, err = h.Key("Many"); err != nil {
		t.Fatal(err)
	}
	if all, err := k.Keys(); len(all) != 150 || err != nil || all[149].Name != "Key149" {
		t.Error(len(all), err)
	}
	if _, err := h.Key(`Microsoft\Nobody`); err == nil {
		t.Error("it found something that is not there")
	}
	// A neighbour with a wrong length: that one is lost, and the others are not
	i := bytes.Index(b, []byte("Windows\x00")) // its name stands 76 bytes behind its beginning
	for i >= 80 && string(b[i-76:i-74]) != "nk" {
		i += 1 + bytes.Index(b[i+1:], []byte("Windows"))
	}
	le.PutUint32(b[i-80:], 0x80000000)
	if h, err = OpenHive(bytes.NewReader(b), int64(len(b))); err != nil {
		t.Fatal(err)
	}
	if k, err := h.Key(`Microsoft\Windows NT\CurrentVersion`); err != nil || k.Text("ProductName") != "Windows 10 Pro" {
		t.Error("a damaged neighbour:", err)
	}
	if _, err := h.Key(`Microsoft\Windows\CurrentVersion`); err == nil {
		t.Error("it reads the damaged one")
	}
}

// log builds a log with entries that all use one form, as Windows does
type entry struct {
	when   time.Time
	source string
	id     uint16
	data   []string
}

func logFile(all ...entry) []byte {
	c := make([]byte, 64<<10)
	copy(c, "ElfChnk\x00")
	o := 512
	put := func(b ...byte) { o += copy(c[o:], b) }
	four := func(n int) { put(le.AppendUint32(nil, uint32(n))...) }
	name := func(s string) {
		four(o + 4) // it stands right behind
		four(0)
		put(0, 0)
		put(le.AppendUint16(nil, uint16(len(s)))...)
		put(wide(s + "\x00")...)
	}
	open := func(s string, more byte) {
		put(1|more, 0xff, 0xff)
		four(0)
		if name(s); more != 0 {
			four(0)
		}
	}
	form := 0
	for i, e := range all {
		start := o
		put(0x2a, 0x2a, 0, 0)
		four(0)
		put(le.AppendUint64(nil, uint64(i+1))...)
		put(le.AppendUint64(nil, uint64(e.when.Unix()+11644473600)*1e7)...)
		put(0x0f, 1, 1, 0, 0x0c, 1)
		four(1)
		if form == 0 {
			form = o + 4
			four(form)
			four(0)
			put(make([]byte, 16)...)
			size := o
			four(0)
			put(0x0f, 1, 1, 0)
			open("Event", 0)
			put(2)
			open("System", 0)
			put(2)
			open("Provider", 0x40)
			put(6)
			name("Name")
			put(0x0d, 0, 0, 1, 3)
			open("EventID", 0x40)
			put(6)
			name("Qualifiers")
			put(0x0e, 4, 0, 6)
			put(2, 0x0e, 1, 0, 6, 4)
			put(4)
			open("EventData", 0)
			put(2)
			open("Data", 0)
			put(2, 0x0e, 2, 0, 0x81, 4)
			open("Data", 0x40)
			put(6)
			name("Name")
			put(0x05, 1, 5, 0)
			put(wide("State")...)
			put(2, 0x0e, 3, 0, 0x14, 4)
			put(4, 4, 0)
			le.PutUint32(c[size:], uint32(o-size-4))
		} else {
			four(form)
		}
		data := wide(strings.Join(e.data, "\x00") + "\x00")
		source := wide(e.source)
		four(5)
		put(le.AppendUint16(nil, uint16(len(source)))...)
		put(1, 0, 2, 0, 6, 0)
		put(le.AppendUint16(nil, uint16(len(data)))...)
		put(0x81, 0, 4, 0, 0x14, 0, 0, 0, 0, 0)
		put(source...)
		put(le.AppendUint16(nil, e.id)...)
		put(data...)
		put(0x9f, 0, 0, 0)
		put(0)
		for (o-start)%8 != 4 {
			put(0)
		}
		four(o + 4 - start)
		le.PutUint32(c[start+4:], uint32(o-start))
	}
	le.PutUint32(c[48:], uint32(o))
	head := make([]byte, 4096)
	copy(head, "ElfFile\x00")
	return append(head, c...)
}

func TestEvents(t *testing.T) {
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	b := logFile(entry{day, "Microsoft-Windows-WER-SystemErrorReporting", 1001, []string{"0x0000009f (0x0000000000000003, 0xffff)", `C:\Windows\MEMORY.DMP`}}, entry{day.Add(time.Hour), "disk", 7, []string{`\Device\Harddisk0\DR0`}}, entry{day.Add(2 * time.Hour), "disk", 7, nil})
	var all []Event
	broken, err := Events(bytes.NewReader(b), int64(len(b)), time.Now().Add(time.Minute), func(e Event) { all = append(all, e) })
	if err != nil || broken != 0 || len(all) != 3 {
		t.Fatal(broken, err, all)
	}
	if e := all[0]; !e.When.Equal(day) || e.Source != "Microsoft-Windows-WER-SystemErrorReporting" || e.ID != 1001 || len(e.Data) != 3 || e.Data[1].Text != `C:\Windows\MEMORY.DMP` || e.Get("State") != "0x9f" {
		t.Errorf("%+v", e)
	}
	if code, ok := bugCheck(all[0]); code != 0x9f || !ok {
		t.Error(code)
	}
	if e := all[2]; e.Source != "disk" || e.ID != 7 {
		t.Errorf("%+v", e)
	}
}

// quick: whatever lies on a disk, nobody waits long for it
func quick(t *testing.T, do func()) {
	// A test that ends on its own could not tell about one that never ends
	stop := time.AfterFunc(5*time.Second, func() { panic("it does not come to an end") })
	do()
	stop.Stop()
}

func FuzzHive(f *testing.F) {
	whole := registry(software())
	f.Add(4096+100, []byte{1})
	f.Fuzz(func(t *testing.T, at int, with []byte) {
		if at < 0 || at > len(whole) {
			return
		}
		b := bytes.Clone(whole)
		copy(b[at:], with)
		h, err := OpenHive(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			return
		}
		quick(t, func() {
			for _, p := range []string{"", "Many", `Microsoft\Windows NT\CurrentVersion`, `Microsoft\Windows\CurrentVersion\Run`} {
				if k, err := h.Key(p); err == nil {
					k.Keys()
					k.Values()
				}
			}
		})
	})
}

func FuzzEvents(f *testing.F) {
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	whole := logFile(entry{day, "disk", 7, []string{"a", "b"}}, entry{day, "Ntfs", 55, nil})
	f.Add(4096+600, []byte{1})
	f.Fuzz(func(t *testing.T, at int, with []byte) {
		if at < 0 || at > len(whole) {
			return
		}
		b := bytes.Clone(whole)
		copy(b[at:], with)
		quick(t, func() { Events(bytes.NewReader(b), int64(len(b)), time.Now().Add(time.Minute), func(Event) {}) })
	})
}

// ill is a Windows with some troubles, in files as they lie on its disk
func ill() map[string][]byte {
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	dump := make([]byte, 8192)
	copy(dump, "PAGEDU64")
	le.PutUint32(dump[0x38:], 0x124)
	log := []entry{{day.AddDate(0, -3, 0), "disk", 7, nil}, {day, "Microsoft-Windows-WER-SystemErrorReporting", 1001, []string{"0x0000009f (0x03, 0xff)", "x"}}}
	for i := range 14 {
		log = append(log, entry{day.Add(time.Duration(i) * time.Hour), "disk", 153, []string{`\Device\Harddisk0\DR0`}})
	}
	log = append(log, entry{day.Add(15 * time.Hour), "EventLog", 6008, nil}, entry{day.Add(16 * time.Hour), "Somebody", 6008, nil})
	all := map[string][]byte{"Windows/System32/config/SOFTWARE": registry(software()), "Windows/System32/winevt/Logs/System.evtx": logFile(log...), "hiberfil.sys": append([]byte("HIBR"), make([]byte, 4092)...), "Windows/Minidump/120126-1.dmp": dump, "Windows/Minidump/notes.txt": []byte("x")}
	for name, s := range map[string]string{ // what its people would miss
		"Users/Ann/Desktop/Shopping list.txt":      "Bread, apples, a new fan for the computer",
		"Users/Ann/Documents/Letter to school.txt": "Dear Mrs. Miller,\r\n\r\nTom has a cold and stays at home today.\r\n\r\nAnn",
		"Users/Ann/Documents/Passwords.txt":        "In the blue book in the kitchen",
		"Users/Tom/Documents/Homework.txt":         "The three states of water are ice, water and steam.",
		"Users/Tom/Downloads/Song.txt":             "La la la",
		"Users/Public/Documents/Family recipe.txt": "Four eggs, a pound of flour, and patience",
	} {
		all[name] = []byte(s)
	}
	if os.Getenv("AWAKE") != "" { // it was switched off as it should be, and its file system has errors
		all["hiberfil.sys"] = make([]byte, 4096)
		all["Windows/System32/winevt/Logs/System.evtx"] = logFile(append(log, entry{day.Add(17 * time.Hour), "Ntfs", 55, []string{"", "C:"}})...)
	}
	return all
}

func TestIll(t *testing.T) {
	if to := os.Getenv("ILL"); to != "" { // for tools/windows-test.sh
		for name, b := range ill() {
			os.MkdirAll(filepath.Dir(filepath.Join(to, name)), 0o755)
			if err := os.WriteFile(filepath.Join(to, name), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	from := os.Getenv("ILLDISK")
	if from == "" {
		t.Skip("tools/windows-test.sh runs this one")
	}
	f, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := f.Stat()
	d, err := Open(f, s.Size())
	if err != nil {
		t.Fatal(err)
	}
	r, err := Look(d)
	if err != nil {
		t.Fatal(err)
	}
	all := r.Title() + "\n" + strings.Join(r.Words(time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)), "\n")
	t.Log(all)
	for _, want := range []string{"Windows 11 Pro 23H2, build 22631.4602", "a blue screen 2 times", "WHEA_UNCORRECTABLE_ERROR", "Before that: 0x9F, DRIVER_POWER_STATE_FAILURE (December 1, 2026).", "until December 2, 2026", "a disk had to be asked again (14 times)", "until December 2, 2026: a disk had", "without being switched off (once)", `for everybody who uses it: "Updater", "Tray[2J". Those`, "put to sleep", "This version of it was installed on November 14, 2023", "This version got its last update on November 11, 2025"} {
		if !strings.Contains(all, want) {
			t.Error("it does not say:", want)
		}
	}
	if len(r.Unread) > 0 {
		t.Error(r.Unread)
	}

	// The same disk with wounds. What can still be read counts, and nothing is said that is not true
	b, err := io.ReadAll(io.NewSectionReader(f, 0, s.Size()))
	if err != nil {
		t.Fatal(err)
	}
	place := d.mft.runs[0].at*d.cluster + 6*int64(d.record) // the list of what is free
	for o := place + int64(raw(b).u16(int(place)+0x14)); raw(b).u32(int(o)) != 0xffffffff; o += raw(b).u32(int(o) + 4) {
		if raw(b).u32(int(o)) == 0x80 {
			le.PutUint16(b[o+32:], 0xfff0)
		}
	}
	look := func() (Report, error) {
		d, err := Open(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			t.Fatal(err)
		}
		return Look(d)
	}
	r, err = look()
	if all := strings.Join(r.Words(time.Now()), "\n"); err != nil || r.Free != -1 || len(r.Unread) != 1 || r.Stops != 2 || strings.Contains(all, "free.") || !strings.Contains(all, "how much is free") {
		t.Error("one damaged record:", err, all)
	}

	// How the file for its sleep begins says whether it sleeps
	sleep := bytes.Index(b, append([]byte("HIBR"), make([]byte, 500)...))
	if sleep < 0 {
		t.Fatal("it does not sleep")
	}
	for word, is := range map[string][2]bool{"hibr": {true}, "RSTR": {true}, "wake": {}, "WAKE": {}, "\x00\x00\x00\x00": {}, "what": {false, true}} {
		copy(b[sleep:], word)
		if r, err := look(); err != nil || r.Asleep != is[0] || r.Unsure != is[1] {
			t.Errorf("%q: %v %v %v", word, r.Asleep, r.Unsure, err)
		}
	}
	// That file can be in the damaged part of the topmost folder
	d, err = Open(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.List(""); err != nil || len(d.seen[5]) < 2 {
		t.Fatal(d.seen, err)
	}
	d.seen[5] = slices.DeleteFunc(d.seen[5], func(e Entry) bool { return strings.EqualFold(e.Name, "hiberfil.sys") })
	if r, err := Look(d); err != nil || r.Asleep || r.Unsure || r.Torn {
		t.Error("without such a file it cannot sleep:", r, err)
	}
	if d, err = Open(bytes.NewReader(b), int64(len(b))); err != nil { // one that lives in another folder
		t.Fatal(err)
	}
	if _, err = d.List(""); err != nil {
		t.Fatal(err)
	}
	copy(b[sleep:], "hibr")
	at := slices.IndexFunc(d.seen[5], func(e Entry) bool { return e.Name == "Windows" })
	whole := slices.Clone(d.seen[5])
	d.seen[5] = slices.Delete(d.seen[5], at, at+1)
	if r, err := Look(d); !errors.Is(err, ErrMissing) || !r.Asleep || r.Unsure {
		t.Error("it sleeps in another folder:", r, err)
	}
	d.seen[5] = slices.DeleteFunc(whole, func(e Entry) bool { return strings.EqualFold(e.Name, "hiberfil.sys") })
	d.hurt[5] = true
	if r, err := Look(d); err != nil || !r.Torn || !r.Unsure || r.NeedsCheck() {
		t.Error("nobody knows whether it sleeps:", r, err)
	}
}

// Only errors of its own disk are a reason to check it, and only as long as nobody has
func TestOwnErrors(t *testing.T) {
	day := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	about := func(id int, drive, does string) Event {
		return Event{Source: "Microsoft-Windows-Ntfs", ID: id, Data: []Field{{"DriveName", drive}, {"DeviceName", `\Device\HarddiskVolume3`}, {"CorruptionActionState", does}}}
	}
	old := func(drive string) Event { // as Windows 7 says it
		return Event{Source: "Ntfs", ID: 55, Data: []Field{{"", ""}, {"", drive}}}
	}
	some, wrong, well, scan := Event{Source: "Somebody"}, about(55, "C:", ""), about(98, "C:", "0"), about(98, "C:", "1")
	for _, c := range []struct {
		what  string
		drive string
		log   []Event
		times int
		want  bool
	}{
		{"its own", "C:", []Event{wrong}, 1, true}, {"with other letters", "c:", []Event{wrong, some}, 1, true}, {"of Windows 7", "C:", []Event{old("C:")}, 1, true},
		{"a USB drive", "C:", []Event{about(55, "E:", ""), old("E:")}, 2, false}, {"a shadow copy", "C:", []Event{about(55, `\\?\Volume{1}`, "")}, 1, false},
		{"nobody knows its letter", "", []Event{wrong, old("")}, 2, false}, {"it wants a scan", "C:", []Event{well, scan}, 1, true},
		{"it is well since then", "C:", []Event{wrong, some, well}, 1, false}, {"it was well before", "C:", []Event{well, wrong}, 1, true},
		{"another one is well", "C:", []Event{wrong, about(98, "D:", "0")}, 1, true}, {"always well", "C:", []Event{well, well}, 0, false},
	} {
		for _, turned := range []bool{false, true} { // the pieces of a log are in no order
			r := Report{drive: c.drive}
			n := notes{r: &r, last: -1, well: -1}
			for i := range c.log {
				if turned {
					i = len(c.log) - 1 - i
				}
				e := c.log[i]
				e.No, e.When = int64(i+1), day.Add(time.Duration(i)*time.Hour)
				n.hear(e)
			}
			n.sum()
			times := 0
			for _, o := range r.Troubles {
				times += o.Times
			}
			if r.Errors != c.want || r.NeedsCheck() != c.want || times != c.times {
				t.Errorf("%s: %v, %+v", c.what, turned, r)
			}
		}
	}
}

func TestLog(t *testing.T) {
	day := time.Date(2026, 6, 1, 10, 0, 0, 0, time.UTC)
	disk := entry{day, "disk", 153, nil}
	said := func(log []byte, r io.ReaderAt) (Report, error) {
		if r == nil {
			r = bytes.NewReader(log)
		}
		var is Report
		err := is.entries(r, int64(len(log)))
		return is, err
	}
	// A clock that was wrong once hides nothing
	r, err := said(logFile(disk, disk, entry{day.AddDate(5, 0, 0), "Somebody", 1, nil}, disk), nil)
	if err != nil || !r.Newest.Equal(day) || len(r.Troubles) != 1 || r.Troubles[0].Times != 3 {
		t.Error("the clock:", r, err)
	}
	// The worst comes first, however often something else was
	r, _ = said(logFile(disk, disk, entry{day, "Service Control Manager", 7031, nil}, entry{day, "disk", 52, nil}, entry{day, "stornvme", 129, nil}), nil)
	if w := strings.Join(r.Words(day), "\n"); len(r.Troubles) != 4 || !strings.HasPrefix(w, "A disk has said itself that it will fail soon") || !strings.Contains(w, "started again (once), a disk had to be asked again (2 times), a service") {
		t.Error("the order:", w)
	}
	// A piece that cannot be read does not take the others with it
	two := append(logFile(disk, disk), logFile(disk)[4096:]...)
	two = append(two, logFile(disk)[4096:]...)
	r, err = said(two, hurt{bytes.NewReader(two), 4096 + 65536 + 100, 4096 + 65536 + 101})
	if err == nil || len(r.Troubles) != 1 || r.Troubles[0].Times != 3 {
		t.Error("a place that cannot be read:", r, err)
	}
	// All blue screens count, also those of the same kind one after the other
	var many []entry
	for i := range 30 {
		many = append(many, entry{day.Add(time.Duration(i) * 5 * time.Minute), "BugCheck", 1001, []string{"0x000000d1 (0x0)"}})
	}
	r, _ = said(logFile(many...), nil)
	if len(r.Crashes) != 30 {
		t.Error(len(r.Crashes), "blue screens")
	}
	r.crash(day.Add(time.Minute), 0xd1, byDump)
	r.crash(day.Add(2*time.Hour), 0xd1, byDump)
	if len(r.Crashes) != 30 {
		t.Error("the same one counts twice")
	}
}

func TestUntil(t *testing.T) {
	for _, c := range [][4]string{{"Windows 10 Home", "1809", "Core", "2020-11-10"}, {"Windows 10 Enterprise", "1809", "Enterprise", "2021-05-11"}, {"Windows 10 Enterprise LTSC 2021", "21H2", "EnterpriseS", ""}, {"Windows 11 Pro N", "24H2", "ProfessionalN", "2026-10-13"},
		{"Windows 11 Education", "24H2", "Education", "2027-10-12"}, {"Windows 11 Pro", "31H2", "Professional", ""}, {"Windows 7 Home Premium", "Service Pack 1", "HomePremium", "2020-01-14"}, {"Windows XP", "Service Pack 3", "", "2014-04-08"},
		{"Windows Server 2019 Standard", "1809", "ServerStandard", ""}, {"Windows", "", "", ""}, {"Windows 8.1 Pro", "", "Professional", "2023-01-10"}} {
		got := ""
		if d := until(c[0], c[1], c[2]); !d.IsZero() {
			got = d.Format(time.DateOnly)
		}
		if got != c[3] {
			t.Errorf("%v: %q", c, got)
		}
	}
	for name, is := range map[string]string{"OneDrive": "OneDrive", `C:\Users\Ann\x`: "", "ann@example.org": "", "Good \x1b[2JTool\n": "Good [2JTool", strings.Repeat("x", 50): strings.Repeat("x", 40)} {
		if program(name) != is {
			t.Errorf("%q: %q", name, program(name))
		}
	}
	r := Report{Name: "Windows 10 Pro 22H2", Supported: until("Windows 10 Pro", "22H2", "Professional"), Longer: true, Free: -1}
	if w := strings.Join(r.Words(time.Now()), "\n"); !strings.Contains(w, "signed up for longer support") {
		t.Error(w)
	}
	if w := strings.Join(r.Words(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)), "\n"); w != "It gets updates until October 14, 2025." {
		t.Error(w)
	}
}
