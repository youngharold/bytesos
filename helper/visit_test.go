package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/phone"
	"bytesos/phone/link"
)

type try struct {
	v       *phone.Visit
	h       *helper
	c       *pretend
	records string
	shown   *strings.Builder
	ended   chan error // what the helper says at its end
	cable   net.Conn   // the phone's end
	allows  bool       // whether the person at the computer allows scripts
	asked   int        // how often that person was asked about it
}

func (r *try) yes(context.Context) bool { return true }
func (r *try) scripts(context.Context, *window) bool {
	r.asked++
	return r.allows
}

func file(t *testing.T, name, words string, age time.Duration, now time.Time) {
	t.Helper()
	if err := os.WriteFile(name, []byte(words), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(name, now.Add(-age), now.Add(-age)); err != nil {
		t.Fatal(err)
	}
}

// begin plugs the pretended phone into a recorded computer
func begin(t *testing.T, recorded string) *try {
	t.Helper()
	c, err := newPretend("testdata/"+recorded, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &try{c: c, records: t.TempDir(), shown: &strings.Builder{}, ended: make(chan error, 1)}
	w := &window{Writer: r.shown}
	r.h = newHelper(c, w.say)
	r.h.now = func() time.Time { return c.Now }
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		conn, err := net.Dial("tcp", l.Addr().String())
		if err == nil {
			err = visit(r.h, conn, w, r)
		}
		r.ended <- err
	}()
	if r.cable, err = l.Accept(); err != nil {
		t.Fatal(err)
	}
	rec, err := phone.NewRecord(r.records)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rec.Close() })
	if r.v, err = phone.Meet(r.cable, rec); err != nil {
		t.Fatal(err)
	}
	if err := r.v.Same(func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	return r
}

func (r *try) look(t *testing.T, name string) link.Found {
	t.Helper()
	f, err := r.v.Look(name)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f
}

func (r *try) fix(t *testing.T, name string, with map[string]string) link.Done {
	t.Helper()
	p, err := r.v.Plan(name, with)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if p.Back == "" || len(p.Lines) == 0 || p.Minutes == 0 {
		t.Errorf("%s: a plan without a way back, words or time: %+v", name, p.Plan)
	}
	d, err := p.Yes(nil)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return d
}

func filesIn(dir string) (names []string) {
	all, _ := os.ReadDir(dir)
	for _, e := range all {
		names = append(names, e.Name())
	}
	return
}

func has(lines []string, words ...string) bool {
	all := strings.Join(lines, "\n")
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(all, w) })
}

func TestLooks(t *testing.T) {
	for _, x := range []struct {
		name, state string
		words, fix  []string
	}{
		{"system", link.Careful, []string{"Windows 11 Famille, version 25H2", "27 days ago", "Computer: Example Laptop 15", "waits for a restart"}, nil},
		{"space", link.Bad, []string{"Drive C: has 3.0 GB free of 237 GB. That is too little"}, nil},
		{"disks", link.Bad, []string{"EXAMPLE SSD 256GB, 256 GB SSD: healthy, 9120 hours used, 12 % of its life used", "Windows warns about it", "17 places", "will fail soon"}, nil},
		{"errors", link.Bad, []string{"cannot be read, 2 times", "without being shut down, 1 time", "photos.exe crashed, 6 times", "oldmail.exe stopped answering", "1 other entry"}, []string{"update"}},
		{"updates", link.Careful, []string{"The last update of Windows was 74 days ago", "Failed 7 days ago", "KB5099999", "the drive is too full"}, []string{"update", "temp"}},
		{"devices", link.Careful, []string{"A phone, camera or music player (VID_1234&PID_ABCF) does not work, code 10", "A Bluetooth device does not work", "Contrôleur Ethernet (VEN_10EC&DEV_8168) has no driver", "Webcam", "switched off"}, []string{"update"}},
		{"autostart", link.Good, []string{"3 programs start with Windows, 1 more is switched off", "OldTool (old.exe), switched off"}, nil},
		{"virus", link.Bad, []string{"Defender is on", "21 days old", "PUA:Win32/Example was found 8 days ago and is NOT dealt with"}, []string{"scan"}},
		{"network", link.Bad, []string{"Example Wi-Fi has an address", "answers in 3 ms", "Names of websites are not found", "a proxy"}, []string{"network"}},
		{"load", link.Careful, []string{"93 % busy", "7.3 GB of 7.9 GB", "updater 50 %, browser 37 %", "browser 1.7 GB"}, []string{"autostart"}},
		{"battery", link.Bad, []string{"charged to 81 %", "36 % of what it did when new", "after 811 charges"}, nil},
		{"print", link.Good, []string{"The print service runs", "No print job"}, nil},
	} {
		t.Run(x.name, func(t *testing.T) {
			r := begin(t, "sick.json")
			f := r.look(t, x.name)
			if f.State != x.state || !has(f.Lines, x.words...) || !slices.Equal(f.Fix, x.fix) {
				b, _ := json.MarshalIndent(f, "", " ")
				t.Errorf("%s", b)
			}
			if len(r.c.did) > 0 {
				t.Errorf("a look has changed something: %v", r.c.did)
			}
		})
	}
	r := begin(t, "healthy.json")
	for _, a := range r.v.Actions {
		if !a.Fix {
			if f := r.look(t, a.Name); f.State != link.Good || len(f.Lines) == 0 || len(f.Fix) > 0 {
				t.Errorf("a healthy computer: %+v", f)
			}
		}
	}
}

// Whatever a computer does not answer, there is a finding and no crash
func TestSilentComputer(t *testing.T) {
	r := begin(t, "healthy.json")
	r.c.WMI, r.c.Registry, r.c.Run, r.c.Services, r.c.Web = nil, nil, nil, nil, ""
	r.c.Folders = map[string]string{}
	for _, a := range r.v.Actions {
		if !a.Fix {
			if f := r.look(t, a.Name); len(f.Lines) == 0 || f.State == "" {
				t.Errorf("%s says nothing", a.Name)
			}
		}
	}
}

// Names of people, computers, addresses, files and serial numbers are only for
// the screen. Every look and every repair is tried, the good and the bad ones.
func TestPrivate(t *testing.T) {
	r := begin(t, "sick.json")
	day := 24 * time.Hour
	file(t, filepath.Join(r.c.Folders["temp"], "PRIVATE letter.tmp"), strings.Repeat("x", 1<<20), 30*day, r.c.Now)
	file(t, filepath.Join(r.c.Folders["startup"], "PRIVATE invoices.xlsx.lnk"), "x", day, r.c.Now)
	file(t, filepath.Join(r.c.Folders["startup for all"], "PRIVATE plan.lnk"), "x", day, r.c.Now)
	file(t, filepath.Join(r.c.Folders["print jobs"], "00002.SHD"), "PRIVATE", day, r.c.Now)
	for name, command := range map[string]string{"Odd": `C:\Users\PRIVATE.combs\odd thing`, "Script": `wscript "C:\Users\x\PRIVATE letter.vbs"`,
		"Shell": `powershell -File C:\Users\x\PRIVATE.ps1`, "Loose": `C:\Users\x\PRIVATE letter.vbs`, "Batch": `"C:\Users\x\PRIVATE.cmd" /x`} {
		r.c.Registry[`HKU\`+r.c.Person+run][name] = text(command)
	}
	var all []string
	keep := func(v any) {
		b, _ := json.Marshal(v)
		all = append(all, string(b))
	}
	look := func(name string) link.Found {
		f := r.look(t, name)
		all = append(all, phone.ForModel(f))
		f.Screen = nil
		keep(f)
		return f
	}
	for _, a := range r.v.Actions {
		if !a.Fix {
			look(a.Name)
		}
	}
	screen := 0
	fix := func(name string, with map[string]string) {
		p, err := r.v.Plan(name, with)
		if err != nil {
			all = append(all, err.Error())
			return
		}
		screen += len(p.Screen)
		p.Screen = nil
		keep(p.Plan)
		d, err := p.Yes(func(_ int, s string) { all = append(all, s) })
		if err != nil {
			t.Error(name, err)
			return
		}
		if d.Check != nil {
			d.Check.Screen = nil
		}
		keep(d)
	}
	everything := func() {
		for _, i := range look("autostart").Items {
			for _, to := range []string{"off", "on"} {
				fix("autostart", map[string]string{"entry": i.ID, "switch": to})
			}
		}
		for _, n := range []string{"temp", "print", "network", "files", "point", "report"} {
			fix(n, nil)
		}
		fix("scan", map[string]string{"how": "quick"})
		look("updates")
		fix("update", map[string]string{"update": "11111111-aaaa"})
		for i := range r.h.done {
			fix("undo", map[string]string{"record": fmt.Sprint(i + 1)})
		}
	}
	failed := slices.Clone(r.c.History)
	everything()
	if screen < 2 {
		t.Error("the screen does not say which file it is")
	}
	left, _ := filepath.Glob(filepath.Join(r.c.Folders["desktop"], "*"))
	for _, f := range left {
		b, _ := os.ReadFile(f)
		all = append(all, string(b))
	}
	// The repairs themselves fail, and what the programs say has names in it
	r.c.Now = r.c.Now.Add(time.Minute)
	for _, k := range []string{"*/RestoreHealth", "MpCmdRun -Scan"} {
		r.c.Run[k] = output{Code: 5, Text: `Error: C:\Users\PRIVATE\x`}
	}
	delete(r.c.Run, "sfc /scannow")
	r.c.History, r.c.fails, r.h.points = failed, true, 0
	n := len(r.h.done)
	everything()
	for name, words := range map[string]string{"files": "could not be repaired", "update": "failed again", "scan": ""} {
		if !slices.ContainsFunc(r.h.done[n:], func(d link.Done) bool { return d.Name == name && d.State != link.Good && has(d.Lines, words) }) {
			t.Error(name, "did not fail in the way that the test is about", r.h.done[n:])
		}
	}
	// Now nothing works any more
	r.h.points = 0
	r.c.stub, r.c.dead, r.c.Tell, r.c.Run = true, "Spooler", nil, nil
	os.RemoveAll(r.c.Folders["desktop"])
	r.c.Now = r.c.Now.Add(time.Minute)
	everything()
	if len(r.h.done) < 15 || len(all) < 80 {
		t.Error("not everything was tried:", len(r.h.done), len(all))
	}
	all = append(all, r.v.Report())
	r.v.End()
	<-r.ended
	files, _ := filepath.Glob(filepath.Join(r.records, "*"))
	if len(files) != 1 {
		t.Fatal(files)
	}
	lines, err := phone.ReadRecord(files[0])
	if err != nil || len(lines) < 60 {
		t.Fatal(len(lines), err)
	}
	all = append(all, lines...)
	for _, s := range all {
		for _, p := range []string{"PRIVATE", "SERIAL", "192.168.", "127.0.0.1", "S-1-5-", "0A:00", os.TempDir()} {
			if strings.Contains(s, p) {
				t.Errorf("%s in %.300s", p, s)
			}
		}
		clean(t, "a visit", s)
	}
}

func TestTemp(t *testing.T) {
	r := begin(t, "sick.json")
	dir, outside, day := r.c.Folders["temp"], t.TempDir(), 24*time.Hour
	os.MkdirAll(filepath.Join(dir, "old", "deep"), 0o755)
	os.MkdirAll(filepath.Join(dir, "mixed"), 0o755)
	file(t, filepath.Join(dir, "old", "deep", "a.tmp"), strings.Repeat("x", 3<<20), 30*day, r.c.Now)
	file(t, filepath.Join(dir, "mixed", "b.tmp"), "old", 30*day, r.c.Now)
	file(t, filepath.Join(dir, "mixed", "c.tmp"), "young", 2*day, r.c.Now)
	file(t, filepath.Join(r.c.Folders["windows temp"], "d.log"), "old", 9*day, r.c.Now)
	// A way out of the folder, as a bad program would lay it
	file(t, filepath.Join(outside, "precious.txt"), "mine", 99*day, r.c.Now)
	os.Symlink(outside, filepath.Join(dir, "trap"))
	_, none := os.Lstat(filepath.Join(dir, "trap")) // Wine says yes and makes no link
	os.Symlink(filepath.Join(outside, "precious.txt"), filepath.Join(dir, "trap.txt"))

	p, err := r.v.Plan("temp", nil)
	if err != nil || !has(p.Lines, "3 temporary files", "3 MB", "Empty folders") || !strings.Contains(p.Back, "none") {
		t.Fatal(p, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "mixed", "b.tmp")); err != nil {
		t.Fatal("the plan alone has deleted something")
	}
	d, err := p.Yes(nil)
	if err != nil || d.State != link.Good || !has(d.Lines, "3 files deleted") || d.Undo || d.Check == nil || d.Check.What != "space" {
		t.Fatal(d, err)
	}
	for name, want := range map[string]bool{"old/deep/a.tmp": false, "mixed/b.tmp": false, "mixed/c.tmp": true, "trap": none == nil} {
		if _, err := os.Lstat(filepath.Join(dir, name)); (err == nil) != want {
			t.Errorf("%s: there %v, want %v", name, err == nil, want)
		}
	}
	if none == nil { // the whole folder is a way to somewhere else
		r.c.Folders["temp"] = filepath.Join(dir, "trap")
		if _, err := r.v.Plan("temp", nil); err == nil || !strings.Contains(err.Error(), "leads somewhere else") {
			t.Error(err)
		}
		if f := r.look(t, "space"); !has(f.Lines, "leads somewhere else") {
			t.Error(f.Lines)
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "precious.txt")); err != nil {
		t.Error("it went out of the folder")
	}
}

func TestPrint(t *testing.T) {
	r := begin(t, "sick.json")
	dir := r.c.Folders["print jobs"]
	for _, n := range []string{"00002.SHD", "00002.SPL", "00003.SHD", "00003.SPL"} {
		file(t, filepath.Join(dir, n), "PRIVATE letter", time.Hour, r.c.Now)
	}
	file(t, filepath.Join(dir, "other.txt"), "", time.Hour, r.c.Now)
	if f := r.look(t, "print"); f.State != link.Careful || !has(f.Lines, "2 print jobs wait", "probably stuck") {
		t.Error(f)
	}
	d := r.fix(t, "print", nil)
	if d.State != link.Good || !d.Undo || d.Check.State != link.Good || r.c.Services["Spooler"] != "running" {
		t.Error(d)
	}
	count := func() int { l, _ := filepath.Glob(filepath.Join(dir, "0*")); return len(l) }
	if count() != 0 {
		t.Error("jobs are still there")
	}
	if back := r.fix(t, "undo", map[string]string{"record": "1"}); back.State != link.Good || count() != 4 {
		t.Error(back, count())
	}
	if _, err := r.v.Plan("undo", map[string]string{"record": "1"}); err == nil {
		t.Error("taken back twice")
	}
	if s := r.v.Report(); !strings.Contains(s, "1. print: The print service runs again, 2 jobs were taken out") || !strings.Contains(s, "Taken back with number 2") {
		t.Error(s)
	}
	// Somebody has printed since then, and Windows counts from the beginning again
	d = r.fix(t, "print", nil)
	file(t, filepath.Join(dir, "00002.SPL"), "newer", 0, r.c.Now)
	if back := r.fix(t, "undo", map[string]string{"record": fmt.Sprint(d.Record)}); back.State != link.Careful || !has(back.Lines, "Not all jobs") {
		t.Error(back)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "00002.SPL")); string(b) != "newer" {
		t.Error("the newer job is lost")
	}
	if _, err := os.Stat(filepath.Join(dir, "00002.SHD")); err == nil {
		t.Error("the head of an old job stands before the pages of a new one")
	}
	if len(filesIn(dir)) != 4 { // the other job, the newer one, and the strange file
		t.Error(filesIn(dir))
	}
	r.fix(t, "print", nil)
	r.v.End()
	<-r.ended
	if left, _ := filepath.Glob(filepath.Join(r.c.Folders["spool"], "bytesos-*")); len(left) > 0 {
		t.Errorf("something stays: %v", left)
	}
	r = begin(t, "sick.json")
	r.c.stub = true
	if d := r.fix(t, "print", nil); d.State != link.Bad || r.c.Services["Spooler"] != "running" {
		t.Error("a service that does not stop", d)
	}
	// Services that need this one run again afterwards, or the person hears of it
	for _, dead := range []string{"", "Fax", "Spooler"} {
		r = begin(t, "sick.json")
		file(t, filepath.Join(r.c.Folders["print jobs"], "00002.SPL"), "x", time.Hour, r.c.Now)
		r.c.need, r.c.dead = []string{"Fax", "LPD"}, dead
		r.c.Services["Fax"], r.c.Services["LPD"] = "running", "running"
		d := r.fix(t, "print", nil)
		want := map[string]string{"": link.Good, "Fax": link.Careful, "Spooler": link.Bad}[dead]
		if d.State != want || r.c.Services["LPD"] != "running" || dead != "Fax" && r.c.Services["Fax"] != "running" || dead == "Fax" && !has(d.Lines, "Fax belongs to it and did not start") {
			t.Error(dead, d, r.c.Services)
		}
		if _, err := os.Stat(filepath.Join(r.c.Folders["print jobs"], "00002.SPL")); (err == nil) != (dead == "Spooler") {
			t.Error(dead, "the job is in the wrong place")
		}
	}
}

// Windows ends the helper at any point of a repair, because somebody closes the
// window. The computer is then as it was, or as it should be.
func TestRescue(t *testing.T) {
	for i, at := range []string{"stop Fax", "stop Spooler", "start Spooler", "start Fax", "stop Fax", "stop Spooler", "start Spooler", "start Fax"} {
		r := begin(t, "sick.json")
		job := filepath.Join(r.c.Folders["print jobs"], "00002.SPL")
		file(t, job, "x", time.Hour, r.c.Now)
		r.c.need, r.c.Services["Fax"] = []string{"Fax"}, "running"
		name, with := "print", map[string]string(nil)
		if i >= 4 { // the same while a repair is taken back
			d := r.fix(t, "print", nil)
			if _, err := os.Stat(job); err == nil {
				t.Fatal("the job is still there")
			}
			name, with = "undo", map[string]string{"record": fmt.Sprint(d.Record)}
		}
		r.closed(t, name, with, at)
		if r.c.Services["Spooler"] != "running" || r.c.Services["Fax"] != "running" {
			t.Error(name, at, r.c.Services)
		}
		if _, err := os.Stat(job); err != nil {
			t.Error(name, at, "the job is lost")
		}
		if left, _ := filepath.Glob(filepath.Join(r.c.Folders["spool"], keptName+"*")); len(left) > 0 {
			t.Error(name, at, "something stays:", left)
		}
	}
	r := begin(t, "sick.json")
	r.closed(t, "scan", map[string]string{"how": "full"}, "run MpCmdRun -Scan -ScanType 2")
	if !slices.Contains(r.c.did, "run MpCmdRun -Scan -Cancel") {
		t.Error("Defender goes on for hours", r.c.did)
	}
	r = begin(t, "sick.json")
	const key, name = `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore`, "SystemRestorePointCreationFrequency"
	r.c.Registry[key][name] = number(60)
	seen := -1
	r.closed(t, "point", nil, "tell SystemRestore CreateRestorePoint", func() { seen = r.c.Registry[key][name].number() })
	if n := r.c.Registry[key][name].number(); n != 60 || seen != 0 {
		t.Error("the value was not put back:", n, seen)
	}
}

// A service does not come back, and the window is closed: whoever has the lock lets
// go of it in time
func TestRescueWaits(t *testing.T) {
	r := begin(t, "sick.json")
	r.c.stub, r.c.hangs = true, true
	r.c.then = func(did string) {
		if did == "stop Spooler" {
			r.h.hurry()
		}
	}
	at := time.Now()
	if d := r.fix(t, "print", nil); d.State != link.Bad || time.Since(at) < 3*time.Second || time.Since(at) > 8*time.Second {
		t.Error(d, time.Since(at))
	}
}

// closed closes the window right after the helper did something
func (r *try) closed(t *testing.T, name string, with map[string]string, at string, first ...func()) {
	t.Helper()
	over := make(chan bool)
	r.c.then = func(did string) {
		if did == at {
			r.c.then = nil
			for _, do := range first {
				do()
			}
			go func() {
				r.h.rescue()
				close(over)
			}()
			if <-r.h.last.Done(); strings.HasPrefix(at, "stop ") {
				return // a service that is about to stop is left alone by this at once
			}
			select {} // the real program is gone now
		}
	}
	p, err := r.v.Plan(name, with)
	if err != nil {
		t.Fatal(name, err)
	}
	go p.Yes(nil)
	select {
	case <-over:
	case <-time.After(5 * time.Second):
		t.Fatal(name, "it never came to:", at)
	}
}

// Ctrl and C during a repair: it is finished, the phone hears how it went, and
// then the helper ends
func TestLeaving(t *testing.T) {
	r := begin(t, "sick.json")
	r.c.then = func(string) { r.h.leaving.Store(true) }
	if d := r.fix(t, "network", nil); d.State != link.Good {
		t.Error(d)
	}
	select {
	case <-r.ended:
	case <-time.After(5 * time.Second):
		t.Error("it goes on")
	}
}

// The phone does not know how a repair ended. Its report must not say that
// nothing was changed.
func TestUnknownEnd(t *testing.T) {
	r := begin(t, "sick.json")
	if s := r.v.Report(); !strings.Contains(s, "Nothing on this computer was changed") {
		t.Error(s)
	}
	p, err := r.v.Plan("network", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.c.slow = func() { r.cable.Close(); time.Sleep(100 * time.Millisecond) }
	if _, err := p.Yes(nil); err == nil {
		t.Error("an answer without a cable")
	}
	if s := r.v.Report(); strings.Contains(s, "Nothing on this computer was changed") || !strings.Contains(s, "I do not know how it ended") {
		t.Error(s)
	}
	<-r.ended
	// A plan that is too old was not begun
	r = begin(t, "sick.json")
	if p, err = r.v.Plan("network", nil); err != nil {
		t.Fatal(err)
	}
	r.c.Now = r.c.Now.Add(time.Hour)
	if _, err := p.Yes(nil); err == nil || !strings.Contains(r.v.Report(), "Nothing on this computer was changed") {
		t.Error(err, r.v.Report())
	}
}

// Each restore point can push an old one out. The plan says so, not the repair.
func TestMostPoints(t *testing.T) {
	r := begin(t, "sick.json")
	for range mostPoints {
		if d := r.fix(t, "point", nil); d.State != link.Good {
			t.Fatal(d)
		}
	}
	for _, n := range []string{"point", "files"} {
		if _, err := r.v.Plan(n, nil); err == nil || !strings.Contains(err.Error(), "that is enough") {
			t.Error(n, err)
		}
	}
	// If Windows cannot say which points there are, an old one must not count as new
	r = begin(t, "sick.json")
	delete(r.c.WMI, "SystemRestore")
	if d := r.fix(t, "files", nil); d.State != link.Bad || slices.ContainsFunc(r.c.did, func(s string) bool { return strings.Contains(s, "RestoreHealth") }) {
		t.Error(d, r.c.did)
	}
}

// What an earlier helper could not clear up, because the power was gone
func TestLeftovers(t *testing.T) {
	c, err := newPretend("testdata/sick.json", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := newHelper(c, func(string) {})
	own, err := h.keep(c.Folders["windows temp"])
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{"spool", "windows temp"} {
		os.MkdirAll(filepath.Join(c.Folders[d], keptName+"old", "x"), 0o755)
		os.MkdirAll(filepath.Join(c.Folders[d], "somebody else's"), 0o755)
	}
	h.leftovers()
	for d, want := range map[string]int{"spool": 2, "windows temp": 2} { // with PRINTERS, and with its own
		if all, _ := os.ReadDir(c.Folders[d]); len(all) != want {
			t.Error(d, all)
		}
	}
	h.clear()
	if _, err := os.Stat(own); err == nil {
		t.Error("its own folder stays")
	}
}

func TestPersonSays(t *testing.T) {
	for s, want := range map[string]bool{"y\n": true, "\r\n\r\nY\r\n": true, "ja\n": true, "n\ny\n": false, "\n": false, "": false, "yellow\n": false, " Sí \n": true} {
		in, out := io.Pipe()
		k := listenTo(in)
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		answer := make(chan bool)
		go func() { answer <- k.yes(ctx) }()
		time.Sleep(20 * time.Millisecond) // the question is on the screen
		io.WriteString(out, s)
		out.Close()
		if <-answer != want || ctx.Err() != nil {
			t.Errorf("%q", s)
		}
		cancel()
	}
}

// What was typed before the question is no answer, and scripts need the whole word
func TestKeyboard(t *testing.T) {
	in, out := io.Pipe()
	defer out.Close()
	k, w := listenTo(in), &window{Writer: io.Discard}
	io.WriteString(out, "scripts\n")
	time.Sleep(20 * time.Millisecond)
	short, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if k.scripts(short, w) {
		t.Error("typed before the question")
	}
	for s, want := range map[string]bool{"y": false, "": false, "script": false, "Scripts": true} {
		answer := make(chan bool)
		go func() { answer <- k.scripts(t.Context(), w) }()
		time.Sleep(20 * time.Millisecond)
		io.WriteString(out, s+"\n")
		if <-answer != want {
			t.Error(s)
		}
	}
}

func TestNetwork(t *testing.T) {
	r := begin(t, "sick.json")
	d := r.fix(t, "network", nil)
	if d.State != link.Good || !has(d.Lines, "forgotten", "Example Wi-Fi has an address") || d.Check == nil {
		t.Error(d)
	}
	// Never the phone's own card, which is number 9
	if !slices.Equal(r.c.did, []string{"run ipconfig /flushdns", "tell Win32_NetworkAdapterConfiguration.Index=3 RenewDHCPLease"}) {
		t.Error(r.c.did)
	}
	r = begin(t, "healthy.json")
	if d := r.fix(t, "network", nil); d.State != link.Good || len(r.c.did) != 1 {
		t.Error("an address set by hand was touched", d, r.c.did)
	}
}

func TestFiles(t *testing.T) {
	r := begin(t, "sick.json")
	logs := filepath.Join(r.c.Folders["windows"], "Logs", "CBS")
	os.MkdirAll(logs, 0o755)
	at := r.c.Now.Format("2006-01-02 15:04:05")
	os.WriteFile(filepath.Join(logs, "CBS.log"), []byte("2026-12-01 10:00:00, Info                  CSI    00000008 [SR] Cannot repair member file [l:34{17}]\"Accessibility.dll\" of Accessibility\r\n"+
		at+", Info                  CSI    00000009 [SR] Repairing corrupted file [l:12]\"example.dll\"\r\n"+
		at+", Info                  CSI    0000000a [SR] Repair complete\r\n"), 0o644)
	var steps []int
	p, err := r.v.Plan("files", nil)
	if err != nil || !has(p.Lines, "already noticed damaged parts") || !strings.Contains(p.Back, "restore point") {
		t.Fatal(p, err)
	}
	if len(r.c.did) > 0 {
		t.Error("the plan has done something", r.c.did)
	}
	d, err := p.Yes(func(n int, _ string) { steps = append(steps, n) })
	if err != nil || d.State != link.Good || !has(d.Lines, "store of Windows is in order", "1 damaged file of Windows was repaired") {
		t.Error(d, err)
	}
	if !slices.IsSorted(steps) || len(steps) < 4 {
		t.Error("steps", steps)
	}
	key := `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore`
	if len(r.c.WMI["SystemRestore"]) != 1 || len(r.c.Registry[key]) != 1 {
		t.Error("no restore point, or something was left in the registry", r.c.Registry[key])
	}
	// The promised way back cannot be made: nothing is changed
	r = begin(t, "sick.json")
	r.c.Tell["CreateRestorePoint"] = row{"ReturnValue": float64(1058)}
	if d := r.fix(t, "files", nil); d.State != link.Bad || slices.ContainsFunc(r.c.did, func(s string) bool { return strings.Contains(s, "RestoreHealth") || strings.Contains(s, "sfc") }) {
		t.Error(d, r.c.did)
	}
	// Restore points are off: the plan says it before the yes
	r = begin(t, "healthy.json")
	if p, err := r.v.Plan("files", nil); err != nil || !strings.Contains(p.Back, "no way back") {
		t.Error(p, err)
	}
	if _, err := r.v.Plan("point", nil); err == nil {
		t.Error("a restore point where they are off")
	}
}

func TestScan(t *testing.T) {
	r := begin(t, "sick.json")
	if d := r.fix(t, "scan", map[string]string{"how": "quick"}); d.State != link.Good || d.Check.What != "virus" || !slices.Contains(r.c.did, "run MpCmdRun -Scan -ScanType 1") {
		t.Error(d, r.c.did)
	}
	r.c.Run["MpCmdRun -Scan"] = output{Code: 2}
	if d := r.fix(t, "scan", map[string]string{"how": "full"}); d.State != link.Careful {
		t.Error(d)
	}
	r.c.WMI["MSFT_MpComputerStatus"] = nil
	if _, err := r.v.Plan("scan", map[string]string{"how": "quick"}); err == nil {
		t.Error("a scan without Defender")
	}
}

func TestAutostart(t *testing.T) {
	r := begin(t, "sick.json")
	id := func(name string) string {
		for _, i := range r.look(t, "autostart").Items {
			if strings.HasPrefix(i.Text, name) {
				return i.ID
			}
		}
		t.Fatal("no " + name)
		return ""
	}
	key := `HKLM\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
	off := map[string]string{"entry": id("ExampleUpdater"), "switch": "off"}
	d := r.fix(t, "autostart", off)
	if v := r.c.Registry[key]["ExampleUpdater"]; d.State != link.Good || !d.Undo || len(v.Data) != 12 || v.Data[0] != 3 {
		t.Error(d, v)
	}
	if !has(d.Check.Lines, "ExampleUpdater (updater.exe), switched off") {
		t.Error(d.Check)
	}
	if _, err := r.v.Plan("autostart", off); err == nil {
		t.Error("switched off twice")
	}
	if d := r.fix(t, "undo", map[string]string{"record": "1"}); d.State != link.Good {
		t.Error(d)
	}
	if _, there := r.c.Registry[key]["ExampleUpdater"]; there {
		t.Error("not as before")
	}
	// Also what somebody switched off long ago can be switched on
	r.look(t, "autostart")
	if d := r.fix(t, "autostart", map[string]string{"entry": id("OldTool"), "switch": "on"}); d.State != link.Good {
		t.Error(d)
	}
	if _, err := r.v.Plan("autostart", map[string]string{"entry": id("SecurityHealth"), "switch": "off"}); err == nil {
		t.Error("the protection was switched off")
	}
	// The same name in a place where every program can write proves nothing
	own := `HKU\` + r.c.Person + run
	r.c.Registry[own]["SecurityHealth "] = text(`C:\Users\x\bad.exe`)
	r.c.Registry[own]["Liar"] = text(`C:\Users\x\bad.exe "C:\Program Files\Scanner\scan.exe"`)
	r.c.Registry[own]["Climber"] = text(`"C:\Program Files\Scanner\..\..\Users\x\bad.exe"`)
	r.c.Registry[own]["Crooked"] = text(`"C:\Program Files\Scanner\/../../Users/x/bad.exe"`)
	r.c.Registry[own]["OtherHalf"] = text(`"C:\Program Files (x86)\Second\tray.exe"`)
	r.c.Registry[own]["RealScanner"] = text(`"C:\Program Files\Scanner\tray.exe" -min`)
	r.c.WMI["AntiVirusProduct"] = []row{{"displayName": "Scanner", "pathToSignedProductExe": `C:\Program Files\Scanner\scan.exe`}, {"displayName": "Second", "pathToSignedProductExe": `%ProgramFiles(x86)%\Second\x.exe`}}
	for name, want := range map[string]bool{"Crooked": true, "OtherHalf": false, "SecurityHealth (bad": true, "Liar": true, "Climber": true, "RealScanner": false} {
		if _, err := r.v.Plan("autostart", map[string]string{"entry": id(name), "switch": "off"}); (err == nil) != want {
			t.Error(name, err)
		}
	}
	// What Windows refuses is said without the name of the person
	r.c.Registry[own]["annae scan"] = text(`"C:\Program Files\Scanner\tray.exe"`)
	if _, err := r.v.Plan("autostart", map[string]string{"entry": id("[name] scan"), "switch": "off"}); err == nil || strings.Contains(err.Error(), "annae") || !strings.Contains(err.Error(), "[name] scan") {
		t.Error("a name in an error:", err)
	}
	delete(r.c.Registry[own], "annae scan")
	// Whether it is on is not read from its name
	r.c.Registry[own]["Trick, switched off"], r.c.Registry[key]["ExampleUpdater"] = text("x"), value{3, []byte{3, 0, 0, 0}}
	offs := map[string]bool{}
	for _, i := range r.look(t, "autostart").Items {
		offs[i.Text] = i.Off
	}
	if off, there := offs["Trick, switched off (x)"]; off || !there || !offs["ExampleUpdater (updater.exe), switched off"] {
		t.Error(offs)
	}
	// A note that could not be written back stays as it is
	r.c.Registry[key]["ExampleUpdater"] = text("xyz")
	if d := r.fix(t, "autostart", off); d.State != link.Bad || r.c.Registry[key]["ExampleUpdater"].text() != "xyz" {
		t.Error(d)
	}
	chat := id("Chat")
	for _, none := range []func(){func() { r.c.WMI["AntiVirusProduct"] = []row{} },
		func() {
			r.c.WMI["AntiVirusProduct"] = []row{{"displayName": "A", "pathToSignedProductExe": `C:\Program Files\A\a.exe`}, {"displayName": "B"}}
		},
		func() {
			r.c.WMI["AntiVirusProduct"] = []row{{"displayName": "B", "pathToSignedProductExe": "scan.exe"}}
		}, func() { delete(r.c.WMI, "AntiVirusProduct") }} {
		none()
		if _, err := r.v.Plan("autostart", map[string]string{"entry": chat, "switch": "off"}); err == nil || !strings.Contains(err.Error(), "protect") {
			t.Error("switched off without knowing what protects this computer", err)
		}
	}
	for _, with := range []map[string]string{nil, {"entry": "..\\x", "switch": "off"}, {"entry": off["entry"], "switch": "delete"}, {"entry": off["entry"]}, {"entry": off["entry"], "switch": "off", "more": "x"}} {
		if _, err := r.v.Plan("autostart", with); err == nil {
			t.Errorf("%v was taken", with)
		}
	}
}

// Only an update of Windows itself counts as the last one, not the daily lists of
// viruses. And a log that was read in part is never called good.
func TestNotGood(t *testing.T) {
	r := begin(t, "healthy.json")
	if f := r.look(t, "updates"); f.State != link.Good {
		t.Fatal(f)
	}
	for i := range r.c.History {
		r.c.History[i].When = r.c.Now.AddDate(-1, 0, 0)
	}
	r.c.History = append(r.c.History, update{ID: "d", Title: "Sicherheitsinformationsupdate - KB2267602 (Version 1.1)", When: r.c.Now.Add(-time.Hour), Result: 2})
	if f := r.look(t, "updates"); f.State != link.Careful || !has(f.Lines, "The last update of Windows was") {
		t.Error("a year without updates:", f)
	}
	r.c.History = r.c.History[len(r.c.History)-1:]
	if f := r.look(t, "updates"); f.State != link.Careful || !has(f.Lines, "no update of Windows itself") {
		t.Error(f)
	}
	for title, want := range map[string]bool{
		"2026-12 Security Update (KB5099999) (26200.7462)":                                                        true,
		"2026-12 Mise à jour cumulative pour Windows 11 (KB5099999)":                                              true,
		"2026-12 x64 ベース システム用 Windows 11 Version 25H2 の累積更新プログラム (KB5099999)":                                    true,
		"Security Update (KB5034123) (26100.4747)":                                                                true,
		"Funktionsupdate für Windows 10, Version 22H2":                                                            true,
		"2026-12 Cumulative Update for .NET Framework 3.5 and 4.8.1 for Windows 11, version 25H2 (KB5099998)":     false,
		"Example Driver Update (123.331.1.0)":                                                                     false,
		"Security Update for Microsoft Office 2016 (KB5002700) 64-Bit Edition":                                    false,
		"9NBLGGH4R32N-Example.App":                                                                                false,
		"Windows Malicious Software Removal Tool x64 - v5.130 (KB890830)":                                         false,
		"Security Intelligence Update for Microsoft Defender Antivirus - KB2267602 (Version 1.421.1.0) - Current": false,
	} {
		r.c.History = []update{{ID: "x", Title: title, When: r.c.Now.Add(-time.Hour), Result: 2}}
		if f := r.look(t, "updates"); (f.State == link.Good) != want {
			t.Error(title, f)
		}
	}
	if f := r.look(t, "errors"); f.State != link.Good {
		t.Fatal(f)
	}
	maps.DeleteFunc(r.c.Run, func(k string, _ output) bool { return strings.Contains(k, "wevtutil") })
	r.c.Run["wevtutil qe Application"] = output{}
	const small = "<Event><System><Provider Name='Example'/><EventID>1</EventID><Level>2</Level><TimeCreated SystemTime='2026-12-27T19:12:01Z'/></System></Event>\n"
	disk := strings.NewReplacer("Example", "disk", ">1<", ">7<").Replace(small)
	for _, x := range []struct{ log, state string }{
		{small, link.Good},
		{strings.Repeat(small, maxEvents), link.Unknown},
		{"<Event><broken" + small, link.Unknown},
		{strings.Replace(small, "</Event>", "<EventData><Data>a\x01b&#x1;</Data></EventData></Event>", 1) + disk, link.Bad},
		{"<Event><System><EventID>x</EventID></System></Event>" + disk, link.Bad},
	} {
		r.c.Run["wevtutil qe System"] = output{Text: x.log}
		if f := r.look(t, "errors"); f.State != x.state || has(f.Lines, "No serious error") != (x.state == link.Good) {
			t.Errorf("%.90q: %v", x.log, f)
		}
	}
	r.c.Run["wevtutil qe System"], r.c.Run["wevtutil qe Application"] = output{}, output{Code: 5}
	if f := r.look(t, "errors"); f.State != link.Unknown {
		t.Error("one of the two logs cannot be read:", f)
	}
}

// An update of Windows is found behind hundreds of lists of viruses, and the
// search for it has an end
func TestReadBack(t *testing.T) {
	for _, x := range []struct{ total, at, read int }{{0, -1, 0}, {5, 4, 5}, {150, -1, 150}, {900, 10, 200}, {900, 450, 600}, {450, 449, 450}, {99999, -1, piece * mostPieces}} {
		all, err := readBack(x.total, func(from, n int) (some []update, err error) {
			for i := from; i < from+n; i++ {
				some = append(some, update{ID: fmt.Sprint(i), Title: map[bool]string{true: "Security Update (KB5034123) (26100.4747)"}[i == x.at], Result: 2})
			}
			return
		})
		if err != nil || len(all) != x.read || x.read > 0 && all[x.read-1].ID != fmt.Sprint(x.read-1) {
			t.Error(x, len(all), err)
		}
	}
	if all, err := readBack(900, func(from, n int) ([]update, error) { return make([]update, 3), errors.New("x") }); err == nil || len(all) != 3 {
		t.Error("an error is lost", len(all), err)
	}
}

// A setting that could not be written back is not touched
func TestPointStrange(t *testing.T) {
	r := begin(t, "sick.json")
	const key, name = `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore`, "SystemRestorePointCreationFrequency"
	r.c.Registry[key][name] = text("1440")
	if d := r.fix(t, "point", nil); d.State != link.Bad || r.c.Registry[key][name].text() != "1440" || slices.ContainsFunc(r.c.did, func(s string) bool { return strings.HasPrefix(s, "set ") }) {
		t.Error(d, r.c.did)
	}
}

func TestUpdate(t *testing.T) {
	r := begin(t, "sick.json")
	with := map[string]string{"update": "11111111-aaaa"}
	if _, err := r.v.Plan("update", with); err == nil {
		t.Error("an update that no look has found")
	}
	r.look(t, "updates")
	d := r.fix(t, "update", with)
	if d.State != link.Good || !d.Restart || len(r.c.WMI["SystemRestore"]) != 1 || has(d.Check.Lines, "Failed") {
		t.Error(d)
	}
	r = begin(t, "sick.json")
	r.look(t, "updates")
	r.c.Offered[0].Terms = true
	if _, err := r.v.Plan("update", with); err == nil || !strings.Contains(err.Error(), "terms") {
		t.Error("terms were accepted for the owner", err)
	}
}

// Only a plan and a yes change anything, and each yes counts once
func TestYes(t *testing.T) {
	r := begin(t, "sick.json")
	p, err := r.v.Plan("network", nil)
	if err != nil || len(r.c.did) > 0 {
		t.Fatal(err, r.c.did)
	}
	if _, err := p.Yes(nil); err != nil {
		t.Fatal(err)
	}
	n := len(r.c.did)
	if _, err := p.Yes(nil); err == nil || len(r.c.did) != n {
		t.Error("one yes counted twice")
	}
	p, _ = r.v.Plan("network", nil)
	r.c.Now = r.c.Now.Add(planTime + time.Second)
	if _, err := p.Yes(nil); err == nil {
		t.Error("a yes to an old plan counted")
	}
	p.ID = "made up"
	if _, err := p.Yes(nil); err == nil {
		t.Error("a yes to no plan counted")
	}
}

// The cable is pulled out during a repair: it is finished, then the helper ends.
func TestPulledOut(t *testing.T) {
	r := begin(t, "sick.json")
	file(t, filepath.Join(r.c.Folders["print jobs"], "00002.SHD"), "x", time.Hour, r.c.Now)
	r.fix(t, "print", nil)
	p, err := r.v.Plan("network", nil)
	if err != nil {
		t.Fatal(err)
	}
	r.c.slow = func() { r.cable.Close(); time.Sleep(300 * time.Millisecond) }
	if _, err := p.Yes(nil); err == nil {
		t.Error("an answer without a cable")
	}
	select {
	case <-r.ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the helper does not end")
	}
	if last := r.c.did[len(r.c.did)-1]; !strings.Contains(last, "RenewDHCPLease") {
		t.Errorf("the repair was left in the middle: %v", r.c.did)
	}
	if left, _ := filepath.Glob(filepath.Join(r.c.Folders["spool"], "bytesos-*")); len(left) > 0 {
		t.Errorf("something stays: %v", left)
	}
}

func TestStop(t *testing.T) {
	r := begin(t, "sick.json")
	p, err := r.v.Plan("scan", map[string]string{"how": "full"})
	if err != nil {
		t.Fatal(err)
	}
	first := true
	r.c.slow = func() {
		if first {
			first = false
			r.v.Stop()
			time.Sleep(200 * time.Millisecond)
		}
	}
	if d, err := p.Yes(nil); err != nil || d.State != link.Bad || !has(d.Lines, "broken off") {
		t.Error(d, err)
	}
	if d := r.h.done[0]; d.Check != nil {
		t.Error("a look that was broken off counts as a finding", d.Check)
	}
	if !slices.Contains(r.c.did, "run MpCmdRun -Scan -Cancel") {
		t.Error("Defender goes on", r.c.did)
	}
}

// A look or a repair that does not exist, or that a model made up
func TestNotOnTheList(t *testing.T) {
	r := begin(t, "sick.json")
	r.v.Actions = append(r.v.Actions, link.Action{Name: "format", Fix: true}, link.Action{Name: "passwords"})
	if _, err := r.v.Plan("format", nil); err == nil || !strings.Contains(err.Error(), "no such") {
		t.Error(err)
	}
	if _, err := r.v.Look("passwords"); err == nil || !strings.Contains(err.Error(), "no such") {
		t.Error(err)
	}
}

func TestReport(t *testing.T) {
	r := begin(t, "sick.json")
	r.look(t, "space")
	d := r.fix(t, "report", nil)
	files, _ := filepath.Glob(filepath.Join(r.c.Folders["desktop"], "BytesOS report *.txt"))
	if d.State != link.Good || len(files) != 1 {
		t.Fatal(d, files)
	}
	b, _ := os.ReadFile(files[0])
	if !strings.Contains(string(b), "Nothing on this computer was changed") || !strings.Contains(string(b), "3.0 GB free") {
		t.Errorf("%s", b)
	}
	if d := r.fix(t, "undo", map[string]string{"record": "1"}); d.State != link.Good {
		t.Error(d)
	}
	// Whoever owns the desktop makes it a way to somewhere else, before and after
	desk, other := r.c.Folders["desktop"], t.TempDir()
	aside := func() {
		if err := errors.Join(os.Rename(desk, desk+" 2"), os.Symlink(other, desk)); err != nil {
			t.Fatal(err)
		}
	}
	p, err := r.v.Plan("report", nil)
	if err != nil {
		t.Fatal(err)
	}
	aside()
	if d, err := p.Yes(nil); err != nil || d.State != link.Bad || len(filesIn(other)) != 0 {
		t.Error("the report went to another place", d, err, filesIn(other))
	}
	os.Remove(desk)
	os.Rename(desk+" 2", desk)
	d = r.fix(t, "report", nil)
	name := filesIn(desk)[0]
	os.WriteFile(filepath.Join(other, name), []byte("of somebody else"), 0o600)
	aside()
	if d := r.fix(t, "undo", map[string]string{"record": fmt.Sprint(d.Record)}); d.State != link.Bad || len(filesIn(other)) != 1 {
		t.Error("a file in another place was deleted", d, filesIn(other))
	}
	os.Remove(desk)
	os.Rename(desk+" 2", desk)
	os.Remove(filepath.Join(desk, name))
	r.c.stub = true
	r.fix(t, "print", nil)
	if s := r.v.Report(); strings.Contains(s, "Nothing on this computer was changed") || !strings.Contains(s, "What did not work") {
		t.Error("a repair that failed may have changed something", s)
	}
	if _, err := os.Stat(files[0]); err == nil {
		t.Error("the report is still there")
	}
}
