package main

import (
	"errors"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// mayBeWoken says that this computer belongs to a home that can call it
var mayBeWoken atomic.Bool

// listenOff tells every card with a cable in it to listen for its own number while this
// computer is off, and says which ones do. Whether they get power then is up to the BIOS.
func listenOff() (all []string) {
	for _, c := range cards("/sys") {
		if c.Kind != "cable" || c.Name == "" || text("/sys/class/net", c.Name, "carrier") != "1" {
			continue
		}
		if err := listenForCall(c.Name); err != nil {
			note("%s does not listen while this computer is off: %v", c.Name, err)
			continue
		}
		note("%s listens while this computer is off", c.Name)
		all = append(all, text("/sys/class/net", c.Name, "address"))
	}
	return
}

func listenForCall(card string) error {
	const (
		ethtool  = 0x8946
		get, set = 5, 6
		ownCall  = 1 << 5 // its own number, sixteen times
	)
	s, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(s)
	w := struct {
		do, can, now uint32
		_            [8]byte
	}{do: get}
	q := struct {
		name [16]byte
		data unsafe.Pointer
		_    [16]byte
	}{data: unsafe.Pointer(&w)}
	copy(q.name[:15], card)
	for {
		if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), ethtool, uintptr(unsafe.Pointer(&q))); e != 0 {
			return e
		}
		if w.can&ownCall == 0 {
			return errors.New("it cannot do that")
		}
		if w.now == ownCall || w.do == set {
			return nil
		}
		w.do, w.now = set, ownCall
	}
}

// rest switches this computer off for its home, and says which of its cards listen then.
// Without one only somebody at its button could start it again, so it has to be said twice.
func (h *hardware) rest(anyway bool) (listen []string, err error) {
	if !h.setting.CompareAndSwap(false, true) {
		return nil, errors.New("somebody is busy at its screen")
	}
	busy := errors.New("a disk is being written just now. Try it again when that is done")
	if !h.job.TryLock() {
		h.setting.Store(false)
		return nil, busy
	}
	quiet := func() bool {
		if !h.writing.TryLock() {
			return false
		}
		h.writing.Unlock()
		return !h.busy()
	}
	if !quiet() {
		err = busy
	} else if listen = listenOff(); len(listen) == 0 && !anyway {
		err = errors.New("no network card of it can listen while it is off, so only its button could start it again. To switch it off all the same, say: off anyway")
	}
	if err != nil {
		h.job.Unlock()
		h.setting.Store(false)
		return nil, err
	}
	// From here on nobody can begin with a disk any more
	note("home switches this computer off")
	go func() {
		time.Sleep(time.Second) // so that home still gets the answer
		for i := 0; i < 60 && !quiet(); i++ {
			time.Sleep(time.Second)
		}
		leave(syscall.LINUX_REBOOT_CMD_POWER_OFF)
	}()
	return listen, nil
}
