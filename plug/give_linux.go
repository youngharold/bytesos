package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"bytesos/ai"
	wire "bytesos/cable"
	"bytesos/door"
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
	Files   []piece // the open files behind the drive, in this order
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

// startOther starts another computer over the network cable
func (h *hardware) startOther(f *face) error {
	name, own, err := h.own()
	if err != nil {
		return err
	} else if name == "" {
		return errors.New("BytesOS must be on a disk of this computer first")
	}
	// The other one asks by the old kind of address. Only a router can give us one that fits
	h.way.set(true)
	defer func() { h.way.set(h.far.now() != strong{}) }()
	if _, err := waiting(f, "an address", "I ask the router for an address.", func(ctx context.Context) (string, error) {
		if len(onCable(ctx)) == 0 {
			return "", errors.Join(ctx.Err(), errors.New("no network cable is connected to this computer"))
		}
		for end := time.Now().Add(40 * time.Second); time.Now().Before(end) && ctx.Err() == nil; time.Sleep(200 * time.Millisecond) {
			if _, ok := h.way.at(wired("/sys", true)); ok {
				return "", nil
			}
		}
		return "", errors.Join(ctx.Err(), errors.New("no router on the network cable has given an address to this computer. Both computers must be on a cable of the same router"))
	}); errors.Is(err, context.Canceled) {
		return nil
	} else if err != nil {
		return err
	}
	end := f.hold(sheet("One moment", "I read the system from the disk of this computer."))
	files, order, err := h.toGive(name, own, f.shop.Load())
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
		page, ended, bad, good := giving(said, done, whole, clever), over, why, done
		mu.Unlock()
		if ended {
			if bad == "" && !good {
				bad = "the part that starts other computers has ended too early"
			}
			if bad != "" {
				return errors.New(bad)
			}
			return nil
		}
		if f.ask(page, time.Hour, func() bool {
			select {
			case <-news:
				return true
			default:
				return false
			}
		}) == escape {
			return nil
		}
	}
}

// toGive is the drive, and the files of the AI that works here
func (h *hardware) toGive(name string, own Own, shop *workshop) (files []*os.File, order []byte, err error) {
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
	o := giveOrder{Size: int64(len(b))}
	if v, err := ai.Version(text("/proc/cpuinfo")); err == nil && shop != nil {
		if w := shop.running(aiName); w != nil {
			o.List, o.ModelMB, o.Files = passOn(w.job, v, func(sum string) int64 {
				if i, err := os.Stat(filepath.Join(shop.dir, "parts", sum)); err == nil {
					return i.Size()
				}
				return 0
			})
			for _, p := range o.Files {
				part, err := os.Open(filepath.Join(shop.dir, "parts", p.Sum))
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
	g := wire.Give{Parts: map[string]wire.Part{}}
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
