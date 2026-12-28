package main

import (
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// The computer and the phone find each other over the cable alone: the phone
// asks everybody on it, which is this computer, and then reads the report.
// Nothing is offered on any other network.
const port = 4242

func forPhone(r Report) []byte {
	b, _ := json.Marshal(struct {
		Report
		Rows [][2]string `json:"rows"` // the same lines that the computer shows
	}{r, rows(r)})
	return b
}

func ownAddress(name string) (*net.IPAddr, error) {
	i, err := net.InterfaceByName(name)
	if err != nil {
		return nil, err
	}
	all, err := i.Addrs()
	if err != nil {
		return nil, err
	}
	for _, a := range all {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() == nil && n.IP.IsLinkLocalUnicast() {
			// By its number: Go remembers for a minute which card had a name, and
			// after plugging in again that is the old one
			return &net.IPAddr{IP: n.IP, Zone: strconv.Itoa(i.Index)}, nil
		}
	}
	return nil, errors.New(name + " has no address yet")
}

// serve runs until the network card is gone. met is called when the phone has
// read a report.
func serve(name string, report func() []byte, all func(io.Writer) error, met func(), way func(own *net.IPAddr, end <-chan bool)) error {
	var own *net.IPAddr
	var l net.Listener
	var err error
	for range 50 { // a new address is tried out for a second or two first
		if own, err = ownAddress(name); err == nil {
			if l, err = net.ListenTCP("tcp6", &net.TCPAddr{IP: own.IP, Zone: own.Zone, Port: port}); err == nil {
				break
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	defer l.Close()
	i, err := net.InterfaceByName(name)
	if err != nil {
		return err
	}
	u, err := net.ListenMulticastUDP("udp6", i, &net.UDPAddr{IP: net.ParseIP("ff02::1"), Port: port})
	if err != nil {
		return err
	}
	// Taken off and plugged in again it is a new card, mostly with the old name
	done := make(chan bool)
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(time.Second):
			}
			if now, err := net.InterfaceByName(name); err != nil || now.Index != i.Index {
				u.Close() // which ends the rest
				return
			}
		}
	}()
	go func() {
		b := make([]byte, 64)
		for {
			n, from, err := u.ReadFromUDP(b)
			if err != nil {
				l.Close()
				return
			}
			if string(b[:n]) == "BytesOS?" && (from.Zone == name || from.Zone == own.Zone) {
				u.WriteToUDP([]byte("BytesOS"), from)
			}
		}
	}()
	defer u.Close()
	if way != nil {
		go way(own, done)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /report", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write(report()); err == nil {
			met()
		}
	})
	var one sync.Mutex
	mux.HandleFunc("GET /machine", func(w http.ResponseWriter, r *http.Request) {
		if !one.TryLock() {
			http.Error(w, "one at a time", http.StatusTooManyRequests)
			return
		}
		defer one.Unlock()
		// Some hardware takes its time to answer
		http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
		w.Header().Set("Content-Type", "application/gzip")
		if err := all(w); err != nil {
			panic(http.ErrAbortHandler) // half of it must not look like all of it
		}
	})
	s := http.Server{Handler: mux, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 4096}
	defer s.Close()
	return s.Serve(l)
}
