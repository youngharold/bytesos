package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Capsule is what was learned from one kind of computer, see docs/learning.md.
// It stays on this device. Nothing that belongs to one person may get in: no
// serial number, no name, no address, nothing from the disks.
type Capsule struct {
	Form    int      `json:"capsule"`
	Maker   string   `json:"maker"`
	Model   string   `json:"model"`
	BIOS    string   `json:"bios"`
	Year    string   `json:"year"`
	Start   string   `json:"start"`
	CPU     string   `json:"cpu"`
	Memory  int      `json:"memory_gb"`
	Disks   []string `json:"disks"`             // only their kinds
	Network []string `json:"network"`           // drivers and the numbers of the chips
	Missing []string `json:"missing,omitempty"` // parts that nothing here can use yet, with the numbers of their kind
	Key     string   `json:"key,omitempty"`     // the one that was pressed when it worked
	After   int      `json:"after,omitempty"`   // seconds from the first press until it ran
	Times   int      `json:"times"`
}

// report is the part of the computer's report that a capsule is made from.
type report struct {
	Maker, Model, Year, BIOS, Start, CPU string
	MemoryMB                             int `json:"memory_mb"`
	Disks, Network                       []struct{ Kind, Driver, ID string }
	Missing                              []struct {
		Kind, Bus, ID string
		Fixed         bool
	}
}

var (
	kinds  = map[string]bool{"SSD": true, "NVMe SSD": true, "hard disk": true, "memory card": true, "cable": true, "Wi-Fi": true}
	starts = map[string]bool{"UEFI": true, "UEFI, Secure Boot": true, "BIOS": true}
	parts  = map[string]bool{"Wi-Fi": true, "network card": true, "disk controller": true, "card reader": true, "USB controller": true, "network adapter": true, "keyboard or mouse": true, "part on USB": true}
	buses  = map[string]bool{"pci": true, "usb": true}
	chip   = regexp.MustCompile(`^[0-9a-f]{4}:[0-9a-f]{4}$`)
	driver = regexp.MustCompile(`^[a-z0-9_-]{1,24}$`)
	year   = regexp.MustCompile(`^(19|20)[0-9]{2}$`)
	// what a number of one single thing looks like: MAC addresses, mail, long numbers
	single = regexp.MustCompile(`(?i)\S*@\S*|([0-9a-f]{2}[:-]){3,}[0-9a-f]{2}|[0-9]{9,}`)
)

func only(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

// words keeps short, ordinary words. The report comes from a strange computer.
func words(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune(" .,:()/+-_@", r)) {
			return r
		}
		return -1
	}, s)
	s = strings.Join(strings.Fields(single.ReplaceAllString(s, "")), " ")
	return strings.TrimSpace(s[:min(len(s), 60)])
}

func newCapsule(b []byte, key string, after time.Duration) (*Capsule, error) {
	var r report
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, err
	}
	c := &Capsule{Form: 1, Maker: words(r.Maker), Model: words(r.Model), BIOS: words(r.BIOS), Year: only(year.MatchString(r.Year), r.Year),
		Start: only(starts[r.Start], r.Start), CPU: words(r.CPU), Memory: min(max(r.MemoryMB+512, 0)/1024, 1<<16), Times: 1, Disks: []string{}, Network: []string{}}
	for _, d := range r.Disks[:min(len(r.Disks), 8)] {
		if kinds[d.Kind] {
			c.Disks = append(c.Disks, d.Kind)
		}
	}
	for _, n := range r.Network[:min(len(r.Network), 8)] {
		if kinds[n.Kind] {
			c.Network = append(c.Network, strings.Join(strings.Fields(n.Kind+" "+only(driver.MatchString(n.Driver), n.Driver)+" "+only(chip.MatchString(n.ID), n.ID)), " "))
		}
	}
	for _, m := range r.Missing[:min(len(r.Missing), 8)] {
		if parts[m.Kind] && buses[m.Bus] && chip.MatchString(m.ID) && (m.Bus == "pci" || m.Fixed) { // and not what somebody has plugged in
			c.Missing = append(c.Missing, m.Kind+" "+m.Bus+" "+m.ID)
		}
	}
	if key != "" && after > 0 && after < 10*time.Minute { // an old computer takes its time
		c.Key, c.After = key, int(after.Seconds())
	}
	return c, nil
}

var notInName = regexp.MustCompile(`[^a-z0-9]+`)

func (c *Capsule) name() string {
	return strings.Trim(notInName.ReplaceAllString(strings.ToLower(c.Maker+" "+c.Model+" "+c.BIOS), "-"), "-")
}

// keep writes the capsule to dir, one file for each model and BIOS version. A
// key that worked before is not forgotten when somebody pressed it by hand.
func (c *Capsule) keep(dir string) error {
	name := c.name()
	if name == "" {
		name = "unknown"
	}
	file := filepath.Join(dir, name+".json")
	if b, err := os.ReadFile(file); err == nil {
		var old Capsule
		if json.Unmarshal(b, &old) == nil {
			c.Times = min(old.Times, 1<<20) + 1
			if c.Key == "" {
				c.Key, c.After = old.Key, old.After
			}
		}
	} else if all, _ := os.ReadDir(dir); len(all) >= 500 {
		return nil // a strange computer must not fill the storage
	}
	b, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(file+".new", append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}
