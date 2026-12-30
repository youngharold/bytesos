package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bytesos/door"
)

// A computer on whose disk BytesOS is installed belongs to one home. It has a
// lasting key, and its own network cards. On these it does three things only:
// it answers when this one home asks who is there, it opens the door to this one
// key, and it stays silent to everybody else. It takes no address from the
// house's network and knows no way out of it: the address that every card gives
// itself is enough for two machines on the same network.

// lasting makes the door of an installed computer.
func (o Own) lasting(d *doorway) (*doorway, error) {
	seed, err1 := base64.RawURLEncoding.DecodeString(o.Key)
	home, err2 := base64.RawURLEncoding.DecodeString(o.Home)
	if err1 != nil || err2 != nil || len(seed) != ed25519.SeedSize || len(home) != ed25519.PublicKeySize {
		return nil, errors.New("the disk does not say who this is")
	}
	var friend ed25519.PublicKey
	if b, err := base64.RawURLEncoding.DecodeString(o.Phone); err == nil && len(b) == ed25519.PublicKeySize && o.Phone != o.Home {
		friend = b
	}
	return &doorway{friend: friend, root: d.root, next: d.next, writing: d.writing, hears: d.hears, tag: d.tag, call: d.call, windows: d.windows, files: d.files, key: ed25519.NewKeyFromSeed(seed), phone: home, stays: true}, nil
}

// friends is all that the phone may do that put BytesOS on this disk, when the computer obeys
// another home: see how it is, ask its AI, bring it a small program, and switch it off. Whoever holds the phone can do that
// at the computer, too. Everything else is for home.
var friends = map[string]bool{"GET /hello": true, "GET /report": true, "PUT /off": true, "POST /ask": true, "PUT /program": true}

func (d *doorway) isFriend(k ed25519.PublicKey) bool { return d.friend != nil && d.friend.Equal(k) }

// mark names an installation without giving away its key
func (o Own) mark() string {
	s := sha256.Sum256([]byte("BytesOS jobs of " + o.Key))
	return hex.EncodeToString(s[:16])
}

// answer says who this is when its home asks, and nothing to others.
func (d *doorway) answer(question string) string {
	if d.waits {
		d.mu.Lock()
		defer d.mu.Unlock()
		who := asksForNew(question)
		if who == nil || d.sent[string(who)] || d.phone != nil && !d.phone.Equal(who) {
			return ""
		}
	} else if question != door.Question(d.phone) && (d.friend == nil || question != door.Question(d.friend)) {
		return ""
	}
	return door.Name(door.Public(d.key))
}

// guestOf is the home whose name lies on the stick that started this computer,
// see tools/make-stick.sh. The start menu passes it on.
func guestOf(line string) ed25519.PublicKey {
	for _, w := range strings.Fields(line) {
		if s, ok := strings.CutPrefix(w, "plug.home="); ok {
			if k, err := base64.RawURLEncoding.DecodeString(s); err == nil && len(k) == ed25519.PublicKeySize {
				return k
			}
		}
	}
	return nil
}

// ownHome finds the disk on which BytesOS is installed. One that can be taken
// out does not count: somebody could have brought it.
func ownHome(sys, dev string) (name string, own Own, err error) {
	list, _ := os.ReadDir(filepath.Join(sys, "block"))
	for _, e := range list {
		n := e.Name()
		if !isDisk(sys, n) || !built(sys, n) {
			continue
		}
		f, err := os.Open(filepath.Join(dev, n))
		if err != nil {
			continue
		}
		o, err := ownOf(f)
		f.Close()
		if err != nil {
			continue
		}
		if name != "" {
			return "", Own{}, errors.New("two disks say who this computer is")
		}
		name, own = n, o
	}
	return name, own, nil
}

// built says whether a disk is part of the computer
func built(sys, n string) bool {
	if text(sys, "block", n, "removable") == "1" {
		return false
	}
	_, err := filepath.EvalSymlinks(filepath.Join(sys, "block", n))
	return err == nil && !onUSB(sys, n)
}

func onUSB(sys, n string) bool {
	p, err := filepath.EvalSymlinks(filepath.Join(sys, "block", n))
	if err != nil {
		return false
	}
	for ; p != "/" && p != "."; p = filepath.Dir(p) {
		s, _ := filepath.EvalSymlinks(filepath.Join(p, "subsystem"))
		if filepath.Base(s) == "usb" {
			return true
		}
	}
	return false
}

// atHome serves one of the computer's own network cards until it is gone, or
// until still says no.
func (d *doorway) atHome(name string, h http.Handler, still func() bool) error {
	own, i, err := waitForAddress(name)
	if err != nil {
		return err
	}
	// The door first: whoever gets an answer comes at once
	l, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: own.IP, Zone: own.Zone, Port: door.Port})
	if err != nil {
		return err
	}
	u, err := net.ListenMulticastUDP("udp6", i, &net.UDPAddr{IP: net.ParseIP("ff02::1"), Port: port})
	if err != nil {
		l.Close()
		return err
	}
	done := make(chan bool)
	go func() {
		defer close(done)
		defer u.Close()
		for {
			time.Sleep(time.Second)
			if now, err := net.InterfaceByName(name); err != nil || now.Index != i.Index {
				return
			}
			if a, err := ownAddress(name); err == nil && !a.IP.Equal(own.IP) {
				return
			}
			if d.over != nil && d.over() || !still() { // this computer has got a new home
				return
			}
		}
	}()
	go func() {
		b := make([]byte, 128)
		for {
			n, from, err := u.ReadFromUDP(b)
			if err != nil {
				return
			}
			if s := d.answer(string(b[:n])); s != "" && from.IP.IsLinkLocalUnicast() && (from.Zone == name || from.Zone == own.Zone) {
				u.WriteToUDP([]byte("BytesOS "+s), from)
			}
		}
	}()
	return d.serveOn(l, h, done)
}

func waitForAddress(name string) (own *net.IPAddr, i *net.Interface, err error) {
	for range 100 { // the cable may take its time, and a new address is tried out first
		if own, err = ownAddress(name); err == nil {
			if i, err = net.InterfaceByName(name); err == nil {
				return
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil, nil, err
}
