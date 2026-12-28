package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMachine(t *testing.T) {
	root := t.TempDir()
	put := func(p, s string) {
		p = filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	edid := make([]byte, 128)
	copy(edid[12:], "SECR")
	copy(edid[72:], "\x00\x00\x00\xff\x00SECRETNUMBER")
	copy(edid[90:], "\x00\x00\x00\xfc\x00DELL U2412M\n")
	pci := "sys/devices/pci0000:00/0000:00:19.0/"
	put(pci+"modalias", "pci:v00008086d00001502sv0000\n")
	put(pci+"uevent", "DRIVER=e1000e\nPCI_ID=8086:1502\n")
	put(pci+"config", strings.Repeat("x", 64)+"SECRET")
	put("sys/devices/ata1/sda1/uevent", "DEVTYPE=partition\nPARTNAME=SECRET family backup\n")
	put("sys/firmware/acpi/tables/iBFT", "SECRET address")
	put("sys/firmware/acpi/tables/SSDT1", strings.Repeat("t", 300000))
	put(pci+"net/eth0/address", "00:11:22:33:44:55\n")
	put(pci+"usb1/1-1/serial", "SECRET1\n")
	put(pci+"usb1/1-1/product", "Keyboard\n")
	put(pci+"usb1/1-1/power/status", "SECRETLY BORING\n")
	put("sys/devices/LNXSYSTM:00/BAT0/uevent", "POWER_SUPPLY_TECHNOLOGY=Li-ion\nPOWER_SUPPLY_SERIAL_NUMBER=SECRET2\n")
	put("sys/devices/virtual/dmi/id/product_name", "Latitude E6430\n")
	put("sys/devices/virtual/dmi/id/product_serial", "SECRET3\n")
	put("sys/devices/virtual/dmi/id/board_asset_tag", "SECRET4\n")
	put("sys/devices/card0/edid", string(edid))
	put("sys/firmware/acpi/tables/DSDT", "code")
	put("sys/firmware/acpi/tables/MSDM", "SECRET5 the key of Windows")
	put("proc/cpuinfo", "model name : Core i5\n")
	put("proc/bus/input/devices", "N: Name=\"Lid\"\nP: Phys=SECRET6\nU: Uniq=SECRET7\n")
	os.Symlink("../../../bus/pci/drivers/e1000e", filepath.Join(root, pci+"driver"))
	os.MkdirAll(filepath.Join(root, "sys/class/dmi"), 0o755)
	os.Symlink("../../devices/virtual/dmi/id", filepath.Join(root, "sys/class/dmi/id"))

	var out bytes.Buffer
	log := "usb 1-1: SerialNumber: SECRET8\nusb 1-2: SerialNumber: AB SECRET9\nusb 1-3: SerialNumber: 12/SECRET\nusb 1-4: New USB device strings: Mfr=1, Product=2, SerialNumber=3\n" +
		"e1000e: eth0: (PCI Express) 00:11:22:33:44:55\ne1000e: works\n"
	if err := machine(root, &out, []byte(`{"maker":"Dell"}`), []byte(log)); err != nil {
		t.Fatal(err)
	}
	z, err := gzip.NewReader(&out)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for r := tar.NewReader(z); ; {
		h, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		got[h.Name] = string(b)
		if strings.Contains(string(b), "SECR") || strings.Contains(string(b), "33:44:55") {
			t.Errorf("%s says who it is: %q", h.Name, b)
		}
	}
	for name, want := range map[string]string{
		"report.json": "Dell", "kernel-log.txt": "e1000e: works", pci + "modalias": "8086", pci + "driver": "e1000e",
		pci + "usb1/1-1/product": "Keyboard", "sys/devices/virtual/dmi/id/product_name": "E6430",
		"sys/firmware/acpi/tables/DSDT": "code", "proc/cpuinfo": "i5", "proc/bus/input/devices": "Lid",
		"sys/devices/LNXSYSTM:00/BAT0/uevent": "Li-ion", "sys/devices/card0/edid": "DELL U2412M",
	} {
		if !strings.Contains(got[name], want) {
			t.Errorf("%s: %q, want %q in it", name, got[name], want)
		}
	}
	if n := len(got["sys/firmware/acpi/tables/SSDT1"]); n != 300000 {
		t.Errorf("a large table is cut to %d bytes", n)
	}
	if len(got[pci+"config"]) != 64 {
		t.Errorf("%d bytes of the PCI settings: reading more than 64 makes some chips hang", len(got[pci+"config"]))
	}
}

func TestNameless(t *testing.T) {
	for in, want := range map[string]string{
		"scsi host2: sas_addr(0x5000c500a1b2c3d4), phy(1)":         "scsi host2: sas_addr((number)), phy(1)",
		"device_name(0x5000c500a1b2c3d5)":                          "device_name((number))",
		"enclosure logical id (0x500605b001234567), slot(3)":       "enclosure logical id ((number)), slot(3)",
		"nvme0: nqn.2014-08.org.nvmexpress:uuid:1234 x":            "nvme0: (number) x",
		"usb 1-4: SerialNumber: 20-80 1234567890\nusb 1-4: next":   "usb 1-4: SerialNumber: (number)\nusb 1-4: next",
		"New USB device strings: Mfr=1, Product=2, SerialNumber=3": "New USB device strings: Mfr=1, Product=2, SerialNumber=3",
		"BIOS-e820: [mem 0x0000000000100000-0x00000000bffdffff]":   "BIOS-e820: [mem 0x0000000000100000-0x00000000bffdffff]",
	} {
		if got := string(nameless([]byte(in))); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestOnlyDrives(t *testing.T) {
	sys := t.TempDir()
	put := func(p, s string) {
		p = filepath.Join(sys, "bus/usb/devices", p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s+"\n"), 0o644)
	}
	device := func(name, product, interfaces, class string) {
		put(name+"/idVendor", "1d6b")
		put(name+"/idProduct", product)
		put(name+"/bNumInterfaces", " "+interfaces)
		put(name+"/busnum", "2")
		put(name+"/devnum", "7")
		put(name+"/"+name+":1.0/bInterfaceClass", class)
		put(name+"/"+name+":1.0/bInterfaceNumber", "00")
		for ep, kind := range map[string]string{"81": "Bulk", "02": "Bulk", "83": "Interrupt"} {
			put(name+"/"+name+":1.0/ep_"+ep+"/bEndpointAddress", ep)
			put(name+"/"+name+":1.0/ep_"+ep+"/type", kind)
		}
	}
	device("1-1", "0104", "1", "08")                                // the one
	device("1-2", "0104", "4", "08")                                // a plug with everything
	device("1-3", "0002", "1", "08")                                // somebody else's stick
	device("1-4", "0104", "1", "02")                                // no drive
	for i, by := range []string{"BytesOS", "Linux 6.1 with dwc2"} { // the same numbers, another maker
		put(fmt.Sprintf("1-%d/manufacturer", 1+4*i), by)
	}
	device("1-5", "0104", "1", "08")
	if all := onlyDrives(sys, "1d6b:0104", ""); len(all) != 2 {
		t.Errorf("%+v", all)
	}
	all := onlyDrives(sys, "1d6b:0104", "BytesOS")
	if len(all) != 1 || all[0].name != "1-1#7" || all[0].file != "/dev/bus/usb/002/007" || all[0].in != 0x81 || all[0].out != 2 {
		t.Errorf("%+v", all)
	}
}
