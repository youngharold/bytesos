package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type sick struct {
	paper
	badRead, badWrite func(at int64) bool
	wrote             []int64
}

func (s *sick) ReadAt(b []byte, at int64) (int, error) {
	if s.badRead != nil && s.badRead(at) {
		return 0, errors.New("a bad place")
	}
	return s.paper.ReadAt(b, at)
}

func (s *sick) WriteAt(b []byte, at int64) (int, error) {
	if s.badWrite != nil && s.badWrite(at) {
		return 0, errors.New("a bad place")
	}
	s.wrote = append(s.wrote, at)
	return s.paper.WriteAt(b, at)
}

func (*sick) Forget() error { return nil }

// One of the two copies cannot be read any more
func TestOwnWithABadPlace(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "disk"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Truncate(4 << 20)
	own := Own{Key: "key", Home: "home"}
	for bad := range int64(2) {
		d := &sick{paper: paper{f}}
		for range 2 {
			if err := putOwn(d, 0, own); err != nil {
				t.Fatal(err)
			}
		}
		d.badRead = func(at int64) bool { return at/place == bad }
		if got, err := getOwn(d, 0); err != nil || got != own {
			t.Error("a bad place takes the good copy along: ", got, err)
		}
		own.Starts++
		if err := putOwn(d, 0, own); err != nil {
			t.Error(err)
		}
		d.badRead = nil
		if got, _ := getOwn(d, 0); got != own {
			t.Error("the change is lost: ", got)
		}
		d.badRead = func(int64) bool { return true }
		if _, err := getOwn(d, 0); err == nil {
			t.Error("reads what cannot be read")
		}
	}
}

// When the first sector cannot be cleared, the old disk stays as it was
func TestInstallStopsAtOnce(t *testing.T) {
	dir := t.TempDir()
	image, err := os.Create(filepath.Join(dir, "image"))
	if err != nil {
		t.Fatal(err)
	}
	defer image.Close()
	const length = 4 << 20
	first := make([]byte, sector)
	copy(first[markAt:], mark)
	first[510], first[511] = 0x55, 0xaa
	first[tableAt+4], first[tableAt+9] = 0x0c, firstPart>>8
	n := (length - firstPart*sector) / sector
	first[tableAt+12], first[tableAt+13] = byte(n), byte(n>>8)
	image.WriteAt(first, 0)
	image.Truncate(length)
	f, err := os.Create(filepath.Join(dir, "disk"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	f.Truncate(smallest)
	d := &sick{paper: paper{f}, badWrite: func(at int64) bool { return at == 0 }}
	if err := install(d, smallest, image, length, Own{Key: "k", Home: "h"}); err == nil || len(d.wrote) > 0 {
		t.Error("goes on: ", err, d.wrote)
	}
	d = &sick{paper: paper{f}}
	if err := install(d, smallest, image, length, Own{Key: "k", Home: "h"}); err != nil {
		t.Fatal(err)
	}
	for bad := range int64(2) { // the key is there twice from the beginning
		d.badRead = func(at int64) bool { return at == length+bad*place }
		if own, err := ownOf(d); err != nil || own.Key != "k" {
			t.Error("the key is there only once: ", err)
		}
	}
}

func TestPrivateNames(t *testing.T) {
	for _, no := range []string{
		"/sys/devices/pci0/ata1/host0/target0/0:0:0:0/vpd_pg80", "/sys/devices/pci0/ata1/0:0:0:0/vpd_pg83",
		"/sys/devices/virtual/nvme-subsystem/nvme-subsys0/subsysnqn", "/sys/devices/pci0/nvme/nvme0/hostnqn",
		"/sys/devices/pci0/net/eth0/address", "/sys/devices/pci0/net/eth0/phys_port_id", "/sys/devices/pci0/sas/sas_address",
		"/sys/devices/pci0/drm/card0/card0-eDP-1/edid", "/sys/devices/pnp0/00:05/tpm/tpm0/pubek",
		"/sys/firmware/dmi/entries/1-0/raw", "/sys/firmware/dmi/entries", "/sys/devices/pci0/i2c-0/0-0050/eeprom",
		"/sys/class/dmi/id/product_serial",
	} {
		if open(no) {
			t.Error("home may read ", no)
		}
	}
	for _, yes := range []string{"/proc/cmdline", "/proc/meminfo", "/sys/class/dmi/id/product_name", "/sys/block/sda/size", "/sys/block/sda/diskseq", "/sys/class/net/eth0/addr_assign_type", "/sys/bus/pci/devices/0000:00:02.0/vendor", "/sys/devices/pci0/drm/card0/card0-eDP-1/modes"} {
		if !open(yes) {
			t.Error("home may not read ", yes)
		}
	}
}

func TestDiskID(t *testing.T) {
	if diskID("") != "" || diskID("7") == diskID("8") || !strings.HasPrefix(diskID("7"), "7-") || len(diskID("7")) < 10 {
		t.Error(diskID("7"))
	}
}
