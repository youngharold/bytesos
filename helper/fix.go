package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"bytesos/phone/link"
)

// plan is what a repair would do, and the repair itself, which waits for a yes
type plan struct {
	link.Plan
	do   func(ctx context.Context, step func(int, string)) result
	look string // the look that shows afterwards whether it helped

	breakable bool   // it does no harm to stop in the middle
	compare   bool   // look before as well: it must not be worse afterwards
	point     bool   // it makes a restore point first
	list      []plan // several steps, see steps.go
}

type result struct {
	link.Done
	undo   func(ctx context.Context, step func(int, string)) result
	script *link.Script // takes a script back
}

func say(state, line string, a ...any) (r result) {
	r.State, r.Lines = state, []string{fmt.Sprintf(line, a...)}
	return
}

func good(line string, a ...any) result { return say(link.Good, line, a...) }
func part(line string, a ...any) result { return say(link.Careful, line, a...) }
func bad(line string, a ...any) result  { return say(link.Bad, line, a...) }

func (h *helper) planTemp(ctx context.Context, _ map[string]string) (p plan, err error) {
	before := h.now().Add(-tempAge)
	s := h.sweepAll(ctx, before, false)
	switch {
	case s.files == 0 && s.astray > 0:
		return p, errors.New("the folder for temporary files really leads somewhere else, so I leave it alone")
	case s.files == 0:
		return p, errors.New("there are no temporary files older than 7 days")
	}
	least := ""
	if s.more {
		least = "at least "
	}
	p.Lines = []string{fmt.Sprintf("Delete "+least+"%s that are older than 7 days, %s together. Programs made them for a short time and forgot them. Empty folders of that age go too. Files in use stay.", many(s.files, "temporary file", "temporary files"), size(s.bytes))}
	p.Back = "There is none: deleted temporary files do not come back."
	p.Minutes, p.look = 2, "space"
	p.do = func(ctx context.Context, step func(int, string)) result {
		s := h.sweepAll(ctx, before, true)
		if s.files == 0 {
			return bad("Nothing could be deleted, all of it is in use.")
		}
		r := good("%s deleted, %s are free again.", many(s.files, "file", "files"), size(s.bytes))
		if s.stay > 0 {
			r.Lines = append(r.Lines, many(s.stay, "file was in use and stays.", "files were in use and stay."))
		}
		return r
	}
	return
}

func (h *helper) planPrint(ctx context.Context, _ map[string]string) (p plan, err error) {
	if h.c.service("Spooler") == "" {
		return p, errors.New("there is no print service on this computer")
	}
	_, jobs, _ := h.printJobs()
	p.Lines = []string{"Stop the print service, take the waiting jobs out of the queue, and start it again."}
	if jobs > 0 {
		p.Lines = append(p.Lines, many(jobs, "waiting print job is", "waiting print jobs are")+" lost, for every printer. Print them again afterwards.")
	}
	p.Back = "As long as the helper runs it can put the jobs back into the queue. When it ends they are deleted."
	p.Minutes, p.look = 1, "print"
	p.do = func(ctx context.Context, step func(int, string)) result {
		dir := h.c.folder("print jobs")
		kept, err := h.keep(filepath.Dir(dir)) // on the same drive, so that moving takes no time
		if err != nil {
			return bad("There is no safe place for the waiting jobs: %v. So I changed nothing.", err)
		}
		jobs, moved, left := 0, 0, 0
		r := h.whilePrintStops(ctx, step, func() {
			var files []string
			files, jobs, _ = h.printJobs()
			moved = move(files, dir, kept)
			left = len(files) - moved
		}, func() { putBack(kept, dir) })
		if r.State == link.Bad {
			return r
		}
		r.Lines = append([]string{fmt.Sprintf("The print service runs again, %s taken out of the queue.", many(jobs, "job was", "jobs were"))}, r.Lines...)
		if left > 0 {
			r.State = link.Careful
			r.Lines[0] = fmt.Sprintf("The print service runs again, but %s could not be taken out of the queue.", many(left, "file", "files"))
		}
		if jobs == 0 {
			r.Back = "None is needed, no job was waiting."
		}
		if moved > 0 {
			r.undo = func(ctx context.Context, step func(int, string)) result {
				back := 0
				r := h.whilePrintStops(ctx, step, func() { back = putBack(kept, dir) }, func() { putBack(kept, dir) })
				switch {
				case r.State == link.Bad:
				case back < moved:
					r.State, r.Lines = link.Careful, append([]string{"Not all jobs could be put back. Newer ones may have taken their numbers."}, r.Lines...)
				default:
					r.Lines = append([]string{"The jobs are in the queue again."}, r.Lines...)
				}
				return r
			}
		}
		return r
	}
	return
}

// whilePrintStops stops the print service and what needs it, does something, and
// starts all of it again. back is for the case that this goes wrong, or that
// Windows ends the helper in the middle.
func (h *helper) whilePrintStops(ctx context.Context, step func(int, string), do, back func()) (r result) {
	also, err := h.c.needing("Spooler")
	if err != nil {
		return bad("Windows does not say what needs the print service: %v. So I changed nothing.", err)
	}
	again := func(ctx context.Context) (off []string, err error) {
		err = h.c.start(ctx, "Spooler")
		for _, s := range slices.Backward(also) { // the last one to stop was needed by the others
			if h.c.start(ctx, s) != nil {
				off = append(off, s)
			}
		}
		return
	}
	defer h.hold(func() {
		back()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		again(ctx)
	})()
	step(10, "stopping the print service")
	// A rescue must not come between the word to stop and what is noted about it.
	// It has only seconds, so it ends the waiting.
	quick, enough := context.WithCancel(ctx)
	defer enough()
	defer context.AfterFunc(h.last, enough)()
	for _, s := range append(slices.Clone(also), "Spooler") {
		var err error
		h.together(func() {
			if err = h.last.Err(); err == nil {
				err = cmp.Or(h.c.stop(quick, s), h.last.Err())
			}
			if err != nil {
				if h.last.Err() != nil { // the rescue may find nothing left to do
					back()
				}
				short, done := h.inTime(ctx)
				defer done()
				again(short)
			}
		})
		if err != nil {
			return bad("The print service does not stop: %v. Restart the computer.", err)
		}
	}
	h.together(do)
	step(60, "starting the print service")
	off, err := again(ctx)
	if err != nil {
		h.together(back)
		return bad("The print service does not start: %v. Restart the computer.", err)
	}
	r.State = link.Good
	for _, s := range off {
		r.State = link.Careful
		r.Lines = append(r.Lines, link.Clean(s, 60)+" belongs to it and did not start again. Restart the computer.")
	}
	return
}

func move(files []string, from, to string) (n int) {
	for _, f := range files {
		if os.Rename(filepath.Join(from, f), filepath.Join(to, f)) == nil {
			n++
		}
	}
	return
}

// jobNumber is what the two files of one print job have in common: 00002.SHD and
// 00002.SPL, or FP00002.SHD
func jobNumber(file string) string {
	n := strings.ToUpper(strings.TrimSuffix(file, filepath.Ext(file)))
	return strings.TrimPrefix(n, "FP")
}

// putBack leaves out jobs whose number a newer one has taken
func putBack(kept, dir string) int {
	taken := map[string]bool{}
	newer, _ := os.ReadDir(dir)
	for _, e := range newer {
		taken[jobNumber(e.Name())] = true
	}
	var files []string
	all, _ := os.ReadDir(kept)
	for _, e := range all {
		if !taken[jobNumber(e.Name())] {
			files = append(files, e.Name())
		}
	}
	return move(files, kept, dir)
}

func (h *helper) planNetwork(ctx context.Context, _ map[string]string) (p plan, err error) {
	all, err := h.cards(ctx)
	if err != nil {
		return p, errors.New("Windows does not say how its network is")
	}
	all = slices.DeleteFunc(all, func(c row) bool { return !c.yes("DHCPEnabled") })
	p.Lines = []string{"Forget all remembered names of websites, and ask the router again for an address."}
	if len(all) == 0 {
		p.Lines = []string{"Forget all remembered names of websites. The address was set by hand here, so it stays."}
	}
	p.Back = "None is needed: Windows asks for both again by itself. An address that was set by hand is not touched."
	p.Minutes, p.look = 1, "network"
	p.do = func(ctx context.Context, step func(int, string)) result {
		var r result
		r.State = link.Good
		if o, err := h.c.run(ctx, nil, "ipconfig", "/flushdns"); err != nil || o.Code != 0 {
			r.State = link.Careful
			r.Lines = append(r.Lines, "Windows did not forget the names.")
		} else {
			r.Lines = append(r.Lines, "Windows has forgotten all remembered names.")
		}
		for i, c := range all {
			step(20+60*i/len(all), "asking the router for an address")
			o, err := h.c.tell(ctx, cimv2, fmt.Sprintf("Win32_NetworkAdapterConfiguration.Index=%d", c.number("Index")), "RenewDHCPLease", nil)
			switch code := o.number("ReturnValue"); {
			case err == nil && o.has("ReturnValue") && code <= 1:
				r.Lines = append(r.Lines, c.text("Description")+" has an address from the router.")
				r.Restart = r.Restart || code == 1
			default:
				r.State = link.Careful
				r.Lines = append(r.Lines, fmt.Sprintf("%s got no answer from the router, code %d.", c.text("Description"), code))
			}
		}
		return r
	}
	return
}

// 43%, 43.0 %, and %43 as in Turkish
var percent = regexp.MustCompile(`(\d{1,3})(?:[.,]\d+)?[ \x{a0}\x{202f}]?%|%(\d{1,3})`)

// progress finds the last percentage in what a program of Windows prints. The
// words around it are in the language of the computer.
func progress(s string) int {
	m := percent.FindAllStringSubmatch(s, -1)
	if len(m) == 0 {
		return -1
	}
	n, _ := strconv.Atoi(m[len(m)-1][1] + m[len(m)-1][2]) // one of the two is empty
	if n > 100 {
		return -1
	}
	return n
}

// between turns the progress of one program into the part from a to b of all
func between(a, b int, what string, step func(int, string)) func(string) {
	last := -1
	return func(s string) {
		if n := progress(s); n > last {
			last = n
			step(a+(b-a)*n/100, what)
		}
	}
}

// protection says whether Windows makes restore points here
func (h *helper) protection() bool {
	return h.c.values(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore`)["RPSessionInterval"].number() != 0
}

func (h *helper) lastPoint(ctx context.Context) (n int64, err error) {
	r, err := h.c.ask(ctx, restore, "SELECT SequenceNumber FROM SystemRestore")
	for _, p := range r {
		n = max(n, p.number("SequenceNumber"))
	}
	return
}

// point makes a restore point. Windows says yes and makes none if there was one
// in the last 24 hours. A documented value in the registry lifts that, and it is
// put back at once. Whether there is a new one is counted afterwards.
func (h *helper) point(ctx context.Context) error {
	const key, name = `HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\SystemRestore`, "SystemRestorePointCreationFrequency"
	if !h.protection() {
		return errors.New("restore points are switched off on this computer")
	}
	if h.points >= mostPoints {
		return errTooManyPoints
	}
	before, err := h.lastPoint(ctx)
	if err != nil {
		return errors.New("Windows does not say which restore points there are")
	}
	old, was := h.c.values(key)[name]
	if was && !old.known() {
		return errors.New("Windows has a setting for restore points that I could not put back")
	}
	putBack := func() {
		if was {
			h.c.set(key, name, old)
		} else {
			h.c.unset(key, name)
		}
	}
	release := h.hold(putBack)
	h.together(func() { h.c.set(key, name, number(0)) })
	r, err := h.c.tell(ctx, restore, "SystemRestore", "CreateRestorePoint", row{
		"Description": "Before BytesOS " + h.now().Format("2006-01-02 15:04"), "RestorePointType": int64(12), "EventType": int64(100)})
	h.together(putBack)
	release()
	if err != nil {
		return errors.New("Windows could not make a restore point")
	}
	if n := r.number("ReturnValue"); n != 0 {
		return fmt.Errorf("Windows could not make a restore point, code %d", uint32(n))
	}
	if n, err := h.lastPoint(ctx); err != nil || n <= before {
		return errors.New("Windows made no restore point")
	}
	h.points++
	return nil
}

// Each new one can push an old one out
const mostPoints = 5

var errTooManyPoints = fmt.Errorf("I have made %d restore points in this visit, and that is enough. Start the helper again", mostPoints)

const (
	backByPoint = "A restore point is made first. To go back: search for \"Create a restore point\" in Windows, then \"System Restore\"."
	noPoint     = "Restore points are switched off here, so there is no way back."
)

func (h *helper) planPoint(ctx context.Context, _ map[string]string) (p plan, err error) {
	if !h.protection() {
		return p, errors.New("restore points are switched off on this computer. Its owner can switch them on: search for \"Create a restore point\"")
	}
	if h.points >= mostPoints {
		return p, errTooManyPoints
	}
	p.point = true
	p.Lines = []string{"Make a restore point, so that Windows can go back to how it is now. Photos and documents are not in it."}
	p.Back = "None is needed. Windows deletes old restore points by itself."
	p.Minutes = 3
	p.do = func(ctx context.Context, step func(int, string)) result {
		step(10, "making a restore point")
		if err := h.point(ctx); err != nil {
			return bad("%v.", err)
		}
		return good("There is a new restore point.")
	}
	return
}

// withPoint does something only when the way back that was promised is there
func (h *helper) withPoint(p *plan, do func(context.Context, func(int, string)) result) error {
	promised := h.protection()
	if promised && h.points >= mostPoints {
		return errTooManyPoints
	}
	if p.Back += " " + noPoint; promised {
		p.Back = backByPoint
	}
	p.Back, p.point = strings.TrimSpace(p.Back), promised
	p.do = func(ctx context.Context, step func(int, string)) result {
		if promised {
			step(1, "making a restore point")
			if err := h.point(ctx); err != nil {
				return bad("%v. So I changed nothing.", err)
			}
		}
		return do(ctx, step)
	}
	return nil
}

// The words of DISM, which can speak English everywhere
func storeHealth(o output) string {
	switch t := strings.ToLower(o.Text); {
	case strings.Contains(t, "no component store corruption detected"):
		return "healthy"
	case strings.Contains(t, "component store is repairable"):
		return "repairable"
	case strings.Contains(t, "component store cannot be repaired"), strings.Contains(t, "not repairable"):
		return "lost"
	}
	return ""
}

func (h *helper) planFiles(ctx context.Context, _ map[string]string) (p plan, err error) {
	o, err := h.c.run(ctx, nil, "dism", "/Online", "/English", "/Cleanup-Image", "/CheckHealth")
	if err != nil || o.Code != 0 {
		return p, fmt.Errorf("the repair program of Windows does not start, code %08x", o.Code)
	}
	switch storeHealth(o) {
	case "repairable":
		p.Lines = append(p.Lines, "Windows has already noticed damaged parts.")
	case "lost":
		return p, errors.New("Windows says that its own parts are damaged beyond repair. It has to be installed again, which can keep files and programs")
	}
	p.Lines = append(p.Lines, "Windows compares its own files with the originals of Microsoft and replaces the damaged ones. It may load them from Microsoft. Programs, photos and documents are not touched.",
		"The computer can be used meanwhile. Leave it switched on and plugged in.")
	p.Minutes = 40
	p.Back = "Only damaged files of Windows are replaced by Microsoft's originals."
	return p, h.withPoint(&p, h.repairFiles)
}

func (h *helper) repairFiles(ctx context.Context, step func(int, string)) result {
	var r result
	r.State = link.Good
	step(5, "checking the store of Windows")
	o, err := h.c.run(ctx, between(5, 60, "repairing the store of Windows", step), "dism", "/Online", "/English", "/NoRestart", "/Cleanup-Image", "/RestoreHealth")
	switch {
	case err == nil && (o.Code == 0 || o.Code == 3010):
		r.Lines = append(r.Lines, "The store of Windows is in order.")
		r.Restart = o.Code == 3010
	case o.Code == 0x800f081f || o.Code == 0x800f0906 || o.Code == 0x800f0907:
		r.State = link.Careful
		r.Lines = append(r.Lines, "The store of Windows is damaged, and the originals could not be loaded. Is there a connection to the internet?")
	default:
		r.State = link.Careful
		r.Lines = append(r.Lines, fmt.Sprintf("The store of Windows could not be repaired, code %08x.", o.Code))
	}
	begin := h.now()
	step(60, "checking the files of Windows")
	o, err = h.c.run(ctx, between(60, 99, "checking the files of Windows", step), "sfc", "/scannow")
	state, line := sfcResult(o, tail(filepath.Join(h.c.folder("windows"), "Logs", "CBS", "CBS.log"), 16<<20), begin)
	if err != nil {
		state, line = link.Careful, "The files of Windows could not be checked."
	}
	r.Lines = append(r.Lines, line)
	if worse[state] > worse[r.State] {
		r.State = state
	}
	return r
}

// The answers of sfc as Microsoft documents them, for the case that its log
// cannot be read. Other languages are shown as they are.
var sfcWords = []struct{ state, text string }{
	{link.Good, "did not find any integrity violations"},
	{link.Good, "keine Integritätsverletzungen gefunden"},
	{link.Good, "aucune violation d'intégrité"},
	{link.Good, "no encontró ninguna infracción de integridad"},
	{link.Good, "successfully repaired them"},
	{link.Good, "erfolgreich repariert"},
	{link.Good, "a pu les réparer"},
	{link.Good, "los reparó correctamente"},
	{link.Careful, "unable to fix some of them"},
	{link.Careful, "konnte einige der Dateien nicht reparieren"},
	{link.Careful, "n'a pas réussi à tous les réparer"},
	{link.Careful, "no pudo corregir algunos de ellos"},
	{link.Bad, "could not perform the requested operation"},
	{link.Bad, "konnte den angeforderten Vorgang nicht ausführen"},
	{link.Bad, "n'a pas réussi à effectuer l'opération demandée"},
	{link.Bad, "no pudo realizar la operación solicitada"},
}

// sfcResult says how the check of the files ended. sfc speaks the language of
// the computer and has no documented exit codes, but its log is always in
// English. Only lines written since the start count.
func sfcResult(o output, log string, begin time.Time) (state, line string) {
	finished, repaired, lost := false, map[string]bool{}, map[string]bool{}
	for _, l := range strings.Split(log, "\n") {
		if len(l) < 20 || !strings.Contains(l, "[SR]") {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02 15:04:05", l[:19], begin.Location())
		if err != nil || t.Before(begin.Truncate(time.Second)) {
			continue
		}
		_, text, _ := strings.Cut(l, "[SR]")
		text = strings.TrimSpace(text)
		switch {
		case strings.HasPrefix(text, "Verify complete"), strings.HasPrefix(text, "Repair complete"):
			finished = true
		case strings.HasPrefix(text, "Cannot repair member file"):
			lost[text] = true // the same file is often named twice
		case strings.HasPrefix(text, "Repairing corrupted file"), strings.HasPrefix(text, "Repaired file"):
			repaired[text] = true
		}
	}
	known, last := "", ""
	for _, l := range strings.FieldsFunc(o.Text, func(r rune) bool { return r == '\n' || r == '\r' }) {
		if l = strings.ReplaceAll(strings.TrimSpace(l), "’", "'"); l == "" {
			continue
		}
		for _, w := range sfcWords {
			if strings.Contains(l, w.text) {
				known = w.state
			}
		}
		if progress(l) < 0 {
			last = l
		}
	}
	// The log says "complete" after every hundred parts. Only at 100 percent all of them are done.
	finished = finished && known != link.Bad && progress(o.Text) == 100
	switch {
	case finished && len(lost) > 0:
		return link.Careful, fmt.Sprintf("%s of Windows could not be repaired.", many(len(lost), "file", "files"))
	case known == link.Careful: // the log may have lost its lines about it
	case finished && len(repaired) > 0:
		return link.Good, many(len(repaired), "damaged file of Windows was repaired.", "damaged files of Windows were repaired.")
	case finished:
		return link.Good, "All files of Windows are as Microsoft made them."
	}
	if known != "" {
		return known, map[string]string{link.Good: "The files of Windows are in order.", link.Careful: "Some files of Windows could not be repaired.", link.Bad: "Windows could not check its files."}[known]
	}
	return link.Unknown, "Windows says about its files: " + link.Clean(last, 160)
}

// tail reads the end of a file, which may be very large
func tail(file string, most int64) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return ""
	}
	b := make([]byte, min(i.Size(), most))
	n, _ := f.ReadAt(b, i.Size()-int64(len(b)))
	return string(b[:n])
}

func (h *helper) planScan(ctx context.Context, with map[string]string) (p plan, err error) {
	r, err := h.c.ask(ctx, defender, "SELECT AntivirusEnabled FROM MSFT_MpComputerStatus")
	if err != nil || len(r) == 0 || !r[0].yes("AntivirusEnabled") {
		return p, errors.New("Microsoft Defender is not in charge of this computer. Use the scanner that is, or switch Defender on in Windows Security")
	}
	kind, much := "1", "where bad programs usually hide"
	if p.Minutes = 15; with["how"] == "full" {
		kind, much, p.Minutes = "2", "on all drives, which can take hours", 180
	}
	p.Lines = []string{"Microsoft Defender loads its newest list of viruses and searches " + much + ". What it finds it locks away by its own rules."}
	p.Back = "In Windows Security, \"Protection history\": what was locked away by mistake can be put back there."
	p.look, p.breakable = "virus", true
	p.do = func(ctx context.Context, step func(int, string)) result {
		step(2, "loading the newest list of viruses")
		news, err := h.c.run(ctx, nil, "MpCmdRun", "-SignatureUpdate")
		step(10, "searching, this takes a while")
		// Defender would go on without us, for hours
		cancelScan := func() {
			end, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			h.c.run(end, nil, "MpCmdRun", "-Scan", "-Cancel")
		}
		defer h.hold(cancelScan)()
		o, err2 := h.c.run(ctx, between(10, 99, "searching", step), "MpCmdRun", "-Scan", "-ScanType", kind)
		var r result
		switch {
		case ctx.Err() != nil:
			cancelScan()
			return bad("The search was broken off.")
		case err2 != nil:
			return bad("The search did not start.")
		case o.Code == 0:
			r = good("The search is finished. Nothing is left that Defender could not deal with.")
		case o.Code == 2:
			r = part("The search found something that Defender could not deal with alone, or it had an error. Open Windows Security.")
		default:
			r = bad("The search ended with code %08x.", o.Code)
		}
		if err != nil || news.Code != 0 {
			r.Lines = append(r.Lines, "The newest list of viruses could not be loaded, so an older one was used.")
		}
		return r
	}
	return
}

func (h *helper) planUpdate(ctx context.Context, with map[string]string) (p plan, err error) {
	all, err := h.c.offered(ctx)
	if err != nil {
		return p, errors.New("Windows cannot ask Microsoft for updates. Is there a connection to the internet?")
	}
	i := slices.IndexFunc(all, func(u update) bool { return u.ID == with["update"] })
	if i < 0 {
		return p, errors.New("Microsoft does not offer this update any more. A newer one has probably taken its place")
	}
	u := all[i]
	switch {
	case u.Terms:
		return p, errors.New("this update has terms that its owner must read and accept. Install it in the settings of Windows")
	case u.Asks:
		return p, errors.New("this update asks something on the screen. Install it in the settings of Windows")
	}
	p.Lines = []string{fmt.Sprintf("Load and install again: %s, up to %d MB.", link.Clean(u.Title, 140), u.MB), "It comes from Microsoft. Leave the computer switched on and plugged in."}
	p.Back = "Many updates can be removed in the settings of Windows, under \"Update history\"."
	p.Minutes, p.look = 30, "updates"
	err = h.withPoint(&p, func(ctx context.Context, step func(int, string)) result {
		done, err := h.c.install(ctx, u.ID, func(s string) { step(30, s) })
		var r result
		switch {
		case err != nil:
			return bad("The update could not be installed: %v.", err)
		case done.Result == 2:
			r = good("The update is installed.")
		case done.Result == 3:
			r = part("The update is installed, with errors, %s.", done.why())
		default:
			r = bad("The update failed again, %s.", done.why())
		}
		r.Restart = done.Restart
		return r
	})
	return
}
