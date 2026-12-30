// plug is the first and only program on a computer that was started from the
// plug. It locks the disks, looks at the hardware and says what it found.
package main

import (
	"bytes"
	"context"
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
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"bytesos/cable"
	"bytesos/door"
	"bytesos/programs/keep"
	cells "bytesos/programs/room"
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
	if len(os.Args) == 2 { // one of its helpers, see helper_linux.go
		switch os.Args[1] {
		case onAir:
			airMain()
		case onWay:
			wayMain()
		case onAsk:
			farMain()
		case onDisk:
			diskMain()
		case onPut:
			putMain()
		case onGive:
			giveMain()
		case onRun:
			runMain()
		}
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
	go tellLog()
	syscall.Reboot(syscall.LINUX_REBOOT_CMD_CAD_OFF) // Ctrl+Alt+Del comes to us
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT)
	screen, _ := os.OpenFile("/dev/tty1", os.O_RDWR, 0)
	keys := &presses{c: make(chan byte, 1)}
	f := newFace(screen, keys)
	go readKeys(screen, f.typed)
	var d *doorway
	var lasting atomic.Pointer[doorway]
	show := func(r Report, done, met bool, code, doing string) {
		l := lasting.Load()
		r.In = d != nil && d.isIn() || l != nil && l.isIn()
		f.show(lookOf(r, done, met, code, doing), page(r, done, met, code, doing))
	}
	show(Report{}, false, false, "", "")
	go f.run()

	// The clock first: a driver that never comes back would stop everything below.
	// Without a report after ten minutes nobody winds it any more. That is long, but
	// a dying disk may need minutes for its answers, and it is read before
	var reported atomic.Bool
	var runs sync.Once
	began, frozen := time.Now(), strings.Contains(" "+text("/proc/cmdline")+" ", " plug.freeze ") // for tools/freeze-test.sh
	go alive(func() bool {
		return (!frozen || time.Since(began) < 20*time.Second) && (reported.Load() || time.Since(began) < 10*time.Minute)
	})

	h := newHardware(f.touch)
	h.settle(12 * time.Second)
	h.signs.say(cable.SignAwake)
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
		if h.busy() {
			return errBusy
		}
		guest := ""
		if k := h.guestNow(); k != nil {
			guest = door.Name(k)
		}
		return startNext(kernel, system, place, guest)
	}
	d = &doorway{root: "/", next: next, writing: h.busy, hears: h.hears, tag: h.tag, call: h.call, news: fresh, onDisk: h.onDisk, made: func(o Own, here, hand bool) {
		h.made.Store(&o.Key)
		h.home.Store(&o.Key)
		h.byPhone.Store(!here && phoneThere())
		// Whoever sits here has the say at once, and nobody from afar has had a door in this
		// start. The phone on the cable is the same, as long as it has let nobody else in
		if here || hand && h.led.Load() && h.guestNow() == nil && !d.isIn() { // on a stick stands whose it is
			h.key.Store(&o.Key)
		}
	}}
	d.disks = func() []Disk {
		if all := h.disks.Load(); all != nil {
			return withEnds("/sys", *all)
		}
		return nil
	}
	d.bring = func() (*workshop, string) {
		is := func(p *atomic.Pointer[string]) string {
			if s := p.Load(); s != nil {
				return *s
			}
			return ""
		}
		shop := f.shop.Load()
		ok, never := mayBring(h.byPhone.Load(), shop != nil, h.noShop.Load(), is(&h.made), is(&h.key), is(&h.shelved))
		if !ok {
			return nil, never
		}
		return shop, ""
	}
	d.windows = func(ctx context.Context) (string, error) {
		all, err := h.inside(ctx)
		return wordsOf(all), err
	}
	d.files = func(ctx context.Context, w io.Writer) (bool, error) { return h.files(ctx, f, w) }
	d.takeOver()
	d.how = h.how
	air := newAir()
	if err := air.bring("/wifi.next"); err != nil {
		note("the Wi-Fi of the stick: %v", err)
	}
	go air.run(h.load, h.again)
	h.far, h.way = &far{}, newWay()
	h.facts.Store(new(string))
	h.found.Store(new(string))
	if err := h.far.bring("/far.next"); err != nil {
		note("the stronger AI of the system before: %v", err)
	}
	h.rooms = &cells.Rooms{New: newRoom}
	h.programs = keep.New(h.rooms, h.keepLittles, note)
	if err := h.programs.Bring("/programs.next"); err != nil {
		note("the programs of the system before: %v", err)
	}
	d.programs = h.programs
	d.receive = func(ctx context.Context, l keep.Program, most int) (string, error) { return h.receive(ctx, f, l, most) }
	last := h.programs.Save
	leavingPrograms.Store(&last)
	f.programs.Store(h.programs)
	h.way.set(h.far.now() != strong{})
	go h.way.run(air)
	code := func() string { // only one of the two doors is there for a new home
		if l := lasting.Load(); d.code() == "" && l != nil {
			return l.code()
		}
		return d.code()
	}
	if k := guestOf(text("/proc/cmdline")); k != nil {
		h.guest.Store(&k)
	}
	air.near = func(card string) bool {
		return slices.ContainsFunc(cards("/sys"), func(c Card) bool { return c.Name == card && c.Kind == "plug" })
	}
	// The key of a Wi-Fi goes only to an installation of the same home. The phone
	// says whom it has let in. With a stick there is one home, and it is here itself
	d.far = h.far
	d.air, d.join = air, func(n network, proved bool, home string) (bool, error) {
		if guest := h.guestNow(); guest != nil {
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
	if guest := h.guestNow(); guest != nil && d.phone == nil {
		d.phone = guest
	}
	d.over = func() bool { // the installation of this home has its own door
		l := lasting.Load()
		return h.guestNow() != nil && l != nil && !l.old
	}
	var shop *workshop
	aiMB, _ := carriesAI(text("/proc/cmdline"))
	works := func() bool { // there is a place where programs can run
		if shop == nil {
			var err error
			if shop, err = newWorkshop(fresh); err != nil {
				note("no programs can run here: %v", err)
				shop = nil
				h.noShop.Store(true)
				return false
			}
			shop.say = note
			h.noShop.Store(false)
			f.shop.Store(shop)
		}
		return true
	}
	awake := func(r *Report) {
		r.ahead = h.ahead.Load()
		runs := shop.names()
		r.Brain, r.Wakes = h.brain.says(aiMB, startedOver(overCable), text("/proc/cpuinfo"), r.MemoryMB, runs)
		// The AI is the computer's own, whoever has woken it
		r.Asks, r.Waits = slices.Contains(runs, aiName), shop.waitsFor()
		r.Works = slices.DeleteFunc(runs, func(n string) bool { return n == aiName })
		if why := shop.ails(aiName, r.Brain == ""); why == soon {
			r.Brain, r.Wakes = "It starts in a moment", false
		} else if why != "" {
			r.Brain, r.Wakes = "It does not run: "+why, false
		}
	}
	// whoever asks hears it, too: an AI wakes up long after the first look
	post := func(r Report) { b := forPhone(r); now.Store(&b) }
	var speed float64
	go func() {
		// Not before the first report: an old computer may take a while to collect
		// enough chance for a key
		<-ready
		door.WaitForChance()
		d.mu.Lock()
		if d.key == nil {
			if _, k, err := ed25519.GenerateKey(rand.Reader); err == nil { // another one at every start
				d.key = k
			}
		}
		d.mu.Unlock()
		serveCable(func() []byte { return *now.Load() }, func() {
			if !met.Swap(true) {
				fresh()
			}
		}, d, &lasting, h, air, &mirror{d: d, show: h.showOn(f)})
	}()
	for {
		r := look("/")
		if speed == 0 { // once, it needs a lot of memory for a moment
			speed = memorySpeed(r.MemoryMB)
		}
		r.ReadGBs = speed
		for i, p := range r.Missing {
			r.Missing[i].File = len(h.x.drivers(p.alias)) > 0
		}
		if h.cores, h.memoryMB = r.Cores, r.MemoryMB; aiMB > 0 && !works() {
			aiMB = 0
		}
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
			r.Air = r.Air || c.Name != "" && c.Kind == "Wi-Fi"
		}
		r.Place, r.Stick, r.Led, r.Cabled = placeNow(), h.guestNow() != nil, h.led.Load(), startedOver(overCable)
		var own Own
		var two error
		turn := h.whose.at()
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
		if r.Own != "" && !h.far.knows(own) && !h.guestOf(own) {
			if s, err := farOf(r.Own, own); err != nil {
				note("the stronger AI on %s: %v", r.Own, err)
			} else {
				h.far.load(own, s)
				if h.far.now() != (strong{}) { // nobody closes it here: somebody may just be trying a new one
					h.way.set(true)
				}
			}
		}
		if r.Own != "" && !h.programs.Knows(own.Key) && !h.guestOf(own) {
			if all, err := littlesOf(r.Own, own); err != nil {
				note("the programs on %s: %v", r.Own, err)
			} else if _, err := h.programs.Join(own.Key, all); err != nil {
				note("the programs on %s: %v", r.Own, err)
			}
		}
		r.Strong = h.far.now().name()
		r.Windows, r.Hidden = hasWindows(r.Disks), hidden("/sys")
		is := tag{}
		if r.Own != "" {
			var err error
			if is, err = tagOf(r.Own, own); err != nil {
				note("the name on %s: %v", r.Own, err)
			}
		}
		if a, ok := is.ahead(time.Now()); ok {
			h.ahead.CompareAndSwap(nil, &a)
			h.noted.CompareAndSwap(nil, &a)
		} else if r.Windows { // its clock is on the time of the place, and stays there when Windows is gone
			h.ahead.CompareAndSwap(nil, new(time.Duration))
		}
		h.turnAs(is, f)
		r.Called, r.Tall = is.Name, tall()
		if !r.Windows { // it is gone, or BytesOS is there now
			h.found.Store(new(string))
		}
		r.Found = *h.found.Load()
		if o := h.did.Load(); o != nil {
			r.Changed = *o
		}
		made := h.made.Load()
		r.Alone, r.Made = r.Own != "" && own.Home == "", made != nil && r.Own != "" && *made == own.Key && r.Changed != "" && h.led.Load()
		r.Open = two == nil && (r.Own == "" && h.led.Load() && !r.Stick && d.whom() == "" || r.Alone) && !slices.ContainsFunc(r.Network, func(c Card) bool { return c.Kind == "plug" })
		// Started from a stick it may be somebody else's until now, and the next one would get that home
		r.Gives = r.Own != "" && !h.led.Load() && two == nil && len(wired("/sys", false)) > 0
		r.Room = (r.Own == "" || h.led.Load()) && !r.Made && two == nil && len(fitting(r.Disks, func(n string) bool { return built("/sys", n) })) > 0
		if r.Room {
			for i := range r.Disks {
				r.Disks[i].Fits = len(fitting(r.Disks[i:i+1], func(n string) bool { return built("/sys", n) })) > 0
			}
		}
		// The phone has done its work here and is gone: nobody has to come back for the first start
		var goes <-chan time.Time
		gone := func() bool {
			return r.Made && h.byPhone.Load() && !phoneThere() && h.guestNow() == nil && !r.Cabled && !h.busy() && h.still() && d.quiet() && lasting.Load().quiet() && f.idle(time.Minute)
		}
		r.ByPhone, r.Goes = h.byPhone.Load(), gone()
		if r.Goes {
			goes = time.After(goesAfter)
		} else if r.Made && r.ByPhone {
			goes = time.After(goesLook)
		}
		awake(&r)
		how := h.how()
		r.Way, r.Without = how.Number, how.Without
		b := forPhone(r)
		if now.Swap(&b) == nil {
			close(ready)
		}
		disks := slices.Clone(r.Disks)
		h.disks.Store(&disks)
		tell(append(b, '\n'))
		reported.Store(true)
		h.signs.say(cable.SignSeen)
		h.signs.end()
		runs.Do(func() { go sayRuns() })
		// While a system is being written, the disk may say already whose it is, and we do
		// not know it yet. We look again when that is done
		if r.Own != "" && h.doing() == "" {
			h.home.Store(&own.Key)
			whose := own.owners()
			h.whose.read(own, turn)
			// Its jobs are there also when it has no home yet: the AI may have come with
			// the stick
			mine := h.belongs(own)
			mayBeWoken.Store(mine && own.Home != "")
			if mine && works() && shop.belongsTo(own.mark(), h.woken.Load()) {
				if shop.disk == nil {
					shop.disk, shop.read, shop.lay, shop.forgets = h.shelf, h.shelfRead, h.lay, forgetPages
					last := shop.settled
					beforeLeaving.Store(&last)
				}
				h.shelved.Store(&own.Key)
				wait := ""
				if h.led.Load() || plugged() {
					wait = "it waits, because this computer did not start from its own disk"
				}
				go shop.goOn(wait)
			}
			l, err := own.lasting(d)
			if err == nil {
				l.over = func() bool {
					return *h.home.Load() != own.Key || !h.whose.is(whose) || l.old && h.led.Load()
				}
			}
			if err == nil && !mine {
				// The door of the old home closes and the new one opens, but only to say
				// hello and to restart this computer. What the old home had running ends
				if o := lasting.Swap(l); o != nil && o.over() {
					note("%v", errMoved)
				}
				if shop != nil {
					shop.close()
				}
			} else if err == nil && mine {
				l.keep, l.old = h.keep, made == nil || *made != own.Key
				if works() {
					l.work = shop
					shop.callsAs(l.key, dialNear)
				}
				l.air, l.join = air, func(n network, proved bool, _ string) (bool, error) { return h.join(air, n, proved, h.belongs) }
				l.news, l.rest, l.receive, l.obey = fresh, h.rest, d.receive, h.obey
				l.seen = func() { // home was here
					select {
					case reached <- true:
					default:
					}
				}
				lasting.Store(l)
			}
		}
		awake(&r)
		post(r)
		show(r, true, met.Load(), code(), h.doing())
	wait:
		for {
			select {
			case <-stop:
				if !h.busy() {
					leave(syscall.LINUX_REBOOT_CMD_RESTART)
				}
			case <-goes:
				switch {
				case !r.Goes && !gone():
					goes = time.After(goesLook)
					continue
				case r.Goes && gone():
					note("BytesOS is on the disk and the phone is gone, so it starts from there")
					leave(syscall.LINUX_REBOOT_CMD_RESTART)
				case r.Goes && !f.idle(goesAfter): // somebody wants it to stay
					h.byPhone.Store(false)
				}
				break wait
			case k := <-keys.c:
				if r.Goes {
					h.byPhone.Store(false)
					break wait
				}
				if h.busy() {
					continue
				}
				switch k {
				case 'o':
					leave(syscall.LINUX_REBOOT_CMD_POWER_OFF)
				case 'r':
					leave(syscall.LINUX_REBOOT_CMD_RESTART)
				case 'l':
					show(Report{}, false, false, "", "")
					break wait
				case 't':
					if r.Tall {
						h.turnOn(f)
					}
				case 'a':
					if r.Wakes {
						go h.wake(shop, false)
					}
				case 'i', 'h', 'w', 'k', 's', 'c', 'f', 'b', 'n', 'm':
					if k == 'm' || k == 'i' && r.Room || k == 'h' && r.Open || k == 'w' && r.Air || k == 'k' || k == 's' && r.Strong != "" || (k == 'c' || k == 'f') && r.Windows || k == 'b' && r.Rises || k == 'n' && r.Gives {
						facts := factsOf(lookOf(r, true, met.Load(), code(), ""))
						h.facts.Store(&facts)
						h.setUp(k, f, d)
					}
				}
			case <-first:
				awake(&r)
				post(r)
				show(r, true, met.Load(), code(), h.doing())
			case <-h.changed:
				h.settle(3 * time.Second)
				break wait
			}
		}
	}
}

var ready = make(chan bool) // there is a first report

// serveCable serves the phone on every network card that is a plug. On the others an
// installed computer listens to its home, see lasting.go.
// With a stick that says whose it is, they listen to that home until there is an
// installation. And they listen to everybody while somebody at the keyboard wants it.
func serveCable(report func() []byte, met func(), d *doorway, lasting *atomic.Pointer[doorway], h *hardware, air *air, screen *mirror) {
	<-ready
	busy := map[string]bool{}
	ejected := map[string]int{}
	all := func(w io.Writer) error { return machine("/", w, report(), kernelLog()) }
	gone := make(chan string)
	for {
		for _, c := range cards("/sys") {
			l, w := lasting.Load(), h.window.Load()
			if l != nil && l.over() {
				l = nil
			}
			if c.Name == "" { // a chip without a driver
				continue
			}
			still := func() bool { return true }
			if c.Kind == "Wi-Fi" { // its station switches it on, see wifi_linux.go
				still = func() bool { return air.isUp(c.Name) }
			}
			if c.Kind != "plug" && l == nil {
				if w != nil {
					l = w
					up := still
					still = func() bool { return h.window.Load() == w && up() }
				} else if h.guestNow() != nil && d.mine() != nil {
					l = d
				}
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
					if d.mine() != nil {
						ctx, stop := context.WithCancel(context.Background())
						defer stop()
						note("the door is closed: %v", d.serve(own, screen.on(ctx, d.handler(report, kernelLog, all)), end))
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
func startNext(kernel, system, place, guest string) error {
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
	line := append([]byte(nextLine(text("/proc/cmdline"), place, guest)), 0)
	if _, _, e := syscall.Syscall6(sysKexecFileLoad, k.Fd(), s.Fd(), uintptr(len(line)), uintptr(unsafe.Pointer(&line[0])), 0, 0); e != 0 {
		return fmt.Errorf("the kernel does not take it: %w", e)
	}
	go func() {
		time.Sleep(time.Second) // so that home still gets the answer
		leave(rebootKexec)
	}()
	return nil
}

// leavingPrograms writes down what the small programs remember
var leavingPrograms atomic.Pointer[func()]

// beforeLeaving is what has to be written down when this computer stops on purpose
var beforeLeaving atomic.Pointer[func()]

func leave(how int) {
	if how != syscall.LINUX_REBOOT_CMD_POWER_OFF {
		go func() { // the kernel asks every driver to stop, and one that hangs would keep all of them waiting
			time.Sleep(time.Minute)
			os.WriteFile("/proc/sysrq-trigger", []byte("b"), 0)
		}()
	}
	if last := leavingPrograms.Load(); last != nil {
		done := make(chan bool)
		go func() { (*last)(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	if last := beforeLeaving.Load(); last != nil {
		done := make(chan bool)
		go func() { (*last)(); close(done) }()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}
	if how == syscall.LINUX_REBOOT_CMD_POWER_OFF && mayBeWoken.Load() {
		done := make(chan bool)
		go func() { listenOff(); close(done) }()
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
	if f := listener(); f != nil {
		f.Write(append([]byte("\r\nREPORT "), b...))
		f.Close()
	}
}

func listener() *os.File {
	for _, w := range strings.Fields(text("/proc/cmdline")) {
		if p, ok := strings.CutPrefix(w, "plug.report="); ok {
			if f, err := os.OpenFile("/dev/"+filepath.Base(p), os.O_WRONLY|syscall.O_NOCTTY, 0); err == nil {
				return f
			}
		}
	}
	return nil
}

// tellLog sends the log there too, so that the tests see each complaint of the kernel
func tellLog() {
	f := listener()
	if f == nil {
		return
	}
	k, err := os.Open("/dev/kmsg")
	if err != nil {
		return
	}
	for b := make([]byte, 8<<10); ; {
		n, err := k.Read(b) // one message at a time
		if err != nil {     // some were lost, or there is no log
			time.Sleep(100 * time.Millisecond)
			continue
		}
		how, s, _ := strings.Cut(string(b[:n]), ";")
		if n, err := strconv.Atoi(strings.SplitN(how, ",", 2)[0]); err != nil || n&7 > 5 { // everyday words
			continue
		}
		s, _, _ = strings.Cut(s, "\n")
		f.WriteString("LOG " + s + "\r\n")
	}
}

func readKeys(f *os.File, out func([]byte)) {
	if f == nil {
		return
	}
	var t syscall.Termios
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), tcgets, uintptr(unsafe.Pointer(&t))); e == 0 {
		t.Lflag &^= icanon | echoInput
		t.Iflag &^= ixon // Ctrl+S would stop the screen
		syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), tcsets, uintptr(unsafe.Pointer(&t)))
	}
	b, rest := make([]byte, 64), []byte(nil)
	for {
		n, err := f.Read(b)
		if err != nil {
			time.Sleep(time.Second)
			continue
		}
		var now []byte
		if now, rest = whole(append(rest, b[:n]...), n == len(b)); len(now) > 0 {
			out(slices.Clone(now))
		}
	}
}

// goesAfter is how long somebody has to say that this computer shall stay as it is
const (
	goesAfter = 15 * time.Second
	goesLook  = 3 * time.Second // is the phone still there?
)

// hardware loads the drivers for what is there and locks every disk that shows up
type hardware struct {
	touched   func(touch) // what to do when a finger is on the screen
	x         index
	base      string
	mu        sync.Mutex
	loading   sync.Mutex // a driver may need one that is still on its way in
	windows   sync.Mutex // one after the other gets a number, see stays_linux.go
	trying    sync.Mutex // a program that was sent, through whichever door
	tried     map[string]bool
	stuck     []stuck // see signs_linux.go
	signs     speaker
	last      time.Time // when something new was seen
	changed   chan bool
	quiet     bool
	opened    atomic.Pointer[string]        // the one disk that may be written now
	did       atomic.Pointer[string]        // the last one that was
	key       atomic.Pointer[string]        // of the installation that was there when this computer started
	home      atomic.Pointer[string]        // of the one that is there now
	whose     whose                         // the home and the phone of that one
	byPhone   atomic.Bool                   // the phone on the cable has put BytesOS on its disk
	noShop    atomic.Bool                   // no program can run in this start
	led       atomic.Bool                   // the phone or a stick started this computer
	ahead     atomic.Pointer[time.Duration] // the clock on the wall, see clock.go
	noted     atomic.Pointer[time.Duration] // and what is written down about it
	noting    atomic.Bool                   // it is being written down
	turned    atomic.Int32                  // the direction somebody has chosen for the picture, see turn_linux.go
	broken    atomic.Pointer[[]string]      // parts without their first sector, see mend.go
	ill       atomic.Pointer[[]ailing]      // and each Windows that should check its disk
	made      atomic.Pointer[string]        // of the one that was made since this computer started
	disks     atomic.Pointer[[]Disk]        // as the last report has them
	shelved   atomic.Pointer[string]        // of the one whose disk can keep jobs
	job       sync.Mutex                    // one disk at a time gets BytesOS, and none while its files are being saved
	saving    atomic.Bool                   // that is what happens now
	mending   atomic.Bool                   // one sector is being written, see mend_linux.go
	stickOpen atomic.Pointer[string]        // the USB drive that they go to. It is not locked
	woken     atomic.Pointer[work]          // the AI that came with the stick in this start
	stick     sync.Mutex                    // one at a time opens the drive that started this computer
	brain     brain
	cores     int
	memoryMB  int
	writing   sync.Mutex
	unlocked  atomic.Pointer[string]            // while its first bytes to its last are written
	locks     sync.Mutex                        // one locks or unlocks at a time
	setting   atomic.Bool                       // somebody sets something up at the screen
	guest     atomic.Pointer[ed25519.PublicKey] // see guestNow
	window    atomic.Pointer[doorway]           // for a new home, see letIn
	redraw    func()
	far       *far           // the stronger AI that it may ask
	programs  *keep.Programs // small ones that it has written for somebody
	rooms     *cells.Rooms
	way       *way                   // into the internet, for that one
	facts     atomic.Pointer[string] // about this computer, for whoever is asked
	found     atomic.Pointer[string] // about the Windows on its disk, once somebody wanted to know
	looks     atomic.Int32           // whoever reads there now
}

func newHardware(touched func(touch)) *hardware {
	h := &hardware{touched: touched, tried: map[string]bool{}, last: time.Now(), changed: make(chan bool, 1)}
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
	how := cable.WayOf(text("/proc/cmdline"))
	for _, d := range how.Without {
		h.tried["module "+h.x.file[d]] = true
		note("the driver %s stays out, this computer stood still with it", d)
	}
	go h.listen(s)
	// The clocks that start a frozen computer again come first: a driver after them may hang. The
	// phone hears nothing yet when one of them does, so the last way goes without
	if how.Number < cable.Ways {
		for _, m := range []string{"lpc_ich", "i2c_i801", "iTCO_wdt", "sp5100_tco", "wdat_wdt"} {
			h.load(m)
		}
	}
	hangForTest("plug.hang=", "start")
	h.ports()
	if startedOver(carried) && guestOf(text("/proc/cmdline")) == nil { // a stick hears no signs
		h.signs.find(3 * time.Second)
		h.signs.say(cable.SignRuns)
	}
	for _, m := range []string{"sd_mod", "efivarfs", "coretemp", "k10temp", "intel_rapl_msr", "acpi_cpufreq"} {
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
			all, _ := filepath.Glob("/dev/input/event*")
			for _, d := range all {
				go h.finger(strings.TrimPrefix(d, "/dev/"))
			}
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
		if e["SUBSYSTEM"] == "input" && e["ACTION"] == "add" {
			go h.finger(e["DEVNAME"])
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

func (h *hardware) load(name string) { h.loadWith(name, "") }

// loadWith also tells the driver what it wants to know
func (h *hardware) loadWith(name, say string) {
	h.loading.Lock()
	defer h.loading.Unlock()
	files := h.x.order(name)
	its := len(files) - 1
	for _, more := range halves[name] {
		files = append(files, h.x.order(more)...)
	}
	for i, file := range files {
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
		line := []byte{0}
		if i == its {
			line = append([]byte(say), 0)
		}
		e, _ := h.insert(f, line, flags, moduleName(file))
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
		open := func(p *atomic.Pointer[string]) bool { o := p.Load(); return o != nil && *o == e.Name() }
		if open(&h.unlocked) || open(&h.stickOpen) || text("/sys/block", e.Name(), "ro") == "1" {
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
		if o := h.stickOpen.Load(); !isDisk("/sys", n) || o != nil && *o == n {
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
		if _, err := f.ReadAt(b, 0); err != nil { // a dead sector. The kernel has said already that it is locked
			return nil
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
