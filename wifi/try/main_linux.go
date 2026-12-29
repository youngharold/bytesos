//go:build router

// SPDX-License-Identifier: GPL-2.0-only

// The first program of a virtual computer that has two simulated radios. One of
// them is a router in a network world of its own, the other one is our station.
// See tools/wifi-test.sh.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"bytesos/wifi"
)

const network, second, password = "our test network", "the second network", "the right password"

var start = time.Now()

func say(format string, a ...any) {
	fmt.Printf("%5.1f s  %s\n", time.Since(start).Seconds(), fmt.Sprintf(format, a...))
}

func main() {
	switch {
	case os.Args[0] == "/front/try" && len(os.Args) == 1 || os.Args[0] == "/front/init":
		front()
	case len(os.Args) == 2 && os.Args[1] == "router-home":
		routerHome()
	case len(os.Args) == 2 && os.Args[1] == "router":
		router()
	case len(os.Args) == 4 && os.Args[1] == "station":
		station(os.Args[2], os.Args[3])
	default:
		bad := test()
		fmt.Println(map[bool]string{true: "NOT PASSED", false: "PASS"}[bad])
		syscall.Reboot(syscall.LINUX_REBOOT_CMD_POWER_OFF)
	}
}

func station(card, password string) {
	key, _ := wifi.Key(password, network)
	s := &wifi.Station{Card: card, Network: network, Key: key, Say: func(f string, a ...any) { fmt.Printf("station: "+f+"\n", a...) },
		Up: func(up bool) { fmt.Printf("=%v\n", up) }}
	fmt.Println("station:", s.Stay())
}

func router() {
	bufio.NewReader(os.Stdin).ReadString('\n') // the radio comes a little later
	key, _ := wifi.Key(password, network)
	r := &wifi.Router{Card: "wlan1", Network: network, Key: key, Kick: make(chan bool), Joined: func([6]byte) { fmt.Println("router: a station has joined") },
		Say: func(f string, a ...any) { fmt.Printf("router: "+f+"\n", a...) }}
	go func() {
		for in := bufio.NewScanner(os.Stdin); in.Scan(); {
			r.Kick <- true
		}
	}()
	go echo()
	fmt.Println("router:", r.Run())
}

// echo gives everything back that comes over the air: single packets and a connection
func echo() {
	var i *net.Interface
	var at string
	for at == "" {
		time.Sleep(100 * time.Millisecond)
		i, _ = net.InterfaceByName("wlan1")
		if i == nil {
			continue
		}
		list, _ := i.Addrs()
		for _, a := range list {
			if n, ok := a.(*net.IPNet); ok && n.IP.IsLinkLocalUnicast() {
				at = n.IP.String()
			}
		}
	}
	var l net.Listener
	var err error
	for range 50 { // the kernel tries a new address out first
		if l, err = net.Listen("tcp6", "["+at+"%wlan1]:7"); err == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if err != nil {
		fmt.Println("router:", err)
		return
	}
	u, err := net.ListenMulticastUDP("udp6", i, &net.UDPAddr{IP: net.ParseIP("ff02::1"), Port: 7})
	if err != nil {
		fmt.Println("router:", err)
		return
	}
	go func() {
		b := make([]byte, 2000)
		for {
			if n, from, err := u.ReadFromUDP(b); err == nil {
				u.WriteToUDP(b[:n], from)
			}
		}
	}()
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() { io.Copy(c, c); c.Close() }()
	}
}

func load(file, with string) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	p := append([]byte(with), 0)
	if _, _, e := syscall.Syscall(313, f.Fd(), uintptr(unsafe.Pointer(&p[0])), 0); e != 0 && e != syscall.EEXIST { // finit_module
		return e
	}
	return nil
}

func begin(more *syscall.SysProcAttr, args ...string) (*exec.Cmd, io.WriteCloser, chan string) {
	c := exec.Command("/init", args...)
	c.SysProcAttr = more
	in, _ := c.StdinPipe()
	out, _ := c.StdoutPipe()
	c.Stderr = os.Stdout
	lines := make(chan string, 100)
	if err := c.Start(); err != nil {
		say("%v", err)
	}
	go func() {
		for s := bufio.NewScanner(out); s.Scan(); {
			say("%s", s.Text())
			lines <- s.Text()
		}
		close(lines)
	}()
	return c, in, lines
}

func wait(lines chan string, what string, most time.Duration) bool {
	for end := time.After(most); ; {
		select {
		case l, ok := <-lines:
			if !ok {
				return false
			}
			if strings.Contains(l, what) {
				return true
			}
		case <-end:
			return false
		}
	}
}

func test() (bad bool) {
	want := func(ok bool, what string, a ...any) {
		say(map[bool]string{true: "ok   ", false: "FAIL "}[ok]+what, a...)
		bad = bad || !ok
	}
	for _, m := range [][2]string{{"proc", "/proc"}, {"sysfs", "/sys"}, {"devtmpfs", "/dev"}} {
		os.MkdirAll(m[1], 0o755)
		syscall.Mount(m[0], m[1], m[0], 0, "")
	}
	order, _ := os.ReadFile("/order")
	for _, f := range strings.Fields(string(order)) {
		with := ""
		if strings.Contains(f, "hwsim") {
			with = "radios=2"
		}
		if err := load("/"+f, with); err != nil {
			say("%s: %v", f, err)
		}
	}
	var two *net.Interface
	for range 50 {
		if two, _ = net.InterfaceByName("wlan1"); two != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if two == nil {
		want(false, "there are two radios")
		return
	}
	r, tell, says := begin(&syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWNET}, "router")
	world, err := os.Open(fmt.Sprintf("/proc/%d/ns/net", r.Process.Pid))
	if err == nil {
		err = wifi.Move(two.Index, int(world.Fd()))
	}
	want(err == nil, "the second radio belongs to the router: %v", err)
	io.WriteString(tell, "go\n")
	if !wait(says, "on the air", 10*time.Second) {
		want(false, "the router is on the air")
		return
	}

	s, _, lines := begin(nil, "station", "wlan0", "the wrong password")
	var there, open bool
	for range 400 {
		if there, open, err = wifi.Port("wlan0"); there || err != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	want(err == nil && there && !open, "at the access point, but without the password nothing passes yet: %v %v %v", there, open, err)
	want(wait(lines, "password may be wrong", 40*time.Second), "with a wrong password it stays outside and says why")
	s.Process.Kill()
	s.Wait()

	t := time.Now()
	s, _, lines = begin(nil, "station", "wlan0", password)
	ok := wait(lines, "=true", 60*time.Second)
	want(ok, "with the right one it is in after %.1f s", time.Since(t).Seconds())
	if !ok {
		return
	}
	there, open, err = wifi.Port("wlan0")
	want(err == nil && there && open, "now the way is open: %v", err)
	at := ask()
	want(at != "", "a question to everybody gets its answer")
	sum, back, n := send(at, 3<<20)
	want(bytes.Equal(sum, back), "%d bytes went to the router and back unchanged, %.1f MB in a second", n, float64(2*n)/1e6/time.Since(t).Seconds())
	n = 0
	for range 1000 {
		if ask() != "" {
			n++
		}
	}
	want(n > 990, "%d of 1000 single packets came back", n)

	t = time.Now()
	io.WriteString(tell, "kick\n")
	want(wait(lines, "=false", 10*time.Second), "thrown out, it says so")
	want(wait(lines, "=true", 60*time.Second), "and is back after %.1f s", time.Since(t).Seconds())
	want(ask() != "", "the network works again")

	t = time.Now()
	r.Process.Kill()
	want(wait(lines, "=false", 60*time.Second), "when the router is gone it knows after %.1f s", time.Since(t).Seconds())
	s.Process.Kill()
	return
}

var known *net.UDPConn

func ask() string {
	if known == nil {
		known, _ = net.ListenUDP("udp6", nil)
	}
	id := []byte(fmt.Sprint("question ", rand.Int63()))
	b := make([]byte, 2000)
	for range 20 {
		known.WriteToUDP(id, &net.UDPAddr{IP: net.ParseIP("ff02::1"), Zone: "wlan0", Port: 7})
		known.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		for {
			n, from, err := known.ReadFromUDP(b)
			if err != nil {
				break
			}
			if bytes.Equal(b[:n], id) {
				return from.IP.String()
			}
		}
	}
	return ""
}

func send(at string, size int) (sum, back []byte, n int) {
	c, err := net.DialTimeout("tcp6", "["+at+"%wlan0]:7", 5*time.Second)
	if err != nil {
		say("%v", err)
		return []byte{1}, nil, 0
	}
	defer c.Close()
	b := make([]byte, size)
	rand.Read(b)
	go func() { c.Write(b); c.(*net.TCPConn).CloseWrite() }()
	c.SetDeadline(time.Now().Add(time.Minute))
	h := sha256.New()
	m, _ := io.Copy(h, c)
	x := sha256.Sum256(b)
	return x[:], h.Sum(nil), int(m)
}
