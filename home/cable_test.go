package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// question is what a computer asks that wants to start from its network
func question(kind uint16, what byte, card byte) []byte {
	b := make([]byte, aHeader)
	b[0], b[1], b[2] = 1, 1, 6
	copy(b[4:], "\x01\x02\x03\x04")
	copy(b[28:], []byte{0x52, 0x54, 0, 0x12, 0x34, card})
	copy(b[236:], cookie)
	b = append(b, 0, 53, 1, what, 93, 2, byte(kind>>8), byte(kind), 97, 17, 0)
	b = append(b, "0123456789abcdef"...)
	b = append(b, 60, 32)
	return append(append(b, "PXEClient:Arch:00000:UNDI:002001"...), 255)
}

func options(b []byte) map[byte][]byte {
	all := map[byte][]byte{}
	for o := b[aHeader:]; len(o) > 1 && o[0] != 255; o = o[2+int(o[1]):] {
		all[o[0]] = o[2 : 2+int(o[1])]
	}
	return all
}

func TestStartAsked(t *testing.T) {
	us := net.IPv4(192, 0, 2, 9)
	for kind, file := range map[uint16]string{0: "bytesos.pxe", 7: "shimx64.efi", 9: "shimx64.efi"} {
		q := startAsked(question(kind, wants, 1))
		if q == nil || !q.can() || q.kind != kind || q.card.String() != "52:54:00:12:34:01" {
			t.Fatal(kind, q)
		}
		b := q.answer(us, offers)
		o := options(b)
		if b[0] != 2 || string(b[4:8]) != "\x01\x02\x03\x04" || b[10] != 0x80 || !bytes.Equal(b[16:20], make([]byte, 4)) || !bytes.Equal(b[20:24], us.To4()) || !strings.HasPrefix(string(b[108:]), file+"\x00") || !strings.HasPrefix(string(b[44:]), "192.0.2.9\x00") {
			t.Errorf("%x", b)
		}
		if o[53][0] != offers || string(o[60]) != "PXEClient" || string(o[97][1:]) != "0123456789abcdef" || !bytes.Equal(o[54], us.To4()) || (o[43] != nil) != (kind == 0) || len(b) < 300 {
			t.Error(kind, o)
		}
	}
	for _, kind := range []uint16{6, 10, 11, 16} { // 32-bit, ARM, the web
		if q := startAsked(question(kind, wants, 1)); q == nil || q.can() {
			t.Error(kind)
		}
	}
	// Whoever only wants an address is none of our business, and neither is nonsense
	for name, b := range map[string][]byte{
		"short": question(0, wants, 1)[:200], "an answer": append([]byte{2}, question(0, wants, 1)[1:]...), "a lease": question(0, 8, 1), "for all": question(0, wants, 1),
		"a phone": bytes.Replace(question(0, wants, 1), []byte("PXEClient"), []byte("android-9"), 1), "cut": question(0, wants, 1)[:aHeader+12], "nothing": {},
	} {
		if name == "for all" {
			b[28] = 0xff
		}
		if startAsked(b) != nil {
			t.Error(name)
		}
	}
	whole := question(7, wants, 1)
	for i := range whole { // and none of it stops us
		startAsked(whole[:i])
		b := bytes.Clone(whole)
		b[i] = 0xff
		if q := startAsked(b); q != nil {
			q.answer(us, agrees)
		}
	}
}

func TestOnlyOneIsStarted(t *testing.T) {
	var out bytes.Buffer
	s := &starter{out: &out, told: map[string]bool{}}
	may := func(kind uint16, card byte) bool { return s.may(startAsked(question(kind, wants, card))) }
	if may(6, 1) || !may(0, 2) || may(0, 3) || !may(7, 2) || may(9, 1) || may(0, 3) {
		t.Error(out.String())
	}
	if n := strings.Count(out.String(), "\n"); n != 3 {
		t.Error(out.String())
	}
	s = &starter{out: &out, told: map[string]bool{}, only: net.HardwareAddr{0x52, 0x54, 0, 0x12, 0x34, 9}}
	if may(0, 1) || !may(0, 9) {
		t.Error("it did not wait for the one that was named")
	}
}

func TestFileAsked(t *testing.T) {
	for b, want := range map[string]string{
		"\x00\x01kernel\x00octet\x00": "kernel", "\x00\x01/grub//Grub.cfg\x00OCTET\x00blksize\x001024\x00": "grub.cfg", "\x00\x01a\\b\\system\x00octet\x00": "system",
		"\x00\x01shimx64.efi\xff\xff\x00octet\x00": "shimx64.efi", "\x00\x01../../etc/passwd\x00octet\x00": "passwd", // no file is opened, there is only the list
		"\x00\x02kernel\x00octet\x00": "", "\x00\x01kernel\x00mail\x00": "", "\x00\x01kernel": "", "": "",
	} {
		if got, _ := fileAsked([]byte(b)); got != want {
			t.Errorf("%q: %q", b, got)
		}
	}
}

// fetch takes a file as a computer does, and loses some of what comes
func fetch(t *testing.T, s *starter, name, how string, lose int) ([]byte, int) {
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer u.Close()
	file, opt := fileAsked([]byte("\x00\x01" + name + "\x00octet\x00" + how))
	go s.hand(file, opt, u.LocalAddr().(*net.UDPAddr), net.IPv4(127, 0, 0, 1))
	var got []byte
	size, window, next, seen := 512, 1, uint16(1), 0
	if opt["blksize"] > 0 {
		size = min(opt["blksize"], 1428)
	}
	if opt["windowsize"] > 0 {
		window = min(opt["windowsize"], 16)
	}
	b := make([]byte, 2000)
	yes := func(n uint16, to *net.UDPAddr) { u.WriteToUDP(binary.BigEndian.AppendUint16([]byte{0, 4}, n), to) }
	for run := 0; ; {
		u.SetReadDeadline(time.Now().Add(4 * time.Second))
		n, from, err := u.ReadFromUDP(b)
		if err != nil {
			t.Fatal(name, how, len(got), err)
		}
		if seen++; lose > 0 && seen%lose == 0 {
			continue
		}
		switch b[1] {
		case 5:
			return nil, seen
		case 6:
			yes(0, from)
		case 3:
			if at := binary.BigEndian.Uint16(b[2:]); at != next {
				if run = 0; at != next-1 || window == 1 {
					yes(next-1, from)
				}
				continue
			}
			got = append(got, b[4:n]...)
			next++
			if run++; n-4 < size || run == window {
				yes(next-1, from)
				run = 0
			}
			if n-4 < size {
				return got, seen
			}
		}
	}
}

func TestHand(t *testing.T) {
	big := bytes.Repeat([]byte("0123456789abcde\n"), 1<<16+99) // so many parts of 8 bytes that their number starts again
	s := &starter{out: os.Stderr, told: map[string]bool{}, fed: map[string]bool{}, done: make(chan bool, 1), files: map[string][]byte{
		"kernel": big[:300_000], "system": big[:512*9], "grub.cfg": {}, "big": big,
	}}
	for _, how := range []string{"", "blksize\x001024\x00tsize\x000\x00", "blksize\x009000\x00windowsize\x0064\x00", "tsize\x000\x00timeout\x003\x00"} {
		for name, file := range s.files {
			if name == "big" {
				continue
			}
			for _, lose := range []int{0, 37} {
				if lose > 0 && (name != "kernel" || !strings.Contains(how, "blksize")) { // each loss takes a second
					continue
				}
				if got, _ := fetch(t, s, name, how, lose); !bytes.Equal(got, file) {
					t.Errorf("%s %q: %d of %d bytes", name, how, len(got), len(file))
				}
			}
		}
	}
	select {
	case <-s.done:
	default:
		t.Error("it does not know that all is there")
	}
	if got, _ := fetch(t, s, "big", "blksize\x008\x00windowsize\x0016\x00", 0); !bytes.Equal(got, big) {
		t.Error("the numbers of the parts start again, and it lost its way")
	}
	if got, n := fetch(t, s, "passwd", "", 0); got != nil || n != 1 {
		t.Error("it gave away something else")
	}
}

// The way of a packet: on which card it came, and which address of ours it belongs to
func TestWays(t *testing.T) {
	p, err := openGate(0)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	all, _ := net.Interfaces()
	for _, c := range all {
		us := homeOn(c.Index, nil)
		if us == nil || c.Flags&net.FlagUp == 0 {
			continue
		}
		at := p.LocalAddr().(*net.UDPAddr).Port
		u, err := net.DialUDP("udp4", nil, &net.UDPAddr{IP: us, Port: at})
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprint(u, "hello")
		p.SetReadDeadline(time.Now().Add(2 * time.Second))
		b := make([]byte, 100)
		n, from, w, err := p.hear(b)
		if err != nil || string(b[:n]) != "hello" || w.card == 0 {
			t.Fatal(c.Name, err, w)
		}
		if err := p.say([]byte("you too"), from, way{c.Index, us}); err != nil { // to ourselves, but with the address of that card
			t.Log(c.Name, err)
		}
		u.Close()
		return
	}
	t.Skip("no network here")
}

func TestStartOneWantsItsDrive(t *testing.T) {
	f := t.TempDir() + "/x.img"
	os.WriteFile(f, make([]byte, 4096), 0o600)
	if err := startOne(context.Background(), os.Stderr, "x", f, nil); err != notOurs {
		t.Error(err)
	}
	if os.Getenv("DRIVE") != "" {
		all, err := filesOf(os.Getenv("DRIVE"))
		for k, v := range all {
			t.Log(k, len(v))
		}
		if err != nil {
			t.Error(err)
		}
	}
}

// An old BIOS keeps only what the router has said, so its start program finds us in itself
func TestWithHome(t *testing.T) {
	program := make([]byte, 2000)
	copy(program[homeAt-len(homeIs):], homeIs)
	b := withHome(program, net.IPv4(192, 0, 2, 9))
	if !bytes.Equal(b[homeAt:homeAt+4], []byte{192, 0, 2, 9}) || program[homeAt] != 0 || len(b) != len(program) {
		t.Errorf("% x", b[homeAt-8:homeAt+8])
	}
	if b := withHome(make([]byte, 2000), net.IPv4(192, 0, 2, 9)); !bytes.Equal(b, make([]byte, 2000)) {
		t.Error("it has changed a program that has no room for it")
	}
	withHome(nil, net.IPv4(192, 0, 2, 9))
}

func TestSameHome(t *testing.T) {
	for _, c := range []struct {
		do    []string
		sudo  string
		given bool
		good  bool
	}{{[]string{"start", "x"}, "", false, true}, {[]string{"start", "x"}, "ann", false, false}, {[]string{"start", "x"}, "ann", true, true}, {[]string{"name"}, "ann", false, true}, {nil, "ann", false, true}} {
		if got := sameHome(c.do, c.sudo, c.given); (got == nil) != c.good {
			t.Errorf("%v: %v", c, got)
		}
	}
}

// Who has the last part goes on, and its thanks for that may get lost
func TestHandLastThanks(t *testing.T) {
	s := &starter{out: io.Discard, told: map[string]bool{}, fed: map[string]bool{}, done: make(chan bool, 1), files: map[string][]byte{"kernel": make([]byte, 700)}}
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	over := make(chan bool)
	go func() {
		s.hand("kernel", nil, u.LocalAddr().(*net.UDPAddr), net.IPv4(127, 0, 0, 1))
		close(over)
	}()
	b := make([]byte, 600)
	for part := byte(1); part <= 2; part++ {
		u.SetReadDeadline(time.Now().Add(3 * time.Second))
		n, from, err := u.ReadFromUDP(b)
		if err != nil || n < 4 || b[3] != part {
			t.Fatal(n, err, b[:4])
		}
		if part == 1 {
			u.WriteToUDP([]byte{0, 4, 0, 1}, from)
		}
	}
	u.Close()
	select {
	case <-over:
	case <-time.After(9 * time.Second):
		t.Fatal("it still waits")
	}
	if !s.fed["kernel"] {
		t.Error("it does not know that all has arrived")
	}
}
