// SPDX-License-Identifier: GPL-2.0-only

package room

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"
)

// Asks is all that a room may ask the kernel for: memory, the time, and its two pipes
var Asks = []int{
	syscall.SYS_READ, syscall.SYS_WRITE, syscall.SYS_CLOSE, syscall.SYS_MMAP, syscall.SYS_MPROTECT, syscall.SYS_MUNMAP, syscall.SYS_MADVISE,
	syscall.SYS_RT_SIGACTION, syscall.SYS_RT_SIGPROCMASK, syscall.SYS_RT_SIGRETURN, syscall.SYS_SIGALTSTACK, syscall.SYS_SCHED_YIELD, syscall.SYS_NANOSLEEP,
	syscall.SYS_GETPID, syscall.SYS_GETTID, syscall.SYS_TGKILL, syscall.SYS_FUTEX, syscall.SYS_SCHED_GETAFFINITY, syscall.SYS_CLOCK_GETTIME, syscall.SYS_CLOCK_NANOSLEEP,
	syscall.SYS_EXIT, syscall.SYS_EXIT_GROUP, syscall.SYS_EPOLL_CREATE1, syscall.SYS_EPOLL_CTL, syscall.SYS_EPOLL_PWAIT, syscall.SYS_EVENTFD2, syscall.SYS_FCNTL,
	numbers[runtime.GOARCH].random,
}

// What the kernel calls the processor, and the numbers of two calls that Go has no name for
var numbers = map[string]struct {
	arch            uint32
	seccomp, random int
}{"amd64": {0xc000003e, 317, 318}, "arm64": {0xc00000b7, 277, 278}}

const (
	user       = 60206
	mostMemory = 320 << 20 // Go takes 64 MB at a time, and uses less
	mostTasks  = 48
	newSpaces  = 0x7e020080 // all of them: files, names, processes, network and so on
)

// Own makes ready to start this same program as a room, on a device where nobody else limits
// it: in a folder with nothing in it but this program, which belongs to nobody. dir is made
// if it is not there. The program has to call Serve(Lock, ...) when it is called with word.
func Own(dir, word string) (*exec.Cmd, error) {
	if err := world(dir); err != nil {
		return nil, fmt.Errorf("its folder: %w", err)
	}
	c := exec.Command("/room", word)
	c.Env, c.Dir = []string{"GOMAXPROCS=2"}, "/"
	c.SysProcAttr = &syscall.SysProcAttr{Chroot: dir, Setsid: true, Credential: &syscall.Credential{Uid: user, Gid: user},
		Cloneflags: syscall.CLONE_NEWPID | syscall.CLONE_NEWIPC | syscall.CLONE_NEWUTS}
	return c, nil
}

var making sync.Mutex

func world(dir string) error {
	making.Lock() // two programs may be opened at the same moment
	defer making.Unlock()
	me := filepath.Join(dir, "room")
	real, err := os.Executable()
	if err != nil {
		return err
	}
	a, err := os.Stat(real)
	if err != nil {
		return err
	}
	if b, err := os.Stat(me); err == nil && os.SameFile(a, b) {
		return nil
	}
	syscall.Unmount(me, syscall.MNT_DETACH) // an older version of this program
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if i, err := os.Lstat(dir); err != nil {
		return err
	} else if s, ok := i.Sys().(*syscall.Stat_t); !ok || !i.IsDir() || int(s.Uid) != os.Geteuid() || i.Mode().Perm()&0o022 != 0 {
		return errors.New("it belongs to somebody else")
	}
	f, err := os.OpenFile(me, os.O_CREATE|os.O_RDONLY|syscall.O_NOFOLLOW, 0o555)
	if err != nil {
		return err
	}
	f.Close()
	if err := syscall.Mount(real, me, "", syscall.MS_BIND, ""); err != nil {
		return err
	}
	return syscall.Mount("", me, "", syscall.MS_BIND|syscall.MS_REMOUNT|syscall.MS_RDONLY|syscall.MS_NOSUID|syscall.MS_NODEV, "")
}

// Lock is for Serve, after Own
func Lock() error {
	if os.Getuid() != user || os.Geteuid() != user {
		return errors.New("it still belongs to somebody")
	}
	if _, err := os.Stat("/proc"); err == nil {
		return errors.New("it sees more than it should")
	}
	// When memory gets scarce, this one goes first. It cannot write to /proc, so the limits do it
	const tasks = 6 // RLIMIT_NPROC
	for what, most := range map[int]uint64{syscall.RLIMIT_CORE: 0, syscall.RLIMIT_NOFILE: 16, syscall.RLIMIT_DATA: mostMemory, tasks: mostTasks} {
		if err := syscall.Setrlimit(what, &syscall.Rlimit{Cur: most, Max: most}); err != nil {
			return err
		}
	}
	syscall.Setpriority(syscall.PRIO_USER, 0, 5) // all its threads: nobody else here has this number
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const noNewRights, filterMode, allThreads = 38, 1, 1
	if _, _, e := syscall.RawSyscall6(syscall.SYS_PRCTL, noNewRights, 1, 0, 0, 0, 0); e != 0 {
		return e
	}
	f, err := filter()
	if err != nil {
		return err
	}
	p := syscall.SockFprog{Len: uint16(len(f)), Filter: &f[0]}
	other, _, e := syscall.RawSyscall(uintptr(numbers[runtime.GOARCH].seccomp), filterMode, allThreads, uintptr(unsafe.Pointer(&p)))
	runtime.KeepAlive(f)
	if e != 0 {
		return e
	}
	if other != 0 {
		return fmt.Errorf("thread %d is not locked", other)
	}
	return nil
}

// filter is the list as the kernel wants to have it. Everything that is not on it is refused.
func filter() (f []syscall.SockFilter, err error) {
	const (
		load, equal, set, give = 0x20, 0x15, 0x45, 0x06 // load a word, compare, any of these bits, answer
		yes, kill              = 0x7fff0000, 0x80000000
		no, unknown            = 0x00050000 | uint32(syscall.EPERM), 0x00050000 | uint32(syscall.ENOSYS)
		number, arch, first    = 0, 4, 16
	)
	n, ok := numbers[runtime.GOARCH]
	if !ok {
		return nil, errors.New("nobody has written this list for " + runtime.GOARCH)
	}
	add := func(code uint16, t, f2 uint8, k uint32) {
		f = append(f, syscall.SockFilter{Code: code, Jt: t, Jf: f2, K: k})
	}
	add(load, 0, 0, arch)
	add(equal, 1, 0, n.arch)
	add(give, 0, 0, kill)
	add(load, 0, 0, number)
	for _, n := range Asks {
		add(equal, 0, 1, uint32(n))
		add(give, 0, 0, yes)
	}
	// Threads, but no new spaces
	add(equal, 0, 4, syscall.SYS_CLONE)
	add(load, 0, 0, first)
	add(set, 1, 0, newSpaces)
	add(give, 0, 0, yes)
	add(give, 0, 0, no)
	add(equal, 0, 1, 435) // clone3 hides its flags. Without it everybody takes clone
	add(give, 0, 0, unknown)
	add(give, 0, 0, no)
	return f, nil
}
