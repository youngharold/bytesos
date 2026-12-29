package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"bytesos/windows"
)

// Somebody at this computer can save the files of its Windows onto a USB drive, without
// any home. One helper reads the disk, see check_linux.go. Another one writes to the
// drive: it sees nothing but the drive and what the first one gives it. Only this one
// drive is unlocked, and only until the copy is there.

const (
	onPut   = "on-put"
	putUser = 60204
	putRoom = "/run/put"
	putTo   = "/to" // in its room
)

var putHelper = helper{mode: onPut, room: putRoom, user: putUser, group: "put", share: "100000 100000"}

// target is a part of a USB drive that files can go to
type target struct {
	disk, id, part, kind string
	is                   string // for a person
}

// drivesFor looks at the USB drives. Others is what cannot be written to.
func drivesFor(sys, dev string) (all []target, others []string) {
	list, _ := os.ReadDir(filepath.Join(sys, "block"))
	for _, e := range list {
		n := e.Name()
		if !isDisk(sys, n) || !onUSB(sys, n) {
			continue
		}
		b := filepath.Join(sys, "block", n)
		size := int64(number(b, "size")) * 512
		if size == 0 { // a reader without a card
			continue
		}
		first := make([]byte, tableSize)
		if f, err := os.Open(filepath.Join(dev, n)); err == nil {
			f.ReadAt(first, 0)
			f.Close()
		}
		if _, err := partitions(first[:sector]); err == nil { // the drive that has started this computer
			continue
		}
		none := noFiles(first, number(b, "queue/logical_block_size"))
		is := strings.TrimSpace(clean(text(b, "device/vendor")) + " " + clean(text(b, "device/model")))
		is = windows.Amount(size) + " USB drive" + map[bool]string{true: ", " + is}[is != ""]
		parts, _ := filepath.Glob(filepath.Join(b, n+"*"))
		if len(parts) == 0 {
			parts = []string{n}
		}
		good, seen := []target{}, ""
		for _, p := range parts {
			p = filepath.Base(p)
			head := make([]byte, 512)
			if f, err := os.Open(filepath.Join(dev, p)); err == nil {
				f.ReadAt(head, 0)
				f.Close()
			}
			part, large := "", int64(number(sys, "class/block", p, "size"))*512
			if large < 32<<20 || none[int64(number(sys, "class/block", p, "start"))] {
				continue // a start area
			}
			if large < size/10*9 { // nobody may take a small part for the whole drive
				part = ", its part with " + windows.Amount(large)
			}
			t := target{disk: n, id: diskID(text(b, "diskseq")), part: p, is: is + part}
			switch k := filesystem(head); k {
			case "exFAT":
				t.kind = "exfat"
				good = append(good, t)
			case "start area or FAT":
				t.kind = "vfat"
				good = append(good, t)
			case "Windows":
				seen = "NTFS"
			case "":
			default:
				seen = k
			}
		}
		if all = append(all, good...); len(good) == 0 {
			others = append(others, is+map[bool]string{true: ", formatted with " + seen, false: ", not formatted in a way that I know"}[seen != ""])
		}
	}
	return
}

// usbDrives is there for the drives of other people as long as somebody wants to copy to one
func (h *hardware) usbDrives() (done func()) {
	drivers := []string{"usb_storage", "uas"}
	h.stick.Lock()
	for _, m := range drivers {
		h.load(m)
	}
	return func() {
		for _, m := range slices.Backward(drivers) {
			h.unload(m)
		}
		h.stick.Unlock()
	}
}

// lookForDrives does not wait for ever for one that is broken
func (h *hardware) lookForDrives(f *face) (all []target, others []string, err error) {
	type seen struct {
		all    []target
		others []string
	}
	c, over := make(chan seen, 1), make(chan bool)
	defer close(over)
	go func() {
		var s seen
		for i, same := 0, 0; i < 20 && same < 4; i++ { // a drive needs some seconds
			select {
			case <-over:
				return
			case <-time.After(500 * time.Millisecond):
			}
			now, more := drivesFor("/sys", "/dev")
			if len(now) > 0 && len(now) == len(s.all) {
				same++
			}
			s = seen{now, more}
		}
		c <- s
	}()
	var got *seen
	for end := time.Now().Add(time.Minute); got == nil; { // one Enter too many is no answer
		a := f.ask(sheet("One moment", "I look for USB drives. Esc goes back."), time.Until(end), func() bool {
			select {
			case s := <-c:
				got = &s
			default:
			}
			return got != nil
		})
		if got == nil && a == escape {
			return nil, nil, errNobody
		} else if got == nil && !time.Now().Before(end) {
			return nil, nil, errors.New("a USB drive does not answer. Take it out, and try another one")
		}
	}
	return got.all, got.others, nil
}

var errNobody = errors.New("nobody wants to any more")

// whichDrive lets somebody choose. ok is false when nobody wants to any more.
func (h *hardware) whichDrive(f *face) (t target, ok bool, err error) {
	for {
		all, others, err := h.lookForDrives(f)
		if err != nil {
			return t, false, err
		}
		h.lock()
		if len(all) == 0 {
			asked := time.Now()
			if a := f.ask(noDrive(others), patience, nil); a == escape || time.Since(asked) >= patience {
				return t, false, nil
			}
			continue
		}
		if len(all) == 1 {
			return all[0], isYes(f.ask(maySave(all[0].is), patience, nil), "yes"), nil
		}
		var names []string
		for _, t := range all {
			names = append(names, t.is)
		}
		n, ok := chosen(f.ask(whichTarget(names), patience, nil), len(all))
		if !ok {
			return t, false, nil
		}
		return all[n], isYes(f.ask(maySave(all[n].is), patience, nil), "yes"), nil
	}
}

// saveHere is all of it
func (h *hardware) saveHere(f *face) error {
	ready, err := h.saves()
	if err != nil {
		return err
	}
	defer ready()
	var from places
	if _, err := waiting(f, "the disk", "I look at the disks of this computer.", func(ctx context.Context) (_ string, err error) {
		from, err = h.sources(ctx)
		return "", err
	}); errors.Is(err, context.Canceled) {
		return nil
	} else if err != nil {
		return err
	}
	done := sync.OnceFunc(h.usbDrives())
	defer done()
	t, ok, err := h.whichDrive(f)
	if errors.Is(err, errNobody) || err == nil && !ok {
		return nil
	} else if err != nil {
		return err
	}
	var p progress
	err = h.onto(f, t, func() error {
		p, err = h.putThere(f, from, t, folderFor(called(makerOf("/sys/class/dmi/id"))))
		return err
	})
	note("saving the files onto a USB drive has ended: %d files, %v", p.Files, err)
	// A drive keeps some of it in its own memory until its driver goes
	end := f.hold(sheet("One moment", "The drive comes to its end. Leave it in."))
	done()
	ready()
	if end(); err != nil {
		return err
	}
	f.ask(saved(p), untilSeen, nil)
	return nil
}

// folderFor is the name of the new folder. Some makers have a / in the names of their computers.
func folderFor(computer string) string {
	if computer == "" {
		computer = "a computer"
	}
	return "Files from " + windows.Safe(strings.NewReplacer("/", "-", "\\", "-").Replace(strings.ToValidUTF8(computer[:min(len(computer), 60)], "")))
}

// onto unlocks one drive and makes it a folder of the helper that writes
func (h *hardware) onto(f *face, t target, do func() error) (err error) {
	d, err := os.Open("/dev/" + t.disk)
	if err != nil {
		return err
	}
	defer d.Close()
	var n uint64
	if err := control(d, blkdiskseq, uintptr(unsafe.Pointer(&n))); err != nil || diskID(strconv.FormatUint(n, 10)) != t.id {
		return errors.New("this is not the drive any more that you have chosen")
	}
	for _, m := range []string{"nls_cp437", "nls_iso8859_1", t.kind} {
		h.load(m)
	}
	if err := putHelper.world(); err != nil {
		return err
	}
	to := putRoom + putTo
	if err := os.Mkdir(to, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	on, off := int32(1), int32(0)
	h.locks.Lock()
	h.stickOpen.Store(&t.disk)
	err = control(d, blkroset, uintptr(unsafe.Pointer(&off)))
	h.locks.Unlock()
	defer func() {
		h.stickOpen.Store(nil)
		control(d, blkroset, uintptr(unsafe.Pointer(&on)))
		h.lock()
	}()
	if err != nil {
		return fmt.Errorf("the drive cannot be unlocked: %w", err)
	}
	how := fmt.Sprintf("uid=%d,gid=%d,fmask=0177,dmask=0077", putUser, putUser)
	if t.kind == "vfat" {
		how += ",utf8=1,codepage=437,iocharset=iso8859-1,shortname=mixed"
	}
	if err := syscall.Mount("/dev/"+t.part, to, t.kind, syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC|syscall.MS_NOATIME, how); err != nil {
		if errors.Is(err, syscall.EROFS) || errors.Is(err, syscall.EACCES) {
			return errors.New("this drive does not let anybody write to it. Some have a small switch for that")
		}
		return fmt.Errorf("I cannot open this drive: %w", err)
	}
	defer func() {
		defer f.hold(sheet("One moment", "The drive comes to its end. Leave it in."))()
		if e := syscall.Unmount(to, 0); e != nil {
			note("the drive: %v", e)
			syscall.Unmount(to, syscall.MNT_DETACH)
			if err == nil {
				err = fmt.Errorf("the drive does not come to an end: %w", e)
			}
		}
	}()
	return do()
}

func (h *hardware) putThere(f *face, from places, t target, folder string) (p progress, err error) {
	c, group, err := putHelper.ready(nil)
	if err != nil {
		return p, err
	}
	defer group.Close()
	in, out, err := os.Pipe()
	if err != nil {
		return p, err
	}
	defer out.Close()
	c.Stdin, c.Env = in, []string{"FOLDER=" + folder, "KIND=" + t.kind}
	said, err := c.StdoutPipe()
	if err != nil {
		in.Close()
		return p, err
	}
	err = c.Start()
	in.Close()
	if err != nil {
		return p, err
	}
	var now atomic.Pointer[progress]
	now.Store(&progress{})
	ended := make(chan bool)
	go func() {
		defer close(ended)
		for d := json.NewDecoder(io.LimitReader(said, 64<<20)); ; {
			var p progress
			if d.Decode(&p) != nil {
				return
			}
			now.Store(&p)
		}
	}()
	defer func() { // it may still wait for the drive, and nothing else can go on before that
		defer f.hold(sheet("One moment", "The drive still writes. Leave it in."))()
		c.Process.Kill()
		c.Wait()
	}()

	_, err = h.carry(context.Background(), f, from, out, func(int64) string { return saving(*now.Load()) })
	out.Close()
	if err == nil { // the rest is its own work, and that takes as long as the copy
		stopped := false
		for over := false; !over; {
			next := time.Now().Add(5 * time.Second)
			stopped = f.ask(saving(*now.Load()), patience, func() bool {
				select {
				case <-ended:
					over = true
				default:
				}
				return over || time.Now().After(next)
			}) == escape
			if over = over || stopped; stopped {
				err = errors.New("it was stopped")
			}
		}
	} else {
		select { // the drive may have been full, and then only this one knows why
		case <-ended:
		case <-time.After(5 * time.Second):
		}
	}
	p = *now.Load()
	switch {
	case p.Done && err == nil:
		return p, nil
	case p.Error != "" && (err == nil || errors.Is(err, syscall.EPIPE)): // it knows best why it has ended first
		err = errors.New(plainText(p.Error))
	case err == nil || errors.Is(err, syscall.EPIPE):
		err = errors.New("the part that writes to the drive has ended too early")
	}
	return p, fmt.Errorf("the copy is not complete: %w. Do not erase anything here", err)
}

// putMain is the helper that writes. It sees only the drive.
func putMain() {
	say := json.NewEncoder(os.Stdout)
	p := progress{}
	end := func(err error) {
		if p.Done = err == nil; err != nil {
			p.Error = err.Error()
			if errors.Is(err, syscall.ENOSPC) {
				p.Error = fmt.Sprintf("the drive is full. %d files are on it, and the others are not", p.Files)
			} else if errors.Is(err, syscall.EIO) || errors.Is(err, syscall.EROFS) || errors.Is(err, syscall.ENODEV) {
				p.Error = "the drive has failed, or somebody has taken it out"
			}
		}
		say.Encode(p)
		os.Exit(0)
	}
	debug.SetMemoryLimit(90 << 20)
	folder := os.Getenv("FOLDER")
	if err := lockHelper(putUser, slices.Concat(airAsks, putAsks), nil, nil); err != nil {
		end(fmt.Errorf("it could not be locked in: %w", err))
	}
	drive, err := os.OpenRoot(putTo)
	if err != nil {
		end(err)
	}
	for n := 1; ; n++ { // what is there already stays as it is
		if p.Folder = folder; n > 1 {
			p.Folder = fmt.Sprintf("%s (%d)", folder, n)
		}
		if err = drive.Mkdir(p.Folder, 0o700); err == nil {
			break
		} else if !errors.Is(err, os.ErrExist) || n > 200 {
			end(err)
		}
	}
	top, err := drive.OpenRoot(p.Folder)
	if err != nil {
		end(err)
	}
	all, err := os.Open(putTo)
	if err != nil {
		end(err)
	}
	written := func() error { // everything is on the drive itself, and no error was forgotten
		if _, _, e := syscall.Syscall(sysSyncfs, all.Fd(), 0, 0); e != 0 {
			return e
		}
		return nil
	}
	w := windows.Put{Top: top, Sums: true, Flush: written, Room: func() int64 {
		var s syscall.Statfs_t
		if err := syscall.Fstatfs(int(all.Fd()), &s); err != nil {
			return 0
		}
		return int64(s.Bavail) * int64(s.Bsize)
	}}
	if os.Getenv("KIND") == "vfat" {
		w.Most = 1<<32 - 1
	}
	w.Say = func(files int, bytes int64) {
		p.Files, p.Bytes = files, bytes
		say.Encode(p)
	}
	if err = w.Begin(); err == nil {
		err = w.From(os.Stdin)
	}
	if err == nil {
		p.Again = true
		w.Say(0, 0)
		err = written()
	}
	if err == nil {
		err = w.Check(func(f *os.File) {
			const dontNeed = 4
			syscall.Syscall6(syscall.SYS_FADVISE64, f.Fd(), 0, 0, dontNeed, 0, 0)
		})
	}
	if err == nil {
		_, err = w.Finish()
	}
	p.Files, p.Bytes, p.Whole = w.Files, w.Bytes, w.Whole()
	if err == nil {
		err = written()
	}
	end(err)
}

const sysSyncfs = 306

// putAsks is what it may ask the kernel for, besides what every helper may
var putAsks = []int{syscall.SYS_OPENAT, syscall.SYS_MKDIRAT, syscall.SYS_UNLINKAT, syscall.SYS_READLINKAT, syscall.SYS_FSTAT, syscall.SYS_NEWFSTATAT,
	syscall.SYS_UTIMENSAT, syscall.SYS_FADVISE64, syscall.SYS_FSYNC, syscall.SYS_LSEEK, syscall.SYS_FSTATFS, sysSyncfs}
