package main

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"bytesos/door"
	"bytesos/windows"
)

// Report is what BytesOS says about a computer after looking at it. No serial
// numbers, no names of users or files: it is about the machine, not its owner.
type Report struct {
	Maker    string   `json:"maker"`
	Model    string   `json:"model"`
	Called   string   `json:"called,omitempty"` // by its people. Only home hears it, no company that makes an AI
	Year     string   `json:"year,omitempty"`   // of its BIOS
	BIOS     string   `json:"bios,omitempty"`
	Start    string   `json:"start"`             // "UEFI", "UEFI, Secure Boot" or "BIOS"
	Way      int      `json:"way"`               // 2 or 3 when it does not start like others, see ../cable/ways.go
	Without  []string `json:"without,omitempty"` // drivers that it stands still with
	CPU      string   `json:"cpu"`
	Cores    int      `json:"cores"`
	Threads  int      `json:"threads"`
	MemoryMB int      `json:"memory_mb"`
	ReadGBs  float64  `json:"memory_read_gb_s,omitempty"`
	Disks    []Disk   `json:"disks"`
	Network  []Card   `json:"network"`
	Missing  []Part   `json:"missing,omitempty"` // see missing.go
	Battery  *Battery `json:"battery,omitempty"`
	HeatC    int      `json:"heat_c,omitempty"`
	Settings string   `json:"bios_settings,omitempty"` // the driver through which they can be read
	Locked   bool     `json:"disks_locked"`
	Own      string   `json:"own_disk,omitempty"`     // BytesOS is installed on this one
	Place    string   `json:"place,omitempty"`        // of the system that runs, see placeNow
	Changed  string   `json:"changed_disk,omitempty"` // since this start
	Works    []string `json:"-"`                      // the programs of home that run now
	Asks     bool     `json:"ai,omitempty"`           // its AI does
	Waits    string   `json:"pool_missing,omitempty"` // for whom its AI waits, see pool.go
	Writing  bool     `json:"-"`                      // a job is being put on its own disk
	In       bool     `json:"-"`                      // a person has let its home in
	Stick    bool     `json:"-"`                      // it was started from a stick that says whose it is
	Alone    bool     `json:"-"`                      // the installation has no home
	Made     bool     `json:"-"`                      // it was made since this start
	ByPhone  bool     `json:"-"`                      // and by the phone
	Goes     bool     `json:"-"`                      // which is gone: the computer starts from there now
	Air      bool     `json:"-"`                      // it could join a Wi-Fi
	Open     bool     `json:"-"`                      // a home could be let in at the keyboard
	Room     bool     `json:"-"`                      // it can go on a disk of this computer now
	Brain    string   `json:"-"`                      // how the AI of the stick is, see brain.go
	Wakes    bool     `json:"-"`                      // and it can be woken now
	Strong   string   `json:"-"`                      // the stronger AI outside that it may ask
	Tall     bool     `json:"-"`                      // the picture can be turned, see turn_linux.go
	Rises    bool     `json:"-"`                      // its BIOS lets us set when it starts by itself, see rise.go
	Gives    bool     `json:"-"`                      // it can start another computer, see give.go
	Cabled   bool     `json:"-"`                      // it was started over its network cable
	ahead    *time.Duration
	Windows  bool   `json:"windows,omitempty"` // on a disk, and it can be read
	Hidden   string `json:"hidden,omitempty"`  // how a disk may be there that nobody sees from here
	Found    string `json:"-"`                 // what it says about itself
	Led      bool   `json:"led,omitempty"`     // the phone or a stick started it, so the home it had stays outside
}

// ID says that a disk is still the same one, at the same start of this
// computer. It says nothing about which disk in the world it is.
type Disk struct {
	End      string `json:"-"` // of its number, only for a page that asks which disk, see setup.go and GET /disks
	ID       string `json:"id,omitempty"`
	Name     string `json:"name"`
	Model    string `json:"model"`
	GB       int    `json:"gb"`
	Kind     string `json:"kind"` // "SSD", "NVMe SSD", "hard disk", "memory card"
	Locked   bool   `json:"locked"`
	Health   string `json:"health"` // "good", "worn", "failing" or "unknown"
	Why      string `json:"why,omitempty"`
	Hours    int    `json:"hours,omitempty"`
	HeatC    int    `json:"heat_c,omitempty"`
	Contents string `json:"contents,omitempty"`
	Raid     bool   `json:"raid,omitempty"` // it belongs together with others, see raid.go
	Fits     bool   `json:"fits,omitempty"` // BytesOS can go there now
}

type Card struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"` // "cable", "Wi-Fi", "plug"
	Driver string `json:"driver,omitempty"`
	ID     string `json:"id,omitempty"`
	Joined bool   `json:"joined,omitempty"` // it is in the Wi-Fi of its home
}

type Battery struct {
	Percent int `json:"percent"`
	Health  int `json:"health"` // full now, in percent of what it was new
}

func text(p ...string) string {
	b, err := os.ReadFile(filepath.Join(p...))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}

func number(p ...string) int {
	n, _ := strconv.Atoi(text(p...))
	return n
}

// Many makers left these fields empty or as they came
var filler = regexp.MustCompile(`(?i)^(to be filled by o\.?e\.?m\.?|system (manufacturer|product name|version)|default string|not (specified|applicable|available)|none|unknown|o\.?e\.?m\.?|invalid|0+|x+)$`)

func clean(s string) string {
	s = strings.Map(func(r rune) rune { // it comes from strangers, and the page of text would obey some of it
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if filler.MatchString(s) {
		return ""
	}
	return s
}

// makerOf is who has made this computer, and what it is called
func makerOf(dmi string) Report {
	first := func(names ...string) string {
		for _, n := range names {
			if s := clean(text(dmi, n)); s != "" {
				return s
			}
		}
		return ""
	}
	r := Report{Maker: first("sys_vendor", "board_vendor"), BIOS: first("bios_version")}
	r.Model = first("product_name", "board_name")
	if strings.EqualFold(r.Maker, "LENOVO") { // its product name is only a number, the name is in the version
		if v := first("product_version"); v != "" {
			r.Model = v + " (" + r.Model + ")"
		}
	}
	return r
}

func look(root string) Report {
	sys := filepath.Join(root, "sys")
	dmi := filepath.Join(sys, "class/dmi/id")
	r := makerOf(dmi)
	if d := text(dmi, "bios_date"); len(d) >= 4 {
		r.Year = d[len(d)-4:]
	}
	r.Start = "BIOS"
	if _, err := os.Stat(filepath.Join(sys, "firmware/efi")); err == nil {
		r.Start = "UEFI"
		v, _ := os.ReadFile(filepath.Join(sys, "firmware/efi/efivars/SecureBoot-8be4df61-93ca-11d2-aa0d-00e098032b8c"))
		if len(v) == 5 && v[4] == 1 {
			r.Start = "UEFI, Secure Boot"
		}
	}
	r.CPU, r.Cores, r.Threads = processor(text(root, "proc/cpuinfo"))
	r.MemoryMB = memory(text(root, "proc/meminfo"))
	r.Disks, r.Locked = disks(root)
	r.Network, r.Missing = cards(sys), missing(sys)
	r.Battery = battery(sys)
	r.HeatC = heat(sys)
	if d, _ := os.ReadDir(filepath.Join(sys, "class/firmware-attributes")); len(d) > 0 {
		r.Settings = d[0].Name()
		r.Rises = len(settingsIn(sys)) > 0
	}
	return r
}

func processor(s string) (name string, cores, threads int) {
	seen, id := map[string]bool{}, ""
	for _, l := range strings.Split(s, "\n") {
		k, v, _ := strings.Cut(l, ":")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		switch k {
		case "processor":
			threads++
		case "model name":
			name = v
		case "physical id":
			id = v
		case "core id":
			seen[id+"/"+v] = true
		}
	}
	name = regexp.MustCompile(`\((R|TM|tm|r)\)|\bCPU\b|\bProcessor\b|@.*$`).ReplaceAllString(name, "")
	if cores = len(seen); cores == 0 {
		cores = threads
	}
	return strings.Join(strings.Fields(name), " "), cores, threads
}

// available is the memory that can be used now, in MB
func available(s string) int {
	for _, l := range strings.Split(s, "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "MemAvailable:" {
			n, _ := strconv.Atoi(f[1])
			return n / 1024
		}
	}
	return memory(s)
}

func memory(s string) int {
	for _, l := range strings.Split(s, "\n") {
		if f := strings.Fields(l); len(f) > 1 && f[0] == "MemTotal:" {
			n, _ := strconv.Atoi(f[1])
			return n / 1024
		}
	}
	return 0
}

// isDisk leaves out what is no disk of the computer: memory, loops, CD drives
func isDisk(sys, n string) bool {
	for _, p := range []string{"loop", "ram", "zram", "sr", "fd", "dm-", "md", "nbd"} {
		if strings.HasPrefix(n, p) {
			return false
		}
	}
	// A drive with two ways to it shows up twice more, and only one can be opened
	hidden := text(sys, "block", n, "hidden") == "1"
	return !hidden && !strings.Contains(n, "boot") && !strings.Contains(n, "rpmb") && number(sys, "block", n, "size") > 0
}

var thisStart = sync.OnceValue(func() string {
	if s := strings.ReplaceAll(text("/proc/sys/kernel/random/boot_id"), "-", ""); len(s) == 32 {
		return s[:16]
	}
	return door.Random()[:12]
})

// diskID uses the number that the kernel gives to every disk that appears. It
// gives none of them twice.
func diskID(number string) string {
	if number == "" {
		return ""
	}
	return number + "-" + thisStart()
}

func disks(root string) (list []Disk, locked bool) {
	sys := filepath.Join(root, "sys")
	all, _ := os.ReadDir(filepath.Join(sys, "block"))
	locked = true
	for _, e := range all {
		n := e.Name()
		if !isDisk(sys, n) {
			continue
		}
		// What hangs on USB is somebody's stick, or the drive that this came from. It is
		// locked like all others, and nobody looks into it
		if onUSB(sys, n) {
			locked = locked && text(sys, "block", n, "ro") == "1"
			continue
		}
		b := filepath.Join(sys, "block", n)
		d := Disk{Name: n, Model: clean(text(b, "device/model")), Locked: text(b, "ro") == "1", Health: "unknown", ID: diskID(text(b, "diskseq"))}
		if d.Model == "" {
			d.Model = clean(text(b, "device/name"))
		}
		d.GB = int((float64(number(b, "size"))*512 + 5e8) / 1e9)
		switch {
		case strings.HasPrefix(n, "nvme"):
			d.Kind = "NVMe SSD"
		case strings.HasPrefix(n, "mmcblk"):
			d.Kind = "memory card"
		case text(b, "queue/rotational") == "1":
			d.Kind = "hard disk"
		default:
			d.Kind = "SSD"
		}
		locked = locked && d.Locked
		d.Contents = contents(filepath.Join(root, "dev"), n, b)
		if d.Raid = joinedDisk(sys, filepath.Join(root, "dev"), n); d.Raid { // every page that asks about a disk says what is on it
			d.Contents = strings.TrimPrefix(d.Contents+", a part of a RAID", ", ")
		}
		if h, ok := health(filepath.Join(root, "dev", n)); ok {
			d.Health, d.Why, d.Hours, d.HeatC = h.Health, h.Why, h.Hours, h.HeatC
		}
		list = append(list, d)
	}
	return
}

// contents says which systems are on a disk, from the first bytes of its parts.
// It reads no folder and no file.
func contents(dev, n, b string) string {
	parts, _ := filepath.Glob(filepath.Join(b, n+"*"))
	sort.Strings(parts)
	names := []string{n}
	if len(parts) > 0 {
		names = nil
		for _, p := range parts {
			names = append(names, filepath.Base(p))
		}
	}
	count := map[string]int{}
	var found []string
	for _, p := range names {
		f, err := os.Open(filepath.Join(dev, p))
		if err != nil {
			continue
		}
		head := make([]byte, 72*1024)
		k, _ := f.ReadAt(head, 0)
		s := filesystem(head[:k])
		if size, err := f.Seek(0, io.SeekEnd); s == "" && err == nil && windows.HasSpare(f, size) {
			s = "Windows" // its first sector is dead, and just then somebody needs what is on it
		}
		f.Close()
		if s != "" {
			if count[s]++; count[s] == 1 {
				found = append(found, s)
			}
		}
	}
	if len(parts) == 2 { // so many it has with BytesOS, and one of them starts the computer
		if f, err := os.Open(filepath.Join(dev, n)); err == nil {
			if hasOwn(f) {
				found = append([]string{"BytesOS"}, slices.DeleteFunc(found, func(s string) bool { return s == "start area or FAT" })...)
			}
			f.Close()
		}
	}
	return strings.Join(found, ", ")
}

func joinedDisk(sys, dev, n string) bool {
	f, err := os.Open(filepath.Join(dev, n))
	if err != nil {
		return false
	}
	defer f.Close()
	return joined(f, int64(number(sys, "block", n, "size"))*512, number(sys, "block", n, "queue/logical_block_size"))
}

func filesystem(h []byte) string {
	at := func(o int, s string) bool { return len(h) >= o+len(s) && string(h[o:o+len(s)]) == s }
	switch {
	case at(3, "NTFS    "):
		return "Windows"
	case at(3, "-FVE-FS-"):
		return "Windows, encrypted"
	case at(0, "LUKS\xba\xbe"):
		return "Linux, encrypted"
	case at(0x438, "\x53\xef"), at(0x10040, "_BHRfS_M"), at(0, "XFSB"),
		at(512, "LABELONE"), at(4096, "\xfc\x4e\x2b\xa9"): // the last two hold others, also on several disks
		return "Linux"
	case at(32, "NXSB"), at(1024, "H+"), at(1024, "HX"):
		return "Mac"
	case at(3, "EXFAT   "):
		return "exFAT"
	case at(82, "FAT32   "), at(54, "FAT1"):
		return "start area or FAT"
	}
	return ""
}

// tableSize is enough of a disk for noFiles, also when its sectors have 4096 bytes
const tableSize = 24 << 10

// noFiles finds the parts of a disk in which nobody keeps files, by what the table at its
// beginning says: what starts the computer, and what repairs or holds other parts. The
// keys are where they begin, in sectors of 512 bytes as the kernel counts them.
func noFiles(table []byte, block int) map[int64]bool {
	all, le := map[int64]bool{}, binary.LittleEndian
	if len(table) < tableSize || table[510] != 0x55 || table[511] != 0xaa || block != 512 && block != 4096 {
		return all
	}
	each := int64(block / 512)
	for i := range 4 {
		switch e := table[446+16*i:]; e[4] {
		case 0x05, 0x0f, 0x85, // others lie inside of it
			0x12, 0x27, 0xde, 0xef: // for the maker's tools, for repairs, for Dell's tests, for the start
			all[int64(le.Uint32(e[8:]))*each] = true
		}
	}
	h := table[block:]
	at, many, size := le.Uint64(h[72:]), le.Uint32(h[80:]), le.Uint32(h[84:])
	if string(h[:8]) != "EFI PART" || at > 8 || size != 128 {
		return all
	}
	for i := range int(min(many, 128)) {
		e := table[min(int(at)*block+i*128, len(table)):]
		if len(e) < 128 {
			break
		}
		switch hex.EncodeToString(e[:16]) {
		case "28732ac11ff8d211ba4b00a0c93ec93b", // for the start
			"16e3c9e35c0bb84d817df92df00215ae", // kept free by Windows
			"a4bb94ded106404da16abfd50179d6ac", // for repairs
			"4861682149646f6e744e656564454649": // for an old BIOS
			all[int64(le.Uint64(e[32:]))*each] = true
		}
	}
	return all
}

// isPlug: many network cards on USB use the same drivers. Only the phone calls
// itself so, and nothing may be offered to anybody else.
func isPlug(sys, card string) bool {
	d, err := filepath.EvalSymlinks(filepath.Join(card, "device")) // one function of the USB device
	if err != nil {
		return false
	}
	name := text(filepath.Dir(d), "product")
	return name == "BytesOS plug" || strings.Contains(name, "QEMU") && strings.Contains(" "+text(sys, "../proc/cmdline")+" ", " plug.prove ")
}

func cards(sys string) (list []Card) {
	all, _ := os.ReadDir(filepath.Join(sys, "class/net"))
	for _, e := range all {
		p := filepath.Join(sys, "class/net", e.Name())
		if _, err := os.Stat(filepath.Join(p, "device")); err != nil {
			continue
		}
		d, _ := filepath.EvalSymlinks(filepath.Join(p, "device/driver"))
		c := Card{Name: e.Name(), Kind: "cable", Driver: filepath.Base(d)}
		switch c.Driver {
		case "cdc_ncm", "cdc_ether", "rndis_host":
			if isPlug(sys, p) {
				c.Kind = "plug"
			}
		case ".":
			c.Driver = ""
		}
		if _, err := os.Stat(filepath.Join(p, "phy80211")); err == nil {
			c.Kind = "Wi-Fi"
		}
		if v := text(p, "device/vendor"); v != "" {
			c.ID = strings.TrimPrefix(v, "0x") + ":" + strings.TrimPrefix(text(p, "device/device"), "0x")
		}
		list = append(list, c)
	}
	// Most Wi-Fi chips need a file of their maker. Without it they are known by their number only
	nets := netPlaces(sys)
	pci, _ := filepath.Glob(filepath.Join(sys, "bus/pci/devices/*"))
	for _, p := range pci {
		real, _ := filepath.EvalSymlinks(p)
		if !slices.ContainsFunc(nets, func(n string) bool { return strings.HasPrefix(n, real+"/") }) && strings.HasPrefix(text(p, "class"), "0x0280") {
			list = append(list, Card{Kind: "Wi-Fi", ID: strings.TrimPrefix(text(p, "vendor"), "0x") + ":" + strings.TrimPrefix(text(p, "device"), "0x")})
		}
	}
	return
}

func battery(sys string) *Battery {
	all, _ := filepath.Glob(filepath.Join(sys, "class/power_supply/*"))
	for _, p := range all {
		if text(p, "type") != "Battery" || text(p, "scope") == "Device" || text(p, "present") == "0" {
			continue
		}
		b := &Battery{Percent: number(p, "capacity")}
		for _, k := range []string{"energy", "charge"} {
			if n := number(p, k+"_full_design"); n > 0 {
				b.Health = min(100, number(p, k+"_full")*100/n)
			}
		}
		return b
	}
	return nil
}

// heat is the hottest place the processor knows about
func heat(sys string) (c int) {
	all, _ := filepath.Glob(filepath.Join(sys, "class/hwmon/hwmon*"))
	for _, p := range all {
		if n := text(p, "name"); n != "coretemp" && n != "k10temp" && n != "zenpower" {
			continue
		}
		in, _ := filepath.Glob(filepath.Join(p, "temp*_input"))
		for _, t := range in {
			c = max(c, number(t)/1000)
		}
	}
	return
}

// Health as the disk itself counts it
type wear struct {
	Health, Why  string
	Hours, HeatC int
}

// ata reads the page of numbers a SATA disk keeps about itself
func ata(page []byte) (w wear, ok bool) {
	if len(page) < 512 {
		return
	}
	var sum byte
	for _, b := range page[:512] {
		sum += b
	}
	if sum != 0 || (page[0] == 0 && page[1] == 0) {
		return
	}
	raw := map[byte]int{}
	for i := 2; i+12 <= 362; i += 12 {
		if id := page[i]; id != 0 {
			raw[id] = int(binary.LittleEndian.Uint32(page[i+5:]))
			if id == 194 || id == 190 || id == 9 { // the higher bytes hold something else
				raw[id] &= 0xffffff
			}
		}
	}
	w.Hours = raw[9]
	if t := raw[194] & 0xff; t > 0 && t < 100 {
		w.HeatC = t
	}
	w.Health = "good"
	switch bad, wait, lost := raw[5], raw[197], raw[198]; {
	case wait > 0 || lost > 0:
		w.Health, w.Why = "failing", fmt.Sprintf("%d places cannot be read", max(wait, lost))
	case bad > 0:
		w.Health, w.Why = "worn", fmt.Sprintf("%d places were replaced", bad)
	}
	return w, true
}

// nvme reads the same from an NVMe disk's log page 2
func nvme(log []byte) (w wear, ok bool) {
	if len(log) < 512 {
		return
	}
	w.HeatC = max(0, int(binary.LittleEndian.Uint16(log[1:]))-273)
	w.Hours = int(binary.LittleEndian.Uint32(log[128:]))
	w.Health = "good"
	switch used := int(log[5]); {
	case log[0]&^2 != 0: // 2 is only "too warm"
		w.Health, w.Why = "failing", "the disk itself warns"
	case used >= 100:
		w.Health, w.Why = "worn", fmt.Sprintf("%d %% of its life is used", used)
	}
	return w, true
}

// Fits is an estimate of the largest model that fits and how fast it answers.
// To write one word piece, a model has to read all of itself from memory once.
func (r Report) Fits() (gb, perSecond float64) {
	free := float64(r.MemoryMB)/1024 - 0.7 // for the system and the text it is working on
	for _, g := range []float64{40, 18, 9, 5, 2.5, 1.2, 0.6, 0.3} {
		if g <= free*0.85 {
			if r.ReadGBs > 0 {
				perSecond = r.ReadGBs * 0.6 / g // what programs reach of it in practice
			}
			return g, perSecond
		}
	}
	return 0, 0
}
