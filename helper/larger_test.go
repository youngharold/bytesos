package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"bytesos/phone"
	"bytesos/phone/link"
)

// Everything that names the owner of the recorded computer
var private = []string{"anna", "examplova", "daughters", "kunterbunt", "ku7", "sn77abc123", "4c4c4544", "s-1-5-21", `c:\users`, "1000-2000"}

func clean(t *testing.T, what, text string) {
	t.Helper()
	for _, p := range private {
		if i := strings.Index(strings.ToLower(text), p); i >= 0 {
			t.Errorf("%s says %q: …%s…", what, p, text[max(0, i-60):min(len(text), i+60)])
		}
	}
}

func TestEverything(t *testing.T) {
	r := begin(t, "sick.json")
	r.old(t)
	r.fix(t, "temp", nil)
	n := 0
	b, err := r.v.Everything("Since Monday it is slow.\nWrite to me: anna@example.org", func(int, string) { n++ })
	if err != nil {
		t.Fatal(err)
	}
	if n < 10 {
		t.Error("it does not say how far it is", n)
	}
	for _, w := range []string{
		"Since Monday it is slow.\n", "[mail address]", "no orders",
		"exact: Windows version 10.0.26200.7462, 64-bit, edition CoreCountrySpecific, language number 1036",
		"exact: BIOS version 1.17 of 2025-03-11, by Example Firmware", "Secure Boot 0",
		"exact: driver NET: Example Ethernet of [name], VEN_10EC&DEV_8168, version 10.68.815.2023 of 2023-08-15",
		"exact: disk 7, level", "- 2026-12-27: Chat of [name], version 9.1 was installed or renewed.\n- 2026-12-22: Example Printer Tools, version 4.2.1 was",
		"1. temp: ", "fix scan how=quick|full = ", "fix autostart entry=ID switch=off|on", "- ID ", "Scripts are switched off", `"steps": [`,
	} {
		if !strings.Contains(b.Text, w) {
			t.Errorf("no %q", w)
		}
	}
	for _, w := range []string{"Old Example", "Hidden part", "Without a day", "Microphone", "Headset", "fix undo", `"script"`} {
		if strings.Contains(b.Text, w) {
			t.Error(w)
		}
	}
	clean(t, "the bundle", b.Text)
	t.Logf("%d bytes", len(b.Text))
	if len(b.Text) > 20000 {
		t.Error("too long", len(b.Text))
	}
	if b.Agreed("the machine at home") != b.Text {
		t.Error("what goes is not what was shown")
	}
	// A normal look stays as short as before, and nothing of it is in the report or the record
	if f := r.look(t, "system"); len(f.More) > 0 {
		t.Error(f.More)
	}
	r.v.End()
	rec := r.record(t)
	clean(t, "the record", rec)
	if !strings.Contains(rec, `"sent"`) || !strings.Contains(rec, "the machine at home") || strings.Contains(rec, "exact") {
		t.Error(rec)
	}
	if slices.ContainsFunc(r.c.did, func(s string) bool {
		return !strings.HasPrefix(s, "tell") && !strings.HasPrefix(s, "set") && !strings.HasPrefix(s, "unset")
	}) {
		t.Error("it did more than look", r.c.did)
	}
}

// old puts an old temporary file on the computer
func (r *try) old(t *testing.T) {
	file(t, filepath.Join(r.c.Folders["temp"], "old.tmp"), "old", 30*24*time.Hour, r.c.Now)
}

// record is what the phone has written down, all of it
func (r *try) record(t *testing.T) string {
	t.Helper()
	var all []string
	for _, f := range filesIn(r.records) {
		l, err := phone.ReadRecord(filepath.Join(r.records, f))
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, l...)
	}
	return strings.Join(all, "\n")
}

func (r *try) work(t *testing.T, answer string) *phone.Work {
	t.Helper()
	p, err := r.v.ReadProposal([]byte(answer), "a larger model")
	if err != nil {
		t.Fatal(err)
	}
	return r.v.Begin(p)
}

func TestSteps(t *testing.T) {
	r := begin(t, "healthy.json")
	r.c.Run["MpCmdRun"] = output{}
	w := r.work(t, `{"cause":"x","steps":[{"do":"look","name":"disks","why":"y"},{"do":"fix","name":"network"},{"do":"fix","name":"scan","with":{"how":"quick"}}]}`)
	p, err := w.Next()
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Steps) != 3 || !p.Steps[0].Look || p.Steps[1].Look || p.Steps[1].Back == "" || len(p.Steps[2].Lines) == 0 || p.Script != nil || len(r.c.did) > 0 {
		t.Fatalf("%+v %v", p.Plan, r.c.did)
	}
	if s := r.shown.String(); !strings.Contains(s, "1. ") || !strings.Contains(s, p.Steps[2].Lines[0]) {
		t.Error("the computer does not show all of it", s)
	}
	var each []string
	p.Each = func(d link.Done) { each = append(each, d.Name+" "+d.State) }
	last := -1
	d, err := p.Yes(func(n int, s string) {
		if n < last || !strings.HasPrefix(s, "Step ") {
			t.Error(n, s)
		}
		last = n
	})
	if err != nil || d.State != link.Good || !has(d.Lines, "All done: 3 steps") {
		t.Fatal(d, err)
	}
	if !slices.Equal(each, []string{"look good", "network good", "scan good"}) {
		t.Error(each)
	}
	if p, err := w.Next(); p != nil || err != nil {
		t.Error("there is more", p, err)
	}
	if s := r.v.Report(); !strings.Contains(s, "1. ") || !strings.Contains(s, "2. ") || strings.Contains(s, "3. ") {
		t.Error(s)
	}
}

func TestStepsStop(t *testing.T) {
	const three = `{"cause":"x","steps":[{"do":"fix","name":"temp"},{"do":"look","name":"disks"},{"do":"fix","name":"network"}]}`
	r := begin(t, "healthy.json")
	r.old(t)
	r.c.WMI["MSFT_PhysicalDisk"][0]["HealthStatus"] = 2.0
	w := r.work(t, three)
	p, err := w.Next()
	if err != nil {
		t.Fatal(err)
	}
	d, err := p.Yes(nil)
	if err != nil || d.State != link.Bad || !has(d.Lines, "Step 2 of 3, disks: this is not good", "The steps before it are done", "did not begin 1 step after it") {
		t.Fatal(d, err)
	}
	if slices.ContainsFunc(r.c.did, func(s string) bool { return strings.Contains(s, "ipconfig") }) {
		t.Error("it went on", r.c.did)
	}
	if _, err := w.Next(); err == nil {
		t.Error("it goes on after it did not help")
	}

	// A no ends it as well
	r = begin(t, "healthy.json")
	r.old(t)
	w = r.work(t, three)
	if p, err = w.Next(); err != nil {
		t.Fatal(err)
	}
	p.No()
	if _, err := w.Next(); err == nil || len(r.c.did) > 0 {
		t.Error("a no does not count", r.c.did)
	}

	// Stop between two steps: the one that runs is finished
	r = begin(t, "healthy.json")
	r.old(t)
	if p, err = r.work(t, `{"cause":"x","steps":[{"do":"fix","name":"network"},{"do":"fix","name":"temp"}]}`).Next(); err != nil {
		t.Fatal(err)
	}
	r.c.then = func(string) { r.v.Stop(); time.Sleep(100 * time.Millisecond) }
	d, err = p.Yes(nil)
	if err != nil || d.State != link.Bad || !has(d.Lines, "Step 2 of 2, temp: it was not begun, because you wanted to stop") || r.h.done[0].State != link.Good {
		t.Error(d, err)
	}
}

// A step after which the same look is worse than before ends the list
func TestStepsWorse(t *testing.T) {
	r := begin(t, "healthy.json")
	r.old(t)
	r.c.then = func(did string) {
		if strings.Contains(did, "flushdns") {
			r.c.Names, r.c.Web = false, "no"
		}
	}
	p, err := r.work(t, `{"cause":"x","steps":[{"do":"fix","name":"network"},{"do":"fix","name":"temp"}]}`).Next()
	if err != nil {
		t.Fatal(err)
	}
	if d, err := p.Yes(nil); err != nil || d.State != link.Bad || !has(d.Lines, "Step 1 of 2") {
		t.Error(d, err)
	}
}

func TestStepsRefused(t *testing.T) {
	r := begin(t, "healthy.json")
	for _, s := range [][]link.Step{
		nil, slices.Repeat([]link.Step{{Do: "look", Name: "disks"}}, link.MaxSteps+1),
		{{Do: "fix", Name: "undo", With: map[string]string{"record": "1"}}}, {{Do: "script", Name: "temp"}}, {{Do: "fix", Name: "format"}},
		{{Do: "look", Name: "temp"}}, {{Do: "look", Name: "disks", With: map[string]string{"a": "b"}}}, {{Do: "fix", Name: "scan"}},
		{{Do: "fix", Name: "scan", With: map[string]string{"how": "quick & calc"}}}, slices.Repeat([]link.Step{{Do: "fix", Name: "point"}}, mostPoints+1),
	} {
		if a := r.h.answer(t.Context(), t.Context(), link.Ask{Do: "steps", Steps: s}, func(int, string) {}, func(link.Answer) {}); a.Why == "" || a.Plan != nil {
			t.Errorf("%+v: %+v", s, a)
		}
	}
}

const harmless = `Get-Service -Name Spooler\nWrite-Output 'done'`

func script(text, rest string) string {
	return `{"cause":"x","steps":[{"do":"fix","name":"point"},{"do":"script","why":"z","script":{"for":"look at a service","text":"` + text + `","minutes":2` + rest + `}},{"do":"fix","name":"temp"}]}`
}

func TestScript(t *testing.T) {
	r := begin(t, "sick.json")
	r.old(t)
	r.c.Script = map[string]output{"Spooler": {Text: "Running  Spooler\r\nfor annae on DESKTOP-KU7 in C:\\Users\\annae\\letter.txt\r\nto 192.168.1.20\r\ndone\r\n"}}
	// Off: the phone does not even read one, and the helper refuses it by itself
	if _, err := r.v.ReadProposal([]byte(script(harmless, "")), "a model"); err == nil || !strings.Contains(err.Error(), "off") {
		t.Fatal(err)
	}
	s := link.Script{For: "x", By: "y", Text: "Get-Date", Minutes: 1}
	if a := r.h.answer(t.Context(), t.Context(), link.Ask{Do: "script", Script: &s}, nil, nil); a.Plan != nil || !strings.Contains(a.Why, "off") {
		t.Fatal(a)
	}
	// Only both together switch it on
	if r.v.AllowScripts(func() bool { return false }) == nil || r.asked != 0 {
		t.Fatal("the phone's no does not count")
	}
	if r.v.AllowScripts(func() bool { return true }) == nil || r.asked != 1 || r.v.Scripts() {
		t.Fatal("the computer's no does not count")
	}
	r.allows = true
	if err := r.v.AllowScripts(func() bool { return true }); err != nil || !r.v.Scripts() {
		t.Fatal(err)
	}
	w := r.work(t, script(harmless, `,"undo":"Write-Output 'back'","look":"print"`))
	p, err := w.Next()
	if err != nil || p.Script != nil || len(p.Steps) != 1 {
		t.Fatal("the script is not alone", p, err)
	}
	if d, err := p.Yes(nil); err != nil || d.State != link.Good {
		t.Fatal(d, err)
	}
	if p, err = w.Next(); err != nil || p.Script == nil || len(p.Steps) != 0 {
		t.Fatal(p, err)
	}
	if !has(p.Lines, "none of my own repairs", "a larger model has written it", "all rights of an administrator", "2 minutes") || !strings.Contains(r.shown.String(), "| Get-Service -Name Spooler\n") {
		t.Error(p.Lines, r.shown)
	}
	if slices.ContainsFunc(r.c.did, func(s string) bool { return strings.HasPrefix(s, "script") }) {
		t.Fatal("it ran before the yes")
	}
	d, err := p.Yes(nil)
	if err != nil || d.State != link.Good || !d.Undo || d.Check == nil || d.Script != p.Script.Text {
		t.Fatalf("%+v %v", d, err)
	}
	if d.Output != "Running  Spooler\nfor [name] on [name] in [place of a file]\nto [address]\ndone" {
		t.Errorf("%q", d.Output)
	}
	if i := slices.Index(r.c.did, "script Get-Service -Name Spooler\nWrite-Output 'done'"); i < 0 {
		t.Error("something else has run", r.c.did)
	}
	if left := filesIn(r.c.Folders["windows temp"]); slices.ContainsFunc(left, func(s string) bool { return strings.HasPrefix(s, keptName) }) {
		t.Error("the script stays on the computer", left)
	}
	// The same plan does not run twice, and a second tap does not end the work
	if _, err := p.Yes(nil); err == nil {
		t.Error("one yes counts twice")
	}
	p.No()
	if n, err := w.Next(); err != nil || n == nil || len(n.Steps) != 1 {
		t.Error("the rest is lost", n, err)
	} else if again, err := w.Next(); again != n || err != nil {
		t.Error("a screen that is opened again makes another plan")
	}
	// The way back is a script too, shown and with a yes of its own
	u, err := r.v.Plan("undo", map[string]string{"record": "2"})
	if err != nil || u.Script == nil || u.Script.Text != "Write-Output 'back'" {
		t.Fatal(u, err)
	}
	if d, err := u.Yes(nil); err != nil || d.State != link.Good || r.c.did[len(r.c.did)-1] != "script Write-Output 'back'" {
		t.Error(d, err, r.c.did)
	}
	if _, err := r.v.Plan("undo", map[string]string{"record": "2"}); err == nil {
		t.Error("taken back twice")
	}
	if s := r.v.Report(); !strings.Contains(s, "   | Get-Service -Name Spooler\n") || !strings.Contains(s, "   > Running  Spooler\n") {
		t.Error(s)
	}
	b, err := r.v.Everything("", nil)
	if err != nil || !strings.Contains(b.Text, "This script has run:\n> Get-Service") || !strings.Contains(b.Text, "It said:\n> Running") || !strings.Contains(b.Text, "has allowed scripts") {
		t.Error(b, err)
	}
	clean(t, "the bundle", b.Text)
	r.v.End()
	rec := r.record(t)
	clean(t, "the record", rec)
	if !strings.Contains(rec, "Get-Service -Name Spooler") || !strings.Contains(rec, "Running  Spooler") {
		t.Error(rec)
	}
}

// What a script is for stands in a line of its own, to its last letter
func TestScriptPurpose(t *testing.T) {
	r := begin(t, "sick.json")
	r.allows = true
	if err := r.v.AllowScripts(func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("a b ", link.MaxLine/4-1) + "end."
	of := func(what string) string { return strings.Replace(script(harmless, ""), "look at a service", what, 1) }
	if _, err := r.v.ReadProposal([]byte(of(long+"x")), "a model"); err == nil || !strings.Contains(err.Error(), "longer than") {
		t.Error("too long to be shown:", err)
	}
	if p, err := r.v.ReadProposal([]byte(of(long)), "a model"); err != nil || p.Steps[1].Script.For != long {
		t.Fatal(p, err)
	}
	for _, name := range []string{"script", "undo"} {
		p, err := r.h.planScript(link.Script{For: long, By: strings.Repeat("m", 40), Text: "Get-Date", Minutes: 1}, name)
		if err != nil || !slices.Contains(p.Lines, long) || has(p.Lines, "take another script back") != (name == "undo") {
			t.Error(name, p.Lines, err)
		}
		for _, l := range p.Lines {
			if len(l) > link.MaxLine {
				t.Error("this line is cut on its way:", l)
			}
		}
	}
}

func TestScriptEnds(t *testing.T) {
	r := begin(t, "healthy.json")
	r.allows = true
	if err := r.v.AllowScripts(func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	r.c.Script = map[string]output{"throw": {Text: "no", Code: 1}, "Start-Sleep": {Text: "half"}}
	one := func(text string) (*phone.Work, *phone.Plan) {
		w := r.work(t, `{"cause":"x","steps":[{"do":"script","script":{"for":"x","text":"`+text+`","minutes":1}},{"do":"fix","name":"temp"}]}`)
		p, err := w.Next()
		if err != nil {
			t.Fatal(err)
		}
		return w, p
	}
	// An error
	w, p := one("throw 'x'")
	if d, err := p.Yes(nil); err != nil || d.State != link.Bad || !has(d.Lines, "error", "code 1") || d.Output != "no" || d.Undo {
		t.Error(d, err)
	}
	if _, err := w.Next(); err == nil {
		t.Error("it goes on after an error")
	}
	// Stop on the phone
	_, p = one("Start-Sleep 900")
	go func() { time.Sleep(100 * time.Millisecond); r.v.Stop() }()
	if d, err := p.Yes(nil); err != nil || d.State != link.Bad || !has(d.Lines, "broken off") || d.Output != "half" {
		t.Error(d, err)
	}
	// The cable is pulled, or somebody presses Ctrl and C at the computer
	for i, end := range []func(*try){func(r *try) { r.cable.Close() }, func(r *try) { r.h.leaving.Store(true); (*r.h.halt.Load())() }} {
		r := begin(t, "healthy.json")
		r.allows = true
		if err := r.v.AllowScripts(func() bool { return true }); err != nil {
			t.Fatal(err)
		}
		r.c.Script = map[string]output{"Start-Sleep": {Text: "half"}}
		p, err := r.work(t, `{"cause":"x","steps":[{"do":"script","script":{"for":"x","text":"Start-Sleep 900","minutes":9}}]}`).Next()
		if err != nil {
			t.Fatal(err)
		}
		r.c.then = func(string) { go end(r) }
		go p.Yes(nil)
		select {
		case <-r.ended:
		case <-time.After(5 * time.Second):
			t.Error(i, "the script goes on")
		}
		if d := r.h.done; len(d) != 1 || !has(d[0].Lines, "broken off") || !d[0].Ran {
			t.Error(i, d)
		}
	}
	// Its time is over
	ctx, cancel := context.WithTimeout(t.Context(), time.Hour)
	defer cancel()
	s := link.Script{For: "x", Text: "Start-Sleep 900", Minutes: 0}
	if got := r.h.runScript(ctx, s, func(int, string) {}); !has(got.Lines, "not finished") || got.Output != "half" {
		t.Error(got)
	}
	// Each visit begins with scripts off
	if h := newHelper(r.c, func(string) {}); h.scripts {
		t.Error("on from the start")
	}
}

// The first script gets a restore point where that is possible, and only once
func TestScriptPoint(t *testing.T) {
	r := begin(t, "sick.json")
	r.h.scripts = true
	s := link.Script{For: "x", Text: "Get-Date", Minutes: 1}
	for i := range 3 {
		p, err := r.h.planScript(s, "script")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(p.Back, []string{"is made first", "from before the first script", "from before the first script"}[i]) {
			t.Error(i, p.Lines, p.Back)
		}
		if got := p.do(t.Context(), func(int, string) {}); got.State != link.Good {
			t.Error(got)
		}
	}
	if r.h.points != 1 {
		t.Error(r.h.points)
	}
}

// The helper checks a script itself, whatever the phone lets through
func TestScriptChecked(t *testing.T) {
	r := begin(t, "healthy.json")
	r.h.scripts = true
	for _, s := range []link.Script{
		{}, {For: "x", Minutes: 1}, {For: "x", Minutes: 1, Text: "iex $a"}, {For: "x", Minutes: 1, Text: "Get-Date", Undo: "iex $a"},
		{For: "x", Minutes: 1, Text: "Get-Date", Look: "temp"}, {For: "x", Text: "Get-Date"}, {For: "x", Minutes: 31, Text: "Get-Date"}, {Minutes: 1, Text: "Get-Date"},
	} {
		if a := r.h.answer(t.Context(), t.Context(), link.Ask{Do: "script", Script: &s}, nil, nil); a.Plan != nil || a.Why == "" {
			t.Errorf("%+v: %+v", s, a)
		}
	}
	if a := r.h.answer(t.Context(), t.Context(), link.Ask{Do: "script"}, nil, nil); a.Why == "" {
		t.Error(a)
	}
}

// The programs of the computer lie in the same place as ever: a script gets there
// only as a file in a folder that nobody else can write into
func TestScriptPlace(t *testing.T) {
	r := begin(t, "healthy.json")
	os.RemoveAll(r.c.Folders["windows temp"])
	if got := r.h.runScript(t.Context(), link.Script{For: "x", Text: "Get-Date", Minutes: 1}, func(int, string) {}); got.State != link.Bad || !has(got.Lines, "changed nothing") {
		t.Error(got)
	}
}

// A step after which nothing is better ends the list, and one that asks for a restart
func TestStepsNoBetter(t *testing.T) {
	r := begin(t, "sick.json") // its drive is too full, and stays so
	r.old(t)
	p, err := r.work(t, `{"cause":"x","steps":[{"do":"fix","name":"temp","why":"it is full"},{"do":"fix","name":"point","why":"to be safe"}]}`).Next()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Why, []string{"it is full", "to be safe"}) || !has(p.Steps[1].Lines, "no look that shows") || has(p.Steps[0].Lines, "no look") {
		t.Error(p.Why, p.Steps)
	}
	var first link.Done
	p.Each = func(d link.Done) { first = d }
	if d, err := p.Yes(nil); err != nil || !has(d.Lines, "Step 1 of 2") || first.State != link.Careful || !has(first.Lines, "not better than before: space") {
		t.Error(d, first, err)
	}
	r.look(t, "updates")
	p, err = r.work(t, `{"cause":"x","steps":[{"do":"fix","name":"point"},{"do":"fix","name":"update","with":{"update":"11111111-aaaa"}},{"do":"fix","name":"point"}]}`).Next()
	if err != nil {
		t.Fatal(err)
	}
	if d, err := p.Yes(nil); err != nil || !d.Restart && !has(d.Lines, "Step 2 of 3") || len(r.h.done) != 3 {
		t.Error(d, err, r.h.done)
	}
}

func TestStepsLate(t *testing.T) {
	defer func(old time.Duration) { lookTime = old }(lookTime)
	lookTime = 50 * time.Millisecond
	r := begin(t, "healthy.json")
	r.c.slow = func() { time.Sleep(100 * time.Millisecond) }
	p, err := r.h.planList(t.Context(), []link.Step{{Do: "look", Name: "errors"}, {Do: "fix", Name: "network"}})
	if err != nil {
		t.Fatal(err)
	}
	if d := r.h.oneByOne(t.Context(), t.Context(), p, func(int, string) {}, func(link.Done) { t.Error("a look that never came") }); !has(d.Lines, "did not answer in time") {
		t.Error(d)
	}
}

// Nothing happens after a yes when the phone is gone before it began
func TestNotBegun(t *testing.T) {
	r := begin(t, "healthy.json")
	halt, cancel := context.WithCancel(t.Context())
	cancel()
	for _, name := range []string{"network", "report"} {
		p, err := r.h.plan(t.Context(), link.Ask{Do: "plan", Name: name})
		if err != nil {
			t.Fatal(err)
		}
		if d := r.h.carryOut(t.Context(), halt, p, func(int, string) {}); d.State != link.Bad || !has(d.Lines, "not begun") {
			t.Error(d)
		}
	}
	if len(r.c.did) > 0 {
		t.Error(r.c.did)
	}
}

// Windows may complain without giving up
func TestScriptComplains(t *testing.T) {
	r := begin(t, "healthy.json")
	r.h.scripts = true
	r.c.Script = map[string]output{"Get-Date": {Text: "Access denied", Errors: true}}
	d := r.h.runScript(t.Context(), link.Script{For: "x", Text: "Get-Date", Minutes: 1}, func(int, string) {})
	if d.State != link.Careful || !has(d.Lines, "reported errors") {
		t.Error(d)
	}
}

// What a script had half done is where the way back matters most
func TestReportHalf(t *testing.T) {
	d := link.Done{Record: 1, Name: "script", State: link.Bad, Lines: []string{"broken off"}, Back: "the restore point", Script: "Get-Date", Ran: true}
	if s := link.Report(time.Now(), nil, []link.Done{d}); !strings.Contains(s, "This script has run") || !strings.Contains(s, "Way back: the restore point") {
		t.Error(s)
	}
	if d.Ran = false; strings.Contains(link.Report(time.Now(), nil, []link.Done{d}), "has run") {
		t.Error("it has not run")
	}
}

// Fuzzing found this: a line can become longer when a name in it is hidden
func TestHiddenNamesNeedRoom(t *testing.T) {
	c, err := newPretend("testdata/sick.json", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	h := newHelper(c, func(string) {})
	h.names, h.allNames = []string{"Bob"}, true
	x := action{Action: link.Action{Name: "space"}, look: func(*helper, context.Context) (f finding) {
		f.State, f.Lines = link.Good, []string{strings.Repeat("Bob ", link.MaxLine/4)}
		f.Items = []link.Item{{ID: "1", Text: strings.Repeat("Bob, ", link.MaxLine/5)}}
		return
	}}
	f := h.look(context.Background(), &x)
	for _, l := range []string{f.Lines[0], f.Items[0].Text} {
		if strings.Contains(l, "Bob") || !strings.Contains(l, "[name]") || len(l) > link.MaxLine+3 {
			t.Errorf("%d bytes: %s", len(l), l)
		}
	}
}
