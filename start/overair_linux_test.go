// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"bytesos/door"
)

// This program can also play the start screen of a whole phone, one without a screen. job-start of
// Second Shift begins it like the real one, see tools/over-air-test.sh
func TestMain(m *testing.M) {
	switch {
	case len(os.Args) == 2 && os.Args[1] == "-built":
		fmt.Println(door.When(built))
	case len(os.Args) == 3 && os.Args[1] == "-config":
		play(os.Args[2])
	default:
		os.Exit(m.Run())
	}
}

// play is the part of the main loop that new programs need, about a hundred times as fast. What one
// from home does wrong is in the file /how
func play(file string) {
	conf, err := readConfig(file)
	if err != nil {
		log.Fatal(err)
	}
	how, _ := os.ReadFile("/how")
	if os.Getenv(fromHome) == "" {
		how = nil
	}
	if string(how) == "crash" {
		log.Fatal("no touch screen found")
	}
	proven, stoodStill, stuck, unseen, seekHouse = 3*time.Second, 2*time.Second, 4*time.Second, 6*time.Second, 0
	lasting = func(string) error { return nil }
	airListen = func() (string, func() (net.Listener, error), error) {
		const at = "127.0.0.1:4245"
		return at, func() (net.Listener, error) { return net.Listen("tcp4", at) }, nil
	}
	s := newScreen("/", conf)
	if s.door, err = newWay("/", conf.Door); err != nil {
		log.Fatal(err)
	}
	s.air = newOverAir("/", conf, s.door, os.Getenv(fromHome))
	s.resting = true
	log.Print("it runs, built ", door.When(built))
	for from := time.Now(); !s.tendAir(time.Now(), from); {
		if string(how) == "hang" && time.Since(from) > time.Second || string(how) == "hang later" && s.air.sure {
			log.Print("now it hangs")
			select {
			case <-time.After(time.Hour):
			}
		}
		select {
		case <-s.air.rings():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// Another device in the house takes all the places it can get, again and again. It has no key
func TestAirStrangers(t *testing.T) {
	p := airPhoneOf(t, true, "")
	d := net.Dialer{Timeout: time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP("127.0.0.2")}}
	stop := make(chan bool)
	defer close(stop)
	for range 2 * mostVisitors {
		go func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				if c, err := d.Dial("tcp4", p.at); err == nil {
					io.Copy(io.Discard, c) // until it is sent away
					c.Close()
				}
				time.Sleep(50 * time.Millisecond)
			}
		}()
	}
	time.Sleep(500 * time.Millisecond)
	for range 5 {
		from := time.Now()
		if p.state(); time.Since(from) > 2*time.Second {
			t.Fatal("home waits for ", time.Since(from))
		}
	}
}

// Home gets in over the Wi-Fi and not over the cable. This needs two networks, which
// tools/over-air-test.sh makes: CARDS=here is the phone, CARDS=there the rest of the world
func TestCards(t *testing.T) {
	switch os.Getenv("CARDS") {
	case "here":
		at, listen, err := listenAtHome()
		if err != nil || at != "192.168.77.1:4245" {
			t.Fatal(at, err)
		}
		l, err := listen()
		if err != nil {
			t.Fatal(err)
		}
		go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "here") }))
		time.Sleep(6 * time.Second)
	case "there":
		time.Sleep(time.Second)
		ask := func(from string) string {
			d := net.Dialer{Timeout: 2 * time.Second, LocalAddr: &net.TCPAddr{IP: net.ParseIP(from)}}
			c := http.Client{Transport: &http.Transport{DialContext: d.DialContext, DisableKeepAlives: true}}
			r, err := c.Get("http://192.168.77.1:4245/")
			if err != nil {
				return err.Error()
			}
			defer r.Body.Close()
			b, _ := io.ReadAll(r.Body)
			return string(b)
		}
		if s := ask("192.168.77.2"); s != "here" {
			t.Error("over the Wi-Fi: ", s)
		}
		if s := ask("192.168.42.2"); !strings.Contains(s, "refused") && !strings.Contains(s, "timeout") {
			t.Error("over the cable: ", s)
		}
	default:
		t.Skip("see tools/over-air-test.sh")
	}
}
