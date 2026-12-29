package main

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"net"
	"os"
	"slices"
	"strings"
	"time"

	"bytesos/door"
)

// one is a computer on which BytesOS was installed from here
type one struct{ name, label, at string }

// book keeps their names, one in a line
func book(file string) (all []one) {
	b, _ := os.ReadFile(file)
	for _, l := range strings.Split(string(b), "\n") {
		if name, label, _ := strings.Cut(strings.TrimSpace(l), " "); len(name) == 43 {
			all = append(all, one{name: name, label: label})
		}
	}
	return
}

func (o one) keep(file string) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(f, "%s %s\n", o.name, strings.Join(strings.Fields(plain(o.label)), " "))
	return errors.Join(err, f.Sync(), f.Close())
}

// rename writes the new label of one of them down, and leaves the others as they are
func rename(file, name, label string) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	label = strings.Join(strings.Fields(plain(label)), " ")
	var s strings.Builder
	for _, l := range strings.SplitAfter(string(b), "\n") {
		if n, _, _ := strings.Cut(strings.TrimSpace(l), " "); n == name {
			l = name + " " + label + "\n"
		}
		s.WriteString(l)
	}
	if err := os.WriteFile(file+".new", []byte(s.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

// which finds those that are meant by a piece of their label or of their name
func which(all []one, say string) (some []one) {
	for _, x := range all {
		if x.name == say {
			return []one{x}
		}
		if strings.Contains(strings.ToLower(x.label), strings.ToLower(say)) || strings.HasPrefix(x.name, say) {
			some = append(some, x)
		}
	}
	for _, x := range some {
		if len(some) > 1 && strings.EqualFold(x.label, say) { // the whole label means more than a piece
			var whole []one
			for _, y := range some {
				if strings.EqualFold(y.label, say) {
					whole = append(whole, y)
				}
			}
			return whole
		}
	}
	return
}

// reachOne says where the one is that is meant. A computer on which BytesOS was
// installed twice has two names, and only the newer one answers.
func reachOne(home ed25519.PublicKey, some []one, say string, wait time.Duration) (o one, err error) {
	if len(some) == 0 {
		return o, fmt.Errorf("no computer is called %q, see reach find", say)
	}
	n := 0
	for _, x := range find(home, some, wait, len(some) > 1) {
		if x.at != "" {
			o, n = x, n+1
		}
	}
	switch n {
	case 0:
		return o, errors.New(some[len(some)-1].label + " does not answer")
	case 1:
		return o, nil
	}
	return one{}, fmt.Errorf("%d computers that are called %q answer, see reach find", n, say)
}

// knock asks on every network of this machine who belongs to this home
func knock(u *net.UDPConn, home ed25519.PublicKey) {
	cards, _ := net.Interfaces()
	for _, c := range cards {
		if c.Flags&net.FlagUp != 0 && c.Flags&net.FlagMulticast != 0 && c.Flags&net.FlagLoopback == 0 {
			u.WriteToUDP([]byte(door.Question(home)), &net.UDPAddr{IP: net.ParseIP("ff02::1"), Zone: c.Name, Port: 4242})
		}
	}
}

// ways are all the addresses under which one computer answers: one for each network
// that it shares with this machine.
func ways(home ed25519.PublicKey, name string, wait time.Duration) (all []string) {
	u, err := net.ListenUDP("udp6", nil)
	if err != nil {
		return nil
	}
	defer u.Close()
	knock(u, home)
	u.SetReadDeadline(time.Now().Add(wait))
	for b := make([]byte, 128); ; {
		n, from, err := u.ReadFromUDP(b)
		if err != nil {
			return all
		}
		at := net.JoinHostPort(from.IP.String()+"%"+from.Zone, fmt.Sprint(door.Port))
		if string(b[:n]) == "BytesOS "+name && from.IP.IsLinkLocalUnicast() && len(all) < 8 && !slices.Contains(all, at) {
			all = append(all, at)
		}
	}
}

// find asks on every network of this machine which computers belong to it, and
// says for each one in the book where it is. Who answers is no proof yet: that
// comes with the key, when it is spoken to. With soon it does not wait long for
// the others when one has answered.
func find(home ed25519.PublicKey, all []one, wait time.Duration, soon bool) []one {
	u, err := net.ListenUDP("udp6", nil)
	if err != nil {
		return all
	}
	defer u.Close()
	end := time.Now().Add(wait)
	b := make([]byte, 128)
	for missing := len(all); missing > 0 && time.Now().Before(end); {
		knock(u, home)
		u.SetReadDeadline(time.Now().Add(time.Second))
		for {
			n, from, err := u.ReadFromUDP(b)
			if err != nil {
				break
			}
			name, ok := strings.CutPrefix(string(b[:n]), "BytesOS ")
			for i := range all {
				if ok && all[i].name == name && all[i].at == "" && from.IP.IsLinkLocalUnicast() {
					all[i].at = net.JoinHostPort(from.IP.String()+"%"+from.Zone, fmt.Sprint(door.Port))
					missing--
					if near := time.Now().Add(1500 * time.Millisecond); soon && near.Before(end) {
						end = near
					}
				}
			}
			if missing == 0 {
				break
			}
		}
	}
	return all
}
