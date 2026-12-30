package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"time"

	"bytesos/internet"
)

// A computer with BytesOS talks only to its home. It asks for an address in the
// internet when its owner wants something from there, which is now a stronger AI,
// and it gives the address back when that is over. The only program of ours that
// listens to that address starts another computer, see give_linux.go.

const (
	onWay   = "on-way"
	wayUser = 60201
	wayRoom = "/run/way"
	lowPort = 10 // CAP_NET_BIND_SERVICE, the answers of a router come to number 68
)

type way struct {
	mu   sync.Mutex
	open bool
	have map[string]internet.Lease
	not  map[string]bool // these cards belong to somebody else now
	turn chan bool
}

func newWay() *way { return &way{have: map[string]internet.Lease{}, turn: make(chan bool, 1)} }

func (w *way) set(open bool) {
	w.mu.Lock()
	w.open = open
	w.mu.Unlock()
	select {
	case w.turn <- true:
	default:
	}
}

// leave keeps the way out away from these cards, until it is called with none
func (w *way) leave(cards []string) {
	w.mu.Lock()
	w.not = map[string]bool{}
	for _, c := range cards {
		w.not[c] = true
	}
	w.mu.Unlock()
	select {
	case w.turn <- true:
	default:
	}
}

func (w *way) mayUse(card string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return !w.not[card]
}

func (w *way) wanted() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.open
}

// out are those who know names and the time, once there is a way out
func (w *way) out() (names, clocks []netip.Addr, yes bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, l := range w.have {
		if l.Router.IsValid() || len(w.have) == 1 {
			names, clocks, yes = append(names, l.Names...), append(append(clocks, l.Clocks...), l.Router), true
		}
	}
	return
}

func (w *way) got(card string, l internet.Lease) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if delete(w.have, card); l.Address.IsValid() {
		w.have[card] = l
	}
}

// run keeps a helper for each network card that is in a network. When a card has left
// its network and came to another one, or back, it gets a new one.
func (w *way) run(air *air) {
	defer func() { // nothing here may end the first program
		if r := recover(); r != nil {
			note("the way out: %v", r)
		}
	}()
	const quiet = "/proc/sys/net/ipv4/icmp_echo_ignore_all"
	if err := os.WriteFile(quiet, []byte("1"), 0); err != nil {
		note("the way out stays shut, this computer would answer strangers: %v", err)
		return
	}
	type helped struct {
		stop func()
		net  string
	}
	have := map[string]helped{}
	again := map[string]time.Time{}
	gone := make(chan string)
	for {
		in := map[string]string{}
		if w.wanted() {
			for _, c := range cards("/sys") {
				if c.Name == "" || !w.mayUse(c.Name) || c.Kind == "plug" || c.Kind == "Wi-Fi" && !air.isUp(c.Name) || c.Kind != "Wi-Fi" && up(c.Name) != nil {
					continue
				}
				if text("/sys/class/net", c.Name, "carrier") == "1" {
					in[c.Name] = "after " + text("/sys/class/net", c.Name, "carrier_changes") + " changes"
				}
			}
		}
		for c, h := range have {
			if in[c] != h.net {
				h.stop()
				delete(again, c)
			}
		}
		for c, net := range in {
			if _, busy := have[c]; busy || time.Now().Before(again[c]) {
				continue
			}
			again[c] = time.Now().Add(10 * time.Second)
			stop, err := w.start(c, func() { gone <- c })
			if err != nil {
				note("the way out through %s: %v", c, err)
				continue
			}
			have[c] = helped{stop, net}
		}
		select {
		case c := <-gone:
			delete(have, c)
		case <-w.turn:
		case <-time.After(2 * time.Second):
		}
	}
}

type wayOrder struct {
	Card  string
	Index int
	Mac   net.HardwareAddr
}

// start begins one helper. Its address goes away with it.
func (w *way) start(card string, end func()) (stop func(), err error) {
	i, err := net.InterfaceByName(card)
	if err != nil {
		return nil, err
	}
	if len(i.HardwareAddr) != 6 {
		return nil, errors.New("this card has no number that a router would know")
	}
	if err := internet.Leave(card); err != nil {
		return nil, err
	}
	b, err := json.Marshal(wayOrder{card, i.Index, i.HardwareAddr})
	if err != nil {
		return nil, err
	}
	c, group, err := helper{mode: onWay, room: wayRoom, user: wayUser, rights: []uintptr{setUpNets, lowPort}, group: "way", share: "20000 100000"}.ready(b)
	if err != nil {
		return nil, err
	}
	defer group.Close()
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, err
	}
	hear := func() {
		defer func() {
			if r := recover(); r != nil {
				note("the way out through %s: %v", card, r)
			}
		}()
		for in := bufio.NewReaderSize(out, 2048); ; time.Sleep(200 * time.Millisecond) {
			b, err := in.ReadSlice('\n') // a line that does not end ends the helper
			if err != nil {
				break
			}
			var said struct {
				internet.Lease
				Error string
			}
			if json.Unmarshal(b, &said) != nil || len(said.Names) > 3 || len(said.Clocks) > 3 {
				break
			}
			if said.Error != "" {
				note("the way out through %s: %s", card, printable(said.Error, 200))
				continue
			}
			w.got(card, said.Lease)
			if said.Address.IsValid() {
				note("the way out goes through %s for the next %v", card, said.For)
			}
		}
	}
	go func() {
		hear()
		c.Process.Kill()
		io.Copy(io.Discard, out)
		c.Wait()
		w.got(card, internet.Lease{})
		internet.Leave(card)
		end()
	}()
	return func() { c.Process.Kill() }, nil
}

// wayMain is that helper
func wayMain() {
	say := json.NewEncoder(os.Stdout)
	fail := func(what string, err error) {
		say.Encode(map[string]string{"Error": what + ": " + err.Error()})
		os.Exit(1)
	}
	var o wayOrder
	if err := json.NewDecoder(os.Stdin).Decode(&o); err != nil || len(o.Mac) != 6 {
		fail("no order", fmt.Errorf("%v", err))
	}
	if err := lockHelper(wayUser, airAsks, waySockets, nil); err != nil {
		fail("it could not be locked in", err)
	}
	k, err := internet.Join(o.Card, o.Index, [6]byte(o.Mac), func(l internet.Lease) {
		if say.Encode(l) != nil {
			os.Exit(1) // nobody is there any more
		}
	})
	if err == nil {
		err = k.Run()
	}
	fail("no address", err)
}

var waySockets = []kind{{syscall.AF_NETLINK, []uint32{syscall.NETLINK_ROUTE}}, {of: syscall.AF_INET}}
