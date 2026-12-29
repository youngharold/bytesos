package main

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"bytesos/wifi"
)

// The station talks with strangers in the air, so it is a process of its own. It
// sees no file and no other process, belongs to nobody, and of all rights it has
// two: to set up network cards, and to send and receive bare packets. Its memory and
// its share of the processor are limited. It says "up" and "down" through a pipe of
// its own, so nothing that it prints can mean that.

const (
	onAir     = "on-air"
	airUser   = 60200
	airRoom   = "/run/air"
	setUpNets = 12 // CAP_NET_ADMIN
	barePkts  = 13 // CAP_NET_RAW
)

// run keeps a station for each Wi-Fi card, as long as home wants that
func (a *air) run(load func(module string), changed func()) {
	type station struct {
		n    network
		stop func()
	}
	have := map[string]station{}
	again := map[string]time.Time{}
	gone := make(chan string)
	for {
		a.late(time.Now())
		want := a.wanted()
		for _, s := range have {
			if s.n != want {
				s.stop()
			}
		}
		if want.Name != "" {
			found := false
			for _, c := range cards("/sys") {
				if c.Kind != "Wi-Fi" || c.Name == "" {
					continue
				}
				found = true
				if _, busy := have[c.Name]; busy || time.Now().Before(again[c.Name]) {
					continue
				}
				for _, m := range []string{"ccm", "ctr", "cmac", "gcm"} { // the kernel would look for a program that loads them
					load(m)
				}
				again[c.Name] = time.Now().Add(5 * time.Second)
				stop, err := a.start(c.Name, want, changed, func() { gone <- c.Name })
				if err != nil {
					if a.hears(want, err.Error()) {
						note("Wi-Fi %s: %v", c.Name, err)
					}
					continue
				}
				have[c.Name] = station{want, stop}
			}
			if !found {
				a.hears(want, "there is no Wi-Fi card that I have a driver for")
			}
		}
		select {
		case c := <-gone:
			delete(have, c)
		case <-a.turn:
		case <-time.After(2 * time.Second):
		}
	}
}

func ipv6(card, what, value string) error {
	return os.WriteFile("/proc/sys/net/ipv6/conf/"+card+"/"+what, []byte(value), 0)
}

// start begins one station. end is called when it is over, for whatever reason.
func (a *air) start(card string, n network, changed, end func()) (stop func(), err error) {
	key, err := hex.DecodeString(n.Key)
	if err != nil {
		return nil, err
	}
	// No address before the network has proved that it knows the password as well,
	// and none that somebody else gives us
	if err := errors.Join(ipv6(card, "accept_ra", "0"), ipv6(card, "disable_ipv6", "1")); err != nil {
		return nil, err
	}
	c, group, err := station(airOrder{Station: wifi.Station{Card: card, Network: n.Name, Key: key}})
	if err != nil {
		return nil, err
	}
	defer group.Close()
	tells, tell, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	out, says, err := os.Pipe()
	if err != nil {
		tells.Close()
		tell.Close()
		return nil, err
	}
	c.ExtraFiles, c.Stdout = []*os.File{tell}, says
	err = c.Start()
	tell.Close()
	says.Close()
	if err != nil {
		tells.Close()
		out.Close()
		return nil, fmt.Errorf("the station does not start: %w", err)
	}
	down := func() {
		ipv6(card, "disable_ipv6", "1")
		if a.set(card, n, false) {
			changed()
		}
	}
	// When it has ended, what it still had to say must not keep the next one waiting
	gone, read := make(chan bool), make(chan bool)
	go func() {
		c.Wait()
		out.SetReadDeadline(time.Now().Add(time.Second))
		tells.SetReadDeadline(time.Now())
		close(gone)
	}()
	rest := func(d time.Duration) (over bool) {
		select {
		case <-gone:
			return true
		case <-time.After(d):
			return false
		}
	}
	go func() {
		defer close(read)
		defer out.Close()
		last := 20 // lines, after its end
		for in := bufio.NewReader(out); last > 0; {
			l, err := in.ReadSlice('\n') // a line that does not end ends the station
			if err != nil {
				c.Process.Kill()
				return
			}
			if s := printable(string(l), 200); a.hears(n, s) {
				note("Wi-Fi %s: %s", card, s)
			}
			if rest(200 * time.Millisecond) { // whatever it has to say, the log is there for others too
				last--
			}
		}
	}()
	go func() {
		one := make([]byte, 1)
		for {
			if k, err := tells.Read(one); k != 1 || err != nil {
				break
			}
			if one[0] != 1 {
				down()
				if rest(time.Second) { // each change makes a new report and a new page
					break
				}
				continue
			}
			if err := ipv6(card, "disable_ipv6", "0"); err != nil {
				note("Wi-Fi %s: %v", card, err)
			} else if a.set(card, n, true) {
				changed()
			}
		}
		tells.Close()
		c.Process.Kill()
		<-read
		<-gone
		down()
		end()
	}()
	return func() { c.Process.Kill() }, nil
}

// airOrder is what the program of the station is told
type airOrder struct {
	wifi.Station
	Look bool // only at what is there
}

// heard is what it answers then
type heard struct {
	Near  []wifi.Near `json:"near"`
	Error string      `json:"error"`
}

// station makes ready to start that program in its small world
func station(o airOrder) (c *exec.Cmd, group *os.File, err error) {
	if err := airRooms(); err != nil {
		return nil, nil, err
	}
	// The system before this one, or its key, may have switched the radio off
	switches, _ := filepath.Glob("/sys/class/net/" + o.Card + "/phy80211/rfkill*/soft")
	for _, s := range switches {
		if text(s) == "1" {
			note("Wi-Fi %s was switched off, I switch it on: %v", o.Card, os.WriteFile(s, []byte("0"), 0))
		}
	}
	b, err := json.Marshal(o)
	if err != nil {
		return nil, nil, err
	}
	if group, err = airGroup(); err != nil {
		return nil, nil, fmt.Errorf("no limits for the station: %w", err)
	}
	c = exec.Command("/init", onAir)
	c.Env, c.Dir, c.Stdin = []string{}, "/", strings.NewReader(string(b))
	c.SysProcAttr = &syscall.SysProcAttr{Chroot: airRoom, Setsid: true, Credential: &syscall.Credential{Uid: airUser, Gid: airUser},
		AmbientCaps: []uintptr{setUpNets, barePkts}, UseCgroupFD: true, CgroupFD: int(group.Fd()), Cloneflags: syscall.CLONE_NEWPID | syscall.CLONE_NEWIPC | syscall.CLONE_NEWUTS}
	return
}

// around asks one card which networks it hears
func around(card string) ([]wifi.Near, error) {
	c, group, err := station(airOrder{Station: wifi.Station{Card: card}, Look: true})
	if err != nil {
		return nil, err
	}
	defer group.Close()
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, fmt.Errorf("the station does not start: %w", err)
	}
	late := time.AfterFunc(time.Minute, func() { c.Process.Kill() })
	defer late.Stop()
	var h heard
	err = json.NewDecoder(io.LimitReader(out, 64<<10)).Decode(&h)
	c.Process.Kill()
	c.Wait()
	switch {
	case err != nil:
		return nil, errors.New("the Wi-Fi card does not answer")
	case h.Error != "":
		return nil, errors.New(printable(h.Error, 200))
	}
	return h.Near, nil
}

// airGroup is where all stations are counted
func airGroup() (*os.File, error) {
	g := groups + "/air"
	if err := limits(); err != nil {
		return nil, err
	}
	if err := os.Mkdir(g, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	for name, most := range map[string]string{"memory.max": "134217728", "pids.max": "64", "cpu.max": "50000 100000"} {
		if err := os.WriteFile(g+"/"+name, []byte(most), 0); err != nil {
			return nil, err
		}
	}
	return os.Open(g)
}

func printable(s string, most int) string {
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return -1
		}
		return r
	}, s)
	return s[:min(len(s), most)]
}

// airRooms makes the station's world: a folder with nothing in it but this program
func airRooms() error {
	me := airRoom + "/init"
	if _, err := os.Stat(me); err == nil {
		return nil
	}
	if err := os.Mkdir(airRoom, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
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

// airMain is the station itself
func airMain() {
	say := func(f string, v ...any) { fmt.Printf(f+"\n", v...) }
	var s airOrder
	if err := json.NewDecoder(os.Stdin).Decode(&s); err != nil {
		say("no order: %v", err)
		os.Exit(1)
	}
	if err := airOnly(); err != nil {
		say("it could not be locked in: %v", err)
		os.Exit(1)
	}
	if s.Look {
		var h heard
		var err error
		if h.Near, err = wifi.Look(s.Card); err != nil {
			h.Error = err.Error()
		}
		json.NewEncoder(os.Stdout).Encode(h)
		os.Exit(0)
	}
	tell := os.NewFile(3, "tell")
	syscall.CloseOnExec(3)
	s.Say = say
	s.Up = func(up bool) {
		b := []byte{0}
		if up {
			b[0] = 1
		}
		if _, err := tell.Write(b); err != nil {
			os.Exit(1) // nobody is there any more
		}
	}
	say("%v", s.Stay())
	os.Exit(1)
}

// airOnly is the last lock: a list of what the station may ask the kernel for.
// It counts for all threads of this process.
func airOnly() error {
	for what, most := range map[int]uint64{syscall.RLIMIT_CORE: 0, syscall.RLIMIT_NOFILE: 64} {
		if err := syscall.Setrlimit(what, &syscall.Rlimit{Cur: most, Max: most}); err != nil {
			return err
		}
	}
	if os.Getuid() != airUser || os.Geteuid() != airUser {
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
	f := filterOf(airAsks, airSockets, airOrders)
	p := struct {
		n uint16
		f *syscall.SockFilter
	}{uint16(len(f)), &f[0]}
	const sysSeccomp, filterMode, allThreads = 317, 1, 1
	err := call(sysSeccomp, filterMode, allThreads, uintptr(unsafe.Pointer(&p)))
	runtime.KeepAlive(f)
	return err
}
