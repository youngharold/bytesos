package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pretendBIOS makes the files as the drivers of these makers show them
func pretendBIOS(t *testing.T, maker, password string, files map[string][2]string) string {
	sys := t.TempDir()
	put := func(p, s string) {
		p = filepath.Join(sys, "class/firmware-attributes", maker, p)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(s+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("authentication/Admin/role", "bios-admin")
	put("authentication/Admin/is_enabled", password)
	put("authentication/System/role", "power-on")
	put("authentication/System/is_enabled", "1")
	put("attributes/pending_reboot", "0")
	put("attributes/SecureBoot/current_value", "Enabled")
	put("attributes/SecureBoot/possible_values", "Disabled;Enabled;")
	for n, v := range files {
		put("attributes/"+n+"/current_value", v[0])
		if v[1] != "" {
			put("attributes/"+n+"/possible_values", v[1])
		}
	}
	return sys
}

func TestRises(t *testing.T) {
	for _, c := range []struct {
		maker string
		files map[string][2]string
		want  string
	}{
		{"dell-wmi-sysman", map[string][2]string{"AcPwrRcvry": {"Off", "Off;Last;On;"}, "WakeOnLan": {"Disabled", "Disabled;LanOnly;LanWithPxeBoot;"}},
			"After a power cut: Off of Off,Last,On, best Last. When home wakes it: Disabled of Disabled,LanOnly,LanWithPxeBoot, best LanOnly"},
		{"thinklmi", map[string][2]string{"OnByAcAttach": {"Disable", "Disable;Enable"}, "WakeOnLAN": {"ACOnly", "Disable;ACOnly;ACandBattery"}, "WakeOnLANDock": {"Enable", "Disable;Enable"}},
			"After a power cut: Disable of Disable,Enable, best Enable. When home wakes it: ACOnly of Disable,ACOnly,ACandBattery, best ACOnly"},
		{"thinklmi", map[string][2]string{"After Power Loss": {"Power Off", "Power On;Power Off;Last State"}, "Wake on LAN": {"Automatic", ""}},
			"After a power cut: Power Off of Power On,Power Off,Last State, best Last State"},
		{"hp-bioscfg", map[string][2]string{"After Power Loss": {"Power Off", "Power Off;Power On;Previous State"}, "Wake On LAN": {"Boot to Hard Drive", "Disabled;Boot to Network;Boot to Hard Drive;Boot to Normal Boot Order"}},
			"After a power cut: Power Off of Power Off,Power On,Previous State, best Previous State. When home wakes it: Boot to Hard Drive of Disabled,Boot to Network,Boot to Hard Drive,Boot to Normal Boot Order, best Boot to Hard Drive"},
		{"dell-wmi-sysman", map[string][2]string{"AcPwrRcvry": {"O\x1b[2Jff", "Off;Last;On;"}, "WakeOnLan": {"Disabled", "Disabled;\x1b[31mOn;"}}, ""},
		{"dell-wmi-sysman", map[string][2]string{"AcPwrRcvryX": {"Off", "Off;On;"}}, ""},
	} {
		sys, got := pretendBIOS(t, c.maker, "0", c.files), []string{}
		for _, s := range settingsIn(sys) {
			if s.read() {
				got = append(got, s.title+": "+s.now+" of "+strings.Join(s.can, ",")+", best "+s.best())
			}
		}
		if s := strings.Join(got, ". "); s != c.want {
			t.Errorf("%s\ngot  %s\nwant %s", c.maker, s, c.want)
		}
	}
	if settingsIn(t.TempDir()) != nil || guarded(t.TempDir()) {
		t.Error("a computer without such a BIOS has one")
	}
}

func TestRiseHere(t *testing.T) {
	two := map[string][2]string{"AcPwrRcvry": {"Off", "Off;Last;On;"}, "WakeOnLan": {"Disabled", "Disabled;LanOnly;"}}
	one := map[string][2]string{"AcPwrRcvry": {"Off", "Off;Last;On;"}}
	for _, c := range []struct {
		name     string
		files    map[string][2]string
		password string
		keys     []string
		want     string // power, wake
		err      string
	}{
		{"yes", two, "0", []string{"1\r", "2\r", "yes\r", "\r"}, "Last Disabled", ""},
		{"the other", two, "0", []string{"2\r", "2\r", "YES\r", "\r"}, "Off LanOnly", ""},
		{"only one", one, "0", []string{"3\r", "yes\r", "\r"}, "On", ""},
		{"a number that is none", one, "0", []string{"7\r", "x\r", "2\r", "yes\r", "\r"}, "Last", ""},
		{"no", one, "0", []string{"2\r", "no\r", "\x1b"}, "Off", ""},
		{"half a yes", one, "0", []string{"2\r", "ye\r", "\x1b"}, "Off", ""},
		{"back", two, "0", []string{"1\r", "\x1b", "\x1b"}, "Off Disabled", ""},
		{"the same again", two, "0", []string{"1\r", "1\r", "\x1b"}, "Off Disabled", ""},
		{"a password", two, "1", nil, "Off Disabled", "password"},
		{"nothing known", nil, "0", nil, "", "does not say"},
	} {
		sys := pretendBIOS(t, "dell-wmi-sysman", c.password, c.files)
		f := &face{texts: make(chan leaf, 1), news: make(chan struct{}, 1), points: [2]int{1024, 768}}
		done := make(chan error, 1)
		go func() { done <- riseHere(f, sys) }()
		var was *line
		for i, k := range c.keys {
			for end := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
				f.mu.Lock()
				l := f.line
				if l != nil && l != was {
					was = l
					if strings.Count(l.page(), "\n") > 22 {
						t.Errorf("%s: page %d is too long:\n%s", c.name, i, l.page())
					}
					l.typed([]byte(k))
					f.mu.Unlock()
					break
				}
				f.mu.Unlock()
				if time.Now().After(end) {
					t.Fatalf("%s: no question %d", c.name, i)
				}
			}
		}
		select {
		case err := <-done:
			if (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
				t.Errorf("%s: %v", c.name, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: it does not end", c.name)
		}
		got := []string{}
		for _, n := range []string{"AcPwrRcvry", "WakeOnLan"} {
			if _, ok := c.files[n]; ok {
				got = append(got, text(sys, "class/firmware-attributes/dell-wmi-sysman/attributes", n, "current_value"))
			}
		}
		if s := strings.Join(got, " "); s != c.want {
			t.Errorf("%s: %q instead of %q", c.name, s, c.want)
		}
		if s := text(sys, "class/firmware-attributes/dell-wmi-sysman/attributes/SecureBoot/current_value"); s != "Enabled" {
			t.Errorf("%s: Secure Boot is %q", c.name, s)
		}
	}
	// A BIOS that says yes and does nothing
	s := setting{rise: rises[0], now: "Off", can: []string{"Off", "On"}}
	if !strings.Contains(isSet(s, "On"), "still says: Off") || s.set("Other") == nil {
		t.Error("it believes every BIOS")
	}
}
