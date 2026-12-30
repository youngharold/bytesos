// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

const oldCPU, newCPU, olderCPU = "flags\t\t: sse4_2 popcnt ssse3 cx16\n", "flags\t\t: avx2 fma f16c bmi1 bmi2 abm movbe sse4_2 popcnt ssse3 cx16\n", "flags\t\t: ssse3 cx16\n"

// putMind lays a small AI on the storage and says what is in each file
func putMind(t *testing.T, s *Screen, files ...string) map[string]string {
	t.Helper()
	os.MkdirAll(s.root+"/data/model", 0o755)
	list, sums := "", map[string]string{}
	for _, n := range append(files, "llama-server") {
		b := []byte("this is " + n)
		h := sha256.Sum256(b)
		sums[n] = hex.EncodeToString(h[:])
		list += sums[n] + "  " + n + "\n"
		if err := os.WriteFile(s.root+"/data/model/"+n, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(s.root+"/data/model/sums", []byte(list+"x ../../etc/passwd\n"+strings.Repeat("a", 64)+"  gone.gguf\n"), 0o644)
	return sums
}

func TestCopyMind(t *testing.T) {
	c, _ := newCanvas(2560, 1440, topLeft)
	shortMind(t)
	both, one := []string{"llama-pc-v2", "llama-pc-v3", "m.gguf"}, []string{"llama-pc-v2", "m.gguf"}
	key := strings.Repeat("0a1b2c3d", 8)
	says := func(code int, what string) func(http.ResponseWriter, *http.Request) bool {
		return func(w http.ResponseWriter, r *http.Request) bool { http.Error(w, what, code); return true }
	}
	for name, x := range map[string]struct {
		cpu    string
		early  int
		is     string
		odd    func(http.ResponseWriter, *http.Request) bool
		free   int
		files  []string
		says   string // on the last page
		first  string // the program for this processor
		arrive int
		stays  bool // it does not even begin
	}{
		"old":           {cpu: oldCPU, early: 2, files: both, says: "small AI is on it", first: "llama-pc-v2", arrive: 3},
		"new":           {cpu: newCPU, files: both, says: "small AI is on it", first: "llama-pc-v3", arrive: 3},
		"only one":      {cpu: newCPU, files: one, says: "small AI is on it", first: "llama-pc-v2", arrive: 2},
		"tight":         {cpu: oldCPU, free: 510 + 260 + 2, files: both, says: "small AI is on it", first: "llama-pc-v2", arrive: 2},
		"no room":       {cpu: oldCPU, is: `{"runs":true,"ready":true,"starts":1}`, files: one, says: "did not get onto it: It says: it works, but only until", first: "llama-pc-v2", arrive: 2},
		"doubt":         {cpu: oldCPU, is: `{"runs":true,"ready":true,"starts":1,"kept":true,"doubt":"no power"}`, files: one, says: "did not get onto it: It says: it works, but only until", first: "llama-pc-v2", arrive: 2},
		"it dies":       {cpu: oldCPU, is: `{"runs":false,"starts":4,"kept":true}`, files: one, says: "is on its disk, but it ends there again and again", first: "llama-pc-v2", arrive: 2},
		"slow":          {cpu: oldCPU, is: `{"runs":true,"starts":1,"kept":true}`, files: one, says: "is on its disk, but it has not woken up yet", first: "llama-pc-v2", arrive: 2},
		"dies later":    {cpu: oldCPU, is: `{"runs":true,"ready":true,"starts":7,"kept":true}`, files: one, says: "ends there again and again", first: "llama-pc-v2", arrive: 2},
		"another start": {cpu: oldCPU, odd: says(410, "only after its next start"), files: one, says: "cannot take it in this start"},
		"spy":           {cpu: oldCPU, odd: says(400, "you gave me "+key[:30]+"-"+key[30:]), files: one, says: "It says: a strange answer"},
		"raw": {cpu: oldCPU, odd: func(w http.ResponseWriter, r *http.Request) bool {
			c, _, _ := w.(http.Hijacker).Hijack()
			io.WriteString(c, key+"\r\n\r\n")
			c.Close()
			return true
		}, files: one, says: "It does not answer any more."},
		"too old":      {cpu: olderCPU, files: one, stays: true},
		"wrong kind":   {cpu: oldCPU, files: []string{"llama-pc-v3", "m.gguf"}, stays: true},
		"no model":     {cpu: oldCPU, files: []string{"llama-pc-v2"}, stays: true},
		"not for it":   {cpu: oldCPU, files: []string{"m.gguf"}, stays: true},
		"no processor": {files: one, stays: true},
		"little free":  {cpu: oldCPU, free: 510 + 260 + 1, files: one, stays: true},
	} {
		t.Run(name, func(t *testing.T) {
			s, o, _ := copyPhone(t, "")
			sums := putMind(t, s, x.files...)
			o.cpu, o.early, o.is, o.odd, o.free, o.parts = x.cpu, x.early, x.is, x.odd, cmp.Or(x.free, 1500), map[string][]byte{}
			os.WriteFile(s.root+"/data/settings/wifi.key", []byte("Our Wi-Fi\n"+key+"\n"), 0o600)
			var logged strings.Builder
			log.SetOutput(&logged)
			defer log.SetOutput(os.Stderr)
			s.beginCopy()
			s.comes(t)
			s.press(t, c, "row")
			if got := strings.Contains(newWords(s, c), "small AI goes along"); got == x.stays || strings.Contains(newWords(s, c), "My small AI stays here: ") != (x.stays && len(x.files) > 1) {
				t.Error("it says that the AI goes along:", got)
			}
			if name == "old" {
				picture(t, s, c, "mind-ask")
			}
			s.copy.at = time.Now().Add(-2 * time.Second)
			s.press(t, c, "Yes, erase it")
			s.comes(t)
			if !s.copy.done {
				t.Fatalf("%+v", s.copy)
			}
			say := newWords(s, c)
			if x.says == "" && strings.Contains(say, "small AI") || !strings.Contains(say, x.says) {
				t.Error(say)
			}
			b, _ := os.ReadFile(s.door.record)
			for what, said := range map[string]string{"page": say, "record": string(b), "log": logged.String()} {
				if strings.Contains(said, key[:12]) {
					t.Error("the key of the Wi-Fi is in the "+what+": ", said)
				}
			}
			if all, _ := s.readMine(); len(all) != 1 {
				t.Error("it is not in the list")
			}
			if name == "old" || name == "no room" {
				picture(t, s, c, "mind-"+strings.ReplaceAll(name, " ", "-"))
			}
			if len(o.parts) != x.arrive {
				t.Error(len(o.parts), "files have come")
			}
			for sum, b := range o.parts {
				if h := sha256.Sum256(b); hex.EncodeToString(h[:]) != sum {
					t.Error("another file arrives")
				}
			}
			if x.arrive == 0 {
				if o.work != "" {
					t.Error(o.work)
				}
				return
			}
			var j struct {
				Files    map[string]string
				Run      []string
				MemoryMB int `json:"memory_mb"`
				Keep     bool
				Again    bool
			}
			job, ok := strings.CutPrefix(o.work, "ai ")
			if err := json.Unmarshal([]byte(job), &j); err != nil || !ok {
				t.Fatal(err, o.work)
			}
			if j.Files["llama-server"] != sums[x.first] || j.Files["model.gguf"] != sums["m.gguf"] || len(j.Files) != x.arrive+map[string]int{"only one": 1}[name] || !j.Keep || !j.Again || j.MemoryMB < 500 || !slices.Contains(j.Run, "2") {
				t.Errorf("%+v", j)
			}
			if name == "only one" && (j.Files["llama-server-v2"] != sums["llama-pc-v2"] || j.Files["llama-server-v3"] != "") { // so that the next computer hears which one it is
				t.Error(j.Files)
			}
			if x.arrive == 3 && fmt.Sprint(o.parts[sums["llama-server"]]) != "[]" {
				t.Error("the program of the phone itself goes there")
			}
		})
	}
}

// When somebody pulls the cable while the AI is on its way, that ends, and the computer is one of ours
func TestCopyMindGone(t *testing.T) {
	for name, x := range map[string]struct {
		end  func(s *Screen)
		says string
	}{
		"cable": {func(s *Screen) {
			s.tendCopy(false)
			s.copy.movedAt = time.Now().Add(-2 * mostSilent)
			s.tendCopy(false)
		}, "It does not answer any more."},
		"stop": {func(s *Screen) { s.tendCopy(true) }, "You have stopped it."},
	} {
		t.Run(name, func(t *testing.T) {
			s, o, _ := copyPhone(t, "")
			putMind(t, s, "llama-pc-v2", "m.gguf")
			hangs, end := make(chan bool, 9), make(chan bool)
			defer close(end)
			o.cpu, o.free, o.parts = oldCPU, 1500, map[string][]byte{}
			o.odd = func(w http.ResponseWriter, r *http.Request) bool {
				if r.Method == "PUT" {
					hangs <- true
					<-end
				}
				return r.Method == "PUT"
			}
			s.beginCopy()
			s.comes(t)
			s.copyNow(s.copy.disks[0])
			<-hangs
			(<-s.help.later)(s) // it is in the list already
			if all, _ := s.readMine(); len(all) != 1 || !s.copy.busy {
				t.Fatal(all, s.copy.busy)
			}
			s.copy.movedAt = time.Now().Add(-9 * time.Minute) // a slow disk, and then it misses some looks
			s.computer = &Computer{}
			s.tendCopy(false)
			s.computer = nil
			s.tendCopy(false)
			if s.tendCopy(false); s.copy.busy == false {
				t.Fatal("it gives up at once")
			}
			from := time.Now()
			x.end(s)
			s.comes(t)
			if !s.copy.done || s.copy.minded != "My small AI did not get onto it: "+x.says || time.Since(from) > 5*time.Second {
				t.Error(s.copy.done, s.copy.minded, time.Since(from))
			}
		})
	}
}

// While it copies, another computer may have come onto the cable. That one keeps the drive
func TestCopyAnother(t *testing.T) {
	shortMind(t)
	s, o, _ := copyPhone(t, "")
	putMind(t, s, "llama-pc-v2", "m.gguf")
	o.cpu, o.free, o.parts = oldCPU, 1500, map[string][]byte{}
	o.odd = func(http.ResponseWriter, *http.Request) bool {
		s.door.mu.Lock()
		s.door.computer = "somebody else"
		s.door.mu.Unlock()
		return false
	}
	old, did := command, 0
	command = func(string, ...string) { did++ }
	defer func() { command = old }()
	s.beginCopy()
	s.comes(t)
	s.copyNow(s.copy.disks[0])
	s.comes(t)
	if !s.copy.done || did != 0 {
		t.Error(s.copy.done, did)
	}
}

// nobody waits minutes for a test
func shortMind(t *testing.T) {
	wait, look, stays := waitForMind, mindLook, mindStays
	waitForMind, mindLook, mindStays = 400*time.Millisecond, 20*time.Millisecond, 70*time.Millisecond
	t.Cleanup(func() { waitForMind, mindLook, mindStays = wait, look, stays })
}
