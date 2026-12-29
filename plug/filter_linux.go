package main

import (
	"slices"
	"syscall"
)

// What a program of home may ask the kernel for: files, memory, time, threads
// and its one socket. Everything that is not here is refused. The numbers are
// those of x86-64, the only processor on which this runs.
var asks = []int{
	syscall.SYS_READ, syscall.SYS_WRITE, syscall.SYS_OPEN, syscall.SYS_CLOSE, syscall.SYS_STAT, syscall.SYS_FSTAT, syscall.SYS_LSTAT,
	syscall.SYS_POLL, syscall.SYS_LSEEK, syscall.SYS_MMAP, syscall.SYS_MPROTECT, syscall.SYS_MUNMAP, syscall.SYS_BRK,
	syscall.SYS_RT_SIGACTION, syscall.SYS_RT_SIGPROCMASK, syscall.SYS_RT_SIGRETURN, syscall.SYS_IOCTL, syscall.SYS_PREAD64, syscall.SYS_PWRITE64,
	syscall.SYS_READV, syscall.SYS_WRITEV, syscall.SYS_ACCESS, syscall.SYS_PIPE, syscall.SYS_SELECT, syscall.SYS_SCHED_YIELD, syscall.SYS_MREMAP,
	syscall.SYS_MSYNC, syscall.SYS_MINCORE, syscall.SYS_MADVISE, syscall.SYS_DUP, syscall.SYS_DUP2, syscall.SYS_PAUSE, syscall.SYS_NANOSLEEP,
	syscall.SYS_GETITIMER, syscall.SYS_ALARM, syscall.SYS_SETITIMER, syscall.SYS_GETPID, syscall.SYS_SENDFILE, syscall.SYS_CONNECT, syscall.SYS_ACCEPT,
	syscall.SYS_SENDTO, syscall.SYS_RECVFROM, syscall.SYS_SENDMSG, syscall.SYS_RECVMSG, syscall.SYS_SHUTDOWN, syscall.SYS_BIND, syscall.SYS_LISTEN,
	syscall.SYS_GETSOCKNAME, syscall.SYS_GETPEERNAME, syscall.SYS_SETSOCKOPT, syscall.SYS_GETSOCKOPT, syscall.SYS_FORK, syscall.SYS_VFORK,
	syscall.SYS_EXECVE, syscall.SYS_EXIT, syscall.SYS_WAIT4, syscall.SYS_KILL, syscall.SYS_UNAME, syscall.SYS_FCNTL, syscall.SYS_FLOCK,
	syscall.SYS_FSYNC, syscall.SYS_FDATASYNC, syscall.SYS_TRUNCATE, syscall.SYS_FTRUNCATE, syscall.SYS_GETDENTS, syscall.SYS_GETCWD, syscall.SYS_CHDIR,
	syscall.SYS_FCHDIR, syscall.SYS_RENAME, syscall.SYS_MKDIR, syscall.SYS_RMDIR, syscall.SYS_CREAT, syscall.SYS_LINK, syscall.SYS_UNLINK,
	syscall.SYS_SYMLINK, syscall.SYS_READLINK, syscall.SYS_CHMOD, syscall.SYS_FCHMOD, syscall.SYS_UMASK, syscall.SYS_GETTIMEOFDAY, syscall.SYS_GETRLIMIT,
	syscall.SYS_GETRUSAGE, syscall.SYS_SYSINFO, syscall.SYS_TIMES, syscall.SYS_GETUID, syscall.SYS_GETGID, syscall.SYS_GETEUID, syscall.SYS_GETEGID,
	syscall.SYS_GETPPID, syscall.SYS_GETPGRP, syscall.SYS_SETSID, syscall.SYS_SIGALTSTACK, syscall.SYS_STATFS, syscall.SYS_FSTATFS,
	syscall.SYS_GETPRIORITY, syscall.SYS_SCHED_GETPARAM, syscall.SYS_SCHED_GETSCHEDULER, syscall.SYS_SCHED_GET_PRIORITY_MAX,
	syscall.SYS_SCHED_GET_PRIORITY_MIN, syscall.SYS_MLOCK, syscall.SYS_MUNLOCK, syscall.SYS_PRCTL, syscall.SYS_ARCH_PRCTL, syscall.SYS_GETTID,
	syscall.SYS_TKILL, syscall.SYS_TIME, syscall.SYS_FUTEX, syscall.SYS_SCHED_SETAFFINITY, syscall.SYS_SCHED_GETAFFINITY,
	syscall.SYS_EPOLL_CREATE, syscall.SYS_GETDENTS64, syscall.SYS_SET_TID_ADDRESS, syscall.SYS_RESTART_SYSCALL, syscall.SYS_FADVISE64,
	syscall.SYS_TIMER_CREATE, syscall.SYS_TIMER_SETTIME, syscall.SYS_TIMER_GETTIME, syscall.SYS_TIMER_GETOVERRUN, syscall.SYS_TIMER_DELETE,
	syscall.SYS_CLOCK_GETTIME, syscall.SYS_CLOCK_GETRES, syscall.SYS_CLOCK_NANOSLEEP, syscall.SYS_EXIT_GROUP, syscall.SYS_EPOLL_WAIT,
	syscall.SYS_EPOLL_CTL, syscall.SYS_TGKILL, syscall.SYS_WAITID, syscall.SYS_OPENAT, syscall.SYS_MKDIRAT, syscall.SYS_NEWFSTATAT,
	syscall.SYS_UNLINKAT, syscall.SYS_RENAMEAT, syscall.SYS_LINKAT, syscall.SYS_SYMLINKAT, syscall.SYS_READLINKAT, syscall.SYS_FCHMODAT,
	syscall.SYS_FACCESSAT, syscall.SYS_PSELECT6, syscall.SYS_PPOLL, syscall.SYS_SET_ROBUST_LIST, syscall.SYS_GET_ROBUST_LIST, syscall.SYS_UTIMENSAT,
	syscall.SYS_EPOLL_PWAIT, syscall.SYS_TIMERFD_CREATE, syscall.SYS_EVENTFD, syscall.SYS_FALLOCATE, syscall.SYS_TIMERFD_SETTIME,
	syscall.SYS_TIMERFD_GETTIME, syscall.SYS_ACCEPT4, syscall.SYS_EVENTFD2, syscall.SYS_EPOLL_CREATE1, syscall.SYS_DUP3, syscall.SYS_PIPE2,
	syscall.SYS_PREADV, syscall.SYS_PWRITEV, syscall.SYS_PRLIMIT64,
	316, // renameat2
	318, // getrandom
	324, // membarrier
	332, // statx
	334, // rseq
	436, // close_range
	439, // faccessat2
	441, // epoll_pwait2
}

// What the station of the Wi-Fi may ask for, see wifi_linux.go: memory, time,
// threads and its sockets. It opens no file and starts no program.
var airAsks = []int{
	syscall.SYS_READ, syscall.SYS_WRITE, syscall.SYS_CLOSE, syscall.SYS_MMAP, syscall.SYS_MPROTECT, syscall.SYS_MUNMAP, syscall.SYS_MADVISE,
	syscall.SYS_RT_SIGACTION, syscall.SYS_RT_SIGPROCMASK, syscall.SYS_RT_SIGRETURN, syscall.SYS_SIGALTSTACK, syscall.SYS_SCHED_YIELD, syscall.SYS_NANOSLEEP,
	syscall.SYS_GETPID, syscall.SYS_GETTID, syscall.SYS_TGKILL, syscall.SYS_FUTEX, syscall.SYS_SCHED_GETAFFINITY, syscall.SYS_CLOCK_GETTIME, syscall.SYS_CLOCK_NANOSLEEP,
	syscall.SYS_EXIT, syscall.SYS_EXIT_GROUP, syscall.SYS_EPOLL_CREATE1, syscall.SYS_EPOLL_CTL, syscall.SYS_EPOLL_PWAIT, syscall.SYS_EVENTFD2, syscall.SYS_PIPE2, syscall.SYS_FCNTL,
	syscall.SYS_BIND, syscall.SYS_SENDTO, syscall.SYS_RECVFROM, syscall.SYS_SETSOCKOPT, syscall.SYS_GETSOCKOPT, syscall.SYS_GETSOCKNAME,
	318, // getrandom
}

// filter makes the list for a program of home into what the kernel wants to have.
func filter() []syscall.SockFilter { return filterOf(asks, []kind{{of: syscall.AF_UNIX}}, nil) }

// screenFilter is for the start screen. It may ask the screen how it is made, and
// nothing else of any device.
func screenFilter() []syscall.SockFilter {
	return filterOf(slices.DeleteFunc(slices.Clone(asks), func(n int) bool { return n == syscall.SYS_IOCTL }), []kind{{of: syscall.AF_UNIX}}, []uint32{0x4600, 0x4602})
}

// kind is one of sockets, and which protocols it may speak. None says all.
type kind struct {
	of    uint32
	speak []uint32
}

// What the station may ask of a network card: is it on, and switch it. The same
// call could also write into the memory of the card that says what it is.
var airOrders = []uint32{syscall.SIOCGIFFLAGS, syscall.SIOCSIFFLAGS}

var airSockets = []kind{{syscall.AF_NETLINK, []uint32{syscall.NETLINK_ROUTE, syscall.NETLINK_GENERIC}}, {of: syscall.AF_PACKET}, {of: syscall.AF_INET}}

// filterOf does that for any list, and says for which kinds of sockets, and for
// which orders to a device if not every one is allowed.
func filterOf(asks []int, sockets []kind, orders []uint32) (f []syscall.SockFilter) {
	const (
		load, equal, set, give = 0x20, 0x15, 0x45, 0x06 // load a word, compare, any of these bits, answer
		yes, kill              = 0x7fff0000, 0x80000000
		no, unknown            = 0x00050000 | uint32(syscall.EPERM), 0x00050000 | uint32(syscall.ENOSYS)
		number, arch           = 0, 4
		first, second, third   = 16, 24, 32
		x86                    = 0xc000003e
	)
	add := func(code uint16, t, f2 uint8, k uint32) {
		f = append(f, syscall.SockFilter{Code: code, Jt: t, Jf: f2, K: k})
	}
	add(load, 0, 0, arch)
	add(equal, 1, 0, x86)
	add(give, 0, 0, kill)
	add(load, 0, 0, number)
	for _, n := range asks {
		add(equal, 0, 1, uint32(n))
		add(give, 0, 0, yes)
	}
	// Sockets of these kinds only
	for _, n := range []int{syscall.SYS_SOCKET, syscall.SYS_SOCKETPAIR} {
		start := len(f)
		add(equal, 0, 0, uint32(n))
		add(load, 0, 0, first)
		for _, k := range sockets {
			if k.speak == nil {
				add(equal, 0, 1, k.of)
				add(give, 0, 0, yes)
				continue
			}
			add(equal, 0, uint8(2+2*len(k.speak)), k.of)
			add(load, 0, 0, third)
			for _, p := range k.speak {
				add(equal, 0, 1, p)
				add(give, 0, 0, yes)
			}
			add(give, 0, 0, no)
		}
		add(give, 0, 0, no)
		f[start].Jf = uint8(len(f) - start - 1)
	}
	if orders != nil {
		add(equal, 0, uint8(2+2*len(orders)), syscall.SYS_IOCTL)
		add(load, 0, 0, second)
		for _, o := range orders {
			add(equal, 0, 1, o)
			add(give, 0, 0, yes)
		}
		add(give, 0, 0, no)
	}
	// Threads and children, but no new spaces
	add(equal, 0, 4, syscall.SYS_CLONE)
	add(load, 0, 0, first)
	add(set, 1, 0, allNewSpaces)
	add(give, 0, 0, yes)
	add(give, 0, 0, no)
	add(equal, 0, 1, 435) // clone3 hides its flags. Without it everybody takes clone
	add(give, 0, 0, unknown)
	add(give, 0, 0, no)
	return
}
