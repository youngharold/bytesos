package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"
	"time"

	"bytesos/windows"
)

// The first program does not read what others have written on a disk, except for its
// first bytes. Another helper does that. It gets the open disk, for reading only, sees
// nothing else, and can speak to nobody but the first program.

const (
	onDisk   = "on-disk"
	diskUser = 60203
	diskRoom = "/run/disk"
)

var diskHelper = helper{mode: onDisk, room: diskRoom, user: diskUser, group: "disk", share: "100000 100000"}

type found struct {
	Report windows.Report
	None   bool          // no Windows there, only a part of a disk that a Windows has made
	Starts bool          // the files are there with which a computer starts Windows
	Fixed  bool          // and the one that it finds without a line in its list
	Mark   *windows.Mark // where it notes that it has to check its disk, when there is a reason
	Error  string
}

// places are the parts of the disks of this computer
type places struct {
	windows []string // a Windows has made them, and they can be read
	broken  []string // those of them that have lost their first sector
	locked  bool     // there are others that it has encrypted
	strange bool     // and others that may hold a Windows without my knowing
	raid    bool     // a disk belongs together with others, and one alone says only half of it
	dead    []string // these cannot be read, in words
	other   []string // these hold something that nobody here looks into, in words
}

// placesOf looks at the first bytes of each. Drives on USB belong to somebody else.
func placesOf(sys, dev string) (all places) {
	disks, _ := os.ReadDir(filepath.Join(sys, "block"))
	for _, e := range disks {
		n := e.Name()
		if !isDisk(sys, n) || onUSB(sys, n) {
			continue
		}
		parts, _ := filepath.Glob(filepath.Join(sys, "block", n, n+"*"))
		if len(parts) == 0 {
			parts = []string{n}
		}
		if joinedDisk(sys, dev, n) {
			all.raid = true
		}
		var none map[int64]bool
		for _, p := range parts {
			p = filepath.Base(p)
			size := int64(number(sys, "class/block", p, "size")) * 512
			is := fmt.Sprintf("Part %s of a disk, %s", p, windows.Amount(size))
			head := make([]byte, 0x10048)
			f, err := os.Open(filepath.Join(dev, p))
			if err == nil {
				if _, err = f.ReadAt(head[:512], 0); err == nil {
					f.ReadAt(head[512:], 512) // what others have made has its name further behind
				}
				spare := (err != nil || filesystem(head) == "") && windows.HasSpare(f, size)
				f.Close()
				if spare {
					all.windows, all.broken = append(all.windows, p), append(all.broken, p)
					continue
				}
			}
			if err != nil && err != io.EOF {
				all.dead = append(all.dead, is)
				continue
			}
			if none == nil { // only now, because a dead disk takes its time for each question
				none = noFilesOn(sys, dev, n)
			}
			switch k := filesystem(head); {
			case k == "Windows":
				all.windows = append(all.windows, p)
			case k == "Windows, encrypted":
				all.locked = true
			case none[int64(number(sys, "class/block", p, "start"))], len(bytes.Trim(head, "\x00")) == 0: // nothing was ever there
			case k == "start area or FAT":
				all.strange = all.strange || size > 4<<30 // an old Windows can live there
				all.other = append(all.other, is+" (FAT)")
			case k != "":
				all.other = append(all.other, is+" ("+k+")")
			default:
				all.strange = true
				all.other = append(all.other, is)
			}
		}
	}
	return
}

func noFilesOn(sys, dev, disk string) map[int64]bool {
	b := make([]byte, tableSize)
	if f, err := os.Open(filepath.Join(dev, disk)); err == nil {
		f.ReadAt(b, 0)
		f.Close()
	}
	return noFiles(b, number(sys, "block", disk, "queue/logical_block_size"))
}

// parts asks the same, but does not wait for a dying disk any longer than somebody wants
func (h *hardware) places(ctx context.Context) (all places, err error) {
	done := make(chan places, 1)
	h.looks.Add(1)
	go func() {
		defer h.looks.Add(-1)
		done <- placesOf("/sys", "/dev")
	}()
	select {
	case all = <-done:
		return all, nil
	case <-ctx.Done():
		return all, ctx.Err()
	}
}

// open does not wait for a dying disk either
func (h *hardware) open(ctx context.Context, part string) (*os.File, error) {
	type opened struct {
		f   *os.File
		err error
	}
	done := make(chan opened, 1)
	h.looks.Add(1)
	go func() {
		defer h.looks.Add(-1)
		f, err := os.Open("/dev/" + part)
		if done <- (opened{f, err}); ctx.Err() == nil {
			return
		}
		select { // nobody has taken it
		case o := <-done:
			o.f.Close()
		default:
		}
	}()
	select {
	case o := <-done:
		return o.f, o.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// alone: one at a time reads there. Whoever was before may need a moment to end.
func (h *hardware) alone() bool {
	for range 30 {
		if h.looks.CompareAndSwap(0, 1) {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

var errLocked = errors.New("BitLocker has encrypted the Windows on its disk. Only Windows itself can open it, with the password of its owner or the recovery key")

// askInside starts a helper for one part of a disk, for one question
func (h *hardware) askInside(ctx context.Context, part, what string) (r found, err error) {
	f, err := h.open(ctx, part)
	if err != nil {
		return r, err
	}
	defer f.Close()
	c, group, err := diskHelper.ready([]byte(what))
	if err != nil {
		return r, err
	}
	defer group.Close()
	c.ExtraFiles = []*os.File{f}
	out, err := c.StdoutPipe()
	if err != nil {
		return r, err
	}
	if err := c.Start(); err != nil {
		return r, err
	}
	h.looks.Add(1)
	// A dying disk can hold whoever reads from it, even after its end. So nobody here waits for that
	stop := context.AfterFunc(ctx, func() { c.Process.Kill(); out.Close() })
	defer stop()
	var a found
	err = json.NewDecoder(io.LimitReader(out, 1<<20)).Decode(&a)
	c.Process.Kill()
	go func() { // a second one has to wait for that
		defer h.looks.Add(-1)
		c.Wait()
	}()
	switch {
	case ctx.Err() != nil:
		return r, ctx.Err()
	case err != nil:
		return r, errors.New("the part that reads it has ended without an answer")
	case a.Error != "":
		return r, errors.New(plainText(a.Error))
	}
	return a, nil
}

// diskMain is the helper. The disk is its file number 3.
func diskMain() {
	var a found
	end := func(err error) {
		if err != nil {
			a.Error = err.Error()
		}
		json.NewEncoder(os.Stdout).Encode(a)
		os.Exit(0)
	}
	debug.SetMemoryLimit(90 << 20)
	order, _ := io.ReadAll(io.LimitReader(os.Stdin, 64<<10))
	if err := lockHelper(diskUser, slices.Concat(airAsks, []int{syscall.SYS_PREAD64, syscall.SYS_LSEEK, syscall.SYS_FSTAT}), nil, nil); err != nil {
		end(fmt.Errorf("it could not be locked in: %w", err))
	}
	var disks int
	first, not, _ := strings.Cut(string(order), "\n")
	if n, _ := fmt.Sscanf(first, "files %d", &disks); n == 1 {
		w := bufio.NewWriterSize(os.Stdout, 1<<20)
		if copyOut(w, disks, not) != nil || w.Flush() != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	f := os.NewFile(3, "disk")
	size, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		end(err)
	}
	if first == "starts" {
		var there []bool
		if there, err = windows.Starts(f, size, slashes(windowsFile), slashes(windowsBook), slashes(fixedFile)); err == nil {
			a.Starts, a.Fixed = there[0] && there[1], there[2]
		}
		end(err)
	}
	d, err := windows.Open(windows.Weak(f, func() {}), size)
	if err != nil {
		end(err)
	}
	if a.Report, err = windows.Look(d); errors.Is(err, windows.ErrMissing) {
		a.None, err = true, nil
	}
	if err == nil && a.Report.NeedsCheck() {
		if m, err := d.Mark(); err == nil {
			a.Mark = &m
		}
	}
	end(err)
}

// inside looks at each Windows on the disks of this computer, for whoever wants to know.
// The last text is about what could not be read.
func (h *hardware) inside(ctx context.Context) (all [][2]string, err error) {
	if !h.alone() {
		return nil, errors.New("I am still busy with that disk")
	}
	defer h.looks.Add(-1)
	const most = 2 * time.Minute // for each part of a disk
	first, stop := context.WithTimeout(ctx, most)
	defer stop()
	at, err := h.places(first)
	slow := errors.New("the disk answers so slowly that I have stopped. It may be dying: save what is important on it first")
	if err != nil && ctx.Err() == nil {
		return nil, slow
	}
	var bad error
	var broken []string // what has lost its first sector, and can be read with the spare one
	var ill []ailing
	asleep, unsure := false, len(at.dead) > 0 || at.locked || at.strange || at.raid || hidden("/sys") != ""
	defer func() { h.broken.Store(&broken); h.ill.Store(&ill) }()
	for _, p := range at.dead {
		note("%s: it cannot be read", p)
		bad = errors.New("its first bytes cannot be read, so the disk may be dying")
	}
	for _, part := range at.windows {
		one, stop := context.WithTimeout(ctx, most)
		disk := diskID(text("/sys/block", wholeOf("/sys", part), "diskseq"))
		a, err := h.askInside(one, part, "look")
		stop()
		if ctx.Err() != nil { // what is there already counts
			bad = slow
			break
		} else if err != nil {
			note("reading %s: %v", part, err)
			if bad = err; errors.Is(err, context.DeadlineExceeded) {
				bad = slow
			}
			continue
		}
		if slices.Contains(at.broken, part) && !at.raid && h.mendable(ctx, part) {
			broken = append(broken, part)
		} else if a.Mark != nil {
			ill = append(ill, ailing{part, whyCheck(a.Report), *a.Mark, a.Report.Frail, disk, len(all)})
		}
		asleep, unsure = asleep || a.Report.Asleep, unsure || a.Report.Unsure
		if r := a.Report; !a.None {
			now := time.Now()
			if b := born(); now.Before(b) { // the battery of its clock is empty
				now = b
			}
			all = append(all, [2]string{oneLine(r.Title()), plainText(strings.Join(r.Words(now), "\n"))})
		}
	}
	if no := leaveAll(asleep, unsure || bad != nil); no != "" {
		for _, s := range ill {
			note("no mark for %s: %s", s.part, no)
			all[s.at][1] += "\nIts disk needs a check that Windows could do itself. I leave it as it is. " + no
		}
		ill = nil
	}
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return nil, ctx.Err()
	case len(all) == 0 && at.locked:
		return nil, errLocked
	case len(all) == 0 && errors.Is(bad, slow):
		return nil, slow
	case len(all) == 0 && bad != nil:
		return nil, fmt.Errorf("I cannot read its Windows: %w", bad)
	case len(all) == 0:
		return nil, errors.New("there is no Windows on its disks. Only a part of a disk that a Windows has made")
	}
	last := &all[len(all)-1][1]
	if bad != nil {
		*last += "\nThere is another part of a disk that I could not read: " + plainText(bad.Error()) + "."
	}
	if at.locked {
		*last += "\nThere is another part of a disk that BitLocker has encrypted."
	}
	facts := wordsOf(all)
	h.found.Store(&facts)
	h.again()
	return all, nil
}

func wordsOf(all [][2]string) string {
	s := ""
	for _, r := range all {
		s += "The Windows on its disk: " + r[0] + "\n" + r[1] + "\n"
	}
	return s
}

// checkHere shows it to somebody at the screen
func (h *hardware) checkHere(f *face) error {
	var all [][2]string
	var forgotten []lost
	h.broken.Store(new([]string))
	h.ill.Store(new([]ailing))
	_, err := waiting(f, "its disk", "I read what its Windows has written down. Nothing on the disk is changed.", func(ctx context.Context) (string, error) {
		var err error
		all, err = h.inside(ctx)
		if err == nil || errors.Is(err, errLocked) { // the part with the start files is never encrypted
			ctx, stop := context.WithTimeout(ctx, 20*time.Second)
			defer stop()
			forgotten = h.unlisted(ctx)
		}
		return "", err
	})
	if errors.Is(err, context.Canceled) {
		return nil
	}
	broken, ill := *h.broken.Load(), *h.ill.Load()
	offers := len(broken) + len(ill) + len(forgotten)
	if err != nil && offers == 0 { // then nobody knows whether there is a Windows
		return err
	} else if err != nil {
		f.ask(sheet("What I could not read", plainText(err.Error())+".", "Press Enter to go on."), patience, nil)
	}
	for i, r := range all {
		pages := leaves(strings.ReplaceAll(r[1], "\n", "\n\n"))
		for k, p := range pages {
			last := i == len(all)-1 && k == len(pages)-1
			if f.ask(checked(r[0], p, k+1, len(pages), last && offers == 0, h.far.now().name()), patience, nil) == escape {
				return nil
			}
		}
	}
	h.mendHere(f, broken)
	h.markHere(f, ill)
	return h.relistHere(f, forgotten)
}
