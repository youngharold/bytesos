package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const (
	blkflsbuf  = 0x1261
	blkrrpart  = 0x125f
	blkgetsize = 0x80081272 // in bytes
	blkdiskseq = 0x80081280
)

type realDisk struct {
	*os.File
	wrote *bool
}

func (d realDisk) WriteAt(b []byte, at int64) (int, error) {
	*d.wrote = true
	return d.File.WriteAt(b, at)
}

func (realDisk) ReadFrom(io.Reader) (int64, error) { return 0, errors.ErrUnsupported }
func (realDisk) Write([]byte) (int, error)         { return 0, errors.ErrUnsupported }
func (realDisk) WriteString(string) (int, error)   { return 0, errors.ErrUnsupported }

func (d realDisk) Forget() error { return control(d.File, blkflsbuf, 0) }

func control(f *os.File, what, value uintptr) error {
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), what, value); e != 0 {
		return e
	}
	return nil
}

// onDisk opens this one disk for writing, for this one job. It locks itself
// again when the job is done, also when it failed.
func (h *hardware) onDisk(name, id string, do func(d disk, size int64) error) error {
	if !h.job.TryLock() { // two at once could make two disks with BytesOS
		if h.saving.Load() { // and whoever saves files may need this very disk
			return errors.New("the files on its disks are being saved. Wait until that is done")
		}
		return errors.New("a disk is being written already")
	}
	defer h.job.Unlock()
	list, _ := disks("/")
	found := false
	for _, d := range list {
		found = found || d.Name == name && d.ID == id && id != ""
	}
	if !found {
		return fmt.Errorf("%q is not the disk any more that was asked about", name)
	}
	// With two of them nobody could say whose computer it is
	for _, d := range list {
		if d.Name != name && built("/sys", d.Name) && isOwn("/dev/"+d.Name) {
			return fmt.Errorf("BytesOS is on %s already. Install it there, or take that disk out first", d.Name)
		}
	}
	if s := number("/sys/block", name, "queue/logical_block_size"); s != sector {
		return fmt.Errorf("its sectors have %d bytes, I can only do %d", s, sector)
	}
	h.opened.Store(&name)
	defer h.opened.Store(nil)
	h.redraw()
	wrote, err := h.write(name, id, do)
	if wrote {
		h.did.Store(&name)
	}
	h.opened.Store(nil)
	if f, err := os.Open("/dev/" + name); err == nil {
		control(f, blkrrpart, 0) // the kernel reads the new table
		f.Close()
	}
	h.lock()
	if err == nil && wrote {
		if err := startEntry(name); err != nil { // most computers find the disk without it
			note("%v", err)
		}
	}
	h.again()
	return err
}

// write opens one disk for one job and locks it again, whatever happens. With an
// id it must be this very disk. wrote says whether anything was written.
func (h *hardware) write(name, id string, do func(d disk, size int64) error) (wrote bool, err error) {
	h.writing.Lock()
	defer h.writing.Unlock()
	f, err := os.OpenFile("/dev/"+name, os.O_RDONLY, 0)
	if err != nil {
		return false, err
	}
	// The name may belong to another one since it was looked up. What is open here
	// stays the same
	same := func(f *os.File) error {
		var n uint64
		if err := control(f, blkdiskseq, uintptr(unsafe.Pointer(&n))); id != "" && (err != nil || diskID(strconv.FormatUint(n, 10)) != id) {
			return fmt.Errorf("%q is not the disk any more that was asked about", name)
		}
		return nil
	}
	if err := same(f); err != nil {
		f.Close()
		return false, err
	}
	defer func() {
		h.unlocked.Store(nil)
		on := int32(1)
		control(f, blkroset, uintptr(unsafe.Pointer(&on)))
		f.Close()
		h.lock()
	}()
	var size int64
	if err := control(f, blkgetsize, uintptr(unsafe.Pointer(&size))); err != nil {
		return false, err
	}
	off := int32(0)
	h.locks.Lock() // so that nobody who locks all disks does it to this one now
	h.unlocked.Store(&name)
	err = control(f, blkroset, uintptr(unsafe.Pointer(&off)))
	h.locks.Unlock()
	if err != nil {
		return false, fmt.Errorf("the disk cannot be unlocked: %w", err)
	}
	w, err := os.OpenFile("/dev/"+name, os.O_RDWR|syscall.O_EXCL, 0) // nobody else uses it
	if err != nil {
		return false, err
	}
	defer w.Close()
	if err := same(w); err != nil {
		return false, err
	}
	err = do(realDisk{w, &wrote}, size)
	return wrote, err
}

// startedOver looks for a word in the start line
func startedOver(word string) bool {
	return slices.Contains(strings.Fields(text("/proc/cmdline")), word)
}

func plugged() bool {
	if guestOf(text("/proc/cmdline")) != nil || startedOver(carried) || startedOver(overCable) {
		return true // a stick is as good as the phone, and so is the network cable
	}
	return phoneThere()
}

// phoneThere says that the phone is on the USB cable now. The command line does not know that: it
// tells what this computer has started from.
func phoneThere() bool {
	return slices.ContainsFunc(cards("/sys"), func(c Card) bool { return c.Kind == "plug" }) ||
		len(onlyDrives("/sys", "1d6b:0104", "BytesOS")) > 0 // for a picky BIOS it is only a drive at first
}

// decide runs at the start of an installed computer's first system: does a newer
// one take over? With the phone on the cable it stays, so that somebody can
// repair what is wrong.
func (h *hardware) decide() {
	if plugged() {
		return
	}
	name, own, err := h.own()
	if name == "" || err != nil {
		return
	}
	n, now := own.next()
	if now != own {
		if err := h.remember(func(Own) Own { return now }); err != nil {
			note("I stay the first system: %v", err)
			return
		}
	}
	if n == 0 {
		return
	}
	dir, err := os.MkdirTemp("/run", "place")
	if err != nil {
		return
	}
	defer os.RemoveAll(dir)
	f, err := os.Open("/dev/" + name)
	if err != nil {
		return
	}
	defer f.Close()
	keep, err := keepsAt(f)
	if err == nil {
		var kernel, system string
		if kernel, system, err = getPlace(f, keep, n, dir); err == nil {
			if err = startNext(kernel, system, strconv.Itoa(n), ""); err == nil {
				time.Sleep(15 * time.Second) // it does not come back, unless it did not work
			}
		}
	}
	note("the system in place %d does not start, I stay: %v", n, err)
}

func isOwn(dev string) bool {
	f, err := os.Open(dev)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = ownOf(f)
	return err == nil
}

// belongs says whether this computer still has the home it had when it started.
// An installation for another one counts from the next start on. Until then
// nobody changes anything there from afar, neither the old home nor the new one.
func (h *hardware) belongs(own Own) bool {
	return h.key.CompareAndSwap(nil, &own.Key) || *h.key.Load() == own.Key
}

// own finds the disk with this computer's own system
func (h *hardware) own() (name string, own Own, err error) {
	name, own, err = ownHome("/sys", "/dev")
	if err == nil && name != "" && !h.belongs(own) {
		return "", Own{}, errMoved
	}
	return
}

// mine opens this disk for writing. What it says now decides whose it is, not
// what it said a moment ago.
func (h *hardware) mine(do func(d disk, size, keep int64, own Own) error) (wrote bool, name string, err error) {
	return h.ownDisk(h.belongs, do)
}

// ownDisk does it for an installation that who says yes to
func (h *hardware) ownDisk(who func(Own) bool, do func(d disk, size, keep int64, own Own) error) (wrote bool, name string, err error) {
	name, now, err := ownHome("/sys", "/dev")
	if err != nil {
		return false, name, err
	}
	if name == "" {
		return false, name, errors.New("there is no disk here with an installed BytesOS")
	}
	if !who(now) {
		return false, name, errMoved
	}
	wrote, err = h.write(name, "", func(d disk, size int64) error {
		at, err := keepsAt(d)
		if err != nil {
			return err
		}
		own, err := getOwn(d, at)
		if err != nil {
			return err
		}
		if !who(own) {
			return errMoved
		}
		return do(d, size, at, own)
	})
	return wrote, name, err
}

// shelf opens it for the jobs
func (h *hardware) shelf(do func(d disk, size, keep int64) error) error {
	// So that the screen says it
	wrote, name, err := h.mine(func(d disk, size, keep int64, _ Own) error { h.again(); return do(d, size, keep) })
	if wrote {
		h.did.Store(&name)
	}
	h.again()
	return err
}

// shelfRead does the same, but the disk stays locked
func (h *hardware) shelfRead(do func(d io.ReaderAt, size, keep int64) error) error {
	name, _, err := h.own()
	if err != nil {
		return err
	}
	if name == "" {
		return errors.New("its disk is not there")
	}
	f, err := os.Open("/dev/" + name)
	if err != nil {
		return err
	}
	defer f.Close()
	var size int64
	if err := control(f, blkgetsize, uintptr(unsafe.Pointer(&size))); err != nil {
		return err
	}
	at, err := keepsAt(f)
	if err != nil {
		return err
	}
	if own, err := getOwn(f, at); err != nil || !h.belongs(own) {
		return cmp.Or(err, errMoved)
	}
	return do(f, size, at)
}

// join writes down in which Wi-Fi this computer should be. who says whether the
// installation on the disk belongs to the home that asks. When it works in one Wi-Fi, another one is tried first and written down when home
// has reached it there: proved.
func (h *hardware) join(a *air, n network, proved bool, who func(Own) bool) (trial bool, err error) {
	if !proved && a.risky(n) {
		if name, own, err := ownHome("/sys", "/dev"); err != nil || name == "" || !who(own) {
			return false, cmp.Or(err, errMoved)
		}
		a.try(n, time.Now().Add(longestTrial))
		return true, nil
	}
	wrote, name, err := h.ownDisk(who, func(d disk, _, at int64, own Own) error {
		if now, err := getAir(d, at, own); err != nil || now != n || n.Name == "" {
			if err := putAir(d, at, own, n); err != nil {
				return err
			}
		}
		a.put(own.Key, n)
		return nil
	})
	if wrote {
		h.did.Store(&name)
		h.again()
	}
	return false, err
}

// airOf reads which Wi-Fi an installation should be in
func airOf(disk string, own Own) (network, error) {
	f, err := os.Open("/dev/" + disk)
	if err != nil {
		return network{}, err
	}
	defer f.Close()
	at, err := keepsAt(f)
	if err != nil {
		return network{}, err
	}
	return getAir(f, at, own)
}

// tagOf reads how somebody calls this installation
func tagOf(disk string, own Own) (tag, error) {
	f, err := os.Open("/dev/" + disk)
	if err != nil {
		return tag{}, err
	}
	defer f.Close()
	at, err := keepsAt(f)
	if err != nil {
		return tag{}, err
	}
	return getTag(f, at, own)
}

// again looks at the computer once more, for the report and the screen
func (h *hardware) again() {
	select {
	case h.changed <- true:
	default:
	}
}

// remember changes what this computer keeps about itself
func (h *hardware) remember(change func(Own) Own) error { return h.rememberOf(h.belongs, change) }

func (h *hardware) rememberOf(who func(Own) bool, change func(Own) Own) error {
	_, _, err := h.ownDisk(who, func(d disk, _, at int64, own Own) error {
		return own.change(d, at, change(own))
	})
	return err
}

// obey hands this computer over, see owner.go. The doors of the ones before close within a second
func (h *hardware) obey(ctx context.Context, asker, home, phone string) error {
	defer h.again() // whatever came of it, the disk knows it best
	_, _, err := h.ownDisk(h.belongs, func(d disk, _, at int64, own Own) error {
		now, err := own.handOver(ctx, d, at, asker, home, phone)
		if err == nil {
			h.whose.set(now)
		}
		return err
	})
	return err
}

// hears what time it is at home. A computer that has BytesOS on its disk writes it down,
// but only when it is new, and nothing is written anywhere when the plug has started it.
func (h *hardware) hears(said string, stays bool) {
	a, err := ahead(said, time.Now())
	if err != nil {
		return
	}
	if old := h.ahead.Load(); old == nil || farApart(*old, a) {
		h.ahead.Store(&a)
		h.redraw()
	}
	if old := h.noted.Load(); !stays || old != nil && !farApart(*old, a) || !h.noting.CompareAndSwap(false, true) {
		return
	}
	go func() { // if the disk has something else to do now, the next word of home brings it again
		defer h.noting.Store(false)
		if h.busy() {
			return
		}
		err := h.retag(func(t *tag) { t.Clock = a.String() })
		if err == nil {
			h.noted.Store(&a)
		}
		note("the clock on the wall is %v ahead of the one in here, written down: %v", a, err)
	}()
}

// tag is what a new installation for this home takes over
func (h *hardware) tag(home string) (t tag) {
	if name, own, err := h.own(); err == nil && name != "" && own.Home == home {
		t, _ = tagOf(name, own)
	}
	t.Clock = ""
	if a := h.ahead.Load(); a != nil {
		t.Clock = a.String()
	}
	if n := int(h.turned.Load()); n > 0 && quarters() == n-1 {
		t.Turn = n
	}
	return t
}

func (h *hardware) retag(change func(*tag)) error { return h.retagOf(h.belongs, change) }

func (h *hardware) retagOf(who func(Own) bool, change func(*tag)) error {
	_, _, err := h.ownDisk(who, func(d disk, _, at int64, own Own) error {
		t, err := getTag(d, at, own)
		if err != nil {
			return err
		}
		old := t
		if change(&t); t == old {
			return nil
		}
		return putTag(d, at, own, t)
	})
	return err
}

// call gives it a name that stays
func (h *hardware) call(name string) error {
	if h.busy() {
		return errBusy
	}
	if err := h.retag(func(t *tag) { t.Name = name }); err != nil {
		return err
	}
	h.again()
	return nil
}

// keep puts a new system into the spare place. It is tried once. When home does
// not reach it, the one before comes back.
func (h *hardware) keep(kernel, system string) (place string, err error) {
	name, own, err := h.own()
	if errors.Is(err, errMoved) {
		return "", err
	}
	if name == "" || err != nil {
		return "", errors.New("BytesOS is not installed here")
	}
	n := own.spare()
	if place = placeNow(); place == strconv.Itoa(n) {
		return "", errors.New("the system that runs is not fine yet, restart it first")
	}
	if _, _, err = h.mine(func(d disk, size, at int64, _ Own) error { return putPlace(d, size, at, n, kernel, system) }); err != nil {
		return "", err
	}
	return strconv.Itoa(n), h.remember(func(o Own) Own { return o.try(n) })
}

// prove tells the first system whether the one that runs now is fine: when home
// has reached it, or, if it was fine before, after two minutes. A new one that
// nobody reaches makes room for the one before.
func (h *hardware) prove(reached <-chan bool) {
	n, err := strconv.Atoi(placeNow())
	if err != nil {
		return
	}
	name, own, err := h.own()
	for range 60 { // an old disk takes its time
		if name != "" && err == nil {
			break
		}
		time.Sleep(time.Second)
		name, own, err = h.own()
	}
	if name == "" || err != nil {
		note("this system lies on a disk that is not there: %v", err)
		return
	}
	wait := 15 * time.Minute
	if own.Fine == n {
		wait = 2 * time.Minute
	}
	for late, fine := time.After(wait), false; !fine; {
		select {
		case <-reached:
			fine = true
		case <-late:
			if fine = own.Fine == n; fine {
				continue
			} else if h.busy() { // whoever saves files here now needs this system until that is done
				late = time.After(time.Second)
				continue
			}
			note("home does not reach this new system, so the one before comes back")
			leave(syscall.LINUX_REBOOT_CMD_RESTART)
			return
		}
	}
	err = h.remember(func(o Own) Own { return o.fine(n) })
	note("the system in place %d is fine, written down: %v", n, err)
}

// placeNow says which system runs: "" the first one, a number for a place on the
// disk, "memory" for one that is gone after the next start
func placeNow() string {
	for _, w := range strings.Fields(text("/proc/cmdline")) {
		if p, ok := strings.CutPrefix(w, "plug.place="); ok {
			return p
		}
	}
	return ""
}
