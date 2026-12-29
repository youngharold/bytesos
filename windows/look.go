package windows

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Report is what a Windows tells while it does not run. No names of people or of the
// computer, no keys, no documents: nobody needs them to find out what is wrong.
type Report struct {
	Name      string    `json:"name"`
	Build     string    `json:"build,omitempty"`
	Supported time.Time `json:"supported,omitzero"` // it gets no more updates since then
	Installed time.Time `json:"installed,omitzero"`
	Size      int64     `json:"size"`
	Free      int64     `json:"free"`
	Asleep    bool      `json:"asleep,omitempty"` // it was not switched off but put to sleep
	Check     bool      `json:"check,omitempty"`  // it wants to check its disk
	Newest    time.Time `json:"newest,omitzero"`  // the last entry in its log
	Crashes   []Crash   `json:"crashes,omitempty"`
	Troubles  []Trouble `json:"troubles,omitempty"`
	Starts    []string  `json:"starts,omitempty"` // programs that start by themselves
	Unread    []string  `json:"unread,omitempty"` // what could not be read, and why
}

// Crash is a blue screen
type Crash struct {
	When time.Time `json:"when"`
	What string    `json:"what"`
	Look string    `json:"look,omitempty"`
}

// Trouble is something that Windows has written down in its last thirty days
type Trouble struct {
	What  string    `json:"what"`
	Times int       `json:"times"`
	Last  time.Time `json:"last"`
}

const month = 30 * 24 * time.Hour

// Look reads all of it. If there is no Windows on this part of the disk, it is ErrMissing.
func Look(d *Disk) (r Report, err error) {
	folder, err := d.Find("Windows/System32/config")
	if err != nil {
		return r, err
	} else if !folder.Folder {
		return r, ErrMissing
	}
	missed := func(what string, err error) {
		if err != nil && !errors.Is(err, ErrMissing) {
			r.Unread = append(r.Unread, what+": "+err.Error())
		}
	}
	r.Size = d.Size
	r.Free, err = d.Free()
	missed("the free space", err)
	r.Check, err = d.Check()
	missed("whether it wants a check", err)
	r.Asleep = d.asleep()
	missed("its version", r.software(d))
	missed("its log", r.log(d))
	missed("its blue screens", r.dumps(d))
	slices.SortFunc(r.Crashes, func(a, b Crash) int { return b.When.Compare(a.When) })
	r.Crashes = r.Crashes[:min(len(r.Crashes), 10)]
	if r.Name == "" {
		r.Name = "Windows"
	}
	return r, nil
}

// asleep: at its end Windows keeps its memory in this file, and goes on from there.
// Newer ones do half of that each time somebody chooses to switch off.
func (d *Disk) asleep() bool {
	s, err := d.Content("hiberfil.sys")
	if err != nil {
		return false
	}
	b := make([]byte, 4)
	s.ReadAt(b, 0)
	return strings.EqualFold(string(b), "hibr")
}

func (d *Disk) hive(name string) (*Hive, error) {
	s, err := d.Content("Windows/System32/config/" + name)
	if err != nil {
		return nil, err
	}
	return OpenHive(s, s.Size)
}

// The last day on which everybody got updates
var ends = []struct {
	name string
	day  string
}{
	{"Windows XP", "2014-04-08"}, {"Windows Vista", "2017-04-11"}, {"Windows 7", "2020-01-14"},
	{"Windows 8.1", "2023-01-10"}, {"Windows 8", "2016-01-12"}, {"Windows 10", "2025-10-14"},
}

func (r *Report) software(d *Disk) error {
	h, err := d.hive("SOFTWARE")
	if err != nil {
		return err
	}
	k, err := h.Key(`Microsoft\Windows NT\CurrentVersion`)
	if err != nil {
		return err
	}
	r.Name = strings.TrimPrefix(plain(k.Text("ProductName")), "Microsoft ")
	r.Build = plain(cmp.Or(k.Text("CurrentBuildNumber"), k.Text("CurrentBuild")))
	if n, _ := strconv.Atoi(r.Build); n >= 22000 { // it still calls itself 10 there
		r.Name = strings.Replace(r.Name, "Windows 10", "Windows 11", 1)
	}
	if v := plain(cmp.Or(k.Text("DisplayVersion"), k.Text("ReleaseId"), k.Text("CSDVersion"))); v != "" {
		r.Name += " " + v
	}
	if n, err := k.Number("UBR"); err == nil {
		r.Build += fmt.Sprint(".", n)
	}
	if n, err := k.Number("InstallDate"); err == nil && n > 0 {
		r.Installed = time.Unix(n, 0).UTC()
	}
	for _, e := range ends {
		if strings.HasPrefix(r.Name, e.name) && !strings.Contains(r.Name, "LTS") {
			r.Supported, _ = time.Parse(time.DateOnly, e.day)
			break
		}
	}
	for _, where := range []string{`Microsoft\Windows\CurrentVersion\Run`, `WOW6432Node\Microsoft\Windows\CurrentVersion\Run`} {
		k, err := h.Key(where)
		if err != nil {
			continue
		}
		all, err := k.Values()
		if err != nil {
			return err
		}
		for _, v := range all {
			if name := plain(v.Name); name != "" && len(r.Starts) < 40 && !slices.Contains(r.Starts, name) {
				r.Starts = append(r.Starts, name)
			}
		}
	}
	return nil
}

// plain leaves only letters that a screen can show
func plain(s string) string {
	s = strings.TrimSpace(strings.Map(func(c rune) rune {
		if c < 32 || c > 126 {
			return -1
		}
		return c
	}, s))
	return s[:min(len(s), 80)]
}

// what an entry of the log means. Most entries mean nothing to anybody.
var troubles = []struct {
	source string
	ids    []int
	what   string
}{
	{"disk", []int{7, 11, 51, 52, 153, 154}, "the disk answered late or not at all"},
	{"Ntfs", []int{55, 137}, "the file system had errors"},
	{"Microsoft-Windows-Ntfs", []int{55, 98, 137}, "the file system had errors"},
	{"WHEA-Logger", []int{1, 17, 18, 19, 20, 46, 47}, "the hardware reported an error"},
	{"Display", []int{4101}, "the graphics driver stopped and came back"},
	{"Kernel-Processor-Power", []int{37}, "the processor was slowed down, often because of heat"},
	{"Service Control Manager", []int{7000, 7001, 7023, 7024, 7031, 7034}, "a service did not start or ended by itself"},
	{"WindowsUpdateClient", []int{20}, "an update could not be installed"},
	{"EventLog", []int{6008}, "it went off without being switched off"},
}

func (r *Report) log(d *Disk) error {
	s, err := d.Content("Windows/System32/winevt/Logs/System.evtx")
	if err != nil {
		return err
	}
	type found struct {
		what string
		when time.Time
	}
	var all []found
	broken, err := Events(s, s.Size, func(e Event) {
		if e.When.After(r.Newest) {
			r.Newest = e.When
		}
		source := strings.TrimPrefix(e.Source, "Microsoft-Windows-")
		if source == "WER-SystemErrorReporting" && e.ID == 1001 || source == "BugCheck" && e.ID == 1001 {
			if code, ok := bugCheck(e); ok {
				r.crash(e.When, code)
			}
			return
		}
		for _, t := range troubles {
			if strings.EqualFold(source, strings.TrimPrefix(t.source, "Microsoft-Windows-")) && slices.Contains(t.ids, e.ID) && len(all) < 100000 {
				if source == "Ntfs" && e.ID == 98 && e.Get("CorruptionActionState") == "0" {
					return // it only says that all is well
				}
				all = append(all, found{t.what, e.When})
				return
			}
		}
	})
	if err != nil {
		return err
	}
	for _, f := range all {
		if r.Newest.Sub(f.when) > month {
			continue
		}
		i := slices.IndexFunc(r.Troubles, func(t Trouble) bool { return t.What == f.what })
		if i < 0 {
			i, r.Troubles = len(r.Troubles), append(r.Troubles, Trouble{What: f.what})
		}
		if t := &r.Troubles[i]; true {
			if t.Times++; f.when.After(t.Last) {
				t.Last = f.when
			}
		}
	}
	slices.SortFunc(r.Troubles, func(a, b Trouble) int { return cmp.Or(b.Times-a.Times, cmp.Compare(a.What, b.What)) })
	if broken > 0 {
		r.Unread = append(r.Unread, fmt.Sprintf("its log: %d entries make no sense", broken))
	}
	return nil
}

// bugCheck finds the number in words like "0x0000009f (0x03, 0x08, ...)"
func bugCheck(e Event) (int64, bool) {
	for _, f := range e.Data {
		word, _, _ := strings.Cut(f.Text, " ")
		if n, err := strconv.ParseInt(strings.TrimPrefix(word, "0x"), 16, 64); err == nil && strings.HasPrefix(word, "0x") {
			return n, true
		}
	}
	return 0, false
}

// crash: the log and the file about the same blue screen are some minutes apart
func (r *Report) crash(when time.Time, code int64) {
	what, look := stopName(code)
	for _, c := range r.Crashes {
		if c.What == what && c.When.Sub(when).Abs() < 15*time.Minute {
			return
		}
	}
	r.Crashes = append(r.Crashes, Crash{when, what, look})
}

func (r *Report) dumps(d *Disk) error {
	all, err := d.List("Windows/Minidump")
	if err != nil {
		return err
	}
	slices.SortFunc(all, func(a, b Entry) int { return b.Changed.Compare(a.Changed) })
	for _, e := range all[:min(len(all), 20)] {
		if e.Folder || !strings.EqualFold(path.Ext(e.Name), ".dmp") {
			continue
		}
		s, err := d.Content("Windows/Minidump/" + e.Name)
		if err != nil {
			continue
		}
		if code, err := dumpCode(io.ReaderAt(s)); err == nil {
			r.crash(e.Changed, code)
		}
	}
	return nil
}
