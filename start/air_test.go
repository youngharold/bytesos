// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"bytesos/door"
)

func TestCopyWifi(t *testing.T) {
	key := strings.Repeat("0a", 32)
	oldMost, oldLook := mostJoining, joinLook
	mostJoining, joinLook = 700*time.Millisecond, 50*time.Millisecond
	defer func() { mostJoining, joinLook = oldMost, oldLook }()
	for name, x := range map[string]struct {
		press string
		air   []string
		want  string
	}{
		"joins":  {"Yes, let it join", []string{"looking\n", "looking\nlooks for it\n", "joined\n"}, "joined"},
		"wrong":  {"Yes, let it join", []string{"looking\nnot joined: it is not here\nit may be too far away\x1b[2J\n"}, "Not joined: it is not here, it may be too far away [2J."},
		"silent": {"Yes, let it join", []string{"looking\n"}, "It does not hear my network."},
		"back":   {"Yes, let it join", []string{"looking\n", "joined\nthe new network did not take the key, so it went back to the one before\n"}, "The new network did not take the key, so it went back to the one before."},
		"lost":   {"Yes, let it join", []string{"looking\n", "gone"}, "unseen"},
		"spy":    {"Yes, let it join", []string{"looking\nno " + key + "\n"}, "It does not hear my network."},
		"SPY":    {"Yes, let it join", []string{"looking\nno " + strings.ToUpper(key) + " x\n"}, "It does not hear my network."},
		"cut":    {"Yes, let it join", []string{"cut"}, "unseen"},
		"none":   {"Yes, let it join", nil, "It says: BytesOS is not installed there."},
		"cable":  {"No, it has a cable", nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			s, o, _ := copyPhone(t, "")
			o.air = x.air
			s.computer.radio = true
			os.WriteFile(s.root+"/data/settings/wifi.key", []byte("Our Wi-Fi\n"+key+"\n"), 0o600)
			c, _ := newCanvas(2560, 1440, topLeft)
			s.press(t, c, "Put BytesOS on it")
			s.comes(t)
			s.press(t, c, "row")
			if offered(s, "Yes, erase it") {
				t.Fatal("it asks two things at once")
			}
			picture(t, s, c, "air-ask")
			var yes rect
			for _, p := range s.places {
				if p.say == "Yes, let it join" {
					yes = p.rect
				}
			}
			s.press(t, c, x.press)
			if s.press(t, c, "No, leave it"); s.copy.asked == nil { // a finger that taps twice
				t.Fatal("a double tap cancels everything")
			}
			for _, p := range s.places { // a finger that taps twice
				if p.say == "Yes, erase it" && p.x < yes.x+yes.w && yes.x < p.x+p.w && p.y < yes.y+yes.h && yes.y < p.y+p.h {
					t.Error("the two yeses lie on each other")
				}
			}
			s.copy.at = time.Now().Add(-2 * time.Second)
			s.press(t, c, "Yes, erase it")
			if name == "joins" {
				for end := time.Now().Add(5 * time.Second); !s.copy.joining.Load() && time.Now().Before(end); {
					time.Sleep(time.Millisecond)
				}
				s.draw(c)
				picture(t, s, c, "air-busy")
			}
			s.comes(t)
			if !s.copy.done || s.copy.joined != x.want {
				t.Fatalf("%v %q", s.copy.done, s.copy.joined)
			}
			if strings.Contains(strings.ToLower(newWords(s, c)), key[:20]) {
				t.Error("the page shows the key")
			}
			picture(t, s, c, "air-"+strings.ToLower(name))
			b, _ := os.ReadFile(s.door.record)
			if strings.Contains(string(b), key) || strings.Contains(string(b), "Our Wi-Fi") {
				t.Error("the record says too much: ", string(b))
			}
			want := door.Name(door.Public(s.door.key)) + ` {"name":"Our Wi-Fi","key":"` + key + `"}`
			if name == "cable" {
				want = ""
			}
			if o.wifi != want || strings.Contains(string(b), "it gets the Wi-Fi") != (want != "") {
				t.Errorf("%q\n%s", o.wifi, b)
			}
		})
	}
	// Without a card or a network of its own nobody is asked
	for _, radio := range []bool{true, false} {
		s, _, _ := copyPhone(t, "")
		s.computer.radio = radio
		if !radio {
			os.WriteFile(s.root+"/data/settings/wifi.key", []byte("Our Wi-Fi\n"+key+"\n"), 0o600)
		}
		c, _ := newCanvas(1440, 2560, upright)
		s.press(t, c, "Put BytesOS on it")
		s.comes(t)
		s.press(t, c, "row")
		if !offered(s, "Yes, erase it") {
			t.Error("it asks for something that cannot be: ", radio)
		}
	}
	c, err := readComputer(strings.NewReader(`{"rows":[["a","b"]],"network":[{"kind":"Wi-Fi","id":"8086:1234"},{"kind":"cable","name":"eth0"}]}`))
	if err != nil || c.radio {
		t.Error("a card without a driver is of no use")
	}
	if c, err = readComputer(strings.NewReader(`{"rows":[["a","b"]],"network":[{"kind":"Wi-Fi","name":"wlan0"}]}`)); err != nil || !c.radio {
		t.Error("it has one")
	}
}

// Whatever a computer answers, the key of the Wi-Fi gets into no file of this device
func TestQuietLog(t *testing.T) {
	root := t.TempDir()
	key := strings.Repeat("0a1b2c3d4e5f6071", 4)
	os.MkdirAll(root+"/data/settings", 0o755)
	var got bytes.Buffer
	q := quietLog{&got, root}
	l := log.New(q, "", 0)
	l.Print("before there is a key: " + key)
	os.WriteFile(root+"/data/settings/wifi.key", []byte("Our Wi-Fi\n"+key+"\n"), 0o600)
	if !strings.Contains(got.String(), key) {
		t.Fatal(got.String())
	}
	got.Reset()
	hex := ""
	for i := 0; i < len(key); i += 2 {
		hex += "0x" + key[i:i+2] + " "
	}
	for _, s := range []string{key, strings.ToUpper(key), key[20:40], strings.ReplaceAll(key, "b", "b "), hex, "malformed HTTP response \"" + key[:30] + "\""} {
		l.Print("copy: ", s)
	}
	if n := strings.Count(got.String(), "a strange answer that is not written down\n"); n != 6 || strings.Count(got.String(), "\n") != 6 {
		t.Error(got.String())
	}
	got.Reset()
	if l.Print("screen 2560x1440, turned left, 0a1b2c3d"); got.String() != "screen 2560x1440, turned left, 0a1b2c3d\n" {
		t.Error(got.String())
	}
	w, err := newWay(root, "")
	if err != nil {
		t.Fatal(err)
	}
	if w.note("it says " + key); w.clean("x"+key) != "a strange answer" || w.clean("fine") != "fine" || (&Way{}).clean(key) != key {
		t.Error("the way does not hide it")
	}
	if b, _ := os.ReadFile(w.record); strings.Contains(string(b), key[:12]) || len(b) == 0 {
		t.Error(string(b))
	}
}
