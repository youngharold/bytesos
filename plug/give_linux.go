package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"bytesos/ai"
	wire "bytesos/cable"
	"bytesos/door"
	"bytesos/internet"
)

const (
	onGive   = "on-give"
	giveUser = 60205
	giveRoom = "/run/give"
)

type giveOrder struct {
	Home    string
	Size    int64
	List    []byte // of its AI, see passOn
	ModelMB int64
	Files   []piece              // the open files behind the drive, in this order
	Alone   map[int]netip.Prefix `json:",omitempty"` // the cards without a router, see hold
}

// sealed is a file in memory that nobody can change any more
func sealed(b []byte) (*os.File, error) {
	const memfdCreate, canSeal, closes, addSeals, all = 319, 2, 1, 1033, 0xf
	name, err := syscall.BytePtrFromString("drive")
	if err != nil {
		return nil, err
	}
	n, _, e := syscall.Syscall(memfdCreate, uintptr(unsafe.Pointer(name)), canSeal|closes, 0)
	if e != 0 {
		return nil, e
	}
	f := os.NewFile(n, "drive")
	if _, err := f.Write(b); err != nil {
		f.Close()
		return nil, err
	}
	if _, _, e := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), addSeals, all); e != 0 {
		f.Close()
		return nil, e
	}
	return f, nil
}

// at is the address that a router has given to one of these cards
func (w *way) at(cards []string) (a netip.Addr, ok bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range cards {
		if l, has := w.have[c]; has && l.Address.IsValid() {
			return l.Address.Addr(), true
		}
	}
	return
}

// hold gives the cards for a cable an address of our own, for as long as somebody needs it. The
// kernel takes them back by itself when this program is not there any more. gone says that none of
// these cards is there any more.
func (h *hardware) hold(ctx context.Context) (alone map[int]netip.Prefix, gone func() bool, stop func(), err error) {
	names := wired("/sys", false)
	h.way.leave(names)
	var used []netip.Prefix
	all, _ := net.Interfaces()
	for _, c := range all {
		if slices.Contains(names, c.Name) {
			continue // what a router has said there does not count any more
		}
		at, _ := c.Addrs()
		for _, a := range at {
			if p, err := netip.ParsePrefix(a.String()); err == nil {
				used = append(used, p)
			}
		}
	}
	ours := ownNets(names, used)
	alone = map[int]netip.Prefix{}
	for name, at := range ours {
		c, err := net.InterfaceByName(name)
		if err != nil {
			continue
		}
		up(name)
		if err := internet.Take(c.Index, at, time.Minute); err != nil {
			note("%s takes no address: %v", name, err)
			continue
		}
		alone[c.Index] = at
	}
	ctx, end := context.WithCancel(ctx)
	over := make(chan bool)
	var none atomic.Bool
	go func() {
		defer close(over)
		defer func() { // nothing here may end the first program
			if r := recover(); r != nil {
				note("the straight cable: %v", r)
			}
		}()
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(2 * time.Second): // whoever had the card before may take its address along
			}
			left := len(alone)
			for i, at := range alone {
				if errors.Is(internet.Take(i, at, time.Minute), syscall.ENODEV) {
					left--
				}
			}
			none.Store(left == 0)
		}
	}()
	stop = func() {
		end()
		<-over
		for name := range ours {
			internet.Leave(name)
		}
		h.way.leave(nil)
	}
	if len(ours) == 0 {
		stop()
		return nil, nil, nil, errors.New("this computer is in networks that leave no numbers for one more")
	} else if len(alone) == 0 {
		stop()
		return nil, nil, nil, errors.New("this computer has no network card for a cable that works")
	}
	return alone, none.Load, stop, nil
}

// startOther starts another computer over the network cable
func (h *hardware) startOther(f *face) error {
	name, own, err := h.own()
	if err != nil {
		return err
	} else if name == "" {
		return errors.New("BytesOS must be on a disk of this computer first")
	}
	if len(wired("/sys", false)) == 0 {
		return errors.New("this computer has no network card for a cable that works")
	}
	// The other one asks by the old kind of address. A router gives us one that fits, or we take one
	h.way.set(true)
	defer func() { h.way.set(h.far.now() != strong{}) }()
	var alone map[int]netip.Prefix
	gone := func() bool { return false }
	_, err = waiting(f, "an address", "I ask the router for an address.", func(ctx context.Context) (string, error) {
		if len(onCable(ctx)) == 0 {
			return "", errors.Join(ctx.Err(), errors.New("nothing answers at the other end of the network cable"))
		}
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(200 * time.Millisecond) {
			if _, ok := h.way.at(wired("/sys", true)); ok {
				return "", nil
			}
		}
		return "", errors.Join(ctx.Err(), errors.New("no router on the network cable has given an address to this computer"))
	})
	if errors.Is(err, context.Canceled) {
		return nil
	} else if err != nil {
		if n, ok := f.choose(isStraight(err.Error()), 2); !ok || n != 0 {
			return nil // also when nobody is there: two that give out addresses would disturb each other
		}
		if _, late := h.way.at(wired("/sys", true)); late { // a router has answered while the question was there
			note("starting another computer: there is a router after all")
		} else {
			note("starting another computer: without a router, the cable goes straight to it")
			var stop func()
			if alone, gone, stop, err = h.hold(context.Background()); err != nil {
				return err
			}
			defer stop()
		}
	}
	end := f.hold(sheet("One moment", "I read the system from the disk of this computer."))
	files, order, err := h.toGive(name, own, f.shop.Load(), alone)
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	if end(); err != nil {
		return err
	}
	c, group, err := helper{mode: onGive, room: giveRoom, user: giveUser, rights: []uintptr{lowPort}, group: "give", share: "100000 100000"}.ready(order)
	if err != nil {
		return err
	}
	defer group.Close()
	c.ExtraFiles = files
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	stop := sync.OnceFunc(func() { c.Process.Kill(); c.Wait() })
	defer stop()

	var mu sync.Mutex
	var said []string
	var why string
	var done, whole, clever, over bool
	news := make(chan bool, 1)
	go func() {
		defer func() { // nothing here may end the first program
			if r := recover(); r != nil {
				note("starting another computer: %v", r)
			}
			mu.Lock()
			over = true
			mu.Unlock()
			select {
			case news <- true:
			default:
			}
		}()
		for in := bufio.NewReaderSize(out, 4096); ; { // a line that does not end ends the helper
			b, err := in.ReadSlice('\n')
			var g given
			if err != nil || json.Unmarshal(b, &g) != nil {
				return
			}
			mu.Lock()
			if g.Say != "" {
				said = append(said[max(0, len(said)-3):], printable(g.Say, 200)) // the last four
				note("starting another computer: %s", said[len(said)-1])
			}
			done, whole, clever = done || g.Done, whole || g.Whole, clever || g.AI
			if g.Error != "" {
				why = printable(g.Error, 400)
			}
			mu.Unlock()
			select {
			case news <- true:
			default:
			}
			time.Sleep(50 * time.Millisecond)
		}
	}()
	for {
		mu.Lock()
		page, ended, bad, good := giving(said, done, whole, clever, alone != nil), over, why, done
		mu.Unlock()
		if ended {
			if bad == "" && !good {
				bad = "the part that starts other computers has ended too early"
			}
			if bad != "" {
				return errors.New(bad)
			}
			return nil
		} else if gone() {
			return errors.New("the network card for this cable is gone")
		}
		if f.ask(page, time.Hour, func() bool {
			select {
			case <-news:
				return true
			default:
				return gone()
			}
		}) == escape {
			return nil
		}
	}
}

// toGive is the drive, and the files of the AI that works here
func (h *hardware) toGive(name string, own Own, shop *workshop, alone map[int]netip.Prefix) (files []*os.File, order []byte, err error) {
	d, err := os.Open("/dev/" + name)
	if err != nil {
		return nil, nil, err
	}
	defer d.Close()
	b, err := driveOn(d, int64(memory(text("/proc/meminfo")))<<20/3) // for a moment it is there twice
	if err != nil {
		return nil, nil, err
	}
	defer debug.FreeOSMemory()
	drive, err := sealed(b)
	if err != nil {
		return nil, nil, err
	}
	files = append(files, drive)
	o := giveOrder{Size: int64(len(b)), Alone: alone}
	if v, err := ai.Version(text("/proc/cpuinfo")); err == nil && shop != nil {
		if w := shop.running(aiName); w != nil {
			o.List, o.ModelMB, o.Files = passOn(w.job, v, func(sum string) int64 {
				if i, err := os.Stat(shop.file(sum)); err == nil {
					return i.Size()
				}
				return 0
			})
			for _, p := range o.Files {
				part, err := os.Open(shop.file(p.Sum))
				if err != nil {
					return files, nil, err
				}
				files = append(files, part)
			}
		}
	}
	if o.Home = own.Home; o.Home == "" {
		if g := h.guestNow(); g != nil {
			o.Home = door.Name(g)
		}
	}
	order, err = json.Marshal(o)
	return files, order, err
}

// giveMain is the helper that talks to the other computer. It sees nothing of this one but
// what it gives away: a copy of the drive, and the files of the AI.
func giveMain() {
	debug.SetMemoryLimit(90 << 20)
	var mu sync.Mutex
	say := func(g given) {
		mu.Lock()
		defer mu.Unlock()
		if json.NewEncoder(os.Stdout).Encode(g) != nil {
			os.Exit(1) // nobody is there any more
		}
	}
	end := func(err error) {
		if err != nil {
			say(given{Error: err.Error()})
		}
		os.Exit(0)
	}
	var o giveOrder
	if err := json.NewDecoder(os.Stdin).Decode(&o); err != nil {
		end(err)
	}
	if err := lockHelper(giveUser, slices.Concat(airAsks, giveAsks), giveSockets, nil); err != nil {
		end(fmt.Errorf("it could not be locked in: %w", err))
	}
	g := wire.Give{Parts: map[string]wire.Part{}, Alone: map[int]net.IPNet{}}
	for i, p := range o.Alone {
		g.Alone[i] = net.IPNet{IP: p.Addr().AsSlice(), Mask: net.CIDRMask(p.Bits(), 32)}
	}
	if len(o.Files) > 0 {
		var b []byte
		var l load
		b, g.AI = wire.AIList(o.List, o.ModelMB)
		_, sum, _ := strings.Cut(g.AI, ":")
		g.Parts[sum] = wire.Part{Of: bytes.NewReader(b), Size: int64(len(b))}
		json.Unmarshal(o.List, &l)
		for i, p := range o.Files {
			say := ""
			if l["model"].Sum == p.Sum {
				say = wire.Arrived("model")
			}
			g.Parts[p.Sum] = wire.Part{Of: os.NewFile(uintptr(4+i), "part"), Size: p.Size, Say: say}
		}
	}
	g.Drive, g.Size, g.Home = os.NewFile(3, "drive"), o.Size, o.Home
	g.Tell, g.Done = func(s string) { say(given{Say: s}) }, func(whole bool) { say(given{Done: true, Whole: whole, AI: g.AI != ""}) }
	end(g.Start(context.Background()))
}

var (
	giveAsks    = []int{syscall.SYS_PREAD64, syscall.SYS_CONNECT, syscall.SYS_LISTEN, syscall.SYS_ACCEPT4, syscall.SYS_GETPEERNAME, syscall.SYS_RECVMSG, syscall.SYS_SENDMSG}
	giveSockets = []kind{{syscall.AF_NETLINK, []uint32{syscall.NETLINK_ROUTE}}, {of: syscall.AF_INET}, {of: syscall.AF_INET6}}
)

// onCable gives the cards with a cable in them. A computer without a home has not switched
// them on yet, and then they need some seconds until they notice their cable
func onCable(ctx context.Context) (names []string) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		for _, name := range wired("/sys", false) {
			up(name)
		}
		if names = wired("/sys", true); len(names) > 0 || ctx.Err() != nil || time.Now().After(end) {
			return
		}
	}
}

// again tries for ten seconds: a card that was just switched on needs a moment until its
// address is good
func again(ctx context.Context, do func() error) error {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(time.Second) {
		if err := do(); err == nil || ctx.Err() != nil || time.Now().After(end) {
			return err
		}
	}
}

// sayRuns tells the computer that has started this one over the cable that BytesOS runs here. Else that one
// thinks at our next start that this one came to nothing, and lets us go another way
func sayRuns() {
	from := startWord(text("/proc/cmdline"), wire.From)
	mark := startWord(text("/proc/cmdline"), wire.Mark)
	if from == "" || mark == "" {
		return
	}
	defer func() {
		if r := recover(); r != nil { // it is only a word, and this is the first program
			note("saying that it runs: %v", r)
		}
	}()
	for range 10 {
		if wire.Runs(context.Background(), from, mark, onCable(context.Background())) == nil {
			return
		}
		time.Sleep(10 * time.Second)
	}
}

// fetched is the drive for a computer that was started over its cable
func fetched(ctx context.Context) ([]byte, error) {
	from := startWord(text("/proc/cmdline"), wire.From)
	var b []byte
	if err := again(ctx, func() (err error) {
		b, err = wire.Fetch(ctx, from, onCable(ctx), min(mostSystem, int64(memory(text("/proc/meminfo")))<<20/2))
		return err
	}); err != nil {
		return nil, err
	}
	if m := startWord(text("/proc/cmdline"), buildMark); m != "" && !bytes.Contains(b, []byte(" "+buildMark+m+" ")) {
		return nil, errors.New("the drive that arrived has another BytesOS than the one that runs here")
	}
	return b, nil
}
