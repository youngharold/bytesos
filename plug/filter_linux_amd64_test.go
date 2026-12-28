package main

import (
	"syscall"
	"testing"
)

// what the kernel would answer
func judge(f []syscall.SockFilter, arch, n, first uint32) uint32 {
	var a uint32
	for i := 0; i < len(f); i++ {
		switch s := f[i]; s.Code {
		case 0x20:
			a = map[uint32]uint32{0: n, 4: arch, 16: first}[s.K]
		case 0x15:
			if a == s.K {
				i += int(s.Jt)
			} else {
				i += int(s.Jf)
			}
		case 0x45:
			if a&s.K != 0 {
				i += int(s.Jt)
			} else {
				i += int(s.Jf)
			}
		case 0x06:
			return s.K
		default:
			panic("a step that is none")
		}
	}
	panic("no answer")
}

func TestFilter(t *testing.T) {
	f := filter()
	const x86, yes, kill, no, unknown = 0xc000003e, 0x7fff0000, 0x80000000, 0x50001, 0x50026
	may := map[uint32]bool{}
	for _, n := range asks {
		may[uint32(n)] = true
	}
	for n := uint32(0); n < 1000; n++ {
		want := uint32(no)
		switch {
		case may[n]:
			want = yes
		case n == 435:
			want = unknown
		case n == syscall.SYS_CLONE:
			want = yes // without flags
		}
		if got := judge(f, x86, n, 0); got != want {
			t.Errorf("%d: %x, not %x", n, got, want)
		}
		if judge(f, x86, n|0x40000000, 0) != no || judge(f, 0x40000003, n, 0) != kill {
			t.Errorf("%d gets in another way", n)
		}
	}
	for first, want := range map[uint32]uint32{1: yes, 2: no, 10: no, 16: no, 17: no, 40: no} {
		if judge(f, x86, syscall.SYS_SOCKET, first) != want || judge(f, x86, syscall.SYS_SOCKETPAIR, first) != want {
			t.Error("socket", first)
		}
	}
	for flag := range 32 {
		x := uint32(1) << flag
		want := uint32(yes)
		if x&allNewSpaces != 0 {
			want = no
		}
		if judge(f, x86, syscall.SYS_CLONE, x|17) != want {
			t.Errorf("clone with %x", x)
		}
	}
	for _, x := range []uint32{syscall.CLONE_NEWNS, syscall.CLONE_NEWUTS, syscall.CLONE_NEWIPC, syscall.CLONE_NEWUSER, syscall.CLONE_NEWPID, syscall.CLONE_NEWNET, cloneCgroup} {
		if x&allNewSpaces != x {
			t.Errorf("%x is missing", x)
		}
	}
}
