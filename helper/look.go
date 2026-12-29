package main

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"bytesos/phone/link"
)

const (
	cimv2    = `root\cimv2`
	storage  = `root\Microsoft\Windows\Storage`
	defender = `root\Microsoft\Windows\Defender`
	rootWMI  = `root\wmi`
	center   = `root\SecurityCenter2`
	restore  = `root\default`
)

// finding collects what a look says. The worst thing that was seen gives the state.
type finding struct{ link.Found }

var worse = map[string]int{"": 0, link.Good: 1, link.Unknown: 2, link.Careful: 3, link.Bad: 4}

func (f *finding) say(state, line string, a ...any) {
	if len(a) > 0 {
		line = fmt.Sprintf(line, a...)
	}
	f.Lines = append(f.Lines, line)
	f.is(state)
}

func (f *finding) is(state string) {
	if worse[state] > worse[f.State] {
		f.State = state
	}
}

func (f *finding) may(fix string) {
	if !slices.Contains(f.Fix, fix) {
		f.Fix = append(f.Fix, fix)
	}
}

// only is for the phone's screen: addresses, places of files
func (f *finding) only(line string, a ...any) { f.Screen = append(f.Screen, fmt.Sprintf(line, a...)) }

func (h *helper) lookSystem(ctx context.Context) (f finding) {
	if r, err := h.c.ask(ctx, cimv2, "SELECT Caption, BuildNumber, LastBootUpTime FROM Win32_OperatingSystem"); err != nil || len(r) == 0 {
		f.say(link.Unknown, "Windows does not say which version it is.")
	} else {
		version := h.c.values(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`)["DisplayVersion"].text()
		if version != "" {
			version = ", version " + version
		}
		f.say(link.Good, "%s%s", strings.TrimPrefix(r[0].text("Caption"), "Microsoft "), version)
		if b := r[0].number("BuildNumber"); b > 0 && b < 22000 {
			f.say(link.Careful, "Microsoft's normal support for Windows 10 ended in October 2025.")
		}
		if t := r[0].time("LastBootUpTime"); !t.IsZero() {
			days := int(h.now().Sub(t).Hours() / 24)
			state := link.Good
			if days > 14 {
				state = link.Careful
			}
			f.say(state, "The last real restart was %s.", ago(t, h.now()))
		}
	}
	if r, _ := h.c.ask(ctx, cimv2, "SELECT Manufacturer, Model FROM Win32_ComputerSystem"); len(r) > 0 {
		what := r[0].text("Manufacturer") + " " + r[0].text("Model")
		if strings.HasPrefix(strings.ToLower(r[0].text("Model")), strings.ToLower(r[0].text("Manufacturer"))) {
			what = r[0].text("Model")
		}
		f.say(link.Good, "Computer: %s", what)
	}
	if h.waitsForRestart() {
		f.say(link.Careful, "Windows waits for a restart to finish something.")
	}
	if h.deep {
		h.deepSystem(ctx, &f)
	}
	return
}

func (h *helper) waitsForRestart() bool {
	const k = `HKLM\SOFTWARE\Microsoft\Windows\CurrentVersion\`
	return h.c.values(k+`Component Based Servicing\RebootPending`) != nil || h.c.values(k+`WindowsUpdate\Auto Update\RebootRequired`) != nil
}

func (h *helper) lookSpace(ctx context.Context) (f finding) {
	r, err := h.c.ask(ctx, cimv2, "SELECT DeviceID, Size, FreeSpace FROM Win32_LogicalDisk WHERE DriveType = 3")
	if err != nil || len(r) == 0 {
		f.say(link.Unknown, "Windows does not say how full the drives are.")
		return
	}
	for _, d := range r {
		all, free := d.number("Size"), d.number("FreeSpace")
		if all <= 0 {
			continue
		}
		state, word := link.Good, ""
		switch percent := free * 100 / all; {
		case free < 5<<30 || percent < 3:
			state, word = link.Bad, " That is too little for updates."
		case free < 20<<30 || percent < 10:
			state, word = link.Careful, " That is getting tight."
		}
		if all < 8<<30 && d.text("DeviceID") != "C:" { // a small part that a maker has filled on purpose
			state, word = link.Good, ""
		}
		f.say(state, "Drive %s has %s free of %s.%s", d.text("DeviceID"), size(free), size(all), word)
	}
	if len(f.Lines) == 0 {
		f.say(link.Unknown, "Windows does not say how large the drives are.")
	}
	some, cancel := context.WithTimeout(ctx, 30*time.Second) // a slow disk must not hold up the rest
	defer cancel()
	s := h.sweepAll(some, h.now().Add(-tempAge), false)
	if s.bytes > 100<<20 {
		least := ""
		if s.more {
			least = "at least "
		}
		f.say(link.Good, "Old temporary files take %s%s.", least, size(s.bytes))
		f.may("temp")
	}
	if s.astray > 0 {
		f.say(link.Careful, "A folder for temporary files really leads somewhere else. I leave it alone.")
	}
	return
}

func (h *helper) lookDisks(ctx context.Context) (f finding) {
	r, err := h.c.ask(ctx, storage, "SELECT DeviceId, FriendlyName, MediaType, BusType, HealthStatus, Size FROM MSFT_PhysicalDisk")
	if err != nil || len(r) == 0 {
		f.say(link.Unknown, "Windows does not say how its disks are.")
		return
	}
	worn, _ := h.c.ask(ctx, storage, "SELECT DeviceId, Wear, Temperature, PowerOnHours, ReadErrorsUncorrected, WriteErrorsUncorrected FROM MSFT_StorageReliabilityCounter")
	warns, _ := h.c.ask(ctx, rootWMI, "SELECT PredictFailure FROM MSStorageDriver_FailurePredictStatus")
	for _, d := range r {
		if d.number("BusType") == 7 { // on USB: the phone, or somebody's stick
			continue
		}
		kind := map[int64]string{3: "hard disk", 4: "SSD"}[d.number("MediaType")]
		if kind == "" {
			kind = "disk"
		}
		state, how := link.Unknown, "Windows does not know its health"
		switch d.number("HealthStatus") {
		case 0:
			if d.has("HealthStatus") {
				state, how = link.Good, "healthy"
			}
		case 1:
			state, how = link.Bad, "Windows warns about it. Save what matters on another disk"
		case 2:
			state, how = link.Bad, "it is failing. Save what matters on another disk today"
		}
		for _, w := range worn {
			if w.text("DeviceId") != d.text("DeviceId") {
				continue
			}
			if h := w.number("PowerOnHours"); h > 0 {
				how += fmt.Sprintf(", %d hours used", h)
			}
			if p := w.number("Wear"); p > 0 {
				how += fmt.Sprintf(", %d %% of its life used", p)
				if p >= 90 && worse[state] < worse[link.Careful] {
					state = link.Careful
				}
			}
			if n := w.number("ReadErrorsUncorrected") + w.number("WriteErrorsUncorrected"); n > 0 {
				how += ", " + many(int(n), "place could not be read or written", "places could not be read or written")
				state = link.Bad
			}
			if t := w.number("Temperature"); t >= 65 {
				how += fmt.Sprintf(", hot: %d degrees", t)
				if worse[state] < worse[link.Careful] {
					state = link.Careful
				}
			}
		}
		f.say(state, "%s, %s %s: %s.", d.text("FriendlyName"), fmt.Sprintf("%.0f GB", float64(d.number("Size"))/1e9), kind, how)
	}
	for _, w := range warns {
		if w.yes("PredictFailure") {
			f.say(link.Bad, "A disk itself says that it will fail soon. Save what matters on another disk today.")
			break
		}
	}
	if len(f.Lines) == 0 {
		f.say(link.Unknown, "There is no disk inside that Windows knows about.")
	}
	return
}

// event is the part of an entry in the log of Windows that is the same in every language
type event struct {
	System struct {
		Provider struct {
			Name string `xml:"Name,attr"`
		}
		EventID     int
		Level       int
		TimeCreated struct {
			SystemTime string `xml:"SystemTime,attr"`
		}
	}
	EventData struct {
		Data []struct {
			Name string `xml:"Name,attr"`
			Text string `xml:",chardata"`
		}
	}
}

const maxEvents = 300

var (
	eventBegins = regexp.MustCompile(`<Event[\s>]`)
	byNumber    = regexp.MustCompile(`&#(x[0-9A-Fa-f]+|[0-9]+);`)
)

// events reads what wevtutil prints: one entry after the other, without a frame.
// Each is read for itself, so that a broken one hides no other. whole says
// whether these are all: a log that was read in part must not be called good.
func events(s string) (all []event, whole bool) {
	s = readable(s)
	whole = true
	for n := 0; ; n++ {
		at := eventBegins.FindStringIndex(s)
		if at == nil || n == maxEvents { // so many were asked for, and there may be more
			return all, whole && n < maxEvents && (n > 0 || strings.TrimSpace(s) == "")
		}
		one, rest, closed := strings.Cut(s[at[0]:], "</Event>")
		var v event
		d := xml.NewDecoder(strings.NewReader(one + "</Event>"))
		d.Strict = false
		if !closed || d.Decode(&v) != nil {
			whole = false
		} else {
			all = append(all, v)
		}
		s = rest
	}
}

// readable takes out the letters that XML does not allow, also those written as
// numbers. Programs put them into the log all the same.
func readable(s string) string {
	s = strings.Map(func(r rune) rune {
		if allowed(r) {
			return r
		}
		return -1
	}, s)
	return byNumber.ReplaceAllStringFunc(s, func(m string) string {
		digits, base := m[2:len(m)-1], 10
		if digits[0] == 'x' {
			digits, base = digits[1:], 16
		}
		if n, err := strconv.ParseInt(digits, base, 32); err != nil || !allowed(rune(n)) {
			return ""
		}
		return m
	})
}

func allowed(r rune) bool {
	return r == '\t' || r == '\n' || r == '\r' || r >= ' ' && r < 0xd800 || r > 0xdfff && r < 0xfffe || r > 0xffff && r <= 0x10ffff
}

func (e event) data(name string, i int) string {
	for k, d := range e.EventData.Data {
		if name != "" && d.Name == name || name == "" && k == i {
			return strings.TrimSpace(d.Text)
		}
	}
	return ""
}

func (e event) when() time.Time {
	t, _ := time.Parse(time.RFC3339Nano, e.System.TimeCreated.SystemTime)
	return t
}

// Some of the important entries are only warnings to Windows. Its log is full of
// others, so these are asked for by their numbers.
const warnings = "EventID=19 or EventID=51 or EventID=129 or EventID=153 or EventID=2004"

// What the numbers of the important entries mean, by who wrote them. The text of
// Windows itself would come in the language of its owner.
var meaning = map[string]struct {
	state, text, fix string
}{
	"Microsoft-Windows-Kernel-Power 41":               {link.Careful, "The computer went off without being shut down", ""},
	"Microsoft-Windows-WER-SystemErrorReporting 1001": {link.Bad, "Windows stopped with a blue screen", "files"},
	"BugCheck 1001":                    {link.Bad, "Windows stopped with a blue screen", "files"},
	"disk 7":                           {link.Bad, "A disk has a place that cannot be read", ""},
	"disk 11":                          {link.Careful, "A disk or its cable made an error", ""},
	"disk 51":                          {link.Careful, "A disk or its cable made an error", ""},
	"disk 153":                         {link.Careful, "A disk answered too late", ""},
	"storahci 129":                     {link.Careful, "A disk answered too late", ""},
	"stornvme 129":                     {link.Careful, "A disk answered too late", ""},
	"Ntfs 55":                          {link.Bad, "The order of the files on a drive is damaged", ""},
	"Microsoft-Windows-Ntfs 55":        {link.Bad, "The order of the files on a drive is damaged", ""},
	"Microsoft-Windows-WHEA-Logger 18": {link.Bad, "The processor or memory reported an error of the hardware", ""},
	"Microsoft-Windows-WHEA-Logger 19": {link.Careful, "The hardware corrected an error by itself", ""},
	"Microsoft-Windows-WHEA-Logger 1":  {link.Bad, "The hardware reported an error", ""},
	"Microsoft-Windows-WindowsUpdateClient 20":            {link.Careful, "An update could not be installed", "update"},
	"Service Control Manager 7031":                        {link.Careful, "A service of Windows crashed", "files"},
	"Service Control Manager 7034":                        {link.Careful, "A service of Windows crashed", "files"},
	"Service Control Manager 7000":                        {link.Good, "A service did not start", ""},
	"Service Control Manager 7001":                        {link.Good, "A service did not start", ""},
	"Service Control Manager 7009":                        {link.Good, "A service took too long to start", ""},
	"Microsoft-Windows-Resource-Exhaustion-Detector 2004": {link.Careful, "The memory was full", "autostart"},
	"Microsoft-Windows-DistributedCOM 10016":              {}, // Microsoft says it is harmless
	"Microsoft-Windows-DistributedCOM 10010":              {},
	"EventLog 6008":                                       {}, // says the same as Kernel-Power 41
	"Microsoft-Windows-TPM-WMI 1796":                      {},
	"Schannel 36871":                                      {},
	"Schannel 36887":                                      {},
	"volmgr 161":                                          {link.Good, "Windows could not write down why it stopped", ""},
	"volmgr 46":                                           {link.Good, "Windows could not write down why it stopped", ""},
}

const days = 14

func (h *helper) lookErrors(ctx context.Context) (f finding) {
	since := fmt.Sprintf("TimeCreated[timediff(@SystemTime) <= %d]", (days * 24 * time.Hour).Milliseconds())
	whole := true
	read := func(log, which string) ([]event, error) {
		o, err := h.c.run(ctx, nil, "wevtutil", "qe", log, "/q:*[System["+which+" and "+since+"]]", fmt.Sprintf("/c:%d", maxEvents), "/rd:true", "/f:xml", "/uni:true")
		if err == nil && o.Code != 0 {
			err = fmt.Errorf("code %d", o.Code)
		}
		all, rest := events(o.Text)
		whole = whole && rest && err == nil
		return all, err
	}
	system, err := read("System", "(Level=1 or Level=2 or (Level=3 and ("+warnings+")))")
	if err != nil {
		f.say(link.Unknown, "The log of Windows cannot be read.")
		return
	}
	type seen struct {
		n     int
		last  time.Time
		state string
		text  string
	}
	count := map[string]*seen{}
	add := func(state, text string, e event) {
		s := count[text]
		if s == nil {
			s = &seen{state: state, text: text}
			count[text] = s
		}
		if s.n++; e.when().After(s.last) {
			s.last = e.when()
		}
	}
	others := 0
	for _, e := range system {
		m, known := meaning[fmt.Sprintf("%s %d", e.System.Provider.Name, e.System.EventID)]
		switch {
		case !known:
			if e.System.Level < 3 {
				others++
			}
			continue
		case m.text == "":
			continue
		}
		add(m.state, m.text, e)
		if m.fix != "" {
			f.may(m.fix)
		}
	}
	apps, _ := read("Application", "(EventID=1000 or EventID=1002) and (Level=1 or Level=2)")
	for _, e := range apps {
		what := map[string]string{"Application Error": "crashed", "Application Hang": "stopped answering"}[e.System.Provider.Name]
		name := e.data("AppName", 0)
		if name == "" {
			name = e.data("", 0)
		}
		if what != "" && name != "" {
			add(link.Good, link.Clean(filepath.Base(strings.ReplaceAll(name, `\`, "/")), 40)+" "+what, e)
		}
	}
	if h.deep {
		h.deepErrors(slices.Concat(system, apps), &f)
	}
	all := make([]*seen, 0, len(count))
	for _, s := range count {
		if s.state == link.Good && s.n >= 5 {
			s.state = link.Careful
		}
		all = append(all, s)
	}
	slices.SortFunc(all, func(a, b *seen) int {
		return cmp.Or(cmp.Compare(worse[b.state], worse[a.state]), cmp.Compare(b.n, a.n), strings.Compare(a.text, b.text))
	})
	for i, s := range all {
		if f.is(s.state); i < 10 {
			f.say(s.state, "%s, %s in %d days, last %s.", s.text, many(s.n, "time", "times"), days, ago(s.last, h.now()))
		}
	}
	switch {
	case !whole:
		f.say(link.Unknown, "I could not read all of the log of Windows, so there may be errors that I have not seen.")
	case len(all) == 0:
		f.say(link.Good, "No serious error in the last %d days.", days)
	}
	if others > 0 {
		f.say(link.Good, "%s that I do not know. They need not mean anything.", many(others, "other entry", "other entries"))
	}
	return
}

// Codes of failed updates that say what to do. The others are shown as they are.
var updateCode = map[uint32]string{
	0x80070070: "the drive is too full",
	0x80070002: "a file was missing",
	0x80070003: "a file was missing",
	0x800f081f: "a part of Windows is damaged",
	0x80073712: "a part of Windows is damaged",
	0x800f0831: "an earlier update is missing",
	0x80240034: "it could not be downloaded",
	0x8024402c: "the server of Microsoft could not be reached",
	0x80072ee2: "the server of Microsoft could not be reached",
	0x80072ee7: "the server of Microsoft could not be reached",
	0x80240017: "it is not meant for this computer",
}

func (u update) why() string {
	if s := updateCode[u.Code]; s != "" {
		return s
	}
	return fmt.Sprintf("code %08x", u.Code)
}

// failed are the updates of the last 90 days that did not work and have not worked since
func failed(all []update, now time.Time) (list []update) {
	good := map[string]time.Time{}
	for _, u := range all {
		if (u.Result == 2 || u.Result == 3) && u.When.After(good[u.ID]) {
			good[u.ID] = u.When
		}
	}
	seen := map[string]bool{}
	for _, u := range all {
		if u.Result == 4 && !seen[u.ID] && now.Sub(u.When) < 90*24*time.Hour && !good[u.ID].After(u.When) {
			seen[u.ID] = true
			list = append(list, u)
		}
	}
	return
}

// What an update of Windows itself has in its title in every language: the build
// that it makes, the month together with the name of Windows, or the name of a new
// version. Drivers, Office, programs of the Store and lists of viruses have none
// of them.
var ofWindows = regexp.MustCompile(`\(\d{5}\.\d+\)|\b20\d\d-\d\d\b.*Windows.(1\d|Server)|Windows.1\d.*\b\d\dH[12]\b`)

func (u update) renewsWindows() bool {
	return u.Result == 2 && ofWindows.MatchString(u.Title) && !strings.Contains(u.Title, ".NET")
}

const piece, mostPieces = 200, 10

// readBack reads the newest updates, and goes on further back as long as none of
// them has renewed Windows: a few hundred lists of viruses can stand before it.
func readBack(total int, read func(from, n int) ([]update, error)) (all []update, err error) {
	for from := 0; from < min(total, mostPieces*piece); from += piece {
		some, err := read(from, min(piece, total-from))
		all = append(all, some...)
		if err != nil || slices.ContainsFunc(some, update.renewsWindows) {
			return all, err
		}
	}
	return
}

func (h *helper) lookUpdates(ctx context.Context) (f finding) {
	all, err := h.c.history(ctx)
	if err != nil {
		f.say(link.Unknown, "Windows does not say what it has updated.")
		return
	}
	var last time.Time
	for _, u := range all {
		if u.renewsWindows() && u.When.After(last) {
			last = u.When
		}
	}
	switch age := h.now().Sub(last); {
	case last.IsZero():
		f.say(link.Careful, "There is no update of Windows itself in its list.")
	case age > 45*24*time.Hour:
		f.say(link.Careful, "The last update of Windows was %s.", ago(last, h.now()))
	default:
		f.say(link.Good, "The last update of Windows was %s.", ago(last, h.now()))
	}
	bad := failed(all, h.now())
	for _, u := range bad {
		f.say(link.Careful, "Failed %s: %s, %s.", ago(u.When, h.now()), link.Clean(u.Title, 120), u.why())
		f.Items = append(f.Items, link.Item{ID: u.ID, Text: u.Title})
		f.may("update")
		switch u.Code {
		case 0x800f081f, 0x80073712, 0x800f0831:
			f.may("files")
		case 0x80070070:
			f.may("temp")
		}
	}
	if h.waitsForRestart() {
		f.say(link.Careful, "Windows waits for a restart to finish an update.")
	}
	return
}

// kindOfDevice finds the numbers of maker and model, and leaves out the rest,
// which can be a serial number
var kindOfDevice = regexp.MustCompile(`(VEN|VID)_[0-9A-Z]{4}&(DEV|PID)_[0-9A-Z]{4}`)

// ownName says what kind of device it is if people give names to such devices,
// like "Anna's phone". Their names are only for the screen.
func ownName(id, class string) string {
	id, class = strings.ToUpper(id), strings.ToUpper(class)
	switch {
	case strings.HasPrefix(id, "BTH"), class == "BLUETOOTH":
		return "A Bluetooth device"
	case class == "WPD":
		return "A phone, camera or music player"
	case class == "PRINTQUEUE", class == "PRINTER":
		return "A printer"
	case strings.HasPrefix(id, `SWD\`), class == "AUDIOENDPOINT":
		return "A device"
	}
	return ""
}

func (h *helper) lookDevices(ctx context.Context) (f finding) {
	r, err := h.c.ask(ctx, cimv2, "SELECT Name, PNPDeviceID, PNPClass, ConfigManagerErrorCode FROM Win32_PnPEntity WHERE ConfigManagerErrorCode <> 0")
	if err != nil {
		f.say(link.Unknown, "Windows does not say how its devices are.")
		return
	}
	for _, d := range r {
		name, id := d.text("Name"), kindOfDevice.FindString(d.text("PNPDeviceID"))
		if name == "" {
			name = "A device without a name"
		} else if kind := ownName(d.text("PNPDeviceID"), d.text("PNPClass")); kind != "" && d.number("ConfigManagerErrorCode") != 45 {
			f.only("%s: %s", kind, name)
			name = kind
		}
		if id != "" {
			name += " (" + id + ")"
		}
		switch code := d.number("ConfigManagerErrorCode"); code {
		case 45: // not plugged in
		case 22:
			f.say(link.Good, "%s is switched off. Somebody may have wanted that.", name)
		case 28:
			f.say(link.Careful, "%s has no driver.", name)
			f.may("update")
		case 14:
			f.say(link.Careful, "%s waits for a restart.", name)
		default:
			f.say(link.Careful, "%s does not work, code %d.", name, code)
		}
	}
	if len(f.Lines) == 0 {
		f.say(link.Good, "Every device has its driver and works.")
	}
	if h.deep {
		h.deepDevices(ctx, &f)
	}
	return
}

func (h *helper) lookVirus(ctx context.Context) (f finding) {
	other, on := "", false
	if r, _ := h.c.ask(ctx, center, "SELECT displayName FROM AntiVirusProduct"); len(r) > 0 {
		for _, p := range r {
			if n := p.text("displayName"); n != "" && !strings.Contains(n, "Defender") {
				other = n
			}
		}
	}
	r, err := h.c.ask(ctx, defender, "SELECT AntivirusEnabled, RealTimeProtectionEnabled, AntivirusSignatureAge, QuickScanAge FROM MSFT_MpComputerStatus")
	switch {
	case err == nil && len(r) > 0 && r[0].yes("AntivirusEnabled") && r[0].yes("RealTimeProtectionEnabled"):
		on = true
		f.say(link.Good, "Microsoft Defender is on.")
		// For "never" Windows says the largest number there is, and WMI makes -1 of it
		switch a := r[0].number("AntivirusSignatureAge"); {
		case a < 0 || a > 3650:
			f.say(link.Careful, "It has no list of viruses yet.")
			f.may("scan")
		case a > 7:
			f.say(link.Careful, "Its list of viruses is %d days old.", a)
			f.may("scan")
		}
		if a := r[0].number("QuickScanAge"); a < 0 || a > 30 {
			f.say(link.Careful, "It has not searched the computer for a month or longer.")
			f.may("scan")
		}
	case other != "":
		f.say(link.Good, "Another virus scanner is in charge: %s. Ask it what it has found.", other)
	case err != nil:
		f.say(link.Unknown, "Microsoft Defender does not answer.")
	default:
		f.say(link.Bad, "The protection against viruses is switched off. Switch it on in Windows Security.")
	}
	found, err := h.c.ask(ctx, defender, "SELECT ThreatID, ThreatStatusID, ActionSuccess, InitialDetectionTime, Resources FROM MSFT_MpThreatDetection")
	kinds, _ := h.c.ask(ctx, defender, "SELECT ThreatID, ThreatName, IsActive FROM MSFT_MpThreat")
	names, active := map[string]string{}, map[string]bool{}
	for _, k := range kinds {
		names[k.text("ThreatID")], active[k.text("ThreatID")] = k.text("ThreatName"), k.yes("IsActive")
	}
	slices.SortStableFunc(found, func(a, b row) int { return b.time("InitialDetectionTime").Compare(a.time("InitialDetectionTime")) })
	told := map[string]bool{}
	for _, d := range found {
		id := d.text("ThreatID")
		if told[id] || len(told) >= 10 || h.now().Sub(d.time("InitialDetectionTime")) > 180*24*time.Hour {
			continue
		}
		told[id] = true
		name, when := names[id], ago(d.time("InitialDetectionTime"), h.now())
		if name == "" {
			name = "Something"
		}
		switch s := d.number("ThreatStatusID"); {
		case active[id] || s >= 100 || s == 1:
			f.say(link.Bad, "%s was found %s and is NOT dealt with.", name, when)
			f.may("scan")
		case s == 5:
			f.say(link.Bad, "%s was found %s, and somebody allowed it.", name, when)
		default:
			f.say(link.Good, "%s was found %s and is dealt with.", name, when)
		}
		for _, p := range d.list("Resources") {
			f.only("%s: %s", name, p)
		}
	}
	if len(told) == 0 && err == nil && on { // nobody has asked another scanner
		f.say(link.Good, "It has found nothing in the last half year.")
	}
	return
}

// cards are the network cards in use, without the phone's
func (h *helper) cards(ctx context.Context) ([]row, error) {
	r, err := h.c.ask(ctx, cimv2, "SELECT Index, Description, MACAddress, DHCPEnabled, IPAddress, DefaultIPGateway, DNSServerSearchOrder FROM Win32_NetworkAdapterConfiguration WHERE IPEnabled = TRUE")
	return slices.DeleteFunc(r, func(c row) bool { return strings.EqualFold(c.text("MACAddress"), link.ComputerCard) }), err
}

func (h *helper) lookNetwork(ctx context.Context) (f finding) {
	r, err := h.cards(ctx)
	if err != nil {
		f.say(link.Unknown, "Windows does not say how its network is.")
		return
	}
	routers := 0
	for _, c := range r {
		own := false
		for _, a := range c.list("IPAddress") {
			ip, err := netip.ParseAddr(a)
			if err != nil || !ip.Is4() {
				continue
			}
			f.only("%s: %s", c.text("Description"), ip)
			if ip.IsLinkLocalUnicast() {
				f.say(link.Bad, "%s got no address from the router.", c.text("Description"))
				f.may("network")
			} else {
				own = true
			}
		}
		if !own {
			continue
		}
		for _, d := range c.list("DNSServerSearchOrder") {
			f.only("Name service: %s", d)
		}
		for _, g := range c.list("DefaultIPGateway") {
			ip, err := netip.ParseAddr(g) // it becomes a part of a question, so it has to be an address
			if err != nil || !ip.Is4() {
				continue
			}
			routers++
			f.only("Router: %s", ip)
			p, err := h.c.ask(ctx, cimv2, "SELECT StatusCode, ResponseTime FROM Win32_PingStatus WHERE Address = '"+ip.String()+"' AND Timeout = 1500")
			if err == nil && len(p) > 0 && p[0].has("StatusCode") && p[0].number("StatusCode") == 0 {
				f.say(link.Good, "%s has an address, and the router answers in %d ms.", c.text("Description"), p[0].number("ResponseTime"))
			} else {
				f.say(link.Good, "%s has an address. The router does not answer to a ping, some never do.", c.text("Description"))
			}
		}
	}
	if len(r) == 0 {
		f.say(link.Bad, "There is no connection, neither by cable nor by Wi-Fi.")
		return
	}
	names, web := h.c.reach(ctx)
	switch {
	case web == "yes":
		f.say(link.Good, "The internet can be reached.")
	case web == "other":
		f.say(link.Careful, "Something answers instead of the internet. It may be a page where you have to sign in.")
	case !names:
		f.say(link.Bad, "Names of websites are not found.")
		f.may("network")
	default:
		f.say(link.Bad, "Names are found, but no website answers.")
		if routers > 0 {
			f.may("network")
		}
	}
	if p := h.c.values(`HKU\` + h.c.person() + `\Software\Microsoft\Windows\CurrentVersion\Internet Settings`); p["ProxyEnable"].number() != 0 {
		f.say(link.Careful, "Websites go through another computer first, a proxy. If nobody here knows why, a bad program may have set it.")
		f.only("Proxy: %s", p["ProxyServer"].text())
	}
	return
}

func (h *helper) lookLoad(ctx context.Context) (f finding) {
	threads := int64(1)
	if r, _ := h.c.ask(ctx, cimv2, "SELECT NumberOfLogicalProcessors FROM Win32_ComputerSystem"); len(r) > 0 {
		threads = max(1, r[0].number("NumberOfLogicalProcessors"))
	}
	if r, err := h.c.ask(ctx, cimv2, "SELECT PercentProcessorTime FROM Win32_PerfFormattedData_PerfOS_Processor WHERE Name = '_Total'"); err == nil && len(r) > 0 {
		p := r[0].number("PercentProcessorTime")
		state := link.Good
		if p >= 85 {
			state = link.Careful
		}
		f.say(state, "The processor is %d %% busy.", p)
	} else {
		f.say(link.Unknown, "Windows does not say how busy the processor is.")
	}
	if r, err := h.c.ask(ctx, cimv2, "SELECT TotalVisibleMemorySize, FreePhysicalMemory FROM Win32_OperatingSystem"); err == nil && len(r) > 0 {
		all, free := r[0].number("TotalVisibleMemorySize")<<10, r[0].number("FreePhysicalMemory")<<10
		state := link.Good
		if all > 0 && free*100/all < 12 {
			state = link.Careful
			f.may("autostart")
		}
		f.say(state, "%s of %s memory are in use.", size(all-free), size(all))
	}
	r, _ := h.c.ask(ctx, cimv2, "SELECT Name, PercentProcessorTime, WorkingSetPrivate FROM Win32_PerfFormattedData_PerfProc_Process WHERE Name <> '_Total' AND Name <> 'Idle'")
	type program struct {
		name        string
		busy, bytes int64
	}
	sum := map[string]*program{}
	var all []*program
	for _, p := range r { // chrome, chrome#1, chrome#2 are one program
		name, _, _ := strings.Cut(p.text("Name"), "#")
		if sum[name] == nil {
			sum[name] = &program{name: name}
			all = append(all, sum[name])
		}
		sum[name].busy += p.number("PercentProcessorTime")
		sum[name].bytes += p.number("WorkingSetPrivate")
	}
	top := func(what string, of func(*program) int64, least int64, show func(int64) string) {
		slices.SortStableFunc(all, func(a, b *program) int { return cmp.Compare(of(b), of(a)) })
		var s []string
		for _, p := range all[:min(3, len(all))] {
			if of(p) >= least {
				s = append(s, link.Clean(p.name, 40)+" "+show(of(p)))
			}
		}
		if len(s) > 0 {
			f.say(link.Good, "%s: %s.", what, strings.Join(s, ", "))
		}
	}
	top("Most work", func(p *program) int64 { return p.busy / threads }, 5, func(n int64) string { return fmt.Sprintf("%d %%", n) })
	top("Most memory", func(p *program) int64 { return p.bytes }, 100<<20, size)
	return
}

// batteryFile is the part of powercfg's report that matters, without the serial number
type batteryFile struct {
	Batteries []struct {
		DesignCapacity, FullChargeCapacity, CycleCount int64
	} `xml:"Batteries>Battery"`
}

func (h *helper) lookBattery(ctx context.Context) (f finding) {
	r, err := h.c.ask(ctx, cimv2, "SELECT EstimatedChargeRemaining FROM Win32_Battery")
	if err != nil {
		f.say(link.Unknown, "Windows does not say whether there is a battery.")
		return
	}
	if len(r) == 0 {
		f.say(link.Good, "This computer has no battery.")
		return
	}
	sum := func(class, field string) (n int64) {
		r, _ := h.c.ask(ctx, rootWMI, "SELECT "+field+" FROM "+class)
		for _, b := range r {
			n += b.number(field)
		}
		return
	}
	made, full, times := sum("BatteryStaticData", "DesignedCapacity"), sum("BatteryFullChargedCapacity", "FullChargedCapacity"), sum("BatteryCycleCount", "CycleCount")
	if made <= 0 || full <= 0 { // many computers answer this only to powercfg
		if dir, err := h.keep(h.c.folder("windows temp")); err == nil {
			defer os.RemoveAll(dir)
			file := filepath.Join(dir, "battery.xml")
			h.c.run(ctx, nil, "powercfg", "/batteryreport", "/xml", "/output", file)
			b, _ := os.ReadFile(file)
			var x batteryFile
			if len(b) < 4<<20 && xml.Unmarshal(b, &x) == nil {
				made, full, times = 0, 0, 0
				for _, b := range x.Batteries {
					made, full, times = made+b.DesignCapacity, full+b.FullChargeCapacity, times+b.CycleCount
				}
			}
		}
	}
	line := fmt.Sprintf("The battery is charged to %d %%", r[0].number("EstimatedChargeRemaining"))
	if made <= 0 || full <= 0 {
		f.say(link.Unknown, "%s. Windows does not know how worn it is.", line)
		return
	}
	health := min(100, full*100/made)
	state := link.Good
	switch {
	case health < 40:
		state = link.Bad
	case health < 65:
		state = link.Careful
	}
	line += fmt.Sprintf(" and holds %d %% of what it did when new", health)
	if times > 0 {
		line += fmt.Sprintf(", after %d charges", times)
	}
	f.say(state, "%s.", line)
	return
}

// printJobs are the files of waiting print jobs. Their names are only numbers.
func (h *helper) printJobs() (files []string, jobs int, oldest time.Time) {
	dir := h.c.folder("print jobs")
	all, _ := os.ReadDir(dir)
	for _, e := range all {
		ext := strings.ToUpper(filepath.Ext(e.Name()))
		if !e.Type().IsRegular() || ext != ".SPL" && ext != ".SHD" {
			continue
		}
		files = append(files, e.Name())
		if ext == ".SHD" { // one for each job, the other holds its pages
			jobs++
			if i, err := e.Info(); err == nil && (oldest.IsZero() || i.ModTime().Before(oldest)) {
				oldest = i.ModTime()
			}
		}
	}
	if jobs == 0 {
		jobs = len(files)
	}
	return
}

func (h *helper) lookPrint(ctx context.Context) (f finding) {
	switch h.c.service("Spooler") {
	case "running":
		f.say(link.Good, "The print service runs.")
	case "":
		f.say(link.Unknown, "There is no print service.")
		return
	default:
		f.say(link.Careful, "The print service does not run, so nothing can be printed.")
		f.may("print")
	}
	_, jobs, oldest := h.printJobs()
	switch {
	case jobs == 0:
		f.say(link.Good, "No print job is waiting.")
	case !oldest.IsZero() && h.now().Sub(oldest) > 10*time.Minute:
		f.say(link.Careful, "%s, the oldest since %s. The queue is probably stuck.", many(jobs, "print job waits", "print jobs wait"), oldest.Format("15:04 on January 2"))
		f.may("print")
	default:
		f.say(link.Good, "%s.", many(jobs, "print job waits", "print jobs wait"))
	}
	return
}
