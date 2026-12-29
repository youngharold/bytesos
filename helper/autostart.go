package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"bytesos/phone/link"
)

// entry is one program that starts with Windows. Windows itself keeps the entry
// and only notes somewhere else that it is switched off, which is what the page
// "Startup apps" of the Task Manager does. The helper does the same, so there is
// always a way back, also without the helper.
type entry struct {
	id, name, command string
	note              string // the key where Windows notes that it is off
	on                bool
	guard             bool // belongs to the protection against viruses
	file              bool // in a Startup folder. Its name can be that of a document
}

const (
	run      = `\Software\Microsoft\Windows\CurrentVersion\Run`
	run32    = `\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Run`
	approved = `\Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved`
)

func (h *helper) entries(ctx context.Context) (all []entry, err error) {
	person := `HKU\` + h.c.person()
	guards, err := h.guards(ctx) // without an answer nothing may be switched off
	add := func(place, name, command, note string, file bool) {
		v, noted := h.c.values(note)[name]
		e := entry{name: name, command: command, note: note, file: file, on: !noted || len(v.Data) == 0 || v.Data[0]&1 == 0}
		sum := sha256.Sum256([]byte(place + "\x00" + name))
		e.id = fmt.Sprintf("%x", sum[:4])
		// Only administrators can write into the place of the computer and into the
		// folder of a scanner. Everywhere else a name proves nothing.
		started := strings.ToLower(programOf(command))
		e.guard = place == "computer" && strings.EqualFold(name, "SecurityHealth") ||
			!strings.Contains(started, `\..`) && slices.ContainsFunc(guards, func(g string) bool { return strings.HasPrefix(started, g) })
		all = append(all, e)
	}
	for _, p := range []struct{ place, key, note string }{
		{"computer", `HKLM` + run, `HKLM` + approved + `\Run`},
		{"computer 32", `HKLM` + run32, `HKLM` + approved + `\Run32`},
		{"person", person + run, person + approved + `\Run`},
	} {
		for name, v := range h.c.values(p.key) {
			if c := v.text(); name != "" && c != "" {
				add(p.place, name, c, p.note, false)
			}
		}
	}
	for _, p := range []struct{ place, folder, note string }{
		{"computer folder", "startup for all", `HKLM` + approved + `\StartupFolder`},
		{"person folder", "startup", person + approved + `\StartupFolder`},
	} {
		files, _ := os.ReadDir(h.c.folder(p.folder))
		for _, f := range files {
			if n := f.Name(); !f.IsDir() && !strings.EqualFold(n, "desktop.ini") {
				add(p.place, n, n, p.note, true)
			}
		}
	}
	slices.SortFunc(all, func(a, b entry) int {
		return strings.Compare(strings.ToLower(a.name)+a.id, strings.ToLower(b.name)+b.id)
	})
	return
}

// guards are the folders of the virus scanners that Windows knows about
func (h *helper) guards(ctx context.Context) (all []string, err error) {
	r, err := h.c.ask(ctx, center, "SELECT pathToSignedProductExe FROM AntiVirusProduct")
	if err == nil && len(r) == 0 { // Defender is on this list too, so an empty one is no answer
		err = errors.New("nothing protects this computer")
	}
	for _, p := range r {
		path := strings.ToLower(p.text("pathToSignedProductExe"))
		if strings.HasPrefix(path, "windowsdefender:") { // a part of Windows, see SecurityHealth
			continue
		}
		s := strings.ToLower(programOf(path))
		if i := strings.LastIndexByte(s, '\\'); i > 3 && !strings.HasPrefix(s, "%") {
			all = append(all, s[:i+1])
		} else if err == nil {
			err = errors.New("it is not clear where a scanner lies")
		}
	}
	return
}

var ending = regexp.MustCompile(`(?i)\.(exe|com|bat|cmd|vbs|js|ps1|scr)(\s|"|$)`)

// programOf is the program in a command, with its full place and without what
// comes behind it, "" if that is not clear
func programOf(command string) string {
	s := strings.TrimSpace(command)
	word, _, _ := strings.Cut(s, " ")
	if rest, ok := strings.CutPrefix(s, `"`); ok {
		s, _, _ = strings.Cut(rest, `"`)
	} else if !strings.ContainsAny(word, `\/"`) {
		s = word // Windows looks for it. Behind it may come the file that it opens
	} else if m := ending.FindStringIndex(s); m != nil {
		s = strings.TrimRight(s[:m[1]], " \t\"")
		if strings.Count(s, `:\`) > 1 || strings.Contains(s, `"`) {
			return "" // that was already the next word
		}
	} else {
		return ""
	}
	s = strings.ReplaceAll(s, "/", `\`)
	for name, usual := range map[string]string{"ProgramFiles": `C:\Program Files`, "ProgramFiles(x86)": `C:\Program Files (x86)`, "ProgramW6432": `C:\Program Files`,
		"ProgramData": `C:\ProgramData`, "windir": `C:\Windows`, "SystemRoot": `C:\Windows`, "SystemDrive": `C:`} {
		if mark := "%" + name + "%"; len(s) > len(mark) && strings.EqualFold(s[:len(mark)], mark) {
			s = cmp.Or(os.Getenv(name), usual) + s[len(mark):] // see surroundings
		}
	}
	return s
}

// program is the name of the program without its place. Scripts can be the owner's
// own files, and where a name ends is not always clear, so those are left out.
func (e entry) program() string {
	p := programOf(e.command)
	f := p[strings.LastIndexByte(p, '\\')+1:]
	switch strings.ToLower(filepath.Ext(f)) {
	case "", ".exe", ".com", ".scr":
	default:
		return ""
	}
	if e.file || strings.Contains(f, " ") && !strings.HasPrefix(strings.TrimSpace(e.command), `"`) {
		return ""
	}
	return f
}

// label is how the entry is called everywhere but on the phone's screen
func (e entry) label() string {
	if e.file {
		return "File " + e.id + " in the Startup folder"
	}
	return link.Clean(e.name, 50)
}

func (e entry) text() string {
	s := e.label()
	if f := e.program(); f != "" && !strings.EqualFold(f, e.name) {
		s += " (" + link.Clean(f, 40) + ")"
	}
	if !e.on {
		s += ", switched off"
	}
	return s
}

func (h *helper) lookAutostart(ctx context.Context) (f finding) {
	on := 0
	all, _ := h.entries(ctx)
	for _, e := range all {
		if e.on {
			on++
		}
		f.Items = append(f.Items, link.Item{ID: e.id, Text: e.text(), Off: !e.on})
		f.only("%s: %s", e.label(), e.command)
	}
	state := link.Good
	if on > 8 {
		state = link.Careful
		f.may("autostart")
	}
	f.say(state, "%s with Windows, %s switched off.", many(on, "program starts", "programs start"), many(len(all)-on, "more is", "more are"))
	for _, i := range f.Items[:min(len(f.Items), 15)] {
		f.say(link.Good, "%s", i.Text)
	}
	return
}

func (h *helper) planAutostart(ctx context.Context, with map[string]string) (p plan, err error) {
	on := with["switch"] == "on"
	all, unsure := h.entries(ctx)
	i := slices.IndexFunc(all, func(e entry) bool { return e.id == with["entry"] })
	if i < 0 {
		return p, fmt.Errorf("this entry is not there any more")
	}
	e := all[i]
	name := e.label()
	switch {
	case unsure != nil && !on:
		return p, fmt.Errorf("Windows does not say which programs protect it, so I switch none off")
	case e.guard && !on:
		return p, fmt.Errorf("%s belongs to the protection against viruses and stays on", name)
	case e.on == on:
		return p, fmt.Errorf("%s is already switched %s", name, with["switch"])
	}
	p.Lines = []string{fmt.Sprintf("%s does not start with Windows any more. The program itself stays, and can be started by hand.", name)}
	if on {
		p.Lines = []string{fmt.Sprintf("%s starts with Windows again.", name)}
	}
	if e.file {
		p.Screen = []string{name + ": " + e.name}
	}
	p.Back = "I can switch it back. By hand: Task Manager, page \"Startup apps\"."
	p.Minutes = 1
	p.look = "autostart"
	p.do = func(ctx context.Context, step func(int, string)) (r result) {
		old, was := h.c.values(e.note)[e.name]
		if was && !old.known() {
			return bad("Windows has noted something about %s that I could not put back. So I changed nothing.", name)
		}
		putBack := func() error {
			if was {
				return h.c.set(e.note, e.name, old)
			}
			return h.c.unset(e.note, e.name)
		}
		if err := h.c.set(e.note, e.name, switched(on, h.now())); err != nil {
			return bad("Windows did not take the change: %v.", err)
		}
		again, _ := h.entries(ctx)
		if i := slices.IndexFunc(again, func(x entry) bool { return x.id == e.id }); i < 0 || again[i].on != on {
			putBack()
			return bad("%s is still as it was.", name)
		}
		r = good("%s is switched %s. This counts from the next start of Windows.", name, with["switch"])
		r.undo = func(context.Context, func(int, string)) result {
			if err := putBack(); err != nil {
				return bad("Windows did not take the change: %v.", err)
			}
			return good("%s is as it was before.", name)
		}
		return
	}
	return
}

// switched is the note that the Task Manager writes: 2 for on, 3 for off and
// since when, in steps of 100 nanoseconds since 1601
func switched(on bool, now time.Time) value {
	b := make([]byte, 12)
	if b[0] = 2; !on {
		b[0] = 3
		binary.LittleEndian.PutUint64(b[4:], uint64(now.Unix()+11644473600)*1e7)
	}
	return value{3, b}
}

// desk opens the desktop. Whoever owns it can make it a way to somewhere else at
// any time, so this is looked at each time and not only for the plan.
func desk(dir string) (*os.Root, error) {
	if !straight(dir) {
		return nil, errAstray
	}
	root, err := os.OpenRoot(dir)
	if err == nil && !itself(root, dir) {
		root.Close()
		err = errAstray
	}
	return root, err
}

var errAstray = errors.New("the folder really leads somewhere else")

// planReport writes the report on the desk of whoever sits at the screen
func (h *helper) planReport(ctx context.Context, _ map[string]string) (p plan, err error) {
	dir := h.c.folder("desktop")
	if dir == "" {
		return p, fmt.Errorf("there is no desktop to put it on")
	}
	if len(h.done) == 0 && len(h.found) == 0 {
		return p, fmt.Errorf("there is nothing to report yet")
	}
	name := "BytesOS report " + h.now().Format("2006-01-02 15-04") + ".txt"
	p.Lines = []string{"A text file on the desktop says what was found, what was done and how to take it back: " + name}
	p.Back = "I can delete it again, and so can you."
	p.Minutes = 1
	p.do = func(context.Context, func(int, string)) result {
		root, err := desk(dir)
		if err != nil {
			return bad("The desktop cannot be opened.")
		}
		defer root.Close()
		f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return bad("The file could not be written.")
		}
		_, err = f.WriteString("\ufeff" + strings.ReplaceAll(link.Report(h.now(), h.found, h.done), "\n", "\r\n"))
		if e := f.Close(); err == nil {
			err = e
		}
		if err != nil {
			return bad("The file could not be written.")
		}
		r := good("The report is on the desktop: %s", name)
		r.undo = func(context.Context, func(int, string)) result {
			root, err := desk(dir)
			if err != nil {
				return bad("The desktop cannot be opened.")
			}
			defer root.Close()
			if root.Remove(name) != nil {
				return bad("The file could not be deleted.")
			}
			return good("The report is deleted.")
		}
		return r
	}
	return
}
