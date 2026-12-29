package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"bytesos/phone/link"
)

func wide(s string, mark bool) (b []byte) {
	if mark {
		b = []byte{0xff, 0xfe}
	}
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return
}

func TestDecode(t *testing.T) {
	for _, s := range []string{
		"Der Windows-Ressourcenschutz hat keine Integritätsverletzungen gefunden.",
		"Защита ресурсов Windows не обнаружила нарушений целостности. 43 %\r\n",
		"Windows 资源保护未找到任何完整性冲突。\r\nsfc 100%\r\n",
	} {
		for _, mark := range []bool{true, false} {
			if got := decode(wide(s, mark)); got != s {
				t.Errorf("%v: %q", mark, got)
			}
		}
		if got := decode([]byte(s)); got != s {
			t.Errorf("%q", got)
		}
	}
	// The old kind of letters: what is not ASCII is lost, the rest is not
	if got := decode([]byte("Aufl\x81sungscache geleert, 20.0%")); got != "Auflsungscache geleert, 20.0%" {
		t.Errorf("%q", got)
	}
	if decode(nil) != "" || decode([]byte{0xff, 0xfe}) != "" || decode([]byte{0xff}) != "" {
		t.Error("nothing is not nothing")
	}
}

func TestProgress(t *testing.T) {
	for s, want := range map[string]int{
		"[===========                20.0%                          ] ": 20,
		"\r[==   4.5%   ]\r[=====  62.3%   ]":                           62,
		"Verification 43% complete.":                                    43,
		"Überprüfung 43 % abgeschlossen.":                               43,
		"Vérification\u00a07\u00a0% terminée.":                          7,
		"Doğrulama %43 tamamlandı.\rDoğrulama %44 tamamlandı.":          44,
		"Проверка 100% завершена.":                                      100,
		"Beginning verification phase of system scan.":                  -1,
		"version 10.0.26100":                                            -1,
		"999%":                                                          -1,
		"":                                                              -1,
	} {
		if got := progress(s); got != want {
			t.Errorf("%q: %d, want %d", s, got, want)
		}
	}
	var heard []int
	step := between(10, 60, "x", func(n int, _ string) { heard = append(heard, n) })
	for _, s := range []string{"Version: 10.0", "0%", "50%", "40%", "50%", "100%"} {
		step(s)
	}
	if !slices.Equal(heard, []int{10, 35, 60}) {
		t.Error(heard)
	}
}

func TestStoreHealth(t *testing.T) {
	const head = "\r\nDeployment Image Servicing and Management tool\r\nVersion: 10.0.26100.1150\r\n\r\nImage Version: 10.0.26100.4061\r\n\r\n"
	for s, want := range map[string]string{
		"No component store corruption detected.\r\nThe operation completed successfully.\r\n": "healthy",
		"The component store is repairable.\r\nThe operation completed successfully.\r\n":      "repairable",
		"The component store cannot be repaired.\r\n":                                          "lost",
		"\r\nError: 740\r\n\r\nElevated permissions are required to run DISM.\r\n":             "",
	} {
		if got := storeHealth(output{Text: head + s}); got != want {
			t.Errorf("%q: %q", s, got)
		}
	}
}

// The sentences are those of Microsoft's page about sfc in four languages
func TestSfcSentences(t *testing.T) {
	begin := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	for state, all := range map[string][]string{
		link.Good: {
			"Windows Resource Protection did not find any integrity violations.",
			"Windows Resource Protection found corrupt files and successfully repaired them.",
			"Der Windows-Ressourcenschutz hat keine Integritätsverletzungen gefunden.",
			"Der Windows-Ressourcenschutz hat beschädigte Dateien gefunden und erfolgreich repariert.",
			"Le programme de protection des ressources Windows n’a trouvé aucune violation d’intégrité.",
			"La protection des ressources Windows a trouvé des fichiers endommagés et a pu les réparer.",
			"Protección de recursos de Windows no encontró ninguna infracción de integridad.",
			"Protección de recursos de Windows encontró archivos dañados y los reparó correctamente.",
		},
		link.Careful: {
			"Windows Resource Protection found corrupt files but was unable to fix some of them.",
			"Der Windows-Ressourcenschutz hat beschädigte Dateien gefunden und konnte einige der Dateien nicht reparieren.",
			"La protection des ressources Windows a trouvé des fichiers endommagés, mais n’a pas réussi à tous les réparer.",
			"Protección de recursos de Windows encontró archivos dañados pero no pudo corregir algunos de ellos.",
		},
		link.Bad: {
			"Windows Resource Protection could not perform the requested operation.",
			"Der Windows-Ressourcenschutz konnte den angeforderten Vorgang nicht ausführen.",
			"La protection des ressources Windows n’a pas réussi à effectuer l’opération demandée.",
			"Protección de recursos de Windows no pudo realizar la operación solicitada.",
		},
		link.Unknown: {
			"Windows リソース保護は、整合性違反を検出しませんでした。",
		},
	} {
		for _, s := range all {
			o := output{Text: decode(wide("\r\nBeginning system scan.\r\n\r\nVerification 100% complete.\r\n\r\n"+s+"\r\n", false))}
			got, line := sfcResult(o, "", begin)
			if got != state || line == "" {
				t.Errorf("%s: %s, %s", s, got, line)
			}
			if state == link.Unknown && !strings.Contains(line, s) {
				t.Error("an unknown sentence is not shown:", line)
			}
		}
	}
}

// The line about the file is from the same page, the others are of the same form
func TestSfcLog(t *testing.T) {
	begin := time.Date(2026, 12, 28, 15, 0, 0, 500, time.UTC)
	line := func(at, s string) string { return at + ", Info                  CSI    00000008 [SR] " + s + "\r\n" }
	const broken = `Cannot repair member file [l:34{17}]"Accessibility.dll" of Accessibility, Version = 6.0.6000.16386, pA = PROCESSOR_ARCHITECTURE_MSIL (8), Culture neutral, VersionScope neutral, PublicKeyToken = {l:8 b:b03f5f7f11d50a3a}, Type neutral, TypeName neutral, PublicKey neutral in the store, file is missing`
	const before, now = "2026-12-27 12:10:42", "2026-12-28 15:20:42"
	done := line(now, "Verifying 100 components") + line(now, "Verify complete")
	for _, x := range []struct{ log, state, words string }{
		{line(before, broken) + line(before, "Verify complete") + done, link.Good, "as Microsoft made them"},
		{line(now, broken) + line(now, broken) + done, link.Careful, "1 file of Windows could not be repaired"},
		{line(now, `Repairing corrupted file \??\C:\Windows\System32\example.dll from store`) + done, link.Good, "1 damaged file of Windows was repaired"},
		{line(before, "Verify complete"), link.Unknown, "Windows says"},
		{line(now, "Verifying 100 components"), link.Unknown, "Windows says"},
		{"[SR]\n[SR] Verify complete\n2026-12-28 15:20:4x, [SR] Verify complete\n", link.Unknown, "Windows says"},
	} {
		if state, words := sfcResult(output{Text: "La vérification 45% est terminée.\rLa vérification 100% est terminée."}, x.log, begin); state != x.state || !strings.Contains(words, x.words) {
			t.Errorf("%.80q: %s, %s", x.log, state, words)
		}
	}
	// The log says "complete" after every hundred parts, also when the rest never came
	for _, s := range []string{"Verification 43% complete.", "Verification 100% complete.\r\nWindows Resource Protection could not perform the requested operation."} {
		if state, words := sfcResult(output{Text: s}, done, begin); state == link.Good {
			t.Errorf("%q: %s", s, words)
		}
	}
	// Windows says that something is left, but the lines about it are gone from the log
	if state, words := sfcResult(output{Text: "Verification 100% complete.\r\nWindows Resource Protection found corrupt files but was unable to fix some of them."}, done, begin); state != link.Careful || !strings.Contains(words, "could not be repaired") {
		t.Error(state, words)
	}
	// Only the end of a long log is read
	f := filepath.Join(t.TempDir(), "CBS.log")
	os.WriteFile(f, []byte(strings.Repeat("x", 1000)+done), 0o600)
	if got := tail(f, int64(len(done))); got != done {
		t.Errorf("%q", got)
	}
	if tail(f+"x", 5) != "" {
		t.Error("a file that is not there")
	}
}

// As wevtutil writes them: the first two from Microsoft's pages, without a frame
// around them, some with prefixes and in the languages of their owners
const recordedEvents = `<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Microsoft-Windows-Kernel-Power' Guid='{331c3b3a-2005-44c2-ac5e-77220c37d6b4}'/><EventID>41</EventID><Version>10</Version><Level>1</Level><Task>63</Task><Opcode>0</Opcode><Keywords>0x8000400000000002</Keywords><TimeCreated SystemTime='2026-03-20T03:44:18.1748993Z'/><EventRecordID>14421</EventRecordID><Correlation/><Execution ProcessID='4' ThreadID='8'/><Channel>System</Channel><Computer>example</Computer><Security UserID='S-1-5-18'/></System><EventData><Data Name='BugcheckCode'>0</Data><Data Name='SleepInProgress'>1</Data></EventData></Event>
<Event xmlns='http://schemas.microsoft.com/win/2004/08/events/event'><System><Provider Name='Application Error'/><EventID Qualifiers='0'>1000</EventID><Level>2</Level><TimeCreated SystemTime='2026-03-19T10:00:00.0000000Z'/><Channel>Application</Channel></System><EventData><Data>größe &amp; länge.exe</Data><Data>1.0</Data></EventData></Event>
`

func TestEvents(t *testing.T) {
	all, whole := events(recordedEvents)
	if len(all) != 2 || !whole {
		t.Fatal(all)
	}
	a, b := all[0], all[1]
	if a.System.Provider.Name != "Microsoft-Windows-Kernel-Power" || a.System.EventID != 41 || a.System.Level != 1 || a.data("SleepInProgress", 0) != "1" || a.when().Format(time.DateTime) != "2026-03-20 03:44:18" {
		t.Errorf("%+v", a)
	}
	if b.System.EventID != 1000 || b.data("AppName", 0) != "" || b.data("", 0) != "größe & länge.exe" || b.data("", 5) != "" {
		t.Errorf("%+v", b)
	}
	one := recordedEvents[:strings.Index(recordedEvents, "\n")+1]
	for _, x := range []struct {
		name, log string
		n         int
		whole     bool
	}{
		{"nothing", " \r\n", 0, true},
		{"no log at all", "Access is denied.", 0, false},
		{"more than were asked for", strings.Repeat(recordedEvents, 500), maxEvents, false},
		{"as many as were asked for", strings.Repeat(one, maxEvents), maxEvents, false},
		{"one less", strings.Repeat(one, maxEvents-1), maxEvents - 1, true},
		{"the end is missing", recordedEvents[:len(recordedEvents)-20], 1, false},
		{"a broken one in the middle", one + "<Event><System><EventID>x</EventID></System></Event>" + one, 2, false},
		{"letters that XML forbids", strings.Replace(one, "example", "a\x01b\x00&#x1;&#2;&#xFFFF;&#99999999999;c&#228;", 1) + one, 2, true},
	} {
		if all, whole := events(x.log); len(all) != x.n || whole != x.whole {
			t.Errorf("%s: %d entries, all of them: %v", x.name, len(all), whole)
		}
	}
}

// sfc speaks the language of its owner, in UTF-16 and without saying so
func TestPrinted(t *testing.T) {
	begin := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	log := "2026-12-28 15:20:42, Info                  CSI    00000008 [SR] Verify complete\r\n"
	for _, s := range []string{ // of the same form as the real ones
		"Επαλήθευση 100% ολοκληρώθηκε.\r\n\r\nΔεν βρέθηκαν παραβιάσεις ακεραιότητας.\r\n",
		"Проверка 100% завершена.\r\n\r\nНарушений целостности не обнаружено.\r\n",
		"验证 100% 已完成。\r\n\r\n未找到任何完整性冲突。\r\n",
		"اكتمل التحقق بنسبة 100%.\r\n\r\nلم يتم العثور على أي انتهاكات للتكامل.\r\n",
		"Verification 100% complete.\r\n\r\nDid not find any integrity violations.\r\n",
	} {
		for _, mark := range []bool{false, true} {
			if got := printed("sfc", wide(s, mark)); got != s {
				t.Errorf("%q", got)
			}
		}
		if state, words := sfcResult(output{Text: printed("sfc", wide(s, false))}, log, begin); state != link.Good {
			t.Errorf("%q: %s, %s", s, state, words)
		}
		long := wide(strings.Repeat(s, 9), false)
		if n := progress(printed("sfc", long[len(long)-400:])); n != 100 {
			t.Errorf("%q: %d percent", s, n)
		}
	}
	if s := "a\x00b, 20.0%"; printed("sfc", []byte(s)) == s || printed("ipconfig", []byte(s)) != s {
		t.Error("only sfc writes like this")
	}
}

func TestRow(t *testing.T) {
	r := row{"a": " x ", "n": "250059350016", "f": 7.0, "b": true, "l": []any{"1", 2.0, nil}, "t": "20260320044418.500000+060", "w": "20260320044418.500000-480", "x": "20260320********.******+***"}
	if r.text("a") != "x" || r.number("n") != 250059350016 || r.number("f") != 7 || !r.yes("b") || r.yes("none") || r.has("none") || r.number("a") != 0 {
		t.Error(r)
	}
	if l := r.list("l"); !slices.Equal(l, []string{"1", "2", ""}) || r.list("a") != nil {
		t.Error(l)
	}
	for k, want := range map[string]string{"t": "2026-03-20 03:44:18", "w": "2026-03-20 12:44:18", "x": "0001-01-01 00:00:00", "a": "0001-01-01 00:00:00"} {
		if got := r.time(k).Format(time.DateTime); got != want {
			t.Error(k, got)
		}
	}
}

func TestWords(t *testing.T) {
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	for d, want := range map[time.Duration]string{time.Minute: "just now", 5 * time.Hour: "5 hours ago", 73 * time.Hour: "3 days ago", -time.Hour: "just now"} {
		if got := ago(now.Add(-d), now); got != want {
			t.Error(d, got)
		}
	}
	for b, want := range map[int64]string{0: "0 MB", 1 << 20: "1 MB", 3 << 29: "1.5 GB", 250059350016: "233 GB"} {
		if got := size(b); got != want {
			t.Error(b, got)
		}
	}
	if ago(time.Time{}, now) != "at an unknown time" || many(1, "file", "files") != "1 file" || many(0, "file", "files") != "0 files" {
		t.Error("words")
	}
}

// Only updates that have not worked since count as failed
func TestFailed(t *testing.T) {
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	day := func(n int) time.Time { return now.AddDate(0, 0, -n) }
	list := failed([]update{
		{ID: "a", When: day(1), Result: 4}, {ID: "a", When: day(2), Result: 4}, {ID: "a", When: day(3), Result: 2},
		{ID: "b", When: day(1), Result: 2}, {ID: "b", When: day(2), Result: 4},
		{ID: "c", When: day(120), Result: 4}, {ID: "d", When: day(4), Result: 5},
	}, now)
	if len(list) != 1 || list[0].ID != "a" || !list[0].When.Equal(day(1)) {
		t.Error(list)
	}
	if s := (update{Code: 0x80070070}).why(); s != "the drive is too full" {
		t.Error(s)
	}
	if s := (update{Code: 0x8007ffff}).why(); s != "code 8007ffff" {
		t.Error(s)
	}
}

// The note of the Task Manager: 2 or 6 is on, 3 or 7 is off
func TestSwitched(t *testing.T) {
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.UTC)
	off := switched(false, now)
	if s := fmt.Sprintf("%x", off.Data); len(off.Data) != 12 || off.Kind != 3 || !strings.HasPrefix(s, "03000000") {
		t.Error(s)
	}
	since := int64(binary.LittleEndian.Uint64(off.Data[4:])/1e7) - 11644473600
	if since != now.Unix() {
		t.Error(time.Unix(since, 0))
	}
	if s := fmt.Sprintf("%x", switched(true, now).Data); s != "020000000000000000000000" {
		t.Error(s)
	}
}

func TestReach(t *testing.T) {
	answer := "Microsoft Connect Test"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		if r.Header.Get("User-Agent") != "" {
			t.Error("it says who it is")
		}
		fmt.Fprint(w, answer)
	}))
	defer s.Close()
	if names, web := reach(t.Context(), s.URL); !names || web != "yes" {
		t.Error(names, web)
	}
	if _, web := reach(t.Context(), s.URL+"/moved"); web != "other" {
		t.Error("a page to sign in:", web)
	}
	answer = strings.Repeat("Welcome to the hotel ", 9999)
	if _, web := reach(t.Context(), s.URL); web != "other" {
		t.Error(web)
	}
	s.Close()
	if _, web := reach(t.Context(), s.URL); web != "no" {
		t.Error(web)
	}
	if names, web := reach(t.Context(), "http://not-there.invalid/"); names || web != "no" {
		t.Error(names, web)
	}
}

// What the notes promise about each action is what the program says itself
func TestNotes(t *testing.T) {
	b, err := os.ReadFile("../docs/helper.md")
	if err != nil {
		t.Skip("no notes here")
	}
	for _, a := range actions {
		line := fmt.Sprintf("| `%s` | %s | %s |", a.Name, a.Does, a.Reads)
		if a.Fix {
			line = fmt.Sprintf("| `%s` | %s | %s | %s | %s |", a.Name, a.Does, a.Reads, a.Changes, a.Back)
		}
		if !strings.Contains(string(b), line) {
			t.Errorf("not in docs/helper.md:\n%s", line)
		}
	}
}

func TestProgramOf(t *testing.T) {
	for s, want := range map[string]string{
		`"C:\Program Files\Example\updater.exe" /quiet`: `C:\Program Files\Example\updater.exe`,
		`C:\Program Files\Example\updater.exe /quiet`:   `C:\Program Files\Example\updater.exe`,
		`C:\Users\paul.combs\chat.exe --x`:              `C:\Users\paul.combs\chat.exe`,
		`C:\Users\paul.combs\chat`:                      ``,
		`%ProgramFiles%\Scanner\s.exe`:                  `C:\Program Files\Scanner\s.exe`,
		`"%programfiles(X86)%\Scanner\s.exe" -x`:        `C:\Program Files (x86)\Scanner\s.exe`,
		`"C:\Program Files\Scanner\/../../x/bad.exe"`:   `C:\Program Files\Scanner\\..\..\x\bad.exe`,
		`wscript "C:\Users\x\Anna letter.vbs"`:          `wscript`,
		`powershell -File C:\Users\x\Anna.ps1`:          `powershell`,
		`rundll32.exe C:\x.dll,Start`:                   `rundll32.exe`,
		``:                                              ``,
		`"`:                                             ``,
	} {
		if got := programOf(s); got != want {
			t.Errorf("%s: %s", s, got)
		}
	}
}

// Every warning that has a meaning is asked for, and the numbers for "never" count as long ago
func TestWarnings(t *testing.T) {
	for _, w := range []string{"disk 51", "disk 153", "storahci 129", "stornvme 129", "Microsoft-Windows-WHEA-Logger 19", "Microsoft-Windows-Resource-Exhaustion-Detector 2004"} {
		n := w[strings.LastIndex(w, " ")+1:]
		if meaning[w].text == "" || !strings.Contains(" "+warnings+" ", "EventID="+n+" ") {
			t.Error(w)
		}
	}
	c, err := newPretend("testdata/healthy.json", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := newHelper(c, func(string) {})
	h.now = func() time.Time { return c.Now }
	s := c.WMI["MSFT_MpComputerStatus"][0]
	s["QuickScanAge"], s["AntivirusSignatureAge"] = int64(-1), int64(-1)
	if f := h.lookVirus(t.Context()); f.State != link.Careful || !has(f.Lines, "no list of viruses", "not searched") {
		t.Error(f)
	}
	// Nobody has asked the other scanner what it has found
	s["AntivirusEnabled"], c.WMI["AntiVirusProduct"], c.WMI["MSFT_MpThreatDetection"] = false, []row{{"displayName": "Scanner"}}, []row{}
	if f := h.lookVirus(t.Context()); !has(f.Lines, "Another virus scanner is in charge: Scanner") || has(f.Lines, "found nothing") {
		t.Error(f)
	}
}

func FuzzDecode(f *testing.F) {
	f.Add([]byte("20.0%"))
	f.Add(wide("Verification 43% complete.", false))
	f.Add(wide("整合性", true))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := decode(b)
		if !utf8.ValidString(s) {
			t.Error("not fit to be shown")
		}
		if n := progress(s); n < -1 || n > 100 {
			t.Error(n)
		}
		storeHealth(output{Text: s})
		if state, line := sfcResult(output{Text: s}, s, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); worse[state] == 0 || line == "" {
			t.Error(state, line)
		}
	})
}

func FuzzEvents(f *testing.F) {
	f.Add(recordedEvents)
	f.Add("<Event><System><EventID>x</EventID></System></Event>")
	f.Fuzz(func(t *testing.T, s string) {
		all, _ := events(s)
		if len(all) > maxEvents {
			t.Error(len(all))
		}
		for _, e := range all {
			e.data("AppName", 0)
			e.when()
		}
	})
}

// Whatever a computer answers, every look says something that is fit to be shown
func FuzzLooks(f *testing.F) {
	f.Add("7", "text", []byte{3, 0, 0, 0}, recordedEvents, int64(5))
	f.Add("20260320044418.500000+060", "PCI\\VEN_10EC&DEV_8168\\SERIAL", []byte("a\x00b\x00"), "<BatteryReport><Batteries><Battery><DesignCapacity>5</DesignCapacity></Battery></Batteries></BatteryReport>", int64(-1))
	f.Add("-9223372036854775808", "\u202egnp.exe", []byte{}, "", int64(1)<<62)
	c, err := newPretend("testdata/sick.json", f.TempDir())
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, a, b string, raw []byte, words string, n int64) {
		some := []any{a, b, float64(n), n, nil, true, []any{a, b, n}}
		p := pretend{Now: c.Now, WMI: map[string][]row{}, Run: map[string]output{}, Files: map[string]string{"powercfg": words}, Registry: map[string]map[string]value{}, Services: map[string]string{"Spooler": a}, Folders: c.Folders, Person: c.Person, Web: b}
		i := 0
		for class, rows := range c.WMI {
			for _, r := range rows {
				x := row{}
				for k := range r {
					x[k] = some[(i+len(k)+len(a))%len(some)]
					i++
				}
				p.WMI[class] = append(p.WMI[class], x)
			}
		}
		for k := range c.Run {
			p.Run[k] = output{Text: words, Code: uint32(n)}
		}
		for k, vs := range c.Registry {
			p.Registry[k] = map[string]value{b: {uint32(len(raw) % 5), raw}}
			for name := range vs {
				p.Registry[k][name] = value{uint32(i % 5), raw}
				i++
			}
		}
		p.History = []update{{ID: a, Title: b, When: c.Now.Add(-time.Duration(n)), Result: 4, Code: uint32(n)}}
		h := newHelper(&p, func(string) {})
		h.now = func() time.Time { return p.Now }
		for i := range actions {
			if x := &actions[i]; !x.Fix {
				h.deep = i%2 == int(n&1)
				r := h.look(context.Background(), x)
				if len(r.Lines) == 0 {
					t.Errorf("%s says nothing", x.Name)
				}
				for _, l := range slices.Concat(r.Lines, r.Screen, r.More) {
					if len(l) > link.MaxLine+3 || link.Clean(l, link.MaxLine) != l {
						t.Errorf("%s: not fit to be shown: %q", x.Name, l)
					}
				}
			}
		}
		if len(p.did) > 0 {
			t.Error("a look has changed something:", p.did)
		}
	})
}

// Whatever a phone sends after the digits, nothing changes without a plan and a yes
func FuzzPhone(f *testing.F) {
	for _, s := range []string{`{"n":1,"do":"list"}`, `{"n":1,"do":"look","name":"system"}`, `{"n":1,"do":"plan","name":"temp"}`, `{"n":2,"do":"plan","name":"autostart","with":{"entry":"x","switch":"off"}}`,
		`{"n":2,"do":"plan","name":"undo","with":{"record":"1"}}`, `{"n":3,"do":"yes","plan":"abc"}`, `{"n":3,"do":"plan","name":"scan","with":{"how":"quick; del"}}`,
		`{"n":4,"do":"everything"}`, `{"n":4,"do":"scripts"}`, `{"n":4,"do":"script","script":{"for":"x","by":"y","text":"Get-Date","minutes":1}}`,
		`{"n":4,"do":"steps","steps":[{"do":"look","name":"disks"},{"do":"fix","name":"scan","with":{"how":"quick"}}]}`} {
		f.Add([]byte(s))
	}
	c, err := newPretend("testdata/sick.json", f.TempDir())
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		var a link.Ask
		if link.Read(b, &a) != nil {
			return
		}
		p := *c
		h := newHelper(&p, func(string) {})
		h.now = func() time.Time { return p.Now }
		for range 2 {
			r := h.answer(context.Background(), context.Background(), a, func(int, string) {}, func(link.Answer) {})
			if r.Why == "" && r.Actions == nil && r.Found == nil && r.Plan == nil && a.Do != "everything" {
				t.Error("no answer")
			}
			if r.Plan != nil && r.Plan.Script != nil || h.scripts {
				t.Error("a script although they are off", r)
			}
			if r.Done != nil || len(p.did) > 0 || strings.HasPrefix(r.Why, "Something unexpected") {
				t.Error(r, p.did)
			}
		}
	})
}
