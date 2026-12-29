package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"time"

	"bytesos/ai"
	wire "bytesos/cable"
	"bytesos/door"
	"bytesos/programs/keep"
	"bytesos/wifi"
)

// What a person sets up at the computer's own screen, without another computer.
// The start screen only says that somebody wants to. All questions are asked here,
// on the page of text, and no other program runs on the screen meanwhile.

const (
	patience  = 5 * time.Minute       // for one answer
	untilSeen = 1000 * 24 * time.Hour // for what somebody must have read, who may come back only tomorrow
)

// setUp does one of these jobs: i puts BytesOS on a disk, h lets a home in, w joins
// a Wi-Fi, k chooses a stronger AI, s asks it something, c looks at the Windows on
// a disk, f saves its files onto a USB drive, b sets when it starts by itself, and m
// makes a small program.
func (h *hardware) setUp(what byte, f *face, d *doorway) {
	if !h.setting.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer h.setting.Store(false)
		defer f.keep()()
		defer func() { // whatever is on a drive or in the air must not stop the first program
			if r := recover(); r != nil {
				note("setting up: %v\n%s", r, debug.Stack())
				f.ask(sheet("That did not work", "Something here is broken. The log has more about it.", "Press Enter to go on."), patience, nil)
			}
		}()
		var err error
		switch what {
		case 'i':
			err = h.installHere(f, d)
		case 'h':
			err = h.letIn(f, d)
		case 'w':
			err = h.joinHere(f, d.air)
		case 'k':
			err = h.strongHere(f, h.far, h.way)
		case 's':
			first := ""
			if q := f.asked.Swap(nil); q != nil && time.Since(q.at) < 10*time.Second {
				first = q.question
			}
			err = h.askHere(f, h.far, h.way, *h.facts.Load()+*h.found.Load(), first)
		case 'c':
			err = h.checkHere(f)
		case 'f':
			err = h.saveHere(f)
		case 'b':
			err = riseHere(f, "/sys")
		case 'n':
			err = h.startOther(f)
		case 'm':
			err = h.makeHere(f, h.far, h.way)
		}
		if err != nil {
			note("setting up: %v", err)
			most := patience
			if what == 'f' {
				most = untilSeen
			}
			f.ask(sheet("That did not work", sentence(keep.ReadHere(err).Error()), "Press Enter to go on."), most, nil) // the log gets less
		}
	}()
}

// installHere puts the system of the stick or the phone on a disk of this computer
func (h *hardware) installHere(f *face, d *doorway) error {
	all, _ := disks("/")
	fits, again := fitting(all, func(n string) bool { return built("/sys", n) }), false
	if len(fits) == 0 {
		return errors.New("there is no disk in this computer that BytesOS could go on")
	}
	far := startedOver(overCable)
	if far && startWord(text("/proc/cmdline"), wire.From) == "" {
		f.ask(homeInstalls(fits), patience, nil)
		return nil
	}
	for i, disk := range fits {
		if isOwn("/dev/" + disk.Name) { // it can only go there again
			fits[i].Contents = "BytesOS"
			fits = fits[i : i+1]
			again = true
			break
		}
	}
	for i, disk := range fits {
		fits[i].End = endOf(filepath.Join("/sys/block", disk.Name, "device"))
	}
	to := fits[0]
	if len(fits) > 1 {
		n, ok := chosen(f.ask(whichDisk(fits), patience, nil), len(fits))
		if !ok {
			return nil
		}
		to = fits[n]
	}
	was := ""
	if again {
		if _, own, err := h.own(); err == nil {
			t, _ := tagOf(to.Name, own)
			was = t.Name
		}
	}
	name := f.ask(whatName(was), patience, nil)
	if name == escape {
		return nil
	} else if name = aLabel(name); name == "" {
		name = was
	}
	if !isYes(f.ask(maySheet(to, again), patience, nil), "erase") {
		return nil
	}
	var image []byte
	var err error
	if far {
		_, err = waiting(f, "the system", "I fetch the system from the computer that has started this one.", func(ctx context.Context) (_ string, err error) {
			image, err = fetched(ctx)
			return "", err
		})
		if errors.Is(err, context.Canceled) {
			return nil
		}
	} else {
		end := f.hold(sheet("One moment", "I read the system from the drive that this computer was started from."))
		image, err = h.ownDrive()
		end()
	}
	if err != nil {
		return fmt.Errorf("%w. Nothing was changed", err)
	}
	if err := d.settleHere(image, to.Name, to.ID, name, h.guestNow()); err != nil {
		return err
	}
	// The system is on the disk. Without its AI it works as well, so that is no fault of it
	if mb, _ := carriesAI(text("/proc/cmdline")); mb > 0 {
		if _, err := ai.Memory(mb, h.memoryMB); err != nil {
			return nil // it could not run here
		}
		if _, err := ai.Version(text("/proc/cpuinfo")); err != nil {
			return nil
		}
		end := f.hold(sheet("One moment", "BytesOS is on the disk. Now its AI goes there as well. That can take some minutes."))
		err := h.keepAI(f)
		if end(); err != nil {
			f.ask(sheet("BytesOS is on the disk", "Only its AI is not: "+err.Error()+".", "Press Enter to go on."), patience, nil)
		}
	}
	return nil
}

const joining = 90 * time.Second

// joinHere lets somebody choose a Wi-Fi. It counts when it works. If it does not,
// the computer goes back to the one that it had.
func (h *hardware) joinHere(f *face, a *air) error {
	card := ""
	for _, c := range cards("/sys") {
		if c.Kind == "Wi-Fi" && c.Name != "" {
			card = c.Name
		}
	}
	if card == "" {
		return errors.New("there is no Wi-Fi card that I have a driver for")
	}
	end := f.hold(sheet("One moment", "I listen which networks are here."))
	all, err := around(card)
	end()
	if err != nil {
		return err
	}
	fits, others := sorted(all)
	name := f.ask(whichWifi(fits, others), patience, nil)
	if name == escape || name == "" {
		return nil
	}
	if n, ok := chosen(name, len(fits)); ok {
		name = fits[n]
	}
	n := network{Name: name}
	for why := ""; n.Key == ""; {
		s := f.ask(whichPassword(name, why), patience, nil)
		if s == escape || s == "" {
			return nil
		}
		key, err := wifi.Key(s, name)
		if err != nil {
			why = capital(err.Error()) + "."
			continue
		}
		n.Key = hex.EncodeToString(key)
	}
	if err := n.check(); err != nil {
		return err
	}
	a.try(n, time.Now().Add(joining))
	end = f.hold(sheet("One moment", "I join the Wi-Fi. That can take a minute."))
	for {
		joined, over, why := a.tried(n)
		if over {
			end()
			return errors.New(why)
		}
		if joined {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	end()
	stays, err := h.keepAir(a, n)
	if err != nil {
		a.stop()
		return err
	}
	h.again()
	how := "It will do so by itself at every start."
	if !stays {
		how = "It stays there until it is switched off. If you put BytesOS on its disk before that, the disk takes the Wi-Fi along."
	}
	f.ask(sheet("It is in the Wi-Fi", "This computer has joined "+shown(name)+". "+how, "Press Enter to go on."), patience, nil)
	return nil
}

// keepAir writes it to the disk of an installation, when this start is one of it.
// Else a system runs that came from a stick, and the disk may belong to others.
func (h *hardware) keepAir(a *air, n network) (stays bool, err error) {
	_, own, err := ownHome("/sys", "/dev")
	if err != nil {
		return false, err
	}
	made := h.made.Load()
	if own.Key == "" || h.led.Load() && (made == nil || *made != own.Key) {
		a.forNow(n)
		return false, nil
	}
	_, err = h.join(a, n, true, func(o Own) bool { return o.Key == own.Key })
	return true, err
}

// settleHere does what settle does, for a person at this computer. Without a home
// nobody else can reach it until somebody lets one in.
func (d *doorway) settleHere(image []byte, disk, id, name string, home ed25519.PublicKey) error {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if !d.busy.TryLock() {
		return errors.New("home is sending something for a disk just now. Try it again when that is done")
	}
	defer d.busy.Unlock()
	own := Own{Key: base64.RawURLEncoding.EncodeToString(key.Seed())}
	is := tag{}
	if d.tag != nil {
		is = d.tag("")
	}
	is.Name = name // the one that was typed here
	if home != nil {
		own.Home = door.Name(home)
	}
	return d.putOn(disk, id, image, own, is, true)
}
