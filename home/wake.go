package main

import (
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"slices"
	"strings"
	"time"
)

// A computer that is off still listens at its network cable, when its BIOS lets it. It
// starts when it hears the number of its own network card sixteen times. Home knows this
// number from the address under which the computer has answered before.

// cardOf takes the number of the network card out of an address
func cardOf(at string) net.HardwareAddr {
	host, _, err := net.SplitHostPort(at)
	if err != nil {
		return nil
	}
	host, _, _ = strings.Cut(host, "%")
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLinkLocalUnicast() || ip.To4() != nil || ip[11] != 0xff || ip[12] != 0xfe {
		return nil
	}
	return net.HardwareAddr{ip[8] ^ 2, ip[9], ip[10], ip[13], ip[14], ip[15]}
}

const mostCards = 4 // of one computer

// cardsOf are the network cards that are known of a computer
func cardsOf(file, name string) (all []net.HardwareAddr) {
	b, _ := os.ReadFile(file)
	for _, l := range strings.Split(string(b), "\n") {
		if n, s, _ := strings.Cut(l, " "); n == name {
			if m, err := net.ParseMAC(s); err == nil && len(m) == 6 {
				all = append(all, m)
			}
		}
	}
	return
}

// meetCards writes down the cards of a computer that has shown its key. The oldest ones
// go when there are too many.
func meetCards(file, name string, cards ...net.HardwareAddr) {
	b, _ := os.ReadFile(file)
	lines, before := strings.Split(strings.TrimSpace(string(b)), "\n"), string(b)
	for _, m := range cards {
		if l := name + " " + m.String(); len(m) == 6 && !slices.Contains(lines, l) {
			lines = append(lines, l)
		}
	}
	for n := len(lines) - 1; n >= 0; n-- {
		newer := 0
		for _, l := range lines[n+1:] {
			if strings.HasPrefix(l, name+" ") {
				newer++
			}
		}
		if lines[n] == "" || newer >= mostCards && strings.HasPrefix(lines[n], name+" ") {
			lines = slices.Delete(lines, n, n+1)
		}
	}
	if now := strings.Join(lines, "\n") + "\n"; now != before && len(lines) > 0 { // without this file only wake does not work
		if os.WriteFile(file+".next", []byte(now), 0o600) == nil {
			os.Rename(file+".next", file)
		}
	}
}

// call is what the card of a computer that is off waits for
func call(card net.HardwareAddr) []byte {
	return append(bytes.Repeat([]byte{0xff}, 6), bytes.Repeat(card, 16)...)
}

// loud are the addresses under which every device on the networks of this machine hears it
func loud() (all []*net.UDPAddr) {
	const discard = 9 // nobody answers there
	cards, _ := net.Interfaces()
	for _, c := range cards {
		if c.Flags&net.FlagUp == 0 || c.Flags&net.FlagLoopback != 0 || c.Flags&net.FlagBroadcast == 0 || strings.HasPrefix(c.Name, "awdl") || strings.HasPrefix(c.Name, "llw") { // two that a Mac has for itself
			continue
		}
		at, _ := c.Addrs()
		for _, a := range at {
			if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && len(n.Mask) >= 4 {
				ip, mask := slices.Clone(n.IP.To4()), n.Mask[len(n.Mask)-4:]
				for i := range ip {
					ip[i] |= ^mask[i]
				}
				all = append(all, &net.UDPAddr{IP: ip, Port: discard})
			}
		}
		all = append(all, &net.UDPAddr{IP: net.ParseIP("ff02::1"), Zone: c.Name, Port: discard})
	}
	return
}

func shout(cards []net.HardwareAddr) (sent int) {
	for _, a := range loud() {
		how := "udp6"
		if a.IP.To4() != nil {
			how = "udp4"
		}
		u, err := net.ListenUDP(how, nil)
		if err != nil {
			continue
		}
		for _, c := range cards {
			if _, err := u.WriteToUDP(call(c), a); err == nil {
				sent++
			}
		}
		u.Close()
	}
	return
}

// wake starts a computer of this home that is off, and waits until it answers
func wake(out io.Writer, home ed25519.PublicKey, some []one, say, file string, most time.Duration) error {
	if len(some) == 0 || say == "" {
		return fmt.Errorf("no computer is called %q, see reach find", say)
	}
	if slices.ContainsFunc(some, func(o one) bool { return o.label != some[0].label }) {
		return fmt.Errorf("more than one computer is called %q. Say the whole name, see reach find", say)
	}
	there := func(wait time.Duration) *one {
		for _, o := range find(home, slices.Clone(some), wait, true) {
			if o.at != "" {
				return &o
			}
		}
		return nil
	}
	if o := there(2 * time.Second); o != nil {
		fmt.Fprintf(out, "%s is awake already.\n", plain(o.label))
		return nil
	}
	var cards []net.HardwareAddr
	for _, o := range some {
		cards = append(cards, cardsOf(file, o.name)...)
	}
	if len(cards) == 0 {
		return errors.New("home does not know its network card yet. Start it once with its button, and say: reach -on NAME hello")
	}
	if shout(cards) == 0 {
		return errors.New("this machine has no network on which it could call")
	}
	fmt.Fprintln(out, "Home calls it. An old computer takes a minute or two to start.")
	for end := time.Now().Add(most); time.Now().Before(end); {
		if o := there(5 * time.Second); o != nil {
			fmt.Fprintf(out, "%s is awake.\n", plain(o.label))
			return nil
		}
		shout(cards)
	}
	return errors.New("it does not answer. Is it on the network cable, and does it have power? Its BIOS must allow this too: key B at its own screen, if it has that")
}

// gone waits until a computer that goes off does not answer any more
func gone(home ed25519.PublicKey, name string, most time.Duration) bool {
	for end := time.Now().Add(most); time.Now().Before(end); time.Sleep(time.Second) {
		if find(home, []one{{name: name}}, 3*time.Second, true)[0].at == "" {
			return true
		}
	}
	return false
}
