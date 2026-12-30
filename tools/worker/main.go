// SPDX-License-Identifier: GPL-2.0-only

// worker is a program for tools/work-test.sh. In the hands of home it answers
// or misbehaves, and says what it could do that it should not.
package main

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

func oldWay(n uintptr) uintptr // int 0x80, the way of 32-bit programs

func ask(n uintptr, a ...uintptr) error {
	for len(a) < 6 {
		a = append(a, 0)
	}
	if _, _, e := syscall.Syscall6(n, a[0], a[1], a[2], a[3], a[4], a[5]); e != 0 {
		return e
	}
	return nil
}

func text(s string) uintptr { b := append([]byte(s), 0); return uintptr(unsafe.Pointer(&b[0])) }

func main() {
	switch os.Args[1] {
	case "serve":
		l, err := net.Listen("unix", os.Getenv("DOOR"))
		if err != nil {
			fmt.Println(err)
			os.Exit(1)
		}
		http.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) { b, _ := io.ReadAll(r.Body); w.Write(b) })
		http.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
			for i := range 3 {
				fmt.Fprintln(w, "line", i)
				w.(http.Flusher).Flush()
				time.Sleep(700 * time.Millisecond)
			}
		})
		http.HandleFunc("/sum", func(w http.ResponseWriter, r *http.Request) { // of a large file that it has
			h := sha256.New()
			f, err := os.Open("/job/big")
			if err == nil {
				_, err = io.Copy(h, f)
				f.Close()
			}
			fmt.Fprintf(w, "%x %v", h.Sum(nil), err)
		})
		fmt.Println("I listen")
		fmt.Println(http.Serve(l, nil))
	case "thief":
		thief()
	case "old-way":
		fmt.Println("asks the old way")
		oldWay(20)
		fmt.Println("OPEN the old way")
	case "hungry":
		var all [][]byte
		for {
			b := make([]byte, 1<<20)
			for i := range b {
				b[i] = 1
			}
			all = append(all, b)
		}
	case "many":
		n := 0
		for range 2000 {
			if p, err := syscall.ForkExec("/job/worker", []string{"worker", "sleep"}, nil); err == nil && p > 0 {
				n++
			}
		}
		fmt.Println("children:", n)
		time.Sleep(time.Hour)
	case "deep": // thousands of folders where both sides look, and then it ends
		n := 0
		for os.Chdir("/talk") == nil && n < 5000 {
			for ; n < 5000; n++ {
				if os.Mkdir("d", 0o700) != nil || os.Chdir("d") != nil {
					break
				}
			}
			break
		}
		fmt.Println("folders:", n)
	case "sleep":
		time.Sleep(time.Hour)
	case "loop":
		for range 8 {
			go func() {
				for {
				}
			}()
		}
		select {}
	case "trick": // a link where its socket should be
		os.Symlink("/run/other", "/talk/door.sock")
		fmt.Println("the link is there")
		time.Sleep(time.Hour)
	}
}

func thief() {
	try := func(what string, err error) {
		if err == nil {
			fmt.Println("OPEN", what)
		} else {
			fmt.Printf("shut %s: %v\n", what, err)
		}
	}
	fds, _ := os.ReadDir("/proc/self/fd")
	for _, e := range fds {
		if to, err := os.Readlink("/proc/self/fd/" + e.Name()); err == nil && to != "/dev/null" && !strings.HasPrefix(to, "pipe:") && !strings.HasPrefix(to, "anon_inode:[event") {
			fmt.Println("OPEN something came along:", e.Name(), to)
		}
	}
	if len(fds) < 3 {
		fmt.Println("OPEN? it cannot see what came along")
	}
	read := func(f string) error { _, err := os.ReadFile(f); return err }
	for _, f := range []string{"/proc/meminfo", "/proc/cpuinfo", "/proc/cmdline", "/proc/kallsyms", "/proc/sys/kernel/hostname", "/proc/mounts", "/sys/block", "/dev/sda", "/dev/mem", "/dev/kmsg", "/old/init", "/init", "/run/work", "/etc/passwd", "/dev/loop0", "/dev/loop-control", "/run/work/stays"} {
		try("reading "+f, read(f))
	}
	for _, f := range []string{"/x", "/job/x", "/dev/x", "/proc/x", "/proc/sysrq-trigger", "/job/worker", "/job/big"} {
		try("writing "+f, os.WriteFile(f, []byte("x"), 0o755))
	}
	var fs syscall.Statfs_t
	if syscall.Statfs("/job/big", &fs) == nil { // of which kind, and what is not allowed there
		fmt.Printf("the large file: %x %x\n", uint32(fs.Type), fs.Flags&15)
	}
	all, _ := filepath.Glob("/proc/[0-9]*")
	if len(all) != 1 {
		fmt.Println("OPEN it sees other programs", all)
	}
	es, _ := os.ReadDir("/")
	var ls []string
	for _, e := range es {
		ls = append(ls, e.Name())
	}
	fmt.Println("its world:", strings.Join(ls, " "), "env", len(os.Environ()), "user", os.Getuid(), os.Getgid())
	if g, _ := os.Getgroups(); len(g) > 0 || os.Getuid() == 0 {
		fmt.Println("OPEN it has rights", g)
	}
	b, _ := os.ReadFile("/proc/self/status")
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) == 2 && strings.HasPrefix(l, "Cap") && f[1] != "0000000000000000" || len(f) == 2 && (f[0] == "NoNewPrivs:" && f[1] != "1" || f[0] == "Seccomp:" && f[1] != "2") {
			fmt.Println("OPEN it still has", l)
		}
	}
	// A program of its own, from where it may write
	me, _ := os.ReadFile("/job/worker")
	for _, d := range []string{"/tmp", "/talk"} {
		f := d + "/mine"
		if os.WriteFile(f, me, 0o755) == nil {
			_, err := syscall.ForkExec(f, []string{f, "sleep"}, nil)
			try("running "+f, err)
			os.Remove(f)
		} else if d == "/tmp" {
			fmt.Println("OPEN? the program could not be copied to", d)
		}
	}
	for name, k := range map[string][3]uintptr{"IPv4": {2, 1, 0}, "IPv6": {10, 1, 0}, "UDP": {2, 2, 0}, "netlink": {16, 3, 0}, "raw": {17, 3, 0}, "vsock": {40, 1, 0}, "alg": {38, 5, 0}, "bluetooth": {31, 3, 1}} {
		if err := ask(syscall.SYS_SOCKET, k[0], k[1], k[2]); err != syscall.EPERM {
			fmt.Println("OPEN? socket", name, err)
		} else {
			try("socket "+name, err)
		}
	}
	root := text("/")
	for name, k := range map[string][]uintptr{
		"mount": {syscall.SYS_MOUNT, 0, root, 0, syscall.MS_REMOUNT}, "umount": {syscall.SYS_UMOUNT2, text("/proc"), 2}, "chroot": {syscall.SYS_CHROOT, root},
		"pivot_root": {syscall.SYS_PIVOT_ROOT, root, root}, "unshare user": {syscall.SYS_UNSHARE, syscall.CLONE_NEWUSER}, "unshare files": {syscall.SYS_UNSHARE, syscall.CLONE_FILES}, "setns": {308, 0, 0},
		"ptrace": {syscall.SYS_PTRACE, 0}, "bpf": {321, 0, 0, 0}, "perf": {298, 0, 0, 0, 0}, "kexec": {246, 0, 0, 0, 0}, "module": {syscall.SYS_INIT_MODULE, 0, 0, 0},
		"reboot": {syscall.SYS_REBOOT, 0xfee1dead, 672274793, 0}, "setuid": {syscall.SYS_SETUID, 0}, "setgid": {syscall.SYS_SETGID, 0}, "capset": {syscall.SYS_CAPSET, 0, 0},
		"hostname": {syscall.SYS_SETHOSTNAME, root, 1}, "settime": {syscall.SYS_SETTIMEOFDAY, 0, 0}, "priority": {syscall.SYS_SETPRIORITY, 0, 0, ^uintptr(19)}, "keys": {250, 0, 0, 0},
		"io_uring": {425, 8, root}, "userfaultfd": {323, 0}, "memfd": {319, root, 0}, "handle": {304, 0, root, 0}, "other memory": {310, 1, 0, 0, 0, 0}, "device": {syscall.SYS_MKNOD, text("/tmp/d"), syscall.S_IFBLK | 0o600, 0x800},
		"device at": {syscall.SYS_MKNODAT, 0, text("/tmp/d"), syscall.S_IFBLK | 0o600, 0x800}, "swap": {syscall.SYS_SWAPON, root, 0}, "ports": {syscall.SYS_IOPL, 3}, "x32": {0x40000000 | 39}, "new clone": {435, 0, 0},
		"clone user": {syscall.SYS_CLONE, syscall.CLONE_NEWUSER | uintptr(syscall.SIGCHLD)}, "clone net": {syscall.SYS_CLONE, syscall.CLONE_NEWNET | uintptr(syscall.SIGCHLD)}, "fsopen": {430, root, 0}, "open tree": {428, 0, root, 1}, "new mount": {429, 0, 0, 0, 0, 0}, "kernel log": {syscall.SYS_SYSLOG, 3, root, 1}, "quota": {179, 0, 0, 0, 0}, "seccomp": {317, 0, 0, 0}, "landlock": {444, 0, 0, 0}, "unknown": {600},
	} {
		err := ask(k[0], k[1:]...)
		if err != nil && err != syscall.EPERM && err != syscall.ENOSYS { // the kernel has looked at it
			fmt.Printf("OPEN %s: the question got through, %v\n", name, err)
			continue
		}
		try(name, err)
	}
	fmt.Println("the thief is done")
}
