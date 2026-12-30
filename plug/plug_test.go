package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math/rand"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMatch(t *testing.T) {
	for _, c := range []struct {
		p, s string
		want bool
	}{
		{"pci:v00008086d00001E03sv*sd*bc*sc*i*", "pci:v00008086d00001E03sv00001028sd00000535bc01sc06i01", true},
		{"pci:v*d*sv*sd*bc01sc06i01*", "pci:v00008086d00001E03sv00001028sd00000535bc01sc06i01", true},
		{"pci:v*d*sv*sd*bc01sc08i02*", "pci:v00008086d00001E03sv00001028sd00000535bc01sc06i01", false},
		{"usb:v*p*d*dc*dsc*dp*ic02isc0Dip00in*", "usb:v18D1p4EE7d0704dcEFdsc02dp01ic02isc0Dip00in01", true},
		{"cpu:type:x86,ven0000fam0006mod*:feature:*0[0-9A-F]*", "cpu:type:x86,ven0000fam0006mod003A:feature:,0B,", true},
		{"a?c", "abc", true}, {"a?c", "ac", false}, {"*", "", true}, {"", "", true}, {"", "x", false}, {"a*", "", false},
	} {
		if match(c.p, c.s) != c.want {
			t.Errorf("%q and %q: not %v", c.p, c.s, c.want)
		}
	}
	// The standard library knows the same rules when there is no slash
	r := rand.New(rand.NewSource(1))
	pick := func(from string, n int) string {
		var b strings.Builder
		for range r.Intn(n) {
			b.WriteByte(from[r.Intn(len(from))])
		}
		return b.String()
	}
	for range 200000 {
		p, s := pick("ab*?", 9), pick("ab", 12)
		if want, _ := path.Match(p, s); want != match(p, s) {
			t.Fatalf("%q and %q: want %v", p, s, want)
		}
	}
}

func TestIndex(t *testing.T) {
	x := readIndex(strings.NewReader("kernel/a/ahci.ko.xz: kernel/a/libahci.ko.xz kernel/a/libata.ko.xz kernel/a/scsi_mod.ko.xz\nkernel/a/libahci.ko.xz: kernel/a/libata.ko.xz\nkernel/a/snd-x.ko.xz:\n"),
		strings.NewReader("# x\nalias pci:v*bc01sc06i01* ahci\nalias pci:v* gone\nalias pci:v*bc01* snd-x\n"))
	if d := x.drivers("pci:v1bc01sc06i01"); len(d) != 2 || d[0] != "ahci" || d[1] != "snd_x" {
		t.Error(d)
	}
	if o := strings.Join(x.order("ahci"), " "); o != "kernel/a/scsi_mod.ko.xz kernel/a/libata.ko.xz kernel/a/libahci.ko.xz kernel/a/ahci.ko.xz" {
		t.Error(o)
	}
	if x.order("nothing") != nil {
		t.Error("a module that is not there has an order")
	}
}

// Two equal disks can be told apart on a page that asks which one, and nowhere else
func TestTwins(t *testing.T) {
	root := t.TempDir()
	for name, s := range map[string]string{
		"sda/size": "488397168", "sda/ro": "1", "sda/device/model": "HGST HTS7250", "sda/device/serial": "RC2508AAK2LF\n",
		"sdb/size": "488397168", "sdb/ro": "1", "sdb/device/model": "HGST HTS7250", "sdb/device/serial": "RC2508AA77QX\n",
	} {
		p := filepath.Join(root, "sys/block", name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := disks(root)
	if len(all) != 2 || all[0].End != "" || all[1].End != "" {
		t.Fatalf("%+v", all)
	}
	named := withEnds(filepath.Join(root, "sys"), all)
	if named[0].End != "K2LF" || named[1].End != "77QX" || all[0].End != "" {
		t.Errorf("%+v %+v", named, all)
	}
}

func TestLook(t *testing.T) {
	root := t.TempDir()
	put := func(name, s string) {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("sys/class/dmi/id/sys_vendor", "LENOVO\n")
	put("sys/class/dmi/id/product_name", "2349G4G\n")
	put("sys/class/dmi/id/product_version", "ThinkPad T430\n")
	put("sys/class/dmi/id/bios_date", "11/14/2013\n")
	put("proc/cpuinfo", "processor : 0\nmodel name : Intel(R) Core(TM) i5-3320M CPU @ 2.60GHz\nphysical id : 0\ncore id : 0\n\nprocessor : 1\nphysical id : 0\ncore id : 0\n\nprocessor : 2\nphysical id : 0\ncore id : 1\n\nprocessor : 3\nphysical id : 0\ncore id : 1\n")
	put("proc/meminfo", "MemTotal:        7864320 kB\n")
	put("sys/block/sda/size", "488397168")
	put("sys/block/sda/ro", "1")
	put("sys/block/sda/queue/rotational", "1")
	put("sys/block/sda/device/model", "HGST HTS7250   ")
	put("sys/block/sda/sda1/ro", "1")
	put("sys/block/loop0/size", "8")
	put("sys/block/sr0/size", "2097151")
	ntfs := make([]byte, 4096)
	copy(ntfs[3:], "NTFS    ")
	put("dev/sda1", string(ntfs))
	put("sys/class/power_supply/BAT0/type", "Battery")
	put("sys/class/power_supply/BAT0/capacity", "81")
	put("sys/class/power_supply/BAT0/energy_full", "31000000")
	put("sys/class/power_supply/BAT0/energy_full_design", "56000000")
	put("sys/bus/pci/devices/0000:03:00.0/class", "0x028000")
	put("sys/bus/pci/devices/0000:03:00.0/vendor", "0x8086")
	put("sys/bus/pci/devices/0000:03:00.0/device", "0x0085")
	put("sys/block/nvme0c0n1/size", "488397168") // the second way to a drive cannot be opened, so not locked either
	put("sys/block/nvme0c0n1/hidden", "1")
	usb := func(card, port, product string) { // a network card on USB, the way Linux shows it
		dev := "sys/devices/usb1/" + port
		put(dev+"/product", product)
		put(dev+"/"+port+":1.0/net/"+card+"/address", "02:00:00:00:00:01")
		put("sys/bus/usb/drivers/cdc_ncm/uevent", "")
		os.Symlink(filepath.Join(root, "sys/bus/usb/drivers/cdc_ncm"), filepath.Join(root, dev, port+":1.0/driver"))
		os.Symlink(filepath.Join(root, dev, port+":1.0"), filepath.Join(root, dev, port+":1.0/net", card, "device"))
		os.MkdirAll(filepath.Join(root, "sys/class/net"), 0o755)
		os.Symlink(filepath.Join(root, dev, port+":1.0/net", card), filepath.Join(root, "sys/class/net", card))
	}
	usb("usb0", "1-1", "BytesOS plug")
	usb("usb1", "1-2", "Dock with a network port")
	usb("usb2", "1-3", "QEMU USB Network Device") // only counts in a test that says so
	kinds := ""
	for _, c := range cards(filepath.Join(root, "sys")) {
		kinds += c.Name + "=" + c.Kind + " "
	}
	if !strings.HasPrefix(kinds, "usb0=plug usb1=cable usb2=cable ") {
		t.Errorf("who is the phone? %s", kinds)
	}
	os.RemoveAll(filepath.Join(root, "sys/class/net"))
	r := look(root)
	if r.Model != "ThinkPad T430 (2349G4G)" || r.Year != "2013" || r.CPU != "Intel Core i5-3320M" || r.Cores != 2 || r.Threads != 4 || r.MemoryMB != 7680 {
		t.Errorf("%+v", r)
	}
	if len(r.Disks) != 1 || r.Disks[0].GB != 250 || r.Disks[0].Contents != "Windows" || r.Disks[0].Kind != "hard disk" || !r.Locked {
		t.Errorf("%+v", r.Disks)
	}
	if r.Battery == nil || r.Battery.Health != 55 || len(r.Network) != 1 || r.Network[0].ID != "8086:0085" || r.Start != "BIOS" {
		t.Errorf("%+v %+v", r.Battery, r.Network)
	}
	r.ReadGBs = 17.3
	p := strings.NewReplacer("\x1b[1;35m", "", "\x1b[0m", "").Replace(page(r, true, true, "482 113", ""))
	for _, l := range strings.Split(p, "\n") {
		if len(l) > 80 {
			t.Errorf("wider than 80: %q", l)
		}
	}
	if strings.Count(p, "\n") > 24 || !strings.Contains(p, "All disks are locked") {
		t.Error(p)
	}
	t.Log(p)
	put("sys/block/sda/ro", "0")
	if !strings.Contains(p, "482 113") {
		t.Error("the code is not on the screen")
	}
	if p := page(r, true, true, "", "sda"); !strings.Contains(p, "on the disk sda") || strings.Contains(p, "Nothing on them was changed") {
		t.Error("does not say what happens to the disk: ", p)
	}
	did := r
	did.Changed = "sda"
	if p := page(did, true, true, "", ""); r.Locked && !strings.Contains(p, "sda was changed") || strings.Contains(p, "Nothing on them was changed") {
		t.Error("says that nothing was changed: ", p)
	}
	if r = look(root); r.Locked || !strings.Contains(page(r, true, false, "482 113", ""), "NOT LOCKED") {
		t.Error("an open disk is not reported")
	}
}

func TestWear(t *testing.T) {
	smart := func(attr map[byte]uint32) []byte {
		p := make([]byte, 512)
		p[0], p[1] = 16, 0
		i := 2
		for id, v := range attr {
			p[i], p[i+5], p[i+6], p[i+7], p[i+8] = id, byte(v), byte(v>>8), byte(v>>16), byte(v>>24)
			i += 12
		}
		var s byte
		for _, b := range p {
			s += b
		}
		p[511] = -s
		return p
	}
	for _, c := range []struct {
		attr map[byte]uint32
		want string
	}{
		{map[byte]uint32{5: 0, 9: 31000, 194: 0x2a0024, 197: 0, 198: 0}, "good"},
		{map[byte]uint32{5: 12, 9: 100}, "worn"},
		{map[byte]uint32{5: 12, 9: 100, 197: 8}, "failing"},
	} {
		if w, ok := ata(smart(c.attr)); !ok || w.Health != c.want {
			t.Errorf("%v: %+v %v", c.attr, w, ok)
		}
	}
	if w, _ := ata(smart(map[byte]uint32{9: 31000, 194: 0x2a0024})); w.Hours != 31000 || w.HeatC != 36 {
		t.Errorf("%+v", w)
	}
	broken := smart(map[byte]uint32{5: 0})
	broken[100]++
	for _, p := range [][]byte{nil, make([]byte, 512), broken} {
		if _, ok := ata(p); ok {
			t.Error("a page that is not right was believed")
		}
	}
	log := make([]byte, 512)
	log[1], log[2], log[5] = 0x37, 0x01, 100
	if w, ok := nvme(log); !ok || w.Health != "worn" || w.HeatC != 38 {
		t.Errorf("%+v", w)
	}
}

// The phone's side of the talk, on this machine's own loopback card if it has a
// cable address there (Macs do)
func TestServe(t *testing.T) {
	name := ""
	all, _ := net.Interfaces()
	for _, i := range all {
		if i.Flags&net.FlagLoopback != 0 {
			if _, err := ownAddress(i.Name); err == nil {
				name = i.Name
			}
		}
	}
	if name == "" {
		t.Skip("no card to try it on")
	}
	r := Report{Maker: "Dell", Model: "Latitude", Locked: true}
	met := make(chan bool, 4)
	everything := func(w io.Writer) error {
		io.WriteString(w, "half")
		if r.Cores == 0 {
			return errors.New("the rest did not come")
		}
		return nil
	}
	go serve(name, func() []byte { return forPhone(r) }, everything, func() { met <- true }, nil)
	own, _ := ownAddress(name)
	var res *http.Response
	var err error
	for range 40 {
		if res, err = http.Get("http://" + net.JoinHostPort(own.IP.String()+"%25"+name, "4242") + "/report"); err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	var got struct {
		Maker string
		Rows  [][2]string
	}
	if json.Unmarshal(b, &got) != nil || got.Maker != "Dell" || len(got.Rows) < 6 || got.Rows[0][1] != "Dell Latitude" {
		t.Errorf("%s", b)
	}
	select {
	case <-met:
	case <-time.After(5 * time.Second):
		t.Fatal("it was not this one that answered. Does another test run here at the same time?")
	}
	if res, err := http.Get("http://" + net.JoinHostPort(own.IP.String()+"%25"+name, "4242") + "/machine"); err == nil {
		if _, err = io.ReadAll(res.Body); err == nil {
			t.Error("half a description looks like a whole one")
		}
	}
	c, err := net.ListenUDP("udp6", &net.UDPAddr{Zone: name})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	c.WriteToUDP([]byte("BytesOS?"), &net.UDPAddr{IP: net.ParseIP("ff02::1"), Zone: name, Port: port})
	k := make([]byte, 20)
	if n, _, err := c.ReadFromUDP(k); err != nil || string(k[:n]) != "BytesOS" {
		t.Errorf("nobody answers on the cable: %q %v", k[:n], err)
	}
}

// A Windows without its first sector has to stay in the menu, because it is the one that
// needs help
func TestHeadless(t *testing.T) {
	root := t.TempDir()
	dev, b := filepath.Join(root, "dev"), filepath.Join(root, "sys/block/sda")
	os.MkdirAll(dev, 0o755)
	os.MkdirAll(filepath.Join(b, "sda1"), 0o755)
	part := make([]byte, 2<<20)
	put := func() {
		if err := os.WriteFile(filepath.Join(dev, "sda1"), part, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put()
	if s := contents(dev, "sda", b); s != "" {
		t.Errorf("an empty part: %q", s)
	}
	spare := part[len(part)-512:]
	copy(spare[3:], "NTFS    ")
	binary.LittleEndian.PutUint16(spare[0x0b:], 512)
	binary.LittleEndian.PutUint64(spare[0x28:], 2<<20/512-1)
	spare[510] = 0x55
	put()
	if s := contents(dev, "sda", b); s != "Windows" {
		t.Errorf("with its spare sector: %q", s)
	}
}
