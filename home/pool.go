// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"bytesos/ai"
	"bytesos/door"
)

// Several computers of this home calculate one model together, see ../docs/pool.md

const (
	spareMB   = 160 // what each of them keeps for itself, see ../plug/work.go
	programMB = 20  // the program of the hub lies in the memory as well
)

// mate is one of them. The first one is the hub, where the model lies
type mate struct {
	one
	ask    asker
	cores  int
	hasMB  int    // of memory at all
	roomMB int    // that it can give, with what an older job of this kind holds now
	cpu    string // which version of the programs it needs
	others []string
	memory string // why the model must lie in the memory of the hub. Empty: it stays on its disk
}

// spokenTo is the way to one computer of this home
func spokenTo(key ed25519.PrivateKey, o one) (asker, error) {
	conf, err := door.Config(key, door.Known(o.name))
	if err != nil {
		return nil, err
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: conf}
	c := door.Straight(func(ctx context.Context) (net.Conn, error) { return d.DialContext(ctx, "tcp", o.at) })
	return func(method, what string, body io.Reader, size int64, w io.Writer) error {
		r, err := http.NewRequest(method, "https://plug"+what, body)
		if err != nil {
			return err
		}
		r.ContentLength = size
		a, err := c.Do(r)
		if err != nil {
			return err
		}
		defer a.Body.Close()
		if a.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(io.LimitReader(a.Body, 500))
			return fmt.Errorf("%s: %s", a.Status, plain(strings.TrimSpace(string(b))))
		}
		_, err = io.Copy(w, io.LimitReader(a.Body, most))
		return err
	}, nil
}

// look asks what it can give for the job with this name. held is the size of a file that may lie
// there already, with this sum
func (m *mate) look(job, sum string, held int64) error {
	var cpu, memory, report, work strings.Builder
	if err := errors.Join(m.ask("GET", "/file?path=/proc/cpuinfo", nil, 0, &cpu), m.ask("GET", "/file?path=/proc/meminfo", nil, 0, &memory),
		m.ask("GET", "/report", nil, 0, &report), m.ask("GET", "/work", nil, 0, &work)); err != nil {
		return fmt.Errorf("%s: %w", m.label, err)
	}
	var r struct {
		Cores    int `json:"cores"`
		MemoryMB int `json:"memory_mb"`
	}
	var all []worker
	if err := errors.Join(json.Unmarshal([]byte(report.String()), &r), json.Unmarshal([]byte(work.String()), &all)); err != nil {
		return fmt.Errorf("%s: %w", m.label, err)
	}
	var err error
	if m.cpu, err = ai.Version(cpu.String()); err != nil {
		return fmt.Errorf("%s: %w", m.label, err)
	}
	free := -1
	for _, l := range strings.Split(memory.String(), "\n") {
		if n, ok := strings.CutPrefix(l, "MemAvailable:"); ok {
			free, err = strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(n), "kB")))
		}
	}
	if free < 0 || err != nil {
		return errors.New(m.label + " does not say how much memory is free")
	}
	m.cores, m.hasMB, m.roomMB = r.Cores, r.MemoryMB, free>>10-spareMB
	for _, w := range all {
		if w.Name == job {
			m.roomMB += w.MemoryMB
		} else {
			m.others = append(m.others, plain(w.Name))
		}
	}
	// It knows better what it has promised to the others. An older BytesOS does not know the question
	var spare strings.Builder
	var its struct {
		MemoryMB *int `json:"memory_mb"`
	}
	if m.ask("GET", "/room?job="+job, nil, 0, &spare) == nil && json.Unmarshal([]byte(spare.String()), &its) == nil && its.MemoryMB != nil {
		m.roomMB = *its.MemoryMB
	}
	if sum == "" {
		return nil
	}
	room, err := m.disk(sum)
	switch {
	case err != nil && strings.HasPrefix(err.Error(), "404"):
		m.memory = "the BytesOS on it is too old to leave the file on its disk"
	case err != nil:
		_, why, _ := strings.Cut(err.Error(), ": ") // without the number
		m.memory = cmp.Or(why, err.Error())
	case !room.Here && int(held>>20) >= room.RoomMB:
		m.memory = fmt.Sprintf("its disk has room for %d MB only", room.RoomMB)
	}
	if room.Loaded || m.memory != "" && m.ask("GET", "/part?sum="+sum, nil, 0, io.Discard) == nil {
		m.roomMB += int(held >> 20)
	}
	return nil
}

// diskRoom is what the computer says about its disk, see use in ../plug/stays.go
type diskRoom struct {
	RoomMB       int `json:"room_mb"`
	Here, Loaded bool
	Rate         int `json:"rate_mb_s"`
}

func (m *mate) disk(sum string) (r diskRoom, err error) {
	var b strings.Builder
	if err = m.ask("GET", "/room?sum="+sum, nil, 0, &b); err == nil {
		err = json.Unmarshal([]byte(b.String()), &r)
	}
	return
}

// plan says how many layers each one calculates, the hub first, and what that needs
type plan struct {
	layers  []int
	needMB  []int // everything together
	ownMB   []int // of that, what its program may take
	filesMB int   // and what the hub uses of a file on its disk. 0: all of it lies in its memory
	missing int   // MB. Then it does not fit
}

// planFor divides the layers so that the memory of nobody gets much fuller than that of the others.
// With disk the file stays on the disk of the hub, and only what it uses itself has to be in its memory
func planFor(s shape, roomMB []int, disk bool) (p plan, err error) {
	if len(roomMB) < 2 || len(roomMB) > ai.Members+1 {
		return p, fmt.Errorf("a hub and 1 to %d members", ai.Members)
	}
	if len(roomMB) > len(s.layers) {
		return p, fmt.Errorf("the model has %d layers, and that is too few for %d computers", len(s.layers), len(roomMB))
	}
	weights, state := make([]int64, len(s.layers)+1), make([]int64, len(s.layers)+1) // of all layers before this one
	for i := range s.layers {
		weights[i+1], state[i+1] = weights[i]+s.layers[i], state[i]+s.state[i]*ai.Talk
	}
	own := func(who, from, to int) int {
		n := state[to] - state[from]
		if who == 0 {
			return ai.HubMB + int(n>>20) + 1
		}
		return ai.PartMB + int((n+weights[to]-weights[from])>>20) + 1
	}
	files := func(from, to int) int64 { return s.size - weights[len(s.layers)] + weights[to] - weights[from] }
	need := func(who, from, to int) int {
		if who == 0 && !disk { // the file lies in its memory, whole
			return own(who, from, to) + int(s.size>>20) + 1 + programMB
		} else if who == 0 {
			return own(who, from, to) + int(files(from, to)>>20) + 1 + programMB
		}
		return own(who, from, to) + 5 // for the program itself
	}
	short := func(who, from, to int) float64 { return float64(max(0, need(who, from, to)-max(0, roomMB[who]))) }
	p.layers = divide(len(s.layers), len(roomMB), short, func(a, b float64) float64 { return a + b })
	from := 0
	for who, n := range p.layers {
		p.missing += int(short(who, from, from+n))
		from += n
	}
	if p.missing == 0 {
		full := func(who, from, to int) float64 {
			n := float64(need(who, from, to)) / float64(roomMB[who])
			if n > 1 {
				return math.Inf(1)
			}
			return n
		}
		p.layers = divide(len(s.layers), len(roomMB), full, math.Max)
	}
	from = 0
	for who, n := range p.layers {
		p.needMB, p.ownMB = append(p.needMB, need(who, from, from+n)), append(p.ownMB, own(who, from, from+n))
		from += n
	}
	if disk {
		p.filesMB = int(files(0, p.layers[0])>>20) + 1
	}
	return p, nil
}

// divide gives each of them at least one layer, in their order, for the least cost altogether
func divide(layers, parts int, cost func(who, from, to int) float64, join func(a, b float64) float64) []int {
	best, begins := make([][]float64, parts), make([][]int, parts)
	for who := range parts {
		best[who], begins[who] = make([]float64, layers+1), make([]int, layers+1)
		for to := range layers + 1 {
			best[who][to] = math.Inf(1)
			if who == 0 {
				if to > 0 {
					best[0][to] = cost(0, 0, to)
				}
				continue
			}
			begins[who][to] = max(who, to-1)
			for from := who; from < to; from++ {
				if c := join(best[who-1][from], cost(who, from, to)); c < best[who][to] {
					best[who][to], begins[who][to] = c, from
				}
			}
		}
	}
	counts := make([]int, parts)
	for who, to := parts-1, layers; who >= 0; who-- {
		counts[who] = to - begins[who][to]
		to = begins[who][to]
	}
	return counts
}

// tell says in plain words who holds what
func (p plan) tell(all []*mate, s shape) string {
	var b strings.Builder
	first := 1
	for i, m := range all {
		n := p.layers[i]
		which := fmt.Sprintf("the layers %d to %d", first, first+n-1)
		if n == 1 {
			which = fmt.Sprintf("the layer %d", first)
		}
		if i == 0 {
			where := "on its disk"
			if p.filesMB == 0 {
				where = "in its memory, because " + m.memory
			}
			which = fmt.Sprintf("the hub: the whole file, %d MB, %s, and the work for %s of %d", s.size>>20, where, which, len(s.layers))
		}
		fmt.Fprintf(&b, "%s  %s. That needs %d MB of memory, and it can give %d\n", m.label, which, p.needMB[i], max(0, m.roomMB))
		first += n
	}
	return b.String()
}

// poolMember is one of them for the hub, see Member in ../plug/pool.go
type poolMember struct {
	Name   string `json:"name"`
	At     string `json:"at"`
	Called string `json:"called,omitempty"`
}

// member says where the hub finds it. The network card is another one there, so only the address counts
func (m *mate) member() (poolMember, error) {
	host, _, err := net.SplitHostPort(m.at)
	host, _, _ = strings.Cut(host, "%")
	if ip := net.ParseIP(host); err != nil || ip == nil || ip.To4() != nil || !ip.IsLinkLocalUnicast() {
		return poolMember{}, fmt.Errorf("%s does not answer in the network of this house", m.label)
	}
	return poolMember{m.name, host, m.label}, nil
}

// matesOf finds all of them. Each one answers only once: two names may mean the same one
func matesOf(key ed25519.PrivateKey, known []one, names []string) (all []*mate, err error) {
	seen := map[string]string{}
	for _, n := range names {
		o, err := reachOne(door.Public(key), which(known, n), n, 15*time.Second)
		if err != nil {
			return nil, err
		}
		if was := seen[o.name]; was != "" {
			return nil, fmt.Errorf("%q and %q are the same computer", was, n)
		}
		seen[o.name] = n
		ask, err := spokenTo(key, o)
		if err != nil {
			return nil, err
		}
		all = append(all, &mate{one: o, ask: ask})
	}
	return all, nil
}

// poolOn lets them calculate a model together. The programs lie in dir, from tools/build-llama-pc.sh
func poolOn(all []*mate, model, dir string, say io.Writer, wait time.Duration) error {
	s, err := shapeOf(model)
	if err != nil {
		return err
	}
	sum, err := sumOf(model)
	if err != nil {
		return err
	}
	var rooms []int
	var members []poolMember
	hub := all[0]
	for i, m := range all {
		if i == 0 {
			err = m.look("ai", sum, s.size)
		} else if err = m.look(ai.Part, "", 0); err == nil {
			var o poolMember
			o, err = m.member()
			members = append(members, o)
		}
		if err != nil {
			return err
		}
		rooms = append(rooms, m.roomMB)
	}
	p, err := planFor(s, rooms, hub.memory == "")
	if err != nil {
		return err
	}
	io.WriteString(say, p.tell(all, s))
	if p.missing > 0 {
		for _, m := range all {
			if len(m.others) > 0 {
				fmt.Fprintf(say, "On %s these work too: %s\n", m.label, strings.Join(m.others, ", "))
			}
		}
		return fmt.Errorf("it does not fit, %d MB are missing. Nothing was changed", p.missing)
	}
	if _, err := ai.Memory(int(s.size>>20), hub.hasMB); err == nil {
		fmt.Fprintf(say, "%s could run this model alone, and that would be faster than together: reach -on %q ai %s\n", hub.label, hub.label, filepath.Base(model))
	}
	// The programs of all of them must be here before anything changes there
	files := make([]string, len(all))
	for i, m := range all {
		name := "part-pc-"
		if i == 0 {
			name = "llama-pc-"
		}
		if files[i], err = filepath.Abs(filepath.Join(dir, name+m.cpu)); err != nil {
			return err
		}
		if _, err := os.Stat(files[i]); err != nil {
			return err
		}
	}
	if model, err = filepath.Abs(model); err != nil {
		return err
	}
	if p.filesMB > 0 { // that takes long, and the AI that runs there now can go on meanwhile
		_, took, err := putFile(hub.ask, ai.Model, model, true, said{say, hub.label})
		if err != nil {
			return fmt.Errorf("%s: %w", hub.label, err)
		}
		if r, err := hub.disk(sum); err == nil && r.Rate > 0 {
			cost, about := p.start(s, r.Rate, took, int(s.size>>20) < hub.roomMB)
			fmt.Fprintf(say, "%s  %s\n", hub.label, cost)
			wait = max(wait, 3*about)
		}
	}
	if err := hub.end("ai"); err != nil {
		return err
	}
	for i, m := range all[1:] {
		if err := errors.Join(m.end(ai.Part), m.ask("PUT", "/pool?hub="+url.QueryEscape(hub.name), nil, 0, said{say, m.label})); err != nil {
			return fmt.Errorf("%s: %w", m.label, err)
		}
		if err := m.put(ai.Part, map[string]any{"files": map[string]string{ai.Part: files[i+1]}, "run": ai.RunPart(m.cores), "memory_mb": p.ownMB[i+1]}, say); err != nil {
			return err
		}
	}
	if err := hub.put("ai", map[string]any{"files": map[string]string{ai.Program: files[0], ai.Model: model}, "run": ai.RunPool(hub.cores, p.layers[1:]),
		"memory_mb": p.ownMB[0], "files_mb": p.filesMB, "members": members}, say); err != nil {
		return err
	}
	return hub.listens(say, wait, 2*time.Second, all[1:]...)
}

// start says what it costs when this computer starts again. rate is how fast the disk has just given
// the file back, in MB a second, and took how long the file was on its way there and back. With
// fits the memory can hold all of it for a moment
func (p plan) start(s shape, rate int, took time.Duration, fits bool) (string, time.Duration) {
	sent, size := int64(0), s.size>>20
	for _, n := range s.layers[p.layers[0]:] {
		sent += n
	}
	// Once for its sum. The program reads all of it as well, and what it sends to the others once
	// more if that had to go meanwhile: 1.4 times the file in tools/pool-test.sh
	reads := size
	if !fits {
		reads = size * 24 / 10
	}
	second := float64(time.Second)
	about, more := time.Duration(float64(reads)/float64(rate)*second), " and the time to send that"
	if took > 0 { // all of it was sent, written and read
		about += time.Duration(max(0, float64(took)-float64(size)/float64(rate)*second) * float64(sent) / float64(s.size))
		more = ""
	}
	long := fmt.Sprintf("%d minutes", int(math.Ceil(about.Minutes())))
	if about < 100*time.Second {
		long = fmt.Sprintf("%d seconds", int(math.Ceil(about.Seconds())))
	}
	return fmt.Sprintf("whenever it starts, it reads %d MB from its disk and sends %d MB to the others. An estimate from what was just measured: about %s%s", reads, sent>>20, long, more), about
}

func sumOf(file string) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

// end ends a job there, if there is one
func (m *mate) end(name string) error {
	if m.ask("GET", "/work?name="+name, nil, 0, io.Discard) != nil {
		return nil
	}
	if err := m.ask("DELETE", "/work?name="+name, nil, 0, io.Discard); err != nil {
		return fmt.Errorf("%s: %w", m.label, err)
	}
	return nil
}

func (m *mate) put(name string, job map[string]any, say io.Writer) error {
	job["percent"], job["again"], job["keep"] = 100, true, true
	b, err := json.Marshal(job)
	if err == nil {
		err = putWork(m.ask, name, b, "/", said{say, m.label})
	}
	if err != nil {
		return fmt.Errorf("%s: %w", m.label, err)
	}
	return nil
}

// said puts the name of the computer in front of what it says
type said struct {
	w   io.Writer
	who string
}

func (s said) Write(b []byte) (int, error) {
	for _, l := range strings.Split(strings.TrimSpace(plain(string(b))), "\n") {
		if _, err := fmt.Fprintf(s.w, "%s  %s\n", s.who, l); err != nil {
			return 0, err
		}
	}
	return len(b), nil
}

// listens waits until the AI can be asked, and says for whom it waits
func (m *mate) listens(say io.Writer, wait, step time.Duration, others ...*mate) error {
	last := "?"
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(step) {
		var b strings.Builder
		if err := m.ask("GET", "/work?name=ai", nil, 0, &b); err != nil {
			return fmt.Errorf("%s: %w", m.label, err)
		}
		var w worker
		if err := json.Unmarshal([]byte(b.String()), &w); err != nil {
			return err
		}
		if w.Ready && m.ask("GET", "/talk/ai/health", nil, 0, io.Discard) == nil {
			fmt.Fprintf(say, "%s  the model can be asked now: reach -on %q open ai 127.0.0.1:8091\n", m.label, m.label)
			return nil
		}
		now := cmp.Or(w.Missing, w.Ended)
		if w.Runs {
			now = ""
		}
		if now != last && now != "" {
			fmt.Fprintf(say, "%s  %s\n", m.label, plain(w.how()))
			for _, o := range others { // the one that is missing knows why
				if !strings.Contains(w.Missing, o.label) {
					continue
				}
				its := make(chan worker, 1)
				go func() {
					var b strings.Builder
					var w worker
					if o.ask("GET", "/work?name="+ai.Part, nil, 0, &b) == nil && json.Unmarshal([]byte(b.String()), &w) == nil {
						its <- w
					}
				}()
				select {
				case w := <-its:
					if w.Ended != "" {
						fmt.Fprintf(say, "%s  %s\n", o.label, plain(w.how()))
					}
				case <-time.After(5 * time.Second): // it does not answer
				}
			}
		} else if now != last {
			fmt.Fprintf(say, "%s  reads the model and gives the others their layers\n", m.label)
		}
		last = now
	}
	return errors.New("it does not listen yet. It goes on trying, see reach -on NAME work ai")
}

// poolOff ends it everywhere, and nobody but home is let in any more. One that does not answer
// does not keep the others from it
func poolOff(key ed25519.PrivateKey, known []one, names []string, say io.Writer) (err error) {
	for i, n := range names {
		all, e := matesOf(key, known, []string{n})
		if e == nil {
			e = all[0].off(i == 0, say)
		}
		err = errors.Join(err, e)
	}
	return
}

func (m *mate) off(hub bool, say io.Writer) error {
	if hub {
		if err := m.end("ai"); err != nil {
			return err
		}
	} else if err := errors.Join(m.end(ai.Part), m.ask("DELETE", "/pool", nil, 0, io.Discard)); err != nil {
		return fmt.Errorf("%s: %w", m.label, err)
	}
	fmt.Fprintf(say, "%s  is free again\n", m.label)
	return nil
}
