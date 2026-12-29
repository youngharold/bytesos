package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// When a computer starts by itself is a setting of its BIOS. Many that were made for
// offices show their settings to the system as files, and take a new value the same way.
// BytesOS knows two of these settings. It reads no others and changes no others.

// rise is one of the two
type rise struct {
	title, about string
	names        []string // that makers give it, only the letters and digits
	good         []string // values that a computer that works for its home should have, the best first
}

var rises = []rise{
	{"After a power cut", "What this computer does when the power comes back. One that works for you should not wait for somebody to press its button.",
		[]string{"acpwrrcvry", "afterpowerloss", "onbyacattach"}, []string{"last", "laststate", "previousstate", "on", "poweron", "enable"}},
	{"When home wakes it", "Whether your home can start this computer over the network cable. Then it can stay off, and needs hardly any power, until there is work for it.",
		[]string{"wakeonlan"}, []string{"lanonly", "enable", "enabled", "aconly", "acandbattery", "boottoharddrive", "boottonormalbootorder"}},
}

// setting is what the BIOS of this computer says about one of them
type setting struct {
	rise
	dir string
	now string
	can []string // the values that it offers, in its own words
}

func onlyLetters(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(s))
}

// plain is a value that can be shown and written: not long, and with nothing strange in it
func plain(s string) bool {
	return s != "" && len(s) <= 40 && !strings.ContainsFunc(s, func(r rune) bool { return r < ' ' || r > '~' })
}

// settingsIn finds the files. It reads none of them: each one is a question to the BIOS
func settingsIn(sys string) (all []setting) {
	makers, _ := os.ReadDir(filepath.Join(sys, "class/firmware-attributes"))
	for _, r := range rises {
		for _, m := range makers {
			dir := filepath.Join(sys, "class/firmware-attributes", m.Name(), "attributes")
			files, _ := os.ReadDir(dir)
			for _, f := range files {
				if slices.Contains(r.names, onlyLetters(f.Name())) {
					all = append(all, setting{rise: r, dir: filepath.Join(dir, f.Name())})
				}
			}
		}
	}
	return
}

// read asks the BIOS. A setting without a list of its values stays away: nobody
// could know what may be written there.
func (s *setting) read() bool {
	s.now, s.can = text(s.dir, "current_value"), nil
	for _, v := range strings.Split(text(s.dir, "possible_values"), ";") {
		if v = strings.TrimSpace(v); plain(v) && len(s.can) < 9 && !slices.Contains(s.can, v) {
			s.can = append(s.can, v)
		}
	}
	return slices.Contains(s.can, s.now) && len(s.can) > 1 // or nobody could set it back
}

// best is the value to propose, or none
func (s setting) best() string {
	for _, g := range s.good {
		for _, v := range s.can {
			if onlyLetters(v) == g {
				return v
			}
		}
	}
	return ""
}

// guarded says that the BIOS has a password for its settings
func guarded(sys string) bool {
	all, _ := filepath.Glob(filepath.Join(sys, "class/firmware-attributes/*/authentication/*"))
	return slices.ContainsFunc(all, func(d string) bool {
		return slices.Contains([]string{"bios-admin", "system", "system-mgmt"}, text(d, "role")) && text(d, "is_enabled") != "0"
	})
}

// set writes a value that the BIOS offers itself, and reads it back
func (s *setting) set(v string) error {
	if !slices.Contains(s.can, v) {
		return errors.New("its BIOS does not know this value")
	}
	f, err := os.OpenFile(filepath.Join(s.dir, "current_value"), os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return errors.New("its BIOS lets nobody change this")
	}
	_, err = f.WriteString(v)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return fmt.Errorf("its BIOS did not take it: %w", err)
	}
	s.now = text(s.dir, "current_value")
	return nil
}

func whichSetting(all []setting) string {
	l := []string{}
	for i, s := range all {
		l = append(l, fmt.Sprintf("%d   %s\n    now: %s", i+1, s.title, s.now))
	}
	return sheet("When should it start by itself?", strings.Join(l, "\n"), "Its BIOS keeps this. The words are those of its maker.",
		"Type its number and press Enter. Esc goes back, and nothing is changed.")
}

func whichValue(s setting) string {
	l := []string{}
	for i, v := range s.can {
		n := fmt.Sprintf("%d   %s", i+1, v)
		switch {
		case v == s.now:
			n += ", as it is now"
		case v == s.best() && !slices.Contains(s.good, onlyLetters(s.now)):
			n += ", good for a computer that works for you"
		}
		l = append(l, n)
	}
	return sheet(s.title, s.about, strings.Join(l, "\n"), "Type its number and press Enter. Esc goes back, and nothing is changed.")
}

func maySet(s setting, v string) string {
	return sheet("This changes a setting of its BIOS", fmt.Sprintf("%s\nfrom: %s\nto:   %s", s.title, s.now, v),
		"Nothing else is changed, and you can set it back here at any time.", "Type the word yes and press Enter to do it. Esc goes back, and nothing is changed.")
}

func isSet(s setting, v string) string {
	if s.now != v {
		return sheet("Its BIOS has taken it", fmt.Sprintf("But it still says: %s. Restart this computer and look here again.", s.now), "Press Enter to go on.")
	}
	return sheet("Done", fmt.Sprintf("%s: %s", s.title, v), "It counts from the next start on.", "Press Enter to go on.")
}
