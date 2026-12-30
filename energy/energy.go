// SPDX-License-Identifier: GPL-2.0-only

// Package energy reads what a device takes while it works on something, for example on the answer of a
// model. Linux tells that in two places. While a battery supplies the device, the battery knows it for
// all of it, with the screen. And most processors since 2011 count what they take themselves, but not
// the screen, the disks and the power supply. A device that has neither says nothing: no guesses.
package energy

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Spent is what one piece of work has taken
type Spent struct {
	Joules  float64 `json:"joules"`
	Seconds float64 `json:"seconds"`
	Battery bool    `json:"battery"` // the whole device, and not only its processor
}

// Say puts it into words, or says nothing when it is too little to be true
func (s *Spent) Say() string {
	if s == nil || !(s.Joules >= 10 && s.Joules < 1e8) {
		return ""
	}
	who := "The processor"
	if s.Battery {
		who = "This device"
	}
	return fmt.Sprintf("%s took about %d joules for it, as much as a 10-watt lamp in %s.", who, round(s.Joules), span(s.Joules/10))
}

// round keeps two digits, because more would not be true
func round(f float64) int {
	d := math.Pow(10, math.Max(0, math.Floor(math.Log10(f))-1))
	return int(math.Round(f/d) * d)
}

func span(seconds float64) string {
	n, unit := seconds, "second"
	if n >= 3600 {
		n, unit = n/3600, "hour"
	} else if n >= 60 {
		n, unit = n/60, "minute"
	}
	say := fmt.Sprint(math.Round(n*10) / 10)
	if n >= 9.95 {
		say = fmt.Sprint(round(n))
	}
	if say == "1" {
		return say + " " + unit
	}
	return say + " " + unit + "s"
}

// And adds the next piece of the same work. Both have to come from the same place
func (s *Spent) And(o *Spent) *Spent {
	if s == nil || o == nil || s.Battery != o.Battery {
		return nil
	}
	return &Spent{s.Joules + o.Joules, s.Seconds + o.Seconds, s.Battery}
}

// Meter reads once a second. The counter of a processor begins anew after some minutes of hard work, and
// a battery only says what it gives at this moment
type Meter struct {
	sys   string
	mu    sync.Mutex
	stop  chan struct{}
	began time.Time
	last  time.Time

	zones []zone // the counters of the processor
	cpu   float64
	noCPU bool

	watts, all float64   // what the battery gives now, and what it has given
	fresh      time.Time // when it has said something new
	moved      bool
	noBattery  bool

	up      string  // where Linux says how long it is up, and that goes on in its sleep
	upBegan float64 // and what it said at the beginning
}

type zone struct {
	file      string
	last, max uint64
}

// Every is how often it reads. A test may be in a hurry
var Every = time.Second

// Begin starts to count. root is "/", or the folder of a test
func Begin(root string) *Meter {
	m := &Meter{sys: filepath.Join(root, "sys/class"), stop: make(chan struct{}), began: time.Now()}
	m.last, m.fresh, m.up = m.began, m.began, filepath.Join(root, "proc/uptime")
	m.upBegan = m.isUp()
	m.find()
	m.watts, m.noBattery = m.gives()
	if m.noCPU && m.noBattery {
		return m
	}
	stop, t := m.stop, time.NewTicker(Every)
	go func() {
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-t.C:
				m.read(now)
			}
		}
	}()
	return m
}

// End says what it was. Nothing when this device does not know, or not for certain
func (m *Meter) End() *Spent {
	if m == nil || m.stop == nil {
		return nil
	}
	close(m.stop)
	m.read(time.Now())
	m.mu.Lock()
	defer m.mu.Unlock()
	m.stop = nil
	s := &Spent{Seconds: m.last.Sub(m.began).Seconds()}
	if m.isUp()-m.upBegan > s.Seconds+3 {
		return nil // it slept in between, and our seconds did not go on
	}
	switch {
	case !m.noBattery && m.moved:
		s.Joules, s.Battery = m.all, true
	case !m.noCPU:
		s.Joules = m.cpu
	default:
		return nil
	}
	return s
}

const (
	mostWatts = 1000 // of one processor or one battery. Whatever says more is wrong
	mostGap   = 30 * time.Second
	mostStale = 5 * time.Second // some batteries say the same number for a minute, whatever goes on
)

func (m *Meter) isUp() float64 {
	first, _, _ := strings.Cut(text(m.up), " ")
	n, _ := strconv.ParseFloat(first, 64)
	return n
}

func (m *Meter) read(now time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	gap := now.Sub(m.last)
	if gap <= 0 {
		return
	}
	m.last = now
	if gap > mostGap { // it slept in between
		m.noCPU, m.noBattery = true, true
	}
	if !m.noBattery {
		var w float64
		w, m.noBattery = m.gives()
		m.all += (m.watts + w) / 2 * gap.Seconds()
		if w != m.watts {
			m.fresh, m.moved = now, true
		}
		m.watts = w
		m.noBattery = m.noBattery || now.Sub(m.fresh) > mostStale
	}
	for i := range m.zones {
		z := &m.zones[i]
		n, ok := number(z.file)
		if m.noCPU = m.noCPU || !ok; m.noCPU {
			return
		}
		d := n - z.last
		if n < z.last { // it has begun anew
			d = z.max - z.last + n
		}
		z.last = n
		j := float64(d) / 1e6
		if j > mostWatts*max(gap.Seconds(), 0.1) {
			m.noCPU = true
			return
		}
		m.cpu += j
	}
}

// find looks for the counters: one for every processor with all that is in it, and one for its memory where
// there is one. The others count parts of these once more
func (m *Meter) find() {
	all, _ := filepath.Glob(filepath.Join(m.sys, "powercap/intel-rapl:*"))
	for _, p := range all {
		if n := text(filepath.Join(p, "name")); !strings.HasPrefix(n, "package") && n != "dram" {
			continue
		}
		z := zone{file: filepath.Join(p, "energy_uj")}
		var ok, most bool
		z.last, ok = number(z.file)
		z.max, most = number(filepath.Join(p, "max_energy_range_uj"))
		if !ok || !most || z.max < z.last {
			m.noCPU = true
			return
		}
		m.zones = append(m.zones, z)
	}
	m.noCPU = len(m.zones) == 0
}

// gives is how many watts come out of the batteries now, when nothing else supplies the device
func (m *Meter) gives() (watts float64, no bool) {
	all, _ := filepath.Glob(filepath.Join(m.sys, "power_supply/*"))
	from, cable, forced, seen := false, false, false, map[string]bool{}
	for _, p := range all {
		file := func(n string) string { return text(filepath.Join(p, n)) }
		if file("scope") == "Device" { // of a mouse
			continue
		}
		forced = forced || strings.Contains(file("charge_behaviour"), "[force-discharge]")
		if file("type") != "Battery" {
			cable = cable || file("online") != "" && file("online") != "0"
			continue
		}
		if file("present") == "0" {
			continue
		}
		switch file("status") {
		case "Full", "Not charging":
			continue // the other one gives it
		case "Discharging", "":
		default:
			return 0, true
		}
		if is := file("voltage_now") + " " + file("current_now") + " " + file("power_now"); seen[is] {
			continue // two names of the same one
		} else {
			seen[is] = true
		}
		w, ok := signed(filepath.Join(p, "power_now"))
		w /= 1e6
		if !ok {
			a, ok1 := signed(filepath.Join(p, "current_now"))
			v, ok2 := signed(filepath.Join(p, "voltage_now"))
			if w, ok = a*v/1e12, ok1 && ok2; w > 0 && file("status") == "" {
				return 0, true // the gauge of a phone has a minus for what goes out
			}
		}
		if w = math.Abs(w); !ok || w > mostWatts {
			return 0, true
		}
		watts, from = watts+w, from || w > 0
	}
	return watts, !from || cable && !forced
}

func text(file string) string {
	b, _ := os.ReadFile(file)
	return strings.TrimSpace(string(b))
}

func number(file string) (uint64, bool) {
	n, err := strconv.ParseUint(text(file), 10, 64)
	return n, err == nil
}

func signed(file string) (float64, bool) {
	n, err := strconv.ParseInt(text(file), 10, 64)
	return float64(n), err == nil
}
