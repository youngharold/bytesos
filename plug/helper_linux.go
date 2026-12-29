package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"unsafe"
)

// The first program has all rights, so it does not listen to strangers itself. For
// that it has helpers: this same program once more, in a world of its own. A helper
// sees no file of the system and no other process, belongs to nobody, and has only
// the rights that its work needs. Its memory and its share of the processor are
// limited.
type helper struct {
	mode   string // what the program is called with
	room   string // its folder
	user   int
	rights []uintptr
	group  string // where it is counted
	share  string // of the processor, as in cpu.max
}

// ready makes ready to start one. It reads its order first.
func (h helper) ready(order []byte) (c *exec.Cmd, group *os.File, err error) {
	if err := h.world(); err != nil {
		return nil, nil, err
	}
	if group, err = h.counted(); err != nil {
		return nil, nil, fmt.Errorf("no limits for %s: %w", h.mode, err)
	}
	c = exec.Command("/init", h.mode)
	c.Env, c.Dir, c.Stdin = []string{}, "/", strings.NewReader(string(order))
	c.SysProcAttr = &syscall.SysProcAttr{Chroot: h.room, Setsid: true, Credential: &syscall.Credential{Uid: uint32(h.user), Gid: uint32(h.user)},
		AmbientCaps: h.rights, UseCgroupFD: true, CgroupFD: int(group.Fd()), Cloneflags: syscall.CLONE_NEWPID | syscall.CLONE_NEWIPC | syscall.CLONE_NEWUTS}
	return
}

// counted is where all of one kind are counted
func (h helper) counted() (*os.File, error) {
	g := groups + "/" + h.group
	if err := limits(); err != nil {
		return nil, err
	}
	if err := os.Mkdir(g, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	for name, most := range map[string]string{"memory.max": "134217728", "pids.max": "64", "cpu.max": h.share} {
		if err := os.WriteFile(g+"/"+name, []byte(most), 0); err != nil {
			return nil, err
		}
	}
	return os.Open(g)
}

// world makes its world: a folder with nothing in it but this program
func (h helper) world() error {
	me := h.room + "/init"
	if _, err := os.Stat(me); err == nil {
		return nil
	}
	if err := os.Mkdir(h.room, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	f, err := os.OpenFile(me+".new", os.O_CREATE|os.O_RDONLY, 0o555)
	if err != nil {
		return err
	}
	f.Close()
	// It gets its name last, so whoever finds it finds all of it
	if err := os.Rename(me+".new", me); err != nil {
		return err
	}
	if err := syscall.Mount("/init", me, "", syscall.MS_BIND, ""); err != nil {
		os.Remove(me)
		return err
	}
	return syscall.Mount("", me, "", syscall.MS_BIND|syscall.MS_REMOUNT|syscall.MS_RDONLY|syscall.MS_NOSUID|syscall.MS_NODEV, "")
}

// lockHelper is the last lock, and a helper closes it itself: a list of what it may
// ask the kernel for. It counts for all threads of this process.
func lockHelper(user int, asks []int, sockets []kind, orders []uint32) error {
	for what, most := range map[int]uint64{syscall.RLIMIT_CORE: 0, syscall.RLIMIT_NOFILE: 64} {
		if err := syscall.Setrlimit(what, &syscall.Rlimit{Cur: most, Max: most}); err != nil {
			return err
		}
	}
	if os.Getuid() != user || os.Geteuid() != user {
		return errors.New("it still belongs to somebody")
	}
	if _, err := os.Open("/proc/self"); err == nil {
		return errors.New("it sees more than it should")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := call(syscall.SYS_PRCTL, noNewRights, 1, 0); err != nil {
		return err
	}
	f := filterOf(asks, sockets, orders)
	p := struct {
		n uint16
		f *syscall.SockFilter
	}{uint16(len(f)), &f[0]}
	const sysSeccomp, filterMode, allThreads = 317, 1, 1
	err := call(sysSeccomp, filterMode, allThreads, uintptr(unsafe.Pointer(&p)))
	runtime.KeepAlive(f)
	return err
}
