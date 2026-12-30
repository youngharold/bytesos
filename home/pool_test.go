// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/ai"
)

func TestDivide(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for range 200 {
		layers, parts := 1+r.Intn(9), 0
		parts = 1 + r.Intn(min(layers, 4))
		weight, room := make([]float64, layers), make([]float64, parts)
		for i := range weight {
			weight[i] = float64(r.Intn(20))
		}
		for i := range room {
			room[i] = 1 + float64(r.Intn(50))
		}
		cost := func(who, from, to int) (n float64) {
			for _, w := range weight[from:to] {
				n += w
			}
			return n / room[who]
		}
		total := func(counts []int) (c float64) {
			from := 0
			for who, n := range counts {
				c = max(c, cost(who, from, from+n))
				from += n
			}
			return
		}
		best := math.Inf(1)
		var try func(counts []int, left int)
		try = func(counts []int, left int) {
			if len(counts) == parts-1 {
				if left > 0 {
					best = min(best, total(append(counts, left)))
				}
				return
			}
			for n := 1; n < left; n++ {
				try(append(counts[:len(counts):len(counts)], n), left-n)
			}
		}
		try(nil, layers)
		got, sum := divide(layers, parts, cost, math.Max), 0
		for _, n := range got {
			if sum += n; n < 1 {
				t.Fatal("somebody gets nothing: ", got)
			}
		}
		if sum != layers || total(got) != best {
			t.Fatal(got, total(got), best)
		}
	}
	// With nothing that fits it is still a whole answer
	if got := divide(5, 3, func(int, int, int) float64 { return math.Inf(1) }, math.Max); len(got) != 3 || got[0]+got[1]+got[2] != 5 || min(got[0], got[1], got[2]) < 1 {
		t.Error(got)
	}
}

func even(layers int, each, state int64) (s shape) {
	for range layers {
		s.layers, s.state = append(s.layers, each<<20), append(s.state, state)
		s.size += each << 20
	}
	return
}

func TestPlan(t *testing.T) {
	s := even(24, 100, 2048) // 2400 MB, and 8 MB of state for each layer
	p, err := planFor(s, []int{4000, 1500, 3000}, false)
	if err != nil || p.missing != 0 || p.layers[0]+p.layers[1]+p.layers[2] != 24 || p.layers[1] >= p.layers[2] {
		t.Fatalf("%+v %v", p, err)
	}
	for i, room := range []int{4000, 1500, 3000} {
		if p.needMB[i] > room || p.ownMB[i] > p.needMB[i] {
			t.Errorf("%d: %+v", i, p)
		}
	}
	if want := ai.PartMB + p.layers[1]*108 + 1; p.ownMB[1] != want {
		t.Error("a member needs", p.ownMB[1], "and not", want)
	}
	// The whole file lies with the hub, so more members do not help it
	p, err = planFor(s, []int{2500, 9000, 9000}, false)
	if want := 2401 + programMB + ai.HubMB + 8 + 1 - 2500; err != nil || p.missing != want || p.layers[0] != 1 {
		t.Errorf("%+v %v, want %d", p, err, want)
	}
	p, err = planFor(s, []int{4000, 200, 200}, false)
	if err != nil || p.missing == 0 {
		t.Errorf("too small members: %+v %v", p, err)
	}
	if p, err = planFor(s, []int{-50, 0}, false); err != nil || p.missing <= 0 {
		t.Errorf("nothing is free: %+v %v", p, err)
	}
	if _, err := planFor(even(2, 1, 1), []int{9000, 9000, 9000}, false); err == nil {
		t.Error("two layers for three")
	}
	if _, err := planFor(s, []int{9000}, false); err == nil {
		t.Error("one alone is no pool")
	}
	// On its disk it is only as large as what the hub uses of it: then the others help
	s.size += 200 << 20 // the first and the last step
	p, err = planFor(s, []int{1200, 2000, 2000}, true)
	if err != nil || p.missing != 0 || p.filesMB != 201+100*p.layers[0] || p.needMB[0] != ai.HubMB+1+8*p.layers[0]+p.filesMB+programMB || p.needMB[0] > 1200 {
		t.Errorf("%+v %v", p, err)
	}
	if p, err := planFor(s, []int{1200, 2000, 2000}, false); err != nil || p.missing == 0 || p.filesMB != 0 {
		t.Errorf("%+v %v", p, err)
	}
	s.size -= 200 << 20
	all := []*mate{{one: one{label: "Kitchen"}, roomMB: 4000, memory: "it is too old"}, {one: one{label: "Attic"}, roomMB: 1500}, {one: one{label: "Shed"}, roomMB: 3000}}
	p = plan{layers: []int{3, 1, 20}, needMB: []int{1, 2, 3}, ownMB: []int{1, 2, 3}}
	if s := p.tell(all, s); s != "Kitchen  the hub: the whole file, 2400 MB, in its memory, because it is too old, and the work for the layers 1 to 3 of 24. That needs 1 MB of memory, and it can give 4000\n"+
		"Attic  the layer 4. That needs 2 MB of memory, and it can give 1500\nShed  the layers 5 to 24. That needs 3 MB of memory, and it can give 3000\n" {
		t.Error(s)
	}
}

// pretended is a computer that only writes down what home wants
type pretended struct {
	availableMB int
	cpu         string
	work        string
	did         []string
	jobs        map[string]string
	refuses     string
	spare       int    // MB, when it knows itself what it has promised
	disk        string // what it says about its disk. Empty: it does not know that question
}

func (p *pretended) ask(method, what string, body io.Reader, _ int64, w io.Writer) error {
	b := []byte{}
	if body != nil {
		b, _ = io.ReadAll(body)
	}
	if method != "GET" {
		s, _, _ := strings.Cut(method+" "+what, "sum=")
		p.did = append(p.did, s)
	}
	if p.refuses != "" && strings.HasPrefix(method+" "+what, p.refuses) {
		return errors.New("no")
	}
	switch method + " " + what {
	case "GET /file?path=/proc/cpuinfo":
		fmt.Fprintln(w, "flags : "+p.cpu)
	case "GET /file?path=/proc/meminfo":
		fmt.Fprintf(w, "MemTotal: 1 kB\nMemAvailable:   %d kB\n", p.availableMB<<10)
	case "GET /report":
		io.WriteString(w, `{"cores":2,"memory_mb":900}`)
	case "GET /work":
		io.WriteString(w, "["+p.work+"]")
	case "GET /work?name=ai", "GET /work?name=part":
		if !strings.Contains(p.work, strings.TrimPrefix(what, "/work?name=")) {
			return errors.New("404")
		}
		io.WriteString(w, p.work)
	case "DELETE /work?name=ai", "DELETE /work?name=part":
		p.work = ""
	case "PUT /work?name=ai", "PUT /work?name=part":
		name := strings.TrimPrefix(what, "/work?name=")
		p.jobs[name] = string(b)
		p.work = `{"name":"` + name + `","runs":true,"ready":true}`
	case "GET /talk/ai/health":
	default:
		if what == "/room?job=ai" || what == "/room?job=part" {
			if p.spare == 0 {
				return errors.New("404 Not Found: 404 page not found")
			}
			fmt.Fprintf(w, `{"memory_mb":%d}`, p.spare)
			return nil
		}
		if strings.HasPrefix(what, "/room?") && p.disk != "" {
			_, err := io.WriteString(w, p.disk)
			return err
		}
		if strings.HasPrefix(what, "/room?") {
			return errors.New("404 Not Found: 404 page not found")
		}
		if strings.HasPrefix(what, "/part?to=disk") && len(b) == 0 {
			return errors.New("404 Not Found: not here")
		}
		if strings.HasPrefix(what, "/part?sum=") && method == "GET" {
			return errors.New("404")
		}
	}
	return nil
}

func TestPoolOn(t *testing.T) {
	const old, new = "ssse3 cx16 sse4_2 popcnt", "ssse3 cx16 sse4_2 popcnt avx2 fma f16c bmi1 bmi2 abm movbe"
	dir := t.TempDir()
	for _, n := range []string{"llama-pc-v2", "llama-pc-v3", "part-pc-v2", "part-pc-v3"} {
		os.WriteFile(filepath.Join(dir, n), []byte(n), 0o755)
	}
	model := filepath.Join(dir, "m.gguf")
	os.WriteFile(model, smallModel(nil), 0o644)
	house := func() (all []*mate, them []*pretended) {
		for i, label := range []string{"Kitchen", "Attic", "Shed"} {
			p := &pretended{availableMB: 1000, cpu: new, jobs: map[string]string{}}
			them = append(them, p)
			all = append(all, &mate{one: one{strings.Repeat(string(rune('a'+i)), 43), label, fmt.Sprintf("[fe80::%d%%7]:4244", i+1)}, ask: p.ask})
		}
		return
	}
	all, them := house()
	them[1].cpu = old
	them[0].work, them[2].work = `{"name":"ai","runs":true,"memory_mb":50}`, `{"name":"camera","runs":true,"memory_mb":70}`
	var say strings.Builder
	if err := poolOn(all, model, dir, &say, time.Second); err != nil {
		t.Fatal(err, say.String())
	}
	for i, want := range []string{
		"[DELETE /work?name=ai PUT /part? PUT /part? PUT /work?name=ai]",
		"[PUT /pool?hub=" + all[0].name + " PUT /part? PUT /work?name=part]",
		"[PUT /pool?hub=" + all[0].name + " PUT /part? PUT /work?name=part]",
	} {
		if got := fmt.Sprint(them[i].did); got != want {
			t.Error(all[i].label, got)
		}
	}
	var hub, part struct {
		Files       map[string]string
		Run         []string
		Members     []map[string]string
		Again, Keep bool
		MemoryMB    int `json:"memory_mb"`
		Percent     int
	}
	if err := errors.Join(json.Unmarshal([]byte(them[0].jobs["ai"]), &hub), json.Unmarshal([]byte(them[1].jobs["part"]), &part)); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(hub.Members); got != fmt.Sprintf("[map[at:fe80::2 called:Attic name:%s] map[at:fe80::3 called:Shed name:%s]]", all[1].name, all[2].name) {
		t.Error(got)
	}
	if got := strings.Join(hub.Run, " "); !strings.Contains(got, " --rpc /talk/part1.sock:1,/talk/part2.sock:1 -ngl 3 -ts 1,2 ") || !hub.Again || !hub.Keep || hub.MemoryMB < ai.HubMB {
		t.Error(got, hub)
	}
	if got := strings.Join(part.Run, " "); got != "part -H /talk/part.sock -t 2" || !part.Again || !part.Keep || part.Percent != 100 || len(part.Members) != 0 {
		t.Error(got, part)
	}
	v2, _ := sumOf(filepath.Join(dir, "part-pc-v2"))
	v3, _ := sumOf(filepath.Join(dir, "part-pc-v3"))
	if part.Files["part"] != v2 || !strings.Contains(them[2].jobs["part"], v3) {
		t.Error("each one gets the program for its processor: ", part.Files)
	}
	if s := say.String(); !strings.Contains(s, "Kitchen could run this model alone, and that would be faster") || !strings.Contains(s, "can be asked now") {
		t.Error(s)
	}
	// It does not fit, or one of them cannot do it: then nothing changes anywhere
	for what, change := range map[string]func(all []*mate, them []*pretended){
		"MB are missing":        func(_ []*mate, them []*pretended) { them[1].availableMB = 100; them[1].work = `{"name":"camera"}` },
		"too old":               func(_ []*mate, them []*pretended) { them[2].cpu = "sse2" },
		"network of this house": func(all []*mate, _ []*pretended) { all[1].at = "192.0.2.7:4244" },
		"Shed: no":              func(_ []*mate, them []*pretended) { them[2].refuses = "GET /report" },
		"no such file":          func(_ []*mate, them []*pretended) { os.Remove(filepath.Join(dir, "llama-pc-v3")) },
	} {
		all, them := house()
		change(all, them)
		say.Reset()
		err := poolOn(all, model, dir, &say, time.Second)
		if err == nil || !strings.Contains(err.Error(), what) || len(them[0].did)+len(them[1].did)+len(them[2].did) > 0 {
			t.Error(what, ": ", err, them[0].did, them[1].did, them[2].did)
		}
		if what == "MB are missing" && !strings.Contains(say.String(), "On Attic these work too: camera\n") {
			t.Error(say.String())
		}
	}
	// It says for whom the hub waits
	all, them = house()
	n := 0
	hears := them[0]
	all[0].ask = func(method, what string, body io.Reader, size int64, w io.Writer) error {
		if method+" "+what == "GET /work?name=ai" {
			if n++; n < 3 {
				io.WriteString(w, `{"name":"ai","missing":"Attic does not answer\u001b","ended":"x"}`)
				return nil
			}
			hears.work = `{"name":"ai","runs":true,"ready":true}`
		}
		return hears.ask(method, what, body, size, w)
	}
	say.Reset()
	if err := all[0].listens(&say, time.Second, time.Millisecond); err != nil || strings.Count(say.String(), "waits and asks again and again: Attic does not answer?\n") != 1 {
		t.Error(err, say.String())
	}
	// A member whose program has ended says why
	n, hears.work, them[1].work = 0, "", `{"name":"part","ended":"it wanted more memory than it may have"}`
	say.Reset()
	if err := all[0].listens(&say, time.Second, time.Millisecond, all[1:]...); err != nil || strings.Count(say.String(), "Attic  has ended: it wanted more memory than it may have\n") != 1 {
		t.Error(err, say.String())
	}
	// What a computer has promised to other programs is not there, also when it is free at the moment
	hears.spare = 77
	if err := all[0].look("ai", "", 0); err != nil || all[0].roomMB != 77 {
		t.Error(err, all[0].roomMB)
	}
	hears.work = `{"name":"ai","runs":true,"ready":true}`
	// And the end of it
	them[1].work = `{"name":"part"}`
	if err := errors.Join(all[0].off(true, &say), all[1].off(false, &say)); err != nil || fmt.Sprint(them[0].did, them[1].did) != "[DELETE /work?name=ai] [DELETE /work?name=part DELETE /pool]" {
		t.Error(err, them[0].did, them[1].did)
	}
}

// The hub can leave the file on its disk
func TestPoolOnADisk(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"llama-pc-v3", "part-pc-v3"} {
		os.WriteFile(filepath.Join(dir, n), []byte(n), 0o755)
	}
	model := filepath.Join(dir, "m.gguf")
	os.WriteFile(model, append(smallModel(nil), make([]byte, 20<<20)...), 0o644)
	for disk, want := range map[string]string{
		`{"room_mb":900}`:                "20 MB, on its disk, and",
		`{"room_mb":900,"rate_mb_s":50}`: "it reads 20 MB from its disk and sends 0 MB to the others. An estimate from what was just measured: about 1 seconds",
		`{"room_mb":7}`:                  "in its memory, because its disk has room for 7 MB only, and",
		`{"room_mb":7,"here":true}`:      "on its disk, and",
		"":                               "in its memory, because the BytesOS on it is too old",
	} {
		var all []*mate
		var hub *pretended
		for i, label := range []string{"Kitchen", "Attic"} {
			p := &pretended{availableMB: 1000, cpu: "ssse3 cx16 sse4_2 popcnt avx2 fma f16c bmi1 bmi2 abm movbe", jobs: map[string]string{}, disk: disk}
			if hub == nil {
				hub = p
			}
			all = append(all, &mate{one: one{strings.Repeat(string(rune('a'+i)), 43), label, fmt.Sprintf("[fe80::%d%%7]:4244", i+1)}, ask: p.ask})
		}
		var say strings.Builder
		if err := poolOn(all, model, dir, &say, time.Second); err != nil {
			t.Fatal(err, say.String())
		}
		var job struct {
			FilesMB int `json:"files_mb"`
		}
		json.Unmarshal([]byte(hub.jobs["ai"]), &job)
		if stays := strings.Contains(want, "disk") && !strings.Contains(want, "because"); stays != (job.FilesMB > 0) || !strings.Contains(say.String(), want) {
			t.Error(disk, job, say.String())
		}
	}
}

func TestStart(t *testing.T) {
	s, p := even(24, 100, 2048), plan{layers: []int{4, 10, 10}}
	// 2400 MB at 50 MB a second are 48 seconds. The other 72 were the way there, for five sixths again
	for want, got := range map[string]func() (string, time.Duration){
		"reads 2400 MB from its disk and sends 2000 MB to the others. An estimate from what was just measured: about 2 minutes": func() (string, time.Duration) { return p.start(s, 50, 120*time.Second, true) },
		"reads 5760 MB from its disk and sends 2000 MB to the others. An estimate from what was just measured: about 3 minutes": func() (string, time.Duration) { return p.start(s, 50, 120*time.Second, false) },
		"about 48 seconds and the time to send that": func() (string, time.Duration) { return p.start(s, 50, 0, true) },
	} {
		if say, about := got(); !strings.Contains(say, want) || about < 40*time.Second {
			t.Error(say, about)
		}
	}
}

func TestHowItWorks(t *testing.T) {
	for want, w := range map[string]worker{
		"part  works and listens, 9 MB, 1 s of processor time, and abcdefghij uses it now (kept on its disk)": {Name: "part", Runs: true, Ready: true, Starts: 1, MemoryMB: 9, Seconds: 1, Hub: strings.Repeat("abcdefghij", 4), Linked: true, Kept: true},
		"ai  waits and asks again and again: Attic is gone, started 3 times":                                  {Name: "ai", Ended: "Attic is gone", Missing: "Attic is gone", Starts: 3},
	} {
		if w.String() != want {
			t.Error(w)
		}
	}
}
