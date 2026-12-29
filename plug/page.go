package main

import (
	"fmt"
	"strings"
)

// rows says in plain words what was found. The computer and the phone show the same.
func rows(r Report) (all [][2]string) {
	add := func(name, f string, a ...any) { all = append(all, [2]string{name, fmt.Sprintf(f, a...)}) }
	what := strings.TrimSpace(r.Maker + " " + r.Model)
	if strings.HasPrefix(strings.ToLower(r.Model), strings.ToLower(r.Maker)) {
		what = r.Model
	}
	if what == "" {
		what = "does not say what it is"
	}
	if r.Year != "" {
		what += ", BIOS from " + r.Year
	}
	add("Computer", "%s", what)
	add("Started by", "%s", r.Start)
	add("Processor", "%s, %s", r.CPU, many(r.Cores, "core", "cores"))
	mem := fmt.Sprintf("%.1f GB", float64(r.MemoryMB)/1024)
	if r.ReadGBs > 0 {
		mem += fmt.Sprintf(", reads %.1f GB in a second", r.ReadGBs)
	}
	add("Memory", "%s", mem)
	if r.Own != "" {
		which := "the first system"
		if r.Place != "" {
			which = "a system in its memory"
		}
		if r.Place == "1" || r.Place == "2" {
			which = "the system in place " + r.Place
		}
		can := "Its home can work on it over the network"
		if r.Led {
			can = "The home it had can come in again after a start without the phone or a stick"
		}
		add("BytesOS", "is installed on %s, %s runs. %s", r.Own, which, can)
	}
	if len(r.Disks) == 0 {
		add("Disks", "none found")
	}
	for i, d := range r.Disks {
		s := fmt.Sprintf("%d GB %s", d.GB, d.Kind)
		if d.Model != "" {
			s += ", " + d.Model
		}
		if d.Contents != "" {
			s += ", with " + d.Contents
		}
		switch d.Health {
		case "good":
			s += ", healthy"
		case "unknown":
			s += ", health unknown"
		default:
			s += ", " + d.Health + ": " + d.Why
		}
		if !d.Locked {
			s += ", NOT LOCKED"
		}
		add([]string{"Disks", ""}[min(i, 1)], "%s", s)
	}
	var net []string
	for _, c := range r.Network {
		switch {
		case c.Kind == "plug":
			net = append(net, "the plug")
		case c.Kind == "Wi-Fi" && c.Name != "":
			net = append(net, "Wi-Fi ("+c.Driver+")"+map[bool]string{true: ", joined"}[c.Joined])
		case c.Kind == "Wi-Fi":
			net = append(net, "Wi-Fi chip "+c.ID)
		default:
			net = append(net, "cable ("+c.Driver+")")
		}
	}
	if len(net) == 0 {
		net = []string{"nothing found"}
	}
	add("Network", "%s", strings.Join(net, ", "))
	if r.Battery != nil {
		add("Battery", "%d %%, holds %d %% of what it did when new", r.Battery.Percent, r.Battery.Health)
	}
	if gb, n := r.Fits(); gb == 0 {
		add("AI on it", "too little memory for a model of its own")
	} else {
		s := fmt.Sprintf("room for a model of %.1f GB", gb)
		if n >= 0.1 {
			s += fmt.Sprintf(", roughly %.1f word pieces a second (estimated)", n)
		}
		add("AI on it", "%s", s)
	}
	return
}

// page is what the computer's own screen shows, 80 letters wide
func page(r Report, done, met bool, code, doing string) string {
	var b strings.Builder
	b.WriteString("\n  \x1b[1;35mBytesOS\x1b[0m\n\n")
	if !done {
		b.WriteString("  Looking at this computer. Nothing on its disks is changed.\n")
		return b.String()
	}
	for _, l := range rows(r) {
		name, s := l[0], l[1]
		for first := true; first || s != ""; first = false {
			cut := s
			if len(cut) > 58 {
				k := strings.LastIndexByte(cut[:59], ' ')
				if k < 1 {
					k = 58
				}
				cut = cut[:k]
			}
			s = strings.TrimSpace(s[len(cut):])
			fmt.Fprintf(&b, "  %-17s %s\n", name, cut)
			name = ""
		}
	}
	b.WriteString("\n")
	switch {
	case doing != "":
		b.WriteString("  \x1b[1;35mHome puts BytesOS on the disk " + doing + ". Please leave it switched on.\x1b[0m\n")
	case r.Writing:
		b.WriteString("  Something for its home is being written to its own disk. Turn it off with O only.\n")
	case r.Locked && r.Changed != "":
		b.WriteString("  The disk " + r.Changed + " was changed. All disks are locked again.\n")
	case r.Locked:
		b.WriteString("  All disks are locked. Nothing on them was changed.\n")
	default:
		b.WriteString("  A DISK COULD NOT BE LOCKED. Nothing was written to it, but take care.\n")
	}
	if len(r.Works) > 0 {
		b.WriteString("  \x1b[1;35mIt works for home: " + strings.Join(r.Works, ", ") + ".\x1b[0m\n")
	}
	if r.Stick && !met {
		if code == "" {
			b.WriteString("  It waits for its home on the network. There: reach new\n")
		} else {
			b.WriteString("  Its home is here and must show \x1b[1;35m" + code + "\x1b[0m.\n")
		}
	}
	if met {
		b.WriteString("  The phone on the cable shows the same.")
		if code != "" {
			b.WriteString(" Its code must be \x1b[1;35m" + code + "\x1b[0m.")
		}
		b.WriteString("\n")
	}
	b.WriteString("\n  O  switch off     R  restart     L  look again\n")
	return b.String()
}

func many(n int, one, more string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, more)
}
