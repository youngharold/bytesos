// plug is the first and only program on a computer that was started from the
// plug. It locks the disks, looks at the hardware and says what it found.
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"bytesos/door"
)

const (
	blkroset          = 0x125d
	blkroget          = 0x125e
	compressedModule  = 4
	sysFinitModule    = 313
	kobjectUevent     = 15
	sgIO              = 0x2285
	nvmeAdminCommand  = 0xc0484e41
	kdSetLed, tcgets  = 0x4b32, 0x5401
	tcsets            = 0x5402
	icanon, echoInput = 2, 8
	ixon              = 0x400
)

func main() {
	if len(os.Args) == 2 && os.Args[1] == lockedIn {
		lockIn()
	}
	if len(os.Args) == 2 && os.Args[1] == onAir {
		airMain()
	}
	if os.Getpid() != 1 {
		b, _ := json.MarshalIndent(look("/"), "", "  ")
		fmt.Println(string(b))
		return
	}
	defer func() { // the first program must never end
		if e := recover(); e != nil {
			// Not here: a console that somebody has stopped would hold it for ever
			go fmt.Println("\n  BytesOS stopped with an error:", e, "\n  The computer restarts in one minute.")
			beforeLeaving.Store(nil) // this was no good start, whatever caused it
			time.Sleep(time.Minute)
			leave(syscall.LINUX_REBOOT_CMD_RESTART)
		}
	}()
	for _, m := range [][3]string{{"proc", "/proc", "proc"}, {"sysfs", "/sys", "sysfs"}, {"devtmpfs", "/dev", "devtmpfs"}, {"tmpfs", "/run", "tmpfs"}} {
		os.MkdirAll(m[1], 0o755)
		syscall.Mount(m[0], m[1], m[2], syscall.MS_NOSUID|syscall.MS_NOEXEC, "")
	}
	syscall.Reboot(syscall.LINUX_REBOOT_CMD_CAD_OFF) // Ctrl+Alt+Del comes to us
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT)
	screen, _ := os.OpenFile("/dev/tty1", os.O_RDWR, 0)
	// One key can stop a console, and whoever writes there waits. So this program
	// never does it itself, and only the newest page counts
	pages := make(chan string, 1)
	go func() {
		for s := range pages {
			// Our purple in place of the one the console came with
			fmt.Fprint(screen, "\x1b]PDb07cf0\x1b[H\x1b[2J\x1b[?25l"+strings.ReplaceAll(s, "\n", "\r\n"))
		}
	}()
	show := func(s string) {
		if screen == nil {
			return
		}
		select {
		case <-pages:
		default:
		}
		pages <- s
	}
	keys := make(chan byte)
	go readKeys(screen, keys)
	show(page(Report{}, false, false, "", ""))

	// The clock first: a driver that never comes back would stop everything below.
	// Without a report after ten minutes nobody winds it any more. That is long, but
	// a dying disk may need minutes for its answers, and it is read before
	var reported atomic.Bool
	began, frozen := time.Now(), strings.Contains(" "+text("/proc/cmdline")+" ", " plug.freeze ") // for tools/freeze-test.sh
	go alive(func() bool {
		return (!frozen || time.Since(began) < 20*time.Second) && (reported.Load() || time.Since(began) < 10*time.Minute)
	})

	h := newHardware()
	h.settle(12 * time.Second)
	// Read only as well: from here on nobody can change what the BIOS starts next. Only
	// an installation opens it for a moment, see startmenu_linux.go
	syscall.Mount("efivarfs", efiVars, "efivarfs", syscall.MS_RDONLY, "")
	if startedByLine(efiVars) {
		note("the BIOS has started it by the line that BytesOS wrote into the start list")
	}

	if placeNow() == "" {
		h.decide()
	}
	reached := make(chan bool, 1)
	go h.prove(reached)

	var now atomic.Pointer[[]byte]
	var met atomic.Bool
	first := make(chan bool, 1)
	fresh := func() {
		select {
		case first <- true:
		default:
		}
	}
	h.redraw = fresh
	next := func(kernel, system, place string) error {
		if h.doing() != "" { // half a system on a disk helps nobody
			return errors.New("a disk is being written")
		}
		return startNext(kernel, system, place)
	}
	d := &doorway{root: "/", next: next, seen: fresh, onDisk: h.onDisk, made: func(o Own) { h.made.Store(&o.Key); h.home.Store(&o.Key) }}
	d.takeOver()
	air := newAir()
	if err := air.bring("/wifi.next"); err != nil {
		note("the Wi-Fi of the stick: %v", err)
	}
	go air.run(h.load, h.again)
	var lasting atomic.Pointer[doorway]
	guest := guestOf(text("/proc/cmdline"))
	air.near = func(card string) bool {
		return slices.ContainsFunc(cards("/sys"), func(c Card) bool { return c.Name == card && c.Kind == "plug" })
	}
	// The key of a Wi-Fi goes only to an installation of the same home. The phone
	// says whom it has let in. With a stick there is one home, and it is here itself
	d.air, d.join = air, func(n network, proved bool, home string) (bool, error) {
		if guest != nil {
			home = door.Name(guest)
		} else if home == "" { // nobody in between: it is home itself that has been let in
			home = d.whom()
		}
		others := false
		trial, err := h.join(air, n, proved, func(o Own) bool { others = o.Home != home; return !others })
		if others && err != nil {
			err = errors.New("the BytesOS on its disk obeys another home. Install yours first")
		}
		return trial, err
	}
	// Whoever starts a computer with the phone or a stick is alone with it: the home
	// that it had until now stays outside until the next start, also when the cable
	// is loose for a moment. A system that this home has sent itself lets it in. An
	// old computer may find the phone late. One that comes after two minutes is
	// somebody who looks after a computer that runs, and its home stays.
	if placeNow() == "" || d.phone != nil {
		h.led.Store(plugged())
		go func() {
			for range 110 {
				time.Sleep(time.Second)
				if plugged() {
					h.led.Store(true)
				}
			}
		}()
	}
	if guest != nil {
		if d.phone == nil {
			d.phone = guest
		}
		d.over = func() bool { // the installation of this home has its own door
			l := lasting.Load()
			return l != nil && !l.old
		}
	}
	var shop *workshop
	var speed float64
	go func() {
		// Not before the first report: an old computer may take a while to collect
		// enough chance for a key
		<-ready
		door.WaitForChance()
		if d.key == nil {
			if _, k, err := ed25519.GenerateKey(rand.Reader); err == nil { // another one at every start
				d.key = k
			}
		}
		cable(func() []byte { return *now.Load() }, func() {
			if !met.Swap(true) {
				fresh()
			}
		}, d, &lasting, guest != nil, &h.led, air)
	}()
	for {
		r := look("/")
		if speed == 0 { // once, it needs a lot of memory for a moment
			speed = memorySpeed(r.MemoryMB)
		}
		r.ReadGBs = speed
		if h.writing.TryLock() {
			r.Locked = h.refuse() == nil
			for i := range r.Disks { // it may have been open for a moment while we looked
				r.Disks[i].Locked = text("/sys/block", r.Disks[i].Name, "ro") == "1"
			}
			h.writing.Unlock()
		} else { // a job is being put on its own disk. Look again when that is done
			r.Writing = true
			go func() {
				h.writing.Lock()
				h.writing.Unlock()
				select {
				case h.changed <- true:
				default:
				}
			}()
		}
		for i, c := range r.Network {
			r.Network[i].Joined = c.Name != "" && air.isUp(c.Name)
		}
		r.Place, r.Stick, r.Led = placeNow(), guest != nil, h.led.Load()
		var own Own
		var two error
		if r.Own, own, two = ownHome("/sys", "/dev"); two != nil {
			h.home.Store(new(string)) // whoever had a door loses it
			lasting.Store(nil)
			note("%v", two)
		}
		if r.Own != "" && !air.knows(own) { // a disk that cannot be read for a moment changes nothing
			if n, err := airOf(r.Own, own); err != nil {
				note("the Wi-Fi on %s: %v", r.Own, err)
			} else {
				air.load(own, n)
			}
		}
		if o := h.did.Load(); o != nil {
			r.Changed = *o
		}
		b := forPhone(r)
		if now.Swap(&b) == nil {
			close(ready)
		}
		tell(append(b, '\n'))
		reported.Store(true)
		if r.Own != "" {
			h.home.Store(&own.Key)
			made := h.made.Load()
			l, err := own.lasting(d)
			if err == nil {
				l.over = func() bool { return *h.home.Load() != own.Key || l.old && h.led.Load() }
			}
			if err == nil && !h.belongs(own) {
				// The door of the old home closes and the new one opens, but only to say
				// hello and to restart this computer. What the old home had running ends
				if o := lasting.Swap(l); o != nil && o.over() {
					note("%v", errMoved)
				}
				if shop != nil {
					shop.close()
				}
			} else if err == nil {
				l.keep, l.old = h.keep, made == nil || *made != own.Key
				if shop == nil {
					var err error
					if shop, err = newWorkshop(fresh); err != nil {
						note("no programs for home: %v", err)
						shop = nil
					} else {
						shop.disk, shop.read, shop.say, shop.home = h.shelf, h.shelfRead, note, own.mark()
						wait := ""
						if h.led.Load() || plugged() {
							wait = "it waits, because the phone or a stick started this computer"
						}
						last := shop.settled
						beforeLeaving.Store(&last)
						go shop.goOn(wait)
					}
				}
				l.work = shop
				l.air, l.join = air, func(n network, proved bool, _ string) (bool, error) { return h.join(air, n, proved, h.belongs) }
				l.seen = func() { // home was here
					select {
					case reached <- true:
					default:
					}
				}
				lasting.Store(l)
			}
		}
		r.Works = shop.names()
		show(page(r, true, met.Load(), d.code(), h.doing()))
	wait:
		for {
			select {
			case <-stop:
				if h.doing() == "" {
					leave(syscall.LINUX_REBOOT_CMD_RESTART)
				}
			case k := <-keys:
				if h.doing() != "" { // half a system on a disk helps nobody
					continue
				}
				switch k | 0x20 {
				case 'o':
					leave(syscall.LINUX_REBOOT_CMD_POWER_OFF)
				case 'r':
					leave(syscall.LINUX_REBOOT_CMD_RESTART)
				case 'l':
					show(page(Report{}, false, false, "", ""))
					break wait
				}
			case <-first:
				r.Works = shop.names()
				show(page(r, true, met.Load(), d.code(), h.doing()))
			case <-h.changed:
				h.settle(3 * time.Second)
				break wait
			}
		}
	}
}

var ready = make(chan bool) // there is a first report

// cable serves the phone on every network card that is a plug. On the others an
// installed computer listens to its home, see lasting.go.
// With a stick that says whose it is, they listen to that home until there is an
// installation.
func cable(report func() []byte, met func(), d *doorway, lasting *atomic.Pointer[doorway], stick bool, led *atomic.Bool, air *air) {
	<-ready
	busy := map[string]bool{}
	ejected := map[string]int{}
	all := func(w io.Writer) error { return machine("/", w, report(), kernelLog()) }
	gone := make(chan string)
	for {
		for _, c := range cards("/sys") {
			l := lasting.Load()
			if l != nil && l.old && led.Load() {
				l = nil
			}
			if c.Name == "" { // a chip without a driver
				continue
			}
			still := func() bool { return true }
			if c.Kind == "Wi-Fi" { // its station switches it on, see wifi_linux.go
				still = func() bool { return air.isUp(c.Name) }
			}
			if c.Kind != "plug" && stick && d.key != nil && l == nil {
				l = d
			}
			if busy[c.Name] || c.Kind != "plug" && l == nil || !still() {
				continue
			}
			if c.Kind != "Wi-Fi" && up(c.Name) != nil {
				continue
			}
			busy[c.Name] = true
			go func() {
				if c.Kind != "plug" {
					l.atHome(c.Name, l.handler(report, kernelLog, all), still)
					gone <- c.Name
					return
				}
				serve(c.Name, report, all, met, func(own *net.IPAddr, end <-chan bool) {
					if d.key != nil {
						note("the door is closed: %v", d.serve(own, d.handler(report, kernelLog, all), end))
					}
				})
				gone <- c.Name
			}()
		}
		if !slices.ContainsFunc(cards("/sys"), func(c Card) bool { return c.Kind == "plug" }) {
			takeOver(ejected)
		}
		select {
		case n := <-gone:
			delete(busy, n)
		case <-time.After(time.Second):
		}
	}
}

// up switches a network card on. The kernel gives it an address for the cable alone.
func up(name string) error {
	s, err := syscall.Socket(syscall.AF_INET6, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer syscall.Close(s)
	// Take no address, no name server and no way out from whoever is on the cable
	os.WriteFile("/proc/sys/net/ipv6/conf/"+name+"/accept_ra", []byte("0"), 0)
	var r struct {
		name  [16]byte
		flags uint16
		_     [22]byte
	}
	copy(r.name[:15], name)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), syscall.SIOCGIFFLAGS, uintptr(unsafe.Pointer(&r))); e != 0 {
		return e
	}
	r.flags |= syscall.IFF_UP
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, uintptr(s), syscall.SIOCSIFFLAGS, uintptr(unsafe.Pointer(&r))); e != 0 {
		return e
	}
	return nil
}

func kernelLog() []byte {
	b := make([]byte, 1<<20)
	n, err := syscall.Klogctl(3, b) // all of it, and it stays there
	if err != nil {
		return nil
	}
	return b[:n]
}

const (
	sysKexecFileLoad = 320
	rebootKexec      = 0x45584543
)

// startNext hands this computer to another kernel and system, without its BIOS
// and without the plug. With Secure Boot the kernel itself refuses one that is
// not signed.
func startNext(kernel, system, place string) error {
	k, err := os.Open(kernel)
	if err != nil {
		return err
	}
	defer k.Close()
	s, err := os.Open(system)
	if err != nil {
		return err
	}
	defer s.Close()
	line := append([]byte(nextLine(text("/proc/cmdline"), place)), 0)
	if _, _, e := syscall.Syscall6(sysKexecFileLoad, k.Fd(), s.Fd(), uintptr(len(line)), uintptr(unsafe.Pointer(&line[0])), 0, 0); e != 0 {
		return fmt.Errorf("the kernel does not take it: %w", e)
	}
	go func() {
		time.Sleep(time.Second) // so that home still gets the answer
		leave(rebootKexec)
	}()
	return nil
}

// beforeLeaving is what has to be written down when this computer stops on purpose
var beforeLeaving atomic.Pointer[func()]

func leave(how int) {
	if how != syscall.LINUX_REBOOT_CMD_POWER_OFF {
		go func() { // the kernel asks every driver to stop, and one that hangs would keep all of them waiting
			time.Sleep(time.Minute)
			os.WriteFile("/proc/sysrq-trigger", []byte("b"), 0)
		}()
	}
	if last := beforeLeaving.Load(); last != nil {
		done := make(chan bool)
		go func() { (*last)(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	if how == rebootKexec {
		letGo("/sys", 10*time.Second)
	}
	err := syscall.Reboot(how)
	if how == rebootKexec { // without its drivers this one is of no use any more
		note("the new system does not start: %v", err)
		syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART)
	}
	select {}
}

// tell sends the report to a serial port when the start line asks for it
func tell(b []byte) {
	for _, w := range strings.Fields(text("/proc/cmdline")) {
		if p, ok := strings.CutPrefix(w, "plug.report="); ok {
			if f, err := os.OpenFile("/dev/"+filepath.Base(p), os.O_WRONLY|syscall.O_NOCTTY, 0); err == nil {
				f.Write(append([]byte("\r\nREPORT "), b...))
				f.Close()
			}
		}
	}
}

func readKeys(f *os.File, out chan<- byte) {
	if f == nil {
		return
	}
	var t syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), tcgets, uintptr(unsafe.Pointer(&t))); e == 0 {
		t.Lflag &^= icanon | echoInput
		t.Iflag &^= ixon // Ctrl+S would stop the screen
		syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), tcsets, uintptr(unsafe.Pointer(&t)))
	}
	b := make([]byte, 1)
	for {
		if n, err := f.Read(b); err != nil {
			time.Sleep(time.Second)
		} else if n == 1 {
			out <- b[0]
		}
	}
}

// hardware loads the drivers for what is there and locks every disk that shows up
type hardware struct {
	x        index
	base     string
	mu       sync.Mutex
	loading  sync.Mutex // a driver may need one that is still on its way in
	tried    map[string]bool
	last     time.Time // when something new was seen
	changed  chan bool
	quiet    bool
	opened   atomic.Pointer[string] // the one disk that may be written now
	did      atomic.Pointer[string] // the last one that was
	key      atomic.Pointer[string] // of the installation that was there when this computer started
	home     atomic.Pointer[string] // of the one that is there now
	led      atomic.Bool            // the phone or a stick started this computer
	made     atomic.Pointer[string] // of the one that was made since this computer started
	writing  sync.Mutex
	unlocked atomic.Pointer[string] // while its first bytes to its last are written
	locks    sync.Mutex             // one locks or unlocks at a time
	redraw   func()
}

func newHardware() *hardware {
	h := &hardware{tried: map[string]bool{}, last: time.Now(), changed: make(chan bool, 1)}
	var u syscall.Utsname
	syscall.Uname(&u)
	var rel []byte
	for _, c := range u.Release {
		if c == 0 {
			break
		}
		rel = append(rel, byte(c))
	}
	h.base = "/lib/modules/" + string(rel)
	dep, err := os.Open(h.base + "/modules.dep")
	if err != nil {
		panic("the drivers do not belong to this kernel")
	}
	al, _ := os.Open(h.base + "/modules.alias")
	h.x = readIndex(dep, al)
	dep.Close()
	al.Close()

	// Listen first, then look around, so that nothing slips through in between
	s, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, kobjectUevent)
	if err != nil {
		panic(err)
	}
	syscall.SetsockoptInt(s, syscall.SOL_SOCKET, syscall.SO_RCVBUF, 1<<20)
	if err := syscall.Bind(s, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK, Groups: 1}); err != nil {
		panic(err)
	}
	h.lock()
	go h.listen(s)
	// The clocks that start a frozen computer again come first: a driver after them may hang
	for _, m := range []string{"lpc_ich", "i2c_i801", "iTCO_wdt", "sp5100_tco", "wdat_wdt", "sd_mod", "efivarfs", "coretemp", "k10temp", "acpi_cpufreq"} {
		h.load(m)
	}
	h.scan()
	return h
}

func (h *hardware) listen(s int) {
	b := make([]byte, 64<<10)
	for {
		n, from, err := syscall.Recvfrom(s, b, 0)
		if err == syscall.ENOBUFS { // too much at once: look at everything again
			h.lock()
			h.scan()
			continue
		}
		if k, ok := from.(*syscall.SockaddrNetlink); err != nil || !ok || k.Pid != 0 { // only the kernel knows about hardware
			continue
		}
		e := map[string]string{}
		for _, f := range bytes.Split(b[:n], []byte{0}) {
			if k, v, ok := strings.Cut(string(f), "="); ok {
				e[k] = v
			}
		}
		if e["ACTION"] != "add" && e["ACTION"] != "remove" {
			continue
		}
		if e["SUBSYSTEM"] == "block" {
			h.lock()
		}
		if s := e["SUBSYSTEM"]; s == "block" || s == "net" || s == "power_supply" {
			h.mu.Lock()
			h.last = time.Now()
			if h.quiet {
				select {
				case h.changed <- true:
				default:
				}
			}
			h.mu.Unlock()
		}
		if m := e["MODALIAS"]; m != "" && e["ACTION"] == "add" {
			h.forDevice(m)
		}
	}
}

// settle waits until no new hardware has shown up for a while
func (h *hardware) settle(most time.Duration) {
	h.mu.Lock()
	h.quiet = false
	h.mu.Unlock()
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		h.mu.Lock()
		still := time.Since(h.last) > 2500*time.Millisecond
		h.mu.Unlock()
		if still {
			break
		}
	}
	h.mu.Lock()
	h.quiet = true
	select {
	case <-h.changed:
	default:
	}
	h.mu.Unlock()
}

func (h *hardware) scan() {
	filepath.WalkDir("/sys/devices", func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Name() == "modalias" {
			h.forDevice(text(p))
		}
		return nil
	})
}

func (h *hardware) forDevice(modalias string) {
	h.mu.Lock()
	seen := h.tried[modalias]
	h.tried[modalias] = true
	h.mu.Unlock()
	if seen || modalias == "" {
		return
	}
	for _, m := range h.x.drivers(modalias) {
		h.load(m)
	}
}

// Some drivers have a second half that they would let a program fetch when they
// have looked at their chip. There is no such program here, so it comes along.
var halves = map[string][]string{
	"iwlwifi":  {"iwldvm", "iwlmvm"},
	"brcmfmac": {"brcmfmac_wcc", "brcmfmac_cyw", "brcmfmac_bca"},
}

func (h *hardware) load(name string) {
	h.loading.Lock()
	defer h.loading.Unlock()
	files := h.x.order(name)
	for _, more := range halves[name] {
		files = append(files, h.x.order(more)...)
	}
	for _, file := range files {
		h.mu.Lock()
		seen := h.tried["module "+file]
		h.tried["module "+file] = true
		h.mu.Unlock()
		if seen {
			continue
		}
		f, err := os.Open(filepath.Join(h.base, file))
		if err != nil {
			continue
		}
		flags := 0
		if strings.HasSuffix(file, ".xz") {
			flags = compressedModule
		}
		none := []byte{0}
		_, _, e := syscall.Syscall(sysFinitModule, f.Fd(), uintptr(unsafe.Pointer(&none[0])), uintptr(flags))
		f.Close()
		if e != 0 && e != syscall.EEXIST && e != syscall.ENODEV {
			if k, err := os.OpenFile("/dev/kmsg", os.O_WRONLY, 0); err == nil {
				fmt.Fprintf(k, "<4>plug: %s: %v\n", name, e)
				k.Close()
			}
		}
	}
}

// doing says which disk is being written.
func (h *hardware) doing() string {
	if o := h.opened.Load(); o != nil {
		return *o
	}
	return ""
}

// lock makes every disk read only in the kernel itself
func (h *hardware) lock() {
	h.locks.Lock()
	defer h.locks.Unlock()
	all, _ := os.ReadDir("/sys/block")
	for _, e := range all {
		if o := h.unlocked.Load(); o != nil && *o == e.Name() || text("/sys/block", e.Name(), "ro") == "1" {
			continue
		}
		if f, err := os.Open("/dev/" + e.Name()); err == nil {
			one := int32(1)
			syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), blkroset, uintptr(unsafe.Pointer(&one)))
			f.Close()
		}
	}
}

// refuse asks the kernel about each disk and each part of it: is it locked? For
// tests in a virtual computer the start line can say plug.prove. Then it also
// tries to write, the same bytes that are there, and must fail.
//
// The caller holds writing.
func (h *hardware) refuse() error {
	h.lock()
	prove := strings.Contains(" "+text("/proc/cmdline")+" ", " plug.prove ")
	all, _ := os.ReadDir("/sys/block")
	for _, e := range all {
		n := e.Name()
		if !isDisk("/sys", n) {
			continue
		}
		parts, _ := filepath.Glob("/sys/block/" + n + "/" + n + "*")
		for _, p := range append(parts, n) {
			if err := locked("/dev/"+filepath.Base(p), prove); err != nil {
				return err
			}
		}
	}
	return nil
}

func locked(dev string, prove bool) error {
	how := os.O_RDONLY
	if prove {
		how = os.O_RDWR
	}
	f, err := os.OpenFile(dev, how, 0)
	if err != nil {
		if prove && errors.Is(err, fs.ErrPermission) {
			return nil
		}
		return err
	}
	defer f.Close()
	ro := int32(0)
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), blkroget, uintptr(unsafe.Pointer(&ro))); e != 0 || ro == 0 {
		return fmt.Errorf("%s can be written", dev)
	}
	if prove {
		b := make([]byte, 512)
		if _, err := f.ReadAt(b, 0); err != nil {
			return err
		}
		if _, err := f.WriteAt(b, 0); !errors.Is(err, fs.ErrPermission) {
			return fmt.Errorf("%s: writing gave %v", dev, err)
		}
	}
	return nil
}

// memorySpeed reads memory with all processors for a third of a second
func memorySpeed(mb int) float64 {
	n := runtime.NumCPU()
	each := min(64, mb/4/n) << 20 / 8
	if each < 1<<20/8 {
		return 0
	}
	var wg sync.WaitGroup
	total := make([]float64, n)
	sums := make([]uint64, n)
	for c := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a := make([]uint64, each)
			for i := range a {
				a[i] = uint64(i)
			}
			start := time.Now()
			var s uint64
			rounds := 0
			for time.Since(start) < 330*time.Millisecond {
				for i := 0; i+8 <= len(a); i += 8 {
					s += a[i] + a[i+1] + a[i+2] + a[i+3] + a[i+4] + a[i+5] + a[i+6] + a[i+7]
				}
				rounds++
			}
			sums[c] = s
			total[c] = float64(rounds*each*8) / time.Since(start).Seconds() / 1e9
		}()
	}
	wg.Wait()
	runtime.KeepAlive(sums)
	var all float64
	for _, t := range total {
		all += t
	}
	runtime.GC()
	return float64(int(all*10)) / 10
}

// health asks the disk for its own numbers. Both questions only read.
func health(dev string) (wear, bool) {
	f, err := os.Open(dev)
	if err != nil {
		return wear{}, false
	}
	defer f.Close()
	data := make([]byte, 512)
	var pin runtime.Pinner // the kernel gets addresses, and Go may move what lies there
	defer pin.Unpin()
	if strings.Contains(dev, "nvme") {
		var c struct {
			op, flags    uint8
			res1         uint16
			nsid         uint32
			d2, d3       uint32
			meta, addr   uint64
			metaLen, len uint32
			d10, d11     uint32
			d12, d13     uint32
			d14, d15     uint32
			timeout, res uint32
		}
		pin.Pin(&data[0])
		c.op, c.nsid, c.addr, c.len = 2, 0xffffffff, uint64(uintptr(unsafe.Pointer(&data[0]))), 512
		c.d10, c.timeout = 127<<16|2, 3000
		_, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), nvmeAdminCommand, uintptr(unsafe.Pointer(&c)))
		runtime.KeepAlive(data)
		if e != 0 {
			return wear{}, false
		}
		return nvme(data)
	}
	// ATA "SMART READ DATA" (B0, D0) inside a SCSI command, PIO in, one block
	cmd := &[16]byte{0x85, 4 << 1, 0x0e, 0, 0xd0, 0, 1, 0, 0, 0, 0x4f, 0, 0xc2, 0, 0xb0, 0}
	sense := make([]byte, 32)
	var io struct {
		id, dir            int32
		cmdLen, senseLen   uint8
		iov                uint16
		len                uint32
		data, cmd, sense   uintptr
		timeout, flags     uint32
		pack               int32
		_                  int32
		usr                uintptr
		status, mask, msg  uint8
		wrote              uint8
		host, driver       uint16
		resid              int32
		duration, infoBits uint32
	}
	io.id, io.dir, io.cmdLen, io.senseLen, io.len, io.timeout = 'S', -3, 16, 32, 512, 5000
	pin.Pin(&data[0])
	pin.Pin(cmd)
	pin.Pin(&sense[0])
	io.data, io.cmd, io.sense = uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&cmd[0])), uintptr(unsafe.Pointer(&sense[0]))
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), sgIO, uintptr(unsafe.Pointer(&io)))
	runtime.KeepAlive(data)
	runtime.KeepAlive(sense)
	runtime.KeepAlive(cmd)
	if e != 0 || io.host != 0 {
		return wear{}, false
	}
	return ata(data)
}
