package main

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"bytesos/phone/link"
)

// everything does all looks once more, and this time they also say the exact
// numbers and versions that a larger model needs to think further. Like all lines
// of a look they hold no names, serial numbers or places of the owner's files.
func (h *helper) everything(ctx context.Context, step func(int, string), part func(link.Found)) {
	h.deep = true
	defer func() { h.deep = false }()
	n := 0
	for i := range actions {
		x := &actions[i]
		if x.Fix {
			continue
		}
		step(n*100/len(looks), "looking: "+x.Does)
		n++
		look, cancel := context.WithTimeout(ctx, lookTime)
		f := h.look(look, x)
		late := look.Err() != nil
		cancel()
		if ctx.Err() != nil {
			return
		}
		if late {
			f = link.Found{What: x.Name, State: link.Unknown, Lines: []string{"Windows did not answer in time."}}
		}
		f.Screen = nil
		part(f)
	}
}

// hideName takes the names of people, of the computer and of its networks out of
// a text before it leaves this computer
func (h *helper) hideName(s string) string {
	// Windows may be stuck, so this has an end, and is tried again only now and then
	if !h.allNames && time.Since(h.named) > time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		h.names = h.findNames(ctx)
		h.allNames, h.named = ctx.Err() == nil, time.Now()
		cancel()
	}
	return link.HideNames(s, h.names)
}

func (h *helper) hideNames(l []string) {
	for i := range l {
		l[i] = h.hideName(l[i])
	}
}

// words that stand where names stand, but name nobody
var nobody = regexp.MustCompile(`(?i)^(windows|user|users|admin|administrator|owner|public|default|guest|none|test|home|office|network|workgroup|local|system|data|recovery|localhost|windows user|default string|system serial number|to be filled by o\.e\.m\.|systemprofile|localservice|networkservice|not (specified|applicable|available)|[\d.\s-]{1,4}|0+|f+)$`)

// findNames gathers the names of people, of the computer and of its networks, and
// its serial numbers, only to take them out of texts. They go nowhere.
func (h *helper) findNames(ctx context.Context) []string {
	var all []string
	add := func(s string) {
		if s = strings.TrimSpace(s); !nobody.MatchString(s) {
			all = append(all, s)
		}
	}
	const now, control = `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`, `HKLM\SYSTEM\CurrentControlSet\`
	person := func(s string) { // both names of somebody stand alone sometimes
		add(s)
		for _, w := range strings.Fields(s) {
			add(w)
		}
	}
	for _, k := range h.c.keys(now + `\ProfileList`) {
		p := h.c.values(now + `\ProfileList\` + k)["ProfileImagePath"].text()
		person(p[strings.LastIndex(p, `\`)+1:])
		person(h.c.values(`HKU\` + k + `\Software\Microsoft\Office\Common\UserInfo`)["UserName"].text())
	}
	for _, k := range h.c.keys(now + `\NetworkList\Profiles`) {
		add(h.c.values(now + `\NetworkList\Profiles\` + k)["ProfileName"].text())
	}
	person(h.c.values(now)["RegisteredOwner"].text())
	add(h.c.values(now)["RegisteredOrganization"].text())
	last := h.c.values(`HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\Authentication\LogonUI`)
	person(last["LastLoggedOnDisplayName"].text())
	who := last["LastLoggedOnUser"].text()
	add(who[strings.LastIndex(who, `\`)+1:])
	add(h.c.values(control + `Control\ComputerName\ComputerName`)["ComputerName"].text())
	add(h.c.values(control + `Services\Tcpip\Parameters`)["Hostname"].text())
	add(h.c.values(control + `Services\Tcpip\Parameters`)["Domain"].text())
	r, _ := h.c.ask(ctx, cimv2, "SELECT Name, FullName FROM Win32_UserAccount WHERE LocalAccount = TRUE")
	for _, x := range r {
		person(x.text("FullName"))
		add(x.text("Name"))
	}
	for _, x := range [][2]string{
		{"SerialNumber", "Win32_BIOS"}, {"SerialNumber", "Win32_BaseBoard"}, {"SerialNumber", "Win32_SystemEnclosure"},
		{"UUID", "Win32_ComputerSystemProduct"}, {"SerialNumber", "Win32_DiskDrive"}, {"VolumeSerialNumber", "Win32_LogicalDisk"}, {"VolumeName", "Win32_LogicalDisk"},
	} {
		r, _ := h.c.ask(ctx, cimv2, "SELECT "+x[0]+" FROM "+x[1])
		for _, s := range r {
			add(s.text(x[0]))
		}
	}
	return all
}

// more is only for everything
func (f *finding) more(line string, a ...any) { f.More = append(f.More, fmt.Sprintf(line, a...)) }

func (h *helper) deepSystem(ctx context.Context, f *finding) {
	if r, _ := h.c.ask(ctx, cimv2, "SELECT Version, OSArchitecture, OSLanguage, TotalVisibleMemorySize FROM Win32_OperatingSystem"); len(r) > 0 {
		now := h.c.values(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`)
		f.more("Windows version %s.%d, %s, edition %s, language number %d, memory %d MB", r[0].text("Version"), now["UBR"].number(), r[0].text("OSArchitecture"),
			now["EditionID"].text(), r[0].number("OSLanguage"), r[0].number("TotalVisibleMemorySize")>>10)
	}
	if r, _ := h.c.ask(ctx, cimv2, "SELECT Manufacturer, SMBIOSBIOSVersion, ReleaseDate FROM Win32_BIOS"); len(r) > 0 {
		f.more("BIOS version %s of %s, by %s", r[0].text("SMBIOSBIOSVersion"), date(r[0].time("ReleaseDate")), r[0].text("Manufacturer"))
	}
	if r, _ := h.c.ask(ctx, cimv2, "SELECT Name, NumberOfCores FROM Win32_Processor"); len(r) > 0 {
		f.more("processor %s, %d cores", r[0].text("Name"), r[0].number("NumberOfCores"))
	}
	if v, ok := h.c.values(`HKLM\SYSTEM\CurrentControlSet\Control\SecureBoot\State`)["UEFISecureBootEnabled"]; ok {
		f.more("Secure Boot %d", v.number())
	}
}

func date(t time.Time) string {
	if t.IsZero() {
		return "an unknown day"
	}
	return t.Format("2006-01-02")
}

// codes are the parts of some entries in the log that are numbers or names of
// parts of Windows. All others can hold anything, so they are never told.
var codes = map[string][]struct {
	name string
	i    int
}{
	"Application Error 1000":                          {{"AppVersion", 1}, {"ModuleName", 3}, {"ModuleVersion", 4}, {"ExceptionCode", 6}, {"FaultingOffset", 7}},
	"Application Hang 1002":                           {{"", 1}},
	"Microsoft-Windows-WER-SystemErrorReporting 1001": {{"param1", 0}},
	"BugCheck 1001":                                   {{"param1", 0}},
	"Microsoft-Windows-Kernel-Power 41":               {{"BugcheckCode", 0}},
	"Microsoft-Windows-WindowsUpdateClient 20":        {{"errorCode", 0}},
	"Service Control Manager 7000":                    {{"param1", 0}},
	"Service Control Manager 7001":                    {{"param1", 0}, {"param2", 1}},
	"Service Control Manager 7009":                    {{"param2", 1}},
	"Service Control Manager 7023":                    {{"param1", 0}},
	"Service Control Manager 7031":                    {{"param1", 0}},
	"Service Control Manager 7034":                    {{"param1", 0}},
}

// one letter, digit or sign after the other that names and numbers of parts of
// Windows have. Everything else is left out.
var plainCode = regexp.MustCompile(`^[\pL\pN ._()\-,&+]{1,80}$`)

func (h *helper) deepErrors(all []event, f *finding) {
	type seen struct {
		n     int
		level int
		last  time.Time
	}
	count, order := map[string]*seen{}, []string{}
	for _, e := range all {
		k := fmt.Sprintf("%s %d", link.Clean(e.System.Provider.Name, 80), e.System.EventID)
		for _, c := range codes[k] {
			if v := e.data(c.name, c.i); plainCode.MatchString(v) {
				k += ", " + v
			}
		}
		s := count[k]
		if s == nil {
			s = &seen{level: e.System.Level}
			count[k] = s
			order = append(order, k)
		}
		if s.n++; e.when().After(s.last) {
			s.last = e.when()
		}
	}
	slices.SortStableFunc(order, func(a, b string) int { return count[b].last.Compare(count[a].last) })
	for _, k := range order[:min(len(order), 30)] {
		s := count[k]
		f.more("%s, level %d, %s, last %s", k, s.level, many(s.n, "time", "times"), s.last.UTC().Format("2006-01-02 15:04"))
	}
}

// deepDevices: the drivers that do not come from Microsoft, of what most often
// makes trouble
func (h *helper) deepDevices(ctx context.Context, f *finding) {
	r, _ := h.c.ask(ctx, cimv2, "SELECT DeviceID, DeviceClass, DeviceName, DriverVersion, DriverDate, DriverProviderName FROM Win32_PnPSignedDriver")
	for _, d := range r {
		class, id := strings.ToUpper(d.text("DeviceClass")), kindOfDevice.FindString(d.text("DeviceID"))
		if !slices.Contains([]string{"NET", "DISPLAY", "HDC", "SCSIADAPTER", "MEDIA", "SYSTEM", "FIRMWARE"}, class) || id == "" || len(f.More) >= 30 ||
			strings.EqualFold(d.text("DriverProviderName"), "Microsoft") || ownName(d.text("DeviceID"), d.text("DeviceClass")) != "" {
			continue
		}
		f.more("driver %s: %s, %s, version %s of %s, by %s", class, d.text("DeviceName"), id, d.text("DriverVersion"), date(d.time("DriverDate")), d.text("DriverProviderName"))
	}
}

// lookChanges: when something is broken since last week, the cause is often what
// came last week
func (h *helper) lookChanges(ctx context.Context) (f finding) {
	const month = 30 * 24 * time.Hour
	type change struct {
		when time.Time
		what string
	}
	var all []change
	person := `HKU\` + h.c.person()
	for _, place := range []string{`HKLM\SOFTWARE`, `HKLM\SOFTWARE\WOW6432Node`, person + `\Software`} {
		place += `\Microsoft\Windows\CurrentVersion\Uninstall`
		for _, k := range h.c.keys(place) {
			v := h.c.values(place + `\` + k)
			when, err := time.ParseInLocation("20060102", v["InstallDate"].text(), h.now().Location())
			name := link.Clean(v["DisplayName"].text(), 80)
			if err != nil || name == "" || v["SystemComponent"].number() == 1 || h.now().Sub(when) > month || when.After(h.now()) {
				continue
			}
			if version := link.Clean(v["DisplayVersion"].text(), 30); version != "" && !strings.Contains(name, version) {
				name += ", version " + version
			}
			all = append(all, change{when, name + " was installed or renewed"})
		}
	}
	updates, err := h.c.history(ctx)
	for _, u := range updates {
		if (u.Result == 2 || u.Result == 3) && h.now().Sub(u.When) <= month && !definitions.MatchString(u.Title) {
			all = append(all, change{u.When, link.Clean(u.Title, 120) + " was installed by Windows Update"})
		}
	}
	slices.SortStableFunc(all, func(a, b change) int { return b.when.Compare(a.when) })
	all = slices.CompactFunc(all, func(a, b change) bool { return a.what == b.what })
	if err != nil {
		f.say(link.Unknown, "Windows does not say what it has updated.")
	}
	if len(all) == 0 && err == nil {
		f.say(link.Good, "Nothing was installed or updated in the last 30 days, as far as Windows knows.")
	}
	most := 12
	if h.deep {
		most = 30
	}
	for _, c := range all[:min(len(all), most)] {
		f.say(link.Good, "%s: %s.", date(c.when), c.what)
	}
	if n := len(all) - most; n > 0 {
		f.say(link.Good, "And %s before that.", many(n, "more change", "more changes"))
	}
	return
}

// definitions are the daily lists of viruses, by their number, which is the same
// in every language
var definitions = regexp.MustCompile(`KB(2267602|4052623|890830)\b`)
