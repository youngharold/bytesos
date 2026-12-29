//go:build !windows

package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"bytesos/phone/link"
)

// Where there is no Windows, the helper can only pretend to be on a computer,
// with recorded answers. That is enough to build and try the phone's side: on one
// machine, or with -cable from this machine to a real phone.
func main() {
	phone := flag.String("phone", "127.0.0.1:4243", "address of the phone")
	real := flag.Bool("cable", false, "call the phone that is on this machine's cable, as the helper for Windows does")
	file := flag.String("pretend", "testdata/sick.json", "recorded computer")
	only := flag.Bool("look", false, "look at everything once, without a phone")
	flag.Parse()
	dir, err := os.MkdirTemp("", "pretend-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	c, err := newPretend(*file, dir)
	if err != nil {
		log.Fatal(err)
	}
	w := &window{Writer: os.Stdout}
	h := newHelper(c, w.say)
	h.now = func() time.Time { return c.Now }
	if *only {
		if err := lookAtAll(h, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	fmt.Print(greeting)
	conn, err := net.Conn(nil), error(nil)
	if *real {
		conn, err = callOverCable(w, 3*time.Minute)
	} else {
		conn, err = net.Dial("tcp", *phone)
	}
	if err != nil {
		log.Fatal(err)
	}
	w.say(ended(visit(h, conn, w, listenTo(os.Stdin))))
}

// callOverCable does what callPhone does on Windows: it finds the card that is
// the phone by its address, and calls from its own address on it.
func callOverCable(w *window, long time.Duration) (net.Conn, error) {
	why := errors.New("there is no phone on the cable")
	told := ""
	for end := time.Now().Add(long); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		all, err := net.Interfaces()
		if err != nil {
			return nil, err
		}
		for _, i := range all {
			if !strings.EqualFold(i.HardwareAddr.String(), link.ComputerCard) {
				continue
			}
			var own net.IP
			as, _ := i.Addrs()
			for _, a := range as {
				if n, ok := a.(*net.IPNet); ok && n.IP.To4() == nil && n.IP.IsLinkLocalUnicast() {
					own = n.IP
				}
			}
			if own == nil {
				why = errors.New("the card to the phone, " + i.Name + ", has no address of its own")
				continue
			}
			d := net.Dialer{Timeout: 3 * time.Second, LocalAddr: &net.TCPAddr{IP: own, Zone: i.Name}}
			conn, err := d.Dial("tcp6", net.JoinHostPort(link.PhoneAddress+"%"+i.Name, strconv.Itoa(link.Port)))
			if err == nil {
				w.say("I call the phone over the card " + i.Name + ".")
				return conn, nil
			}
			why = err
		}
		if s := why.Error(); s != told {
			told = s
			w.say("Waiting: " + s + ".")
		}
	}
	return nil, why
}
