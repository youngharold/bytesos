// SPDX-License-Identifier: GPL-2.0-only

package room

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"

	"bytesos/programs"
	"bytesos/programs/run"
)

const word = "this-is-the-room"

func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == word {
		Serve(Lock, func(s programs.Step) programs.Shown {
			if s.Text == "try the walls" {
				return programs.Shown{Error: walls()}
			}
			if s.Text == "for ever" {
				for {
				}
			}
			return run.Do(s)
		})
	}
	os.Exit(m.Run())
}

// walls is what a program could do that had found a way out of its language
func walls() string {
	open := []string{}
	try := func(name string, err error) {
		if err == nil {
			open = append(open, name)
		}
	}
	_, err := os.Open("/")
	try("sees its folder", err)
	_, err = os.Open("/room")
	try("opens a file", err)
	try("makes a file", os.WriteFile("/x", nil, 0o600))
	_, err = net.Dial("tcp4", "127.0.0.1:80")
	try("dials", err)
	_, _, e := syscall.RawSyscall(syscall.SYS_SOCKET, syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	try("has a socket", errOf(e))
	try("starts a program", exec.Command("/room").Run())
	try("signals somebody", syscall.Kill(-1, 0))
	_, _, e = syscall.RawSyscall(syscall.SYS_CLONE, syscall.CLONE_NEWUSER|uintptr(syscall.SIGCHLD), 0, 0)
	try("makes a space", errOf(e))
	_, _, e = syscall.RawSyscall6(syscall.SYS_PRCTL, 1, 0, 0, 0, 0, 0)
	try("changes itself", errOf(e))
	try("becomes somebody", syscall.Setuid(0))
	_, _, e = syscall.RawSyscall(syscall.SYS_IOCTL, 0, 0x5401, 0)
	try("orders a device", errOf(e))
	b := make([]byte, 8)
	if _, err := syscall.Read(0, b[:0]); err != nil {
		return "it cannot even read: " + err.Error()
	}
	return "open: " + strings.Join(open, ", ")
}

func errOf(e syscall.Errno) error {
	if e == 0 {
		return nil
	}
	return e
}

func rooms(t *testing.T) *Rooms {
	if os.Getuid() != 0 {
		t.Skip("only root can make a room")
	}
	dir := t.TempDir()
	os.Chmod(dir, 0o755)
	t.Cleanup(func() { syscall.Unmount(dir+"/room", syscall.MNT_DETACH) })
	r := &Rooms{New: func() (*exec.Cmd, func(), error) {
		c, err := Own(dir, word)
		return c, func() {}, err
	}}
	t.Cleanup(func() { r.End("A") })
	return r
}

const counts = `# Counter
def start():
    return {"n": 0}

def show(s):
    return [big(s["n"]), button("More", "more"), button("Hang", "hang"), button("Eat", "eat"), button("One long line", "line")]

def tap(s, id, said):
    if id == "hang":
        for i in range(1000000000):
            s["n"] = i % 7
    if id == "line":
        x = [""] * 1000000
        for i in range(100000):
            "".join(x)
    if id == "eat":
        x = "x" * 1000
        s["all"] = [x * 1000 + str(i) for i in range(100000)]
    s["n"] += 1
`

func TestRoom(t *testing.T) {
	r := rooms(t)
	s := r.Step("A", programs.Step{Text: counts, Now: time.Now()})
	if s.Error != "" || len(s.Page) == 0 || s.Page[0].Text != "0" {
		t.Fatalf("%+v", s)
	}
	pid := r.room.c.Process.Pid
	from := time.Now()
	for range 50 {
		if s = r.Step("A", programs.Step{Text: counts, State: s.State, Do: "tap", ID: "more", Now: time.Now()}); s.Error != "" {
			t.Fatal(s.Error)
		}
	}
	if s.Page[0].Text != "50" || r.room.c.Process.Pid != pid {
		t.Errorf("%+v", s.Page[0])
	}
	t.Logf("a step takes %.2f ms", float64(time.Since(from).Microseconds())/50e3)
	for name, id := range map[string]string{"never ends": "hang", "eats all memory": "eat", "hides in one line": "line"} {
		from := time.Now()
		o := r.Step("A", programs.Step{Text: counts, State: s.State, Do: "tap", ID: id, Now: time.Now()})
		if o.Error == "" {
			t.Errorf("one that %s is fine", name)
		}
		t.Logf("one that %s: %.1f s, %s", name, time.Since(from).Seconds(), o.Error)
		if time.Since(from) > mostStep+2*time.Second {
			t.Error("this takes too long")
		}
		if o := r.Step("A", programs.Step{Text: counts, State: s.State, Now: time.Now()}); o.Error != "" || o.Page[0].Text != "50" {
			t.Errorf("and nothing works after it: %+v", o)
		}
	}
	ctx, stop := context.WithTimeout(context.Background(), time.Minute)
	defer stop()
	if err := r.Check(ctx, "# Fine\ndef start():\n    return {}\n\ndef show(s):\n    return [big(1)]\n"); err != nil {
		t.Error(err)
	}
	if err := r.Check(ctx, "# Wrong\ndef start():\n    return {}\n\ndef show(s):\n    return [big(s[\"x\"])]\n"); err == nil {
		t.Error("a wrong one is fine")
	}
}

func TestWalls(t *testing.T) {
	r := rooms(t)
	if s := r.Step("A", programs.Step{Text: "try the walls"}); s.Error != "open: " {
		t.Error(s.Error)
	}
	// It is nobody, sees nobody, and has only its two pipes and what Go needs
	pid := r.room.c.Process.Pid
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Uid:\t60206\t60206\t60206\t60206", "Gid:\t60206", "CapEff:\t0000000000000000", "CapPrm:\t0000000000000000", "Seccomp:\t2", "NoNewPrivs:\t1", "NSpid:"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %q in\n%s", want, b)
		}
	}
	for l := range strings.SplitSeq(string(b), "\n") {
		if strings.HasPrefix(l, "Groups:") && strings.TrimSpace(strings.TrimPrefix(l, "Groups:")) != "" {
			t.Error("it is in a group:", l)
		}
	}
}

// Whoever has started it is gone, in the middle of a step that never ends
func TestAlone(t *testing.T) {
	r := rooms(t)
	c, _, err := r.New()
	if err != nil {
		t.Fatal(err)
	}
	in, _ := c.StdinPipe()
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(in, `{"text":"for ever","most":1000000000}`)
	in.Close()
	done := make(chan error)
	go func() { done <- c.Wait() }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		c.Process.Kill()
		t.Error("it goes on for ever")
	}
}

// Two programs may be opened at the same moment, right after a start
func TestTwoAtOnce(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("only root can make a room")
	}
	for range 40 {
		dir := t.TempDir()
		os.Chmod(dir, 0o755)
		done := make(chan error, 6)
		for range cap(done) {
			go func() {
				c, err := Own(dir, word)
				if err == nil {
					err = c.Run() // nobody asks it anything
				}
				done <- err
			}()
		}
		for range cap(done) {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
		b, _ := os.ReadFile("/proc/self/mounts")
		if n := strings.Count(string(b), dir+"/room "); n != 1 {
			t.Error("mounted", n, "times")
		}
		syscall.Unmount(dir+"/room", syscall.MNT_DETACH)
	}
	// Nobody else's folder
	dir := t.TempDir()
	os.Chown(dir, 1234, 1234)
	if _, err := Own(dir, word); err == nil {
		t.Error("a folder of somebody else")
	}
}
