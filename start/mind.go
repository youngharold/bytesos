// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"bytesos/ai"
)

// The small AI of this device goes along when it puts BytesOS on a computer, if that has the memory
// for it. There it runs from the computer's own disk and asks nobody else.

// mind is that AI, with the programs for the kinds of processors that an ordinary computer has
type mind struct {
	model    string            // a file
	sums     map[string]string // of all files here
	programs map[string]string // by the kind of processor
	mb       int
}

// ownMind is what lies on the storage. See ../../second-shift/tools/put-mind.sh
func (s *Screen) ownMind() (m mind, ok bool) {
	at := func(n string) string { return filepath.Join(s.root, "data/model", n) }
	b, err := os.ReadFile(at("sums"))
	if err != nil {
		return m, false
	}
	m = mind{sums: map[string]string{}, programs: map[string]string{}}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) != 2 || len(f[0]) != 64 || f[1] != filepath.Base(f[1]) {
			continue
		}
		file := at(f[1])
		i, err := os.Stat(file)
		if err != nil {
			continue
		}
		m.sums[file] = f[0]
		if v, is := strings.CutPrefix(f[1], "llama-pc-"); is {
			m.programs[v] = file
		} else if strings.HasSuffix(f[1], ".gguf") {
			m.model, m.mb = file, int(i.Size()>>20)
		}
	}
	return m, m.model != "" && len(m.programs) > 0
}

// job is the one for this computer, and the files that go there. freeMB is what it has to give now
func (m mind) job(cpuinfo string, cores, memoryMB, freeMB int) (job []byte, files []string, err error) {
	v, err := ai.Version(cpuinfo)
	if err != nil {
		return nil, nil, err
	}
	older := m.programs[v] == "" // a newer processor can do with the older program
	its := v
	if older {
		its = ai.Old
	}
	program := m.programs[its]
	if program == "" {
		return nil, nil, errors.New("I have no AI program for its kind of processor")
	}
	own, err := ai.Memory(m.mb, memoryMB)
	if err != nil {
		return nil, nil, err
	}
	names := map[string]string{ai.Program: m.sums[program], ai.Model: m.sums[m.model]}
	files = []string{program, m.model}
	need := own + besides
	for _, f := range files {
		need += m.size(f)
	}
	if need > freeMB {
		return nil, nil, fmt.Errorf("it needs %.1f GB of free memory there, and only %.1f GB are free now", float64(need)/1024, float64(freeMB)/1024)
	}
	// The other program is for the next computer that this one starts
	if older {
		names[ai.Other(ai.Old)] = m.sums[program]
	}
	for other, file := range m.programs {
		if other != its && need+m.size(file) <= freeMB {
			names[ai.Other(other)], files = m.sums[file], append(files, file)
		}
	}
	job, err = json.Marshal(map[string]any{"files": names, "run": ai.Run(cores), "memory_mb": own, "percent": 100, "again": true, "keep": true})
	return job, files, err
}

// besides is what the computer keeps for itself, see spareMB in ../plug, and some more
const besides = 160 + 100

func (m mind) size(file string) int {
	i, err := os.Stat(file)
	if err != nil {
		return 1 << 20 // it fits nowhere
	}
	return int(i.Size()>>20) + 1
}

// moving is how far the AI is on its way
type moving struct{ sent, size atomic.Int64 }

var (
	waitForDisk = 3 * time.Minute  // until the computer works with the new installation
	waitForMind = 4 * time.Minute  // until the AI listens there
	mindStays   = 20 * time.Second // it listens before it has read its model, and can still fail then
	mindLook    = 2 * time.Second

	errAway    = errors.New("it does not answer any more")
	errStopped = errors.New("you have stopped it")
	errMissing = errors.New("a part of it is missing here")
	errLong    = errors.New("it took too long")
	errEnds    = errors.New("my small AI is on its disk, but it ends there again and again. The computer may be too small for it")
	errAsleep  = errors.New("my small AI is on its disk, but it has not woken up yet")
)

// away says in own words why nothing comes back: what the other side has sent does not belong
// into the notes of this device
func away(ctx context.Context) error {
	switch why := context.Cause(ctx); {
	case errors.Is(why, errStopped):
		return errStopped
	case errors.Is(why, context.DeadlineExceeded):
		return errLong
	}
	return errAway
}

// thinks asks the computer whether the AI of this device can live there
func (w *Way) thinks(ctx context.Context, who string, m mind, cores, memoryMB int) (job []byte, files []string, err error) {
	c, err := w.near(who)
	if err != nil {
		return nil, nil, err
	}
	defer c.CloseIdleConnections()
	ctx, end := context.WithTimeout(ctx, 20*time.Second)
	defer end()
	var is [2]string
	for i, f := range []string{"/proc/cpuinfo", "/proc/meminfo"} {
		r, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://plug/file?path="+f, nil)
		if err != nil {
			return nil, nil, err
		}
		res, err := c.Do(r)
		if err != nil {
			return nil, nil, errAway
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if res.Body.Close(); err != nil {
			return nil, nil, errAway
		}
		is[i] = string(b)
	}
	free := 0
	if _, l, ok := strings.Cut(is[1], "MemAvailable:"); ok {
		fmt.Sscan(l, &free)
	}
	return m.job(is[0], cores, memoryMB, free>>10)
}

// giveMind sends it to the computer on whose disk this device has just put BytesOS
func (w *Way) giveMind(ctx context.Context, k copying) error {
	c, err := w.near(k.who)
	if err != nil {
		return errAway
	}
	defer c.CloseIdleConnections()
	ask := func(method, what string, body io.Reader, size int64) (int, string, error) {
		r, err := http.NewRequestWithContext(ctx, method, "https://plug"+what, body)
		if err != nil {
			return 0, "", errAway
		}
		r.ContentLength = size
		res, err := c.Do(r)
		if err != nil {
			return 0, "", away(ctx)
		}
		defer res.Body.Close()
		b, err := io.ReadAll(io.LimitReader(res.Body, 256<<10))
		if err != nil {
			return 0, "", away(ctx)
		}
		return res.StatusCode, string(b), nil
	}
	pause := func(d time.Duration) error {
		select {
		case <-ctx.Done():
			return away(ctx)
		case <-time.After(d):
			return nil
		}
	}
	// What it says is for the page only, and never with the key that it may have got before
	refused := func(code int, said string) error {
		if code == http.StatusGone && w.home != "" {
			return errors.New("it cannot take it in this start. Your home can give it one later")
		} else if code == http.StatusGone {
			return errors.New("it cannot take it in this start")
		}
		return errors.New("it says: " + w.clean(strings.TrimSpace(printable(said[:min(len(said), 300)]))))
	}
	var all int64
	for _, f := range k.files {
		i, err := os.Stat(f)
		if err != nil {
			return errMissing
		}
		all += i.Size()
	}
	k.moving.size.Store(all)
	send := func(file string) error {
		f, err := os.Open(file)
		if err != nil {
			return errMissing
		}
		defer f.Close()
		i, err := f.Stat()
		if err != nil {
			return errMissing
		}
		part, late := "/part?sum="+k.mind.sums[file], time.Now().Add(waitForDisk)
		code, said, err := ask(http.MethodGet, part, nil, 0)
		for ; err == nil && code == http.StatusTooEarly; code, said, err = ask(http.MethodGet, part, nil, 0) {
			if time.Now().After(late) {
				return errors.New("it cannot use its new disk yet")
			}
			if err := pause(time.Second); err != nil {
				return err
			}
		}
		if err != nil {
			return err
		}
		if code == http.StatusOK { // it is there already
			k.moving.sent.Add(i.Size())
			return nil
		}
		if code != http.StatusNotFound {
			return refused(code, said)
		}
		code, said, err = ask(http.MethodPut, part, counted{io.LimitReader(f, i.Size()), &k.moving.sent}, i.Size())
		if err == nil && code != http.StatusOK {
			err = refused(code, said)
		}
		return err
	}
	for _, f := range k.files {
		if err := send(f); err != nil {
			return err
		}
	}
	code, said, err := ask(http.MethodPut, "/work?name=ai", bytes.NewReader(k.job), int64(len(k.job)))
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return refused(code, said)
	}
	// Does it lie on the disk for certain, and does it run? An old computer needs a while to wake it
	since, starts := time.Now(), 0
	for late := time.Now().Add(waitForMind); ; {
		code, b, err := ask(http.MethodGet, "/work?name=ai", nil, 0)
		if err != nil {
			return err
		}
		var its struct {
			Runs, Ready, Kept bool
			Doubt             string
			Starts            int
		}
		if code != http.StatusOK || json.Unmarshal([]byte(b), &its) != nil {
			return errors.New("it does not know anything about it any more")
		}
		good := its.Runs && its.Ready && its.Starts == starts
		if starts = its.Starts; !good {
			since = time.Now()
		}
		switch {
		case !its.Kept || its.Doubt != "":
			return refused(code, said)
		case its.Starts > 2:
			return errEnds
		case good && time.Since(since) >= mindStays:
			w.note("my small AI is on its disk, too")
			return nil
		case time.Now().After(late):
			return errAsleep
		}
		if err := pause(mindLook); err != nil {
			return err
		}
	}
}
