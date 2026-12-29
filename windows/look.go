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
	Supported time.Time `json:"supported,omitzero"` // until then everybody gets updates for it
	Longer    bool      `json:"longer,omitempty"`   // and whoever signs up gets them longer
	Installed time.Time `json:"installed,omitzero"` // this version of it
	Size      int64     `json:"size"`
	Free      int64     `json:"free"`               // -1: nobody knows
	Asleep    bool      `json:"asleep,omitempty"`   // it was not switched off but put to sleep
	Unsure    bool      `json:"unsure,omitempty"`   // nobody could find out whether it is asleep
	Check     bool      `json:"check,omitempty"`    // it wants to check its disk
	Errors    bool      `json:"errors,omitempty"`   // its own file system had some, and it has not said since then that all is well
	Frail     bool      `json:"frail,omitempty"`    // places on a disk could not be read
	Torn      bool      `json:"torn,omitempty"`     // the description of a folder is damaged
	Headless  bool      `json:"headless,omitempty"` // the first sector is gone, so it cannot start
	Behind    bool      `json:"behind,omitempty"`   // the newest changes to its settings are not in here
	Newest    time.Time `json:"newest,omitzero"`    // the last entry in its log
	Stops     int       `json:"stops,omitempty"`    // so many blue screens, and the last ones of them:
	Crashes   []Crash   `json:"crashes,omitempty"`
	Troubles  []Trouble `json:"troubles,omitempty"`
	Starts    []string  `json:"starts,omitempty"` // programs that start by themselves for everybody
	Unread    []string  `json:"unread,omitempty"` // what could not be read, and why

	drive string // the letter that it gives to its own disk, such as C:
}

// Crash is a blue screen
type Crash struct {
	When time.Time `json:"when"`
	What string    `json:"what"`
	Look string    `json:"look,omitempty"`
	from int       // who has told about it, one bit for each
}

// Trouble is something that Windows has written down in its last thirty days
type Trouble struct {
	What  string    `json:"what"`
	Rank  int       `json:"rank"` // the lower, the worse
	Times int       `json:"times"`
	Last  time.Time `json:"last"`
}

// NeedsCheck says whether this Windows has a reason to check its disk and has not noted that
// it will. While it sleeps, it remembers the disk as it was, so nobody may change anything there.
func (r Report) NeedsCheck() bool {
	if r.Check || r.Asleep || r.Unsure || r.Headless || len(r.Troubles) > 0 && r.Troubles[0].Rank == dying {
		return false
	}
	return r.Torn || r.Errors
}

const (
	month   = 30 * 24 * time.Hour
	forLog  = 40 * time.Second // a log can be long, and somebody can have made it longer
	dying   = 0                // the rank of a disk that knows that it will fail
	frail   = 2                // up to this one a disk has lost something
	ofDisks = 5                // and up to this one it is about a disk
	ofFiles = 6                // the file system itself
)

// Look reads what is worth knowing
func Look(d *Disk) (r Report, err error) {
	defer sound(&err)
	// Each part for itself: one that makes no sense does not take the others with it
	part := func(what string, do func() error) {
		err := func() (err error) {
			defer sound(&err)
			return do()
		}()
		if err != nil && !errors.Is(err, ErrMissing) {
			r.Unread = append(r.Unread, what+" ("+err.Error()+")")
		}
	}
	// First of all, because an old Windows can lie in another folder and sleep all the same
	r.Unsure = true
	part("whether it sleeps", func() (err error) {
		r.Asleep, err = d.asleep()
		r.Unsure = err != nil && !errors.Is(err, ErrMissing)
		return
	})
	folder, err := d.Find("Windows/System32/config")
	if err != nil {
		return r, err
	} else if !folder.Folder {
		return r, ErrMissing
	}
	r.Headless = d.spared
	r.Size, r.Free = d.Size, -1
	part("how much is free", func() error {
		n, err := d.Free()
		if err == nil {
			r.Free = n
		}
		return err
	})
	part("whether it wants to check its disk", func() (err error) { r.Check, err = d.Check(); return })
	part("which one it is", func() error { return r.software(d) })
	part("its log", func() error { return r.log(d) })
	part("its records of blue screens", func() error { return r.dumps(d) })
	if r.Torn = len(d.hurt) > 0; r.Torn {
		r.Unread = append(r.Unread, "all of its folders, because some are damaged")
	}
	r.Frail = d.blind || slices.ContainsFunc(r.Troubles, func(t Trouble) bool { return t.Rank <= frail })
	slices.SortFunc(r.Crashes, func(a, b Crash) int { return b.When.Compare(a.When) })
	r.Stops = len(r.Crashes)
	r.Crashes = r.Crashes[:min(len(r.Crashes), 10)]
	if r.Name == "" {
		r.Name = "Windows"
	}
	return r, nil
}

// asleep: at its end Windows keeps its memory in this file, and goes on from there.
// Newer ones do half of that each time somebody chooses to switch off. When it has come
// back, the file begins with another word or is empty.
func (d *Disk) asleep() (bool, error) {
	s, err := d.Content("hiberfil.sys")
	if err != nil {
		return false, err
	}
	b := make([]byte, 4)
	if n, err := s.ReadAt(b, 0); n < len(b) && err != io.EOF {
		return false, err
	}
	switch strings.ToLower(string(b)) {
	case "hibr", "rstr": // the second one: it wanted to come back and did not get there
		return true, nil
	case "wake", "\x00\x00\x00\x00":
		return false, nil
	}
	return false, errors.New("its file for that begins with something that I do not know")
}

func (d *Disk) hive(name string) (*Hive, error) {
	s, err := d.Content("Windows/System32/config/" + name)
	if err != nil {
		return nil, err
	}
	return OpenHive(s, s.Size)
}

// The last day on which everybody got updates, at home and in companies, as Microsoft
// says it at learn.microsoft.com/lifecycle
var ends = map[string][2]string{
	"Windows XP": {"2014-04-08", "2014-04-08"}, "Windows Vista": {"2017-04-11", "2017-04-11"}, "Windows 7": {"2020-01-14", "2020-01-14"},
	"Windows 8": {"2016-01-12", "2016-01-12"}, "Windows 8.1": {"2023-01-10", "2023-01-10"},
	"Windows 10 1511": {"2017-10-10", "2017-10-10"}, "Windows 10 1607": {"2018-04-10", "2019-04-09"}, "Windows 10 1703": {"2018-10-09", "2019-10-08"},
	"Windows 10 1709": {"2019-04-09", "2020-10-13"}, "Windows 10 1803": {"2019-11-12", "2021-05-11"}, "Windows 10 1809": {"2020-11-10", "2021-05-11"},
	"Windows 10 1903": {"2020-12-08", "2020-12-08"}, "Windows 10 1909": {"2021-05-11", "2022-05-10"}, "Windows 10 2004": {"2021-12-14", "2021-12-14"},
	"Windows 10 20H2": {"2022-05-10", "2023-05-09"}, "Windows 10 21H1": {"2022-12-13", "2022-12-13"}, "Windows 10 21H2": {"2023-06-13", "2024-06-11"},
	"Windows 10 22H2": {"2025-10-14", "2025-10-14"},
	"Windows 11 21H2": {"2023-10-10", "2024-10-08"}, "Windows 11 22H2": {"2024-10-08", "2025-10-14"}, "Windows 11 23H2": {"2025-11-11", "2026-11-10"},
	"Windows 11 24H2": {"2026-10-13", "2027-10-12"}, "Windows 11 25H2": {"2027-10-12", "2028-10-10"}, "Windows 11 26H1": {"2028-03-14", "2029-03-13"},
	"Windows 11 26H2": {"2028-10-09", "2029-10-09"},
}

// until says when the updates end. Editions with a time of their own, such as those for
// machines and servers, are left out.
func until(name, version, edition string) (day time.Time) {
	company := 0
	switch edition = strings.TrimSuffix(edition, "N"); {
	case edition == "Enterprise", edition == "Education":
		company = 1
	case edition == "", strings.HasPrefix(edition, "Core"), strings.HasPrefix(edition, "Professional"), strings.HasPrefix(edition, "Home"), edition == "Ultimate", edition == "Starter", edition == "Business":
	default:
		return
	}
	word := strings.Fields(name)
	if len(word) < 2 {
		return
	}
	e, ok := ends[word[0]+" "+word[1]]
	if !ok {
		e, ok = ends[word[0]+" "+word[1]+" "+version]
	}
	if ok {
		day, _ = time.Parse(time.DateOnly, e[company])
	}
	return
}

func (r *Report) software(d *Disk) error {
	h, err := d.hive("SOFTWARE")
	if err != nil {
		return err
	}
	r.Behind = h.Behind
	k, err := h.Key(`Microsoft\Windows NT\CurrentVersion`)
	if err != nil {
		return err
	}
	if root := k.Text("SystemRoot"); len(root) > 2 && root[1] == ':' {
		r.drive = root[:2]
	}
	r.Name = strings.TrimPrefix(plain(k.Text("ProductName"), 60), "Microsoft ")
	r.Build = plain(cmp.Or(k.Text("CurrentBuildNumber"), k.Text("CurrentBuild")), 20)
	if n, _ := strconv.Atoi(r.Build); n >= 22000 { // it still calls itself 10 there
		r.Name = strings.Replace(r.Name, "Windows 10", "Windows 11", 1)
	}
	version := plain(cmp.Or(k.Text("DisplayVersion"), k.Text("ReleaseId"), k.Text("CSDVersion")), 20)
	r.Supported = until(r.Name, version, k.Text("EditionID"))
	r.Longer = strings.HasPrefix(r.Name, "Windows 10") && version == "22H2"
	if version != "" {
		r.Name += " " + version
	}
	if n, err := k.Number("UBR"); err == nil {
		r.Build += fmt.Sprint(".", n)
	}
	if n, err := k.Number("InstallDate"); err == nil && n > 0 {
		r.Installed = time.Unix(n, 0).UTC()
	}
	for _, where := range [][2]string{{`Microsoft\Windows\CurrentVersion\Run`, "Run"}, {`WOW6432Node\Microsoft\Windows\CurrentVersion\Run`, "Run32"}} {
		k, err := h.Key(where[0])
		if err != nil {
			continue
		}
		all, err := k.Values()
		if err != nil {
			return err
		}
		off := map[string]bool{} // what somebody has switched off stays in the list
		if k, err := h.Key(`Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\` + where[1]); err == nil {
			said, _ := k.Values()
			for _, v := range said {
				if b := k.Raw(v.Name); len(b) > 0 && b[0]&1 != 0 {
					off[strings.ToLower(v.Name)] = true
				}
			}
		}
		for _, v := range all {
			if name := program(v.Name); name != "" && !off[strings.ToLower(v.Name)] && len(r.Starts) < 40 && !slices.Contains(r.Starts, name) {
				r.Starts = append(r.Starts, name)
			}
		}
	}
	return nil
}

// program is the name of one. Some put a whole path there, and that can have the name of
// a person in it.
func program(name string) string {
	if strings.ContainsAny(name, `\/:@"%`) {
		return ""
	}
	return plain(name, 40)
}

// plain leaves only letters that a screen can show
func plain(s string, most int) string {
	s = strings.TrimSpace(strings.Map(func(c rune) rune {
		if c < 32 || c > 126 {
			return -1
		}
		return c
	}, s))
	return s[:min(len(s), most)]
}

// what an entry of the log means. Most entries mean nothing to anybody. The worst come first.
var troubles = []struct {
	source []string
	ids    []int
	rank   int
	what   string
}{
	{[]string{"disk"}, []int{52}, dying, "a disk has said itself that it will fail soon"},
	{[]string{"disk"}, []int{7}, 1, "a place on a disk could not be read"},
	{[]string{"disk"}, []int{154}, 2, "a disk reported an error of its hardware"},
	{[]string{"disk"}, []int{11, 51}, 3, "a disk or its cable made errors"},
	{[]string{"storahci", "stornvme", "iaStor", "iaStorA", "iaStorAC", "iaStorAV", "iaStorAVC", "iaStorV", "iaStorVD", "nvstor", "nvstor64", "amdsata", "amd_sata", "atapi", "msahci", "LSI_SAS"}, []int{129}, 4, "a disk did not answer any more and was started again"},
	{[]string{"disk"}, []int{153}, 5, "a disk had to be asked again"},
	{[]string{"Ntfs"}, []int{55, 98}, ofFiles, "the file system had errors"},
	{[]string{"WHEA-Logger"}, []int{1, 17, 18, 19, 20, 46, 47}, 7, "the hardware reported an error"},
	{[]string{"EventLog"}, []int{6008}, 8, "it went off without being switched off"},
	{[]string{"Display"}, []int{4101}, 9, "the graphics driver stopped and came back"},
	{[]string{"Kernel-Processor-Power"}, []int{37}, 10, "the processor was slowed down, because of heat or of its power supply"},
	{[]string{"WindowsUpdateClient"}, []int{20}, 11, "an update could not be installed"},
	{[]string{"Service Control Manager"}, []int{7000, 7001, 7023, 7024, 7031, 7034}, 12, "a service did not start or ended by itself"},
}

const ( // who has told about a blue screen
	byReport = 1 << iota
	byPower
	byDump
)

func (r *Report) log(d *Disk) error {
	s, err := d.Content("Windows/System32/winevt/Logs/System.evtx")
	if errors.Is(err, ErrMissing) {
		if _, err := d.Find("Windows/System32/config/SysEvent.Evt"); err == nil {
			return errors.New("it is one of the old kind")
		}
	}
	if err != nil {
		return err
	}
	return r.entries(s, s.Size)
}

func (r *Report) entries(log io.ReaderAt, size int64) error {
	n := notes{r: r, last: -1, well: -1}
	broken, err := Events(log, size, time.Now().Add(forLog), n.hear)
	n.sum()
	slices.SortFunc(r.Troubles, func(a, b Trouble) int { return a.Rank - b.Rank })
	if errors.Is(err, errEndless) {
		return errors.New("only a part of it, there is too much in it")
	} else if err != nil {
		return fmt.Errorf("only a part of it, then: %w", err)
	}
	if broken > 0 {
		return fmt.Errorf("%d pieces of it are damaged", broken)
	}
	return nil
}

// notes is what stays in mind of a log while it is read
type notes struct {
	r    *Report
	all  []found
	last int64 // the newest entry
	well int64 // and the newest one that says that the file system of this Windows is well
}

type found struct {
	kind int
	when time.Time
	no   int64
	own  bool // it names the drive of this Windows
}

func (n *notes) hear(e Event) {
	r := n.r
	if e.No > n.last { // the clock may have been wrong once, but the numbers go on
		n.last, r.Newest = e.No, e.When
	}
	source := strings.TrimPrefix(e.Source, "Microsoft-Windows-")
	if (source == "WER-SystemErrorReporting" || source == "BugCheck") && e.ID == 1001 {
		if code, ok := bugCheck(e); ok {
			r.crash(e.When, code, byReport)
		}
		return
	} else if source == "Kernel-Power" && e.ID == 41 {
		if code, err := strconv.ParseInt(e.Get("BugcheckCode"), 0, 64); err == nil && code != 0 {
			r.crash(e.When, code, byPower)
		}
		return
	}
	// The log tells about every drive that was ever plugged in
	own := r.drive != "" && slices.ContainsFunc(e.Data, func(f Field) bool {
		return (f.Name == "" || f.Name == "DriveName") && strings.EqualFold(strings.TrimRight(f.Text, `\`), r.drive)
	})
	for i, t := range troubles {
		if !slices.Contains(t.ids, e.ID) || !slices.ContainsFunc(t.source, func(s string) bool { return strings.EqualFold(s, source) }) {
			continue
		}
		if e.ID == 98 { // mostly it only says that all is well
			if does, err := strconv.ParseInt(e.Get("CorruptionActionState"), 0, 64); err != nil {
				return
			} else if does == 0 {
				if own {
					n.well = max(n.well, e.No)
				}
				return
			}
		}
		if len(n.all) < 100000 {
			n.all = append(n.all, found{i, e.When, e.No, own})
		}
		return
	}
}

// sum puts the last thirty days into the report
func (n *notes) sum() {
	r := n.r
	for _, f := range n.all {
		if age := r.Newest.Sub(f.when); age > month || age < -24*time.Hour {
			continue
		}
		t := troubles[f.kind]
		i := slices.IndexFunc(r.Troubles, func(o Trouble) bool { return o.Rank == t.rank })
		if i < 0 {
			i, r.Troubles = len(r.Troubles), append(r.Troubles, Trouble{What: t.what, Rank: t.rank})
		}
		o := &r.Troubles[i]
		if o.Times++; f.when.After(o.Last) {
			o.Last = f.when
		}
		r.Errors = r.Errors || t.rank == ofFiles && f.own && f.no > n.well
	}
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

// crash: several tell about the same blue screen, some minutes apart. But nobody tells
// about the same one twice.
func (r *Report) crash(when time.Time, code int64, from int) {
	what, look := stopName(code)
	for i, c := range r.Crashes {
		if c.What == what && c.from&from == 0 && c.When.Sub(when).Abs() < 15*time.Minute {
			r.Crashes[i].from |= from
			return
		}
	}
	if len(r.Crashes) < 10000 {
		r.Crashes = append(r.Crashes, Crash{when, what, look, from})
	}
}

func (r *Report) dumps(d *Disk) error {
	all, err := d.List("Windows/Minidump")
	if err != nil {
		return err
	}
	slices.SortFunc(all, func(a, b Entry) int { return b.Changed.Compare(a.Changed) })
	bad := 0
	for _, e := range all[:min(len(all), 50)] {
		if e.Folder || !strings.EqualFold(path.Ext(e.Name), ".dmp") {
			continue
		}
		s, err := d.Content("Windows/Minidump/" + e.Name)
		if err == nil {
			var code int64
			if code, err = dumpCode(s); err == nil {
				r.crash(e.Changed, code, byDump)
			}
		}
		if err != nil {
			bad++
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d of them", bad)
	}
	return nil
}
