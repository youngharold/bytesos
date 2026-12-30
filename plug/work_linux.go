package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	lockedIn     = "locked-in" // the word with which this program starts itself on the other side
	noNewRights  = 38          // prctl
	dropRight    = 24
	setFilter    = 22
	filterMode   = 2
	cloneCgroup  = 0x02000000
	oPath        = 0x200000
	allNewSpaces = 0x7e020000 // every flag that makes a new space
)

func newWorkshop(seen func()) (*workshop, error) {
	s := &workshop{dir: "/run/work", all: map[string]*work{}, seen: seen, begin: beginLocked, used: usedBy, dial: dialDoor, free: func() int {
		return field("/proc/meminfo", "MemAvailable:") >> 10
	}}
	os.WriteFile("/proc/sys/user/max_user_namespaces", []byte("0"), 0)
	if err := os.MkdirAll(filepath.Join(s.dir, "parts"), 0o755); err != nil {
		return nil, err
	}
	// Here programs may be files that run. Everywhere else in /run they may not
	if err := syscall.Mount("tmpfs", s.dir, "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV, "mode=755,size=90%"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(s.dir, "parts"), 0o755); err != nil {
		return nil, err
	}
	if err := errors.Join(limits(), share(groups+"/work")); err != nil {
		return nil, fmt.Errorf("no limits for programs: %w", err)
	}
	os.WriteFile(groups+"/work/cpu.weight", []byte("20"), 0) // all of them together count less than this system
	return s, nil
}

// limits asks the kernel once to count what groups of processes use
var limits = sync.OnceValue(func() error {
	if err := syscall.Mount("cgroup2", groups, "cgroup2", syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, ""); err != nil && err != syscall.EBUSY {
		return err
	}
	return share(groups)
})

// share lets the groups in this one have limits of their own
func share(group string) error {
	if err := os.Mkdir(group, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return os.WriteFile(group+"/cgroup.subtree_control", []byte("+memory +cpu +pids"), 0)
}

func field(file, name string) int {
	b, _ := os.ReadFile(file)
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == name {
			n, _ := strconv.Atoi(f[1])
			return n
		}
	}
	return 0
}

// dialDoor speaks to the socket of a program. The program owns the folder and
// could put a link there at any moment, so the file is opened first, without
// following a link, and then that very file is asked.
func dialDoor(ctx context.Context, socket string) (net.Conn, error) {
	fd, err := syscall.Open(socket, oPath|syscall.O_NOFOLLOW|syscall.O_CLOEXEC, 0)
	if err != nil {
		return nil, errors.New("it does not listen yet")
	}
	defer syscall.Close(fd)
	var s syscall.Stat_t
	if err := syscall.Fstat(fd, &s); err != nil || s.Mode&syscall.S_IFMT != syscall.S_IFSOCK {
		return nil, errors.New("it does not listen yet")
	}
	return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", fmt.Sprintf("/proc/self/fd/%d", fd))
}

func usedBy(name string) (int, float64) {
	g := filepath.Join(groups, "work", name)
	// Not the pages of files: the kernel takes them back when somebody else wants the memory
	files := field(g+"/memory.stat", "active_file") + field(g+"/memory.stat", "inactive_file")
	return max(0, number(g, "memory.current")-files) >> 20, float64(field(g+"/cpu.stat", "usage_usec")) / 1e6
}

// groups is where the kernel keeps the limits
var groups = "/sys/fs/cgroup"

// beginLocked starts this program once more in spaces of its own. That side
// locks itself in and then becomes the program of home.
func beginLocked(name string, j Job, in inside, says io.Writer) (wait func() error, end func(), err error) {
	g := filepath.Join(groups, "work", name)
	if in.Screen { // no work of home, and not to be slowed down by it
		g = filepath.Join(groups, name)
	}
	if err := os.Mkdir(g, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, nil, err
	}
	talk := filepath.Join(in.Dir, "talk")
	// Not the named result: a return with an error would empty that one before
	// the deferred call, and a fault in process 1 ends the whole computer
	clean := func() {
		os.WriteFile(g+"/cgroup.kill", []byte("1"), 0)
		defer func() {
			for syscall.Unmount(talk, syscall.MNT_DETACH) == nil {
			}
		}()
		for range 100 {
			if err := os.Remove(g); err == nil || errors.Is(err, os.ErrNotExist) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	defer func() {
		if err != nil {
			clean()
		}
	}()
	for _, l := range [][2]string{
		{"memory.max", strconv.Itoa((j.MemoryMB + in.pages) << 20)}, {"memory.oom.group", "1"}, {"pids.max", "256"},
		{"cpu.max", fmt.Sprintf("%d 100000", max(1000, 1000*j.Percent*processors))},
	} {
		if err := os.WriteFile(filepath.Join(g, l[0]), []byte(l[1]), 0); err != nil {
			return nil, nil, err
		}
	}
	if _, err := os.Stat(g + "/memory.swap.max"); err == nil {
		if err := os.WriteFile(g+"/memory.swap.max", []byte("0"), 0); err != nil {
			return nil, nil, err
		}
	}
	// The only place that both sides see. It is small and new each time
	if err := os.Mkdir(talk, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, nil, err
	}
	if err := syscall.Mount("tmpfs", talk, "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, fmt.Sprintf("mode=700,uid=%d,gid=%d,size=64k,nr_inodes=16", in.User, in.User)); err != nil {
		return nil, nil, fmt.Errorf("its talk: %w", err)
	}
	if in.open != nil {
		if err := in.open(talk, in.User); err != nil {
			return nil, nil, fmt.Errorf("its talk: %w", err)
		}
	}
	group, err := os.Open(g)
	if err != nil {
		return nil, nil, err
	}
	defer group.Close()
	b, err := json.Marshal(in)
	if err != nil {
		return nil, nil, err
	}
	ok, tell, err := os.Pipe() // closed without a word when the program has started
	if err != nil {
		return nil, nil, err
	}
	defer ok.Close()
	c := exec.Command("/proc/self/exe", lockedIn)
	c.Env, c.Dir, c.Stdin, c.Stdout, c.Stderr, c.ExtraFiles = []string{}, "/", strings.NewReader(string(b)), says, says, []*os.File{tell}
	c.WaitDelay = 5 * time.Second
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true, UseCgroupFD: true, CgroupFD: int(group.Fd()),
		Cloneflags: syscall.CLONE_NEWNS | syscall.CLONE_NEWPID | syscall.CLONE_NEWNET | syscall.CLONE_NEWIPC | syscall.CLONE_NEWUTS | cloneCgroup}
	err = c.Start()
	tell.Close()
	if err != nil {
		return nil, nil, err
	}
	ok.SetReadDeadline(time.Now().Add(30 * time.Second))
	why, err := io.ReadAll(io.LimitReader(ok, 1000))
	if err != nil || len(why) > 0 {
		c.Process.Kill()
		c.Wait()
		return nil, nil, fmt.Errorf("it could not be locked in: %s %v", why, err)
	}
	return func() error {
		err := c.Wait()
		if x, ok := err.(*exec.ExitError); ok && x.Sys().(syscall.WaitStatus).Signal() == syscall.SIGILL {
			return errors.New("it uses instructions that this processor does not know")
		}
		if n := field(g+"/memory.events", "oom_group_kill") + field(g+"/memory.events", "oom_kill"); n > 0 {
			return fmt.Errorf("it wanted more than %d MB", j.MemoryMB+in.pages)
		}
		return err
	}, clean, nil
}

// lockIn is the other side. It never comes back.
func lockIn() {
	runtime.LockOSThread()
	tell := os.NewFile(3, "tell")
	syscall.CloseOnExec(3)
	err := func() error {
		var in inside
		if err := json.NewDecoder(os.Stdin).Decode(&in); err != nil {
			return err
		}
		if in.User < 60001 || in.User > 60100 {
			return errors.New("for whom?")
		}
		if err := room(in); err != nil {
			return err
		}
		null, err := os.OpenFile("/dev/null", os.O_RDWR, 0)
		if err != nil {
			return err
		}
		if err := syscall.Dup3(int(null.Fd()), 0, 0); err != nil {
			return err
		}
		// Whatever this process has open is no business of the program
		for fd := 4; fd < 1024; fd++ {
			syscall.CloseOnExec(fd)
		}
		if err := giveUp(in.User, in.Screen); err != nil {
			return err
		}
		return syscall.Exec("/job/"+in.Run[0], append([]string{in.Run[0]}, in.Run[1:]...), []string{"HOME=/tmp", "TMPDIR=/tmp", "PATH=/job", "DOOR=/talk/door.sock", "LANG=C.UTF-8"})
	}()
	fmt.Fprint(tell, err)
	os.Exit(1)
}

// room is all of the world that the program sees
func room(in inside) error {
	const quiet = syscall.MS_NOSUID | syscall.MS_NODEV
	if err := syscall.Mount("", "/", "", syscall.MS_REC|syscall.MS_PRIVATE, ""); err != nil {
		return err
	}
	root := filepath.Join(in.Dir, "root")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	if err := syscall.Mount("tmpfs", root, "tmpfs", quiet, "mode=755,size=1m"); err != nil {
		return err
	}
	for _, d := range []string{"job", "talk", "tmp", "proc", "dev"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			return err
		}
	}
	show := func(from, to string, how uintptr) error { // one file, and it stays as it is
		f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL, 0o444)
		if err != nil {
			return err
		}
		f.Close()
		if err := syscall.Mount(from, to, "", syscall.MS_BIND, ""); err != nil {
			return err
		}
		return syscall.Mount("", to, "", syscall.MS_BIND|syscall.MS_REMOUNT|syscall.MS_NOSUID|how, "")
	}
	for name, from := range in.Files {
		how := uintptr(syscall.MS_RDONLY | syscall.MS_NODEV)
		if name != in.Run[0] {
			how |= syscall.MS_NOEXEC
		}
		if err := show(from, filepath.Join(root, "job", name), how); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	for _, d := range []string{"null", "zero", "urandom", "random"} {
		if err := show("/dev/"+d, filepath.Join(root, "dev", d), syscall.MS_NOEXEC); err != nil {
			return err
		}
	}
	if in.Screen {
		for name, from := range map[string]string{"fb0": framebuffer(), "mice": "/dev/input/mice"} {
			if _, err := os.Stat(from); err != nil {
				continue
			}
			if err := os.Chown(from, in.User, in.User); err != nil {
				return err
			}
			if err := show(from, filepath.Join(root, "dev", name), syscall.MS_NOEXEC); err != nil {
				return err
			}
		}
	}
	talk := filepath.Join(root, "talk")
	if err := syscall.Mount(filepath.Join(in.Dir, "talk"), talk, "", syscall.MS_BIND, ""); err != nil {
		return err
	}
	if err := syscall.Mount("", talk, "", syscall.MS_BIND|syscall.MS_REMOUNT|quiet|syscall.MS_NOEXEC, ""); err != nil {
		return err
	}
	if err := syscall.Mount("tmpfs", filepath.Join(root, "tmp"), "tmpfs", quiet|syscall.MS_NOEXEC, fmt.Sprintf("mode=700,uid=%d,gid=%d,size=%dm", in.User, in.User, max(1, in.MemoryMB/2))); err != nil {
		return err
	}
	// Only itself, nothing about the machine
	if err := syscall.Mount("proc", filepath.Join(root, "proc"), "proc", quiet|syscall.MS_NOEXEC|syscall.MS_RDONLY, "hidepid=2,subset=pid"); err != nil {
		return err
	}
	// This system runs from memory, and the kernel does not let go of such a
	// first root (pivot_root refuses it). So the room is moved on top of it, and
	// everything else that is mounted is taken away in here before the door shuts.
	if err := os.Chdir(root); err != nil {
		return err
	}
	if err := syscall.Mount(".", "/", "", syscall.MS_MOVE, ""); err != nil {
		return fmt.Errorf("moving in: %w", err)
	}
	list, err := os.ReadDir("/")
	if err != nil {
		return err
	}
	for _, d := range list {
		for syscall.Unmount("/"+d.Name(), syscall.MNT_DETACH) == nil {
		}
	}
	for _, d := range []string{"/proc/self", "/sys/block", "/run/work"} {
		if _, err := os.Lstat(d); err == nil {
			return errors.New("the old world is still there: " + d)
		}
	}
	if err := syscall.Chroot("."); err != nil {
		return err
	}
	if err := os.Chdir("/"); err != nil {
		return err
	}
	if err := syscall.Mount("", "/", "", syscall.MS_REMOUNT|syscall.MS_RDONLY|quiet, ""); err != nil {
		return err
	}
	syscall.Sethostname([]byte("worker"))
	return os.Chdir("/job")
}

func call(n, a, b, c uintptr) error {
	if _, _, e := syscall.RawSyscall(n, a, b, c); e != 0 {
		return e
	}
	return nil
}

// giveUp lets go of every right. The last step is a list of what the program
// may ask the kernel for.
func giveUp(user int, screen bool) error {
	syscall.Umask(0o077)
	for what, most := range map[int]uint64{syscall.RLIMIT_CORE: 0, syscall.RLIMIT_NOFILE: 1024} {
		if err := syscall.Setrlimit(what, &syscall.Rlimit{Cur: most, Max: most}); err != nil {
			return err
		}
	}
	for right := uintptr(0); right < 64; right++ {
		if err := call(syscall.SYS_PRCTL, dropRight, right, 0); err != nil && err != syscall.EINVAL {
			return err
		}
	}
	u := uintptr(user)
	if err := errors.Join(call(syscall.SYS_SETGROUPS, 0, 0, 0), call(syscall.SYS_SETRESGID, u, u, u), call(syscall.SYS_SETRESUID, u, u, u)); err != nil {
		return err
	}
	if err := call(syscall.SYS_SETRESUID, 0, 0, 0); err == nil {
		return errors.New("the rights come back")
	}
	if err := call(syscall.SYS_PRCTL, noNewRights, 1, 0); err != nil {
		return err
	}
	f := filter()
	if screen {
		f = screenFilter()
	}
	p := struct {
		n uint16
		f *syscall.SockFilter
	}{uint16(len(f)), &f[0]}
	err := call(syscall.SYS_PRCTL, setFilter, filterMode, uintptr(unsafe.Pointer(&p)))
	runtime.KeepAlive(f)
	return err
}
