// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMissing(t *testing.T) {
	root := t.TempDir()
	sys := filepath.Join(root, "sys")
	put := func(dir string, all map[string]string) {
		for n, s := range all {
			p := filepath.Join(sys, dir, n)
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte(s+"\n"), 0o644)
		}
	}
	link := func(to, at string) {
		os.MkdirAll(filepath.Dir(filepath.Join(sys, at)), 0o755)
		if err := os.Symlink(filepath.Join(sys, to), filepath.Join(sys, at)); err != nil {
			t.Fatal(err)
		}
	}
	pci := func(n int, class, id, under string) string {
		at := fmt.Sprintf("0000:00:%02x.0", n)
		v, d, _ := strings.Cut(id, ":")
		put("devices/pci0000:00/"+at, map[string]string{"class": class, "vendor": "0x" + v, "device": "0x" + d, "modalias": "pci:v" + v})
		link("devices/pci0000:00/"+at, "bus/pci/devices/"+at)
		if under != "" { // a network card at this place below it
			put("devices/pci0000:00/"+at+"/"+under+"/net/eth0", map[string]string{"address": "02:00:00:00:00:01"})
			link("devices/pci0000:00/"+at+"/"+under+"/net/eth0", "class/net/eth"+at[8:10])
		}
		return "devices/pci0000:00/" + at
	}
	driver := func(at string) { put("bus/drivers/x", map[string]string{"y": ""}); link("bus/drivers/x", at+"/driver") }
	pci(1, "0x028000", "14e4:4315", "")               // nothing for it
	driver(pci(2, "0x028000", "14e4:4311", ""))       // a bridge takes care of it, and there is no card
	driver(pci(3, "0x028000", "168c:001c", "ssb0:0")) // the same, and it works
	driver(pci(4, "0x020000", "8086:1502", "."))      // works
	pci(5, "0x020000", "10ec:8168", "")               // does not
	pci(6, "0x010400", "1234:5678", "")               // a maker that we do not know
	pci(7, "0x040300", "8086:1c20", "")               // sound is of no interest
	pci(8, "0x080501", "1180:e822", "")               // a card reader
	pci(9, "0x0c0330", "SECRET:12", "")               // no number
	pci(10, "0x0c0340", "8086:9a1b", "")              // USB4
	pci(11, "0xff0000", "10ec:5264", "")              // a card reader that says nothing about itself
	pci(12, "0xff0000", "8086:1111", "")              // who knows what
	usb := func(n string, class, id string, ifaces ...string) string {
		v, p, _ := strings.Cut(id, ":")
		put("devices/usb1/"+n, map[string]string{"bDeviceClass": class, "idVendor": v, "idProduct": p, "serial": "SECRET", "product": "SECRET"})
		link("devices/usb1/"+n, "bus/usb/devices/"+n)
		for i, f := range ifaces {
			at := fmt.Sprintf("%s:1.%d", n, i)
			put("devices/usb1/"+n+"/"+at, map[string]string{"bInterfaceClass": f[:2], "bInterfaceSubClass": f[2:4], "bInterfaceProtocol": f[4:], "modalias": "usb:" + n})
			link("devices/usb1/"+n+"/"+at, "bus/usb/devices/"+at)
		}
		return "devices/usb1/" + n + "/" + n + ":1.0"
	}
	usb("usb1", "09", "1d6b:0002", "090000")                    // the connector itself
	usb("1-1", "00", "0bda:8176", "ffffff")                     // a Wi-Fi stick
	driver(usb("1-2", "00", "046d:c31c", "030101"))             // a keyboard that works
	usb("1-3", "e0", "0a5c:217f", "e00101", "ffffff")           // Bluetooth
	usb("1-4", "ef", "04f2:b221", "0e0100", "0e0200")           // a camera
	driver(usb("1-5", "00", "17ef:7203", "020600", "ff0000"))   // half of it works
	usb("1-6", "ff", "138a:0018", "ff0000")                     // for fingerprints
	usb("1-7", "ef", "0bda:c820", "e00101", "e00101", "ffffff") // Bluetooth and Wi-Fi in one
	usb("1-8", "e0", "0bda:8771", "e00101", "e00101")           // only Bluetooth
	put("devices/usb1/1-1", map[string]string{"removable": "fixed"})
	got := ""
	all := missing(sys)
	for i := range all {
		all[i].File = all[i].ID == "14e4:4311" || all[i].ID == "1234:5678"
		if all[i].Fixed != (all[i].Bus == "pci" || all[i].ID == "0bda:8176") {
			t.Error("is it built in? ", all[i])
		}
		got += all[i].Bus + " " + all[i].say() + "|" + all[i].alias + "\n"
	}
	want := `pci Wi-Fi by Broadcom (14e4:4315)|pci:v14e4
pci Wi-Fi by Broadcom (14e4:4311), its driver is here and may need a file of its maker|pci:v14e4
pci network card by Realtek (10ec:8168)|pci:v10ec
pci disk controller (1234:5678), its driver is here, but does not run|pci:v1234
pci card reader by Ricoh (1180:e822)|pci:v1180
pci card reader by Realtek (10ec:5264)|pci:v10ec
usb part on USB by Realtek (0bda:8176)|usb:1-1
usb part on USB by Realtek (0bda:c820)|usb:1-7
`
	if got != want {
		t.Error(got)
	}
	n := 0
	for _, c := range cards(sys) {
		if c.Name == "" {
			n++
		}
	}
	if n != 2 {
		t.Error("chips without a card: ", n)
	}
	r := look(root)
	if p := fmt.Sprint(rows(r)); !strings.Contains(p, "Not used yet Wi-Fi by Broadcom (14e4:4315), ") {
		t.Error(p)
	}
	if len(missing(t.TempDir())) != 0 {
		t.Error("something is missing in nothing")
	}
	for i := range 20 {
		pci(0x20+i, "0x020000", "10ec:8168", "")
	}
	if n := len(missing(sys)); n != mostMissing {
		t.Error("so many: ", n)
	}
}
