// SPDX-License-Identifier: GPL-2.0-only
package energy

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// made is a device of files. set changes one of them at once, as the kernel does
func made(t *testing.T, files map[string]string) (string, func(name, v string)) {
	root := t.TempDir()
	set := func(name, v string) {
		f := filepath.Join(root, "sys/class", name)
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f+"~", []byte(v+"\n"), 0o644)
		if err := os.Rename(f+"~", f); err != nil {
			t.Fatal(err)
		}
	}
	for n, v := range files {
		set(n, v)
	}
	return root, set
}

// steps gives a meter its seconds one by one, without waiting for them
func steps(m *Meter, n int, each func(i int)) {
	for i := range n {
		each(i)
		m.read(m.last.Add(time.Second))
	}
}

func end(m *Meter) *Spent {
	close(m.stop)
	m.stop = make(chan struct{})
	return m.End()
}

func hurry(t *testing.T, d time.Duration) {
	was := Every
	Every = d
	t.Cleanup(func() { Every = was })
}

func processor(n string, more map[string]string) map[string]string {
	f := map[string]string{
		"powercap/intel-rapl/enabled":                    "1",
		"powercap/intel-rapl:0/name":                     "package-0",
		"powercap/intel-rapl:0/energy_uj":                n,
		"powercap/intel-rapl:0/max_energy_range_uj":      "65532610987",
		"powercap/intel-rapl:0:0/name":                   "core",
		"powercap/intel-rapl:0:0/energy_uj":              "77",
		"powercap/intel-rapl:0:0/max_energy_range_uj":    "65532610987",
		"powercap/intel-rapl:0:1/name":                   "dram",
		"powercap/intel-rapl:0:1/energy_uj":              "1000",
		"powercap/intel-rapl:0:1/max_energy_range_uj":    "65532610987",
		"powercap/intel-rapl:1/name":                     "psys",
		"powercap/intel-rapl:1/energy_uj":                "5",
		"powercap/intel-rapl:1/max_energy_range_uj":      "65532610987",
		"powercap/intel-rapl-mmio:0/name":                "package-0",
		"powercap/intel-rapl-mmio:0/energy_uj":           "9",
		"powercap/intel-rapl-mmio:0/max_energy_range_uj": "65532610987",
	}
	for k, v := range more {
		f[k] = v
	}
	return f
}

func near(t *testing.T, s *Spent, joules float64, battery bool) {
	t.Helper()
	if s == nil {
		t.Fatal("it says nothing")
	}
	if d := s.Joules - joules; d > 0.01 || d < -0.01 || s.Battery != battery {
		t.Errorf("%+v, not %v %v", *s, joules, battery)
	}
}

func TestProcessor(t *testing.T) {
	hurry(t, time.Hour)
	// Its counter begins anew in the middle: 30 watts, and 2 for the memory
	start := uint64(65532610987 - 45_000_000)
	root, set := made(t, processor(fmt.Sprint(start), nil))
	m := Begin(root)
	steps(m, 10, func(i int) {
		set("powercap/intel-rapl:0/energy_uj", fmt.Sprint((start+uint64(i+1)*30_000_000)%65532610987))
		set("powercap/intel-rapl:0:1/energy_uj", fmt.Sprint(1000+(i+1)*2_000_000))
		set("powercap/intel-rapl:0:0/energy_uj", fmt.Sprint((i+1)*9_000_000))
	})
	s := end(m)
	near(t, s, 320, false)
	if s.Seconds < 10 || s.Seconds > 11 {
		t.Error(s.Seconds)
	}
	for name, spoil := range map[string]func(set func(string, string), i int){
		"gone":     func(set func(string, string), i int) { set("powercap/intel-rapl:0/energy_uj", "") },
		"too much": func(set func(string, string), i int) { set("powercap/intel-rapl:0/energy_uj", "9000000000") },
	} {
		root, set := made(t, processor("0", nil))
		m := Begin(root)
		steps(m, 3, func(i int) {
			if i == 1 {
				spoil(set, i)
			}
		})
		if s := end(m); s != nil {
			t.Errorf("%s: %+v", name, *s)
		}
	}
	// It slept in between
	root, _ = made(t, processor("0", nil))
	m = Begin(root)
	m.read(m.last.Add(time.Hour))
	if s := end(m); s != nil {
		t.Errorf("slept: %+v", *s)
	}
	// The same, and our seconds have not gone on meanwhile
	for up, want := range map[string]bool{"100.5 1.0": true, "3700.0 1.0": false} {
		root, _ = made(t, processor("0", nil))
		os.MkdirAll(root+"/proc", 0o755)
		os.WriteFile(root+"/proc/uptime", []byte("100.0 1.0\n"), 0o644)
		m = Begin(root)
		os.WriteFile(root+"/proc/uptime", []byte(up+"\n"), 0o644)
		if s := end(m); (s != nil) != want {
			t.Errorf("%s: %+v", up, s)
		}
	}
	// Only root may read it, and here it cannot be read
	root, _ = made(t, processor("0", map[string]string{"powercap/intel-rapl:0/energy_uj": "permission"}))
	if s := Begin(root).End(); s != nil {
		t.Errorf("%+v", *s)
	}
}

func TestBattery(t *testing.T) {
	hurry(t, time.Hour)
	laptop := map[string]string{
		"power_supply/AC/type": "Mains", "power_supply/AC/online": "0",
		"power_supply/BAT0/type": "Battery", "power_supply/BAT0/status": "Discharging", "power_supply/BAT0/present": "1", "power_supply/BAT0/power_now": "12000000",
		"power_supply/BAT1/type": "Battery", "power_supply/BAT1/status": "Not charging", "power_supply/BAT1/present": "1", "power_supply/BAT1/power_now": "0",
		"power_supply/mouse/type": "Battery", "power_supply/mouse/scope": "Device", "power_supply/mouse/status": "Discharging",
	}
	root, set := made(t, laptop)
	m := Begin(root)
	steps(m, 10, func(i int) { set("power_supply/BAT0/power_now", fmt.Sprint(20000000+i%2)) })
	near(t, end(m), 16+9*20, true)
	// It says something new, but only after half a minute
	set("power_supply/BAT0/power_now", "5000000")
	m = Begin(root)
	steps(m, 36, func(i int) {
		if i >= 30 {
			set("power_supply/BAT0/power_now", fmt.Sprint(25000000+i))
		}
	})
	if s := end(m); s != nil {
		t.Errorf("an old number was taken for one of now: %+v", *s)
	}

	// Some say the same for a minute. Then the processor is better, and without it nobody knows
	root, set = made(t, laptop)
	m = Begin(root)
	steps(m, 5, func(int) {})
	if s := end(m); s != nil {
		t.Errorf("it has said nothing new: %+v", *s)
	}
	for n, v := range processor("0", nil) {
		set(n, v)
	}
	m = Begin(root)
	steps(m, 5, func(i int) { set("powercap/intel-rapl:0/energy_uj", fmt.Sprint((i+1)*8_000_000)) })
	near(t, end(m), 40, false)

	// The cable comes in the middle
	root, set = made(t, laptop)
	m = Begin(root)
	steps(m, 5, func(i int) {
		set("power_supply/BAT0/power_now", fmt.Sprint(12000000+i*1000))
		if i == 3 {
			set("power_supply/AC/online", "1")
		}
	})
	if s := end(m); s != nil {
		t.Errorf("with the cable: %+v", *s)
	}

	// A phone: a minus is what goes out, and with the cable in it can use its battery on purpose
	phone := map[string]string{
		"power_supply/charger/type": "USB", "power_supply/charger/online": "1", "power_supply/charger/charge_behaviour": "auto inhibit-charge [force-discharge]",
		"power_supply/battery/type": "Battery", "power_supply/battery/current_now": "-500000", "power_supply/battery/voltage_now": "4000000",
	}
	root, set = made(t, phone)
	m = Begin(root)
	steps(m, 4, func(i int) { set("power_supply/battery/current_now", "-1000000") })
	near(t, end(m), 3+3*4, true)
	for n := range map[string]string{"type": "", "current_now": "", "voltage_now": ""} { // the same battery under another name
		b, _ := os.ReadFile(filepath.Join(root, "sys/class/power_supply/battery", n))
		set("power_supply/bms/"+n, string(b[:len(b)-1]))
	}
	if w, no := (&Meter{sys: filepath.Join(root, "sys/class")}).gives(); w != 4 || no {
		t.Error("counted twice:", w, no)
	}
	root, set = made(t, laptop)
	for n, v := range map[string]string{"power_supply/AC/online": "2", "power_supply/BAT0/status": "Unknown", "power_supply/BAT1/status": "Charging"} {
		was, _ := os.ReadFile(filepath.Join(root, "sys/class", n))
		set(n, v)
		if _, no := (&Meter{sys: filepath.Join(root, "sys/class")}).gives(); !no {
			t.Errorf("%s: %s: it believes the battery", n, v)
		}
		set(n, string(was[:len(was)-1]))
	}
	for n, v := range map[string]string{"power_supply/charger/charge_behaviour": "[auto] inhibit-charge force-discharge", "power_supply/battery/current_now": "300000"} {
		root, _ = made(t, phone)
		f := filepath.Join(root, "sys/class", n)
		os.WriteFile(f, []byte(v), 0o644)
		if s := Begin(root).End(); s != nil {
			t.Errorf("%s: %+v", v, *s)
		}
	}
}

func TestNothing(t *testing.T) {
	if s := Begin(t.TempDir()).End(); s != nil || s.Say() != "" {
		t.Errorf("%+v", s)
	}
	var m *Meter
	if m.End() != nil {
		t.Error("no meter")
	}
}

// With its own seconds, as in real use
func TestItself(t *testing.T) {
	hurry(t, 10*time.Millisecond)
	root, set := made(t, processor("0", nil))
	m := Begin(root)
	for i := range 20 {
		set("powercap/intel-rapl:0/energy_uj", fmt.Sprint((i+1)*500_000))
		time.Sleep(5 * time.Millisecond)
	}
	near(t, m.End(), 10, false)
	if m.End() != nil {
		t.Error("twice")
	}
}

func TestSay(t *testing.T) {
	for _, c := range []struct {
		s    Spent
		want string
	}{
		{Spent{Joules: 9}, ""},
		{Spent{Joules: 10.2}, "The processor took about 10 joules for it, as much as a 10-watt lamp in 1 second."},
		{Spent{Joules: 900}, "The processor took about 900 joules for it, as much as a 10-watt lamp in 1.5 minutes."},
		{Spent{Joules: 54000}, "The processor took about 54000 joules for it, as much as a 10-watt lamp in 1.5 hours."},
		{Spent{Joules: 213.7, Battery: true}, "This device took about 210 joules for it, as much as a 10-watt lamp in 21 seconds."},
		{Spent{Joules: 4460}, "The processor took about 4500 joules for it, as much as a 10-watt lamp in 7.4 minutes."},
		{Spent{Joules: 99.7}, "The processor took about 100 joules for it, as much as a 10-watt lamp in 10 seconds."},
		{Spent{Joules: 90000}, "The processor took about 90000 joules for it, as much as a 10-watt lamp in 2.5 hours."},
	} {
		if got := c.s.Say(); got != c.want {
			t.Errorf("%q, not %q", got, c.want)
		}
	}
	a, b := &Spent{3, 1, true}, &Spent{4, 2, true}
	if s := a.And(b); s == nil || *s != (Spent{7, 3, true}) {
		t.Error(s)
	}
	if a.And(&Spent{4, 2, false}) != nil || a.And(nil) != nil {
		t.Error("two places do not add up")
	}
}
