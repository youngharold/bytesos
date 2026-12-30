// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// What is in this computer and is not used yet. With its number somebody can find out which
// driver it needs, and the next version can bring it. Only what BytesOS would use counts: no
// sound, no camera, no graphics chip and no Bluetooth, for which it has no use so far.

type Part struct {
	Kind string `json:"kind"`
	Bus  string `json:"bus"` // "pci" or "usb"
	ID   string `json:"id"`
	File bool   `json:"file,omitempty"` // its driver is here and does not run
	// Fixed: it is built in. What somebody has put into a USB port is their own affair, see ../start/learn.go
	Fixed bool `json:"fixed,omitempty"`

	// Alias is what the kernel's drivers know it by: numbers of its kind, none of this very one
	Alias string `json:"alias,omitempty"`
}

// mostMissing is as much as somebody would read
const mostMissing = 8

// pciKinds goes by the first digits of the class
var pciKinds = []struct{ class, kind string }{
	{"0x0280", "Wi-Fi"}, {"0x02", "network card"}, {"0x01", "disk controller"}, {"0x0805", "card reader"},
	{"0x0c0300", "USB controller"}, {"0x0c0310", "USB controller"}, {"0x0c0320", "USB controller"}, {"0x0c0330", "USB controller"},
}

var makers = map[string]string{
	"pci 1000": "LSI", "pci 1002": "AMD", "pci 1022": "AMD", "pci 1039": "SiS", "pci 104c": "Texas Instruments", "pci 105a": "Promise", "pci 1095": "Silicon Image", "pci 10b7": "3Com",
	"pci 10b9": "ALi", "pci 10de": "Nvidia", "pci 10ec": "Realtek", "pci 1106": "VIA", "pci 1180": "Ricoh", "pci 11ab": "Marvell", "pci 1217": "O2 Micro", "pci 14c3": "MediaTek",
	"pci 14e4": "Broadcom", "pci 1524": "ENE", "pci 168c": "Atheros", "pci 17cb": "Qualcomm", "pci 1814": "Ralink", "pci 1969": "Atheros", "pci 197b": "JMicron", "pci 1b21": "ASMedia",
	"pci 1b4b": "Marvell", "pci 8086": "Intel", "pci 9004": "Adaptec", "pci 9005": "Adaptec",
	"usb 050d": "Belkin", "usb 07d1": "D-Link", "usb 0846": "Netgear", "usb 0a5c": "Broadcom", "usb 0b05": "ASUS", "usb 0bda": "Realtek", "usb 0cf3": "Atheros", "usb 0e8d": "MediaTek",
	"usb 13b1": "Linksys", "usb 148f": "Ralink", "usb 2001": "D-Link", "usb 2357": "TP-Link", "usb 8086": "Intel", "usb 8087": "Intel",
}

// Some makers build things that are of no use here, or two in one, and their class does not say so
var (
	fingers    = []string{"138a", "147e", "08ff", "06cb", "27c6", "1c7a", "04f3", "10a5"} // readers for fingerprints
	twoInOne   = []string{"0bda", "0e8d"}                                                 // USB sticks with Wi-Fi and Bluetooth
	itsReaders = "0x10ec"                                                                 // card readers without a class
)

var fourDigits = regexp.MustCompile(`^[0-9a-f]{4}$`)

// say is for the page
func (p Part) say() string {
	s := p.Kind
	if m := makers[p.Bus+" "+p.ID[:4]]; m != "" {
		s += " by " + m
	}
	s += " (" + p.ID + ")"
	if p.File && p.Kind == "Wi-Fi" {
		s += ", its driver is here and may need a file of its maker"
	} else if p.File {
		s += ", its driver is here, but does not run"
	}
	return s
}

// netPlaces are the places of all network cards that work. One can lie deeper than its chip
func netPlaces(sys string) (all []string) {
	list, _ := filepath.Glob(filepath.Join(sys, "class/net/*"))
	for _, n := range list {
		if p, err := filepath.EvalSymlinks(n); err == nil {
			all = append(all, p+"/")
		}
	}
	return
}

func missing(sys string) (all []Part) {
	nets := netPlaces(sys)
	driven := func(p string) bool { _, err := os.Lstat(filepath.Join(p, "driver")); return err == nil }
	works := func(p string) bool { // it has a network card, whatever takes care of the chip itself
		real, err := filepath.EvalSymlinks(p)
		return err == nil && slices.ContainsFunc(nets, func(n string) bool { return strings.HasPrefix(n, real+"/") })
	}
	add := func(p, kind, bus, vendor, device string, fixed bool) {
		vendor, device = strings.TrimPrefix(vendor, "0x"), strings.TrimPrefix(device, "0x")
		if fourDigits.MatchString(vendor) && fourDigits.MatchString(device) && len(all) < mostMissing {
			all = append(all, Part{Kind: kind, Bus: bus, ID: vendor + ":" + device, Fixed: fixed, Alias: text(p, "modalias")})
		}
	}
	pci, _ := filepath.Glob(filepath.Join(sys, "bus/pci/devices/*"))
	for _, p := range pci {
		class := text(p, "class")
		if strings.HasPrefix(class, "0xff00") && text(p, "vendor") == itsReaders {
			class = "0x0805"
		}
		i := slices.IndexFunc(pciKinds, func(k struct{ class, kind string }) bool { return strings.HasPrefix(class, k.class) })
		if i < 0 {
			continue
		}
		if k := pciKinds[i].kind; k == "Wi-Fi" && !works(p) || k != "Wi-Fi" && !driven(p) {
			add(p, k, "pci", text(p, "vendor"), text(p, "device"), true)
		}
	}
	usb, _ := filepath.Glob(filepath.Join(sys, "bus/usb/devices/*"))
	for _, p := range usb {
		if strings.Contains(filepath.Base(p), ":") || text(p, "bDeviceClass") == "09" {
			continue
		}
		vendor := text(p, "idVendor")
		kind, alias, used := "", "", works(p)
		its, _ := filepath.Glob(p + ":*")
		for _, i := range its {
			used = used || driven(i)
			k := ""
			switch text(i, "bInterfaceClass") {
			case "02", "0a":
				k = "network adapter"
			case "03":
				k = "keyboard or mouse"
			case "e0":
				if text(i, "bInterfaceSubClass")+text(i, "bInterfaceProtocol") != "0101" {
					k = "network adapter"
				} else if !slices.Contains(twoInOne, vendor) { // it is Bluetooth, and nothing else
					used = true
				}
			case "ff":
				if !slices.Contains(fingers, vendor) {
					k = "part on USB"
				}
			}
			if kind == "" && k != "" {
				kind, alias = k, i
			}
		}
		if kind != "" && !used {
			add(alias, kind, "usb", vendor, text(p, "idProduct"), text(p, "removable") == "fixed")
		}
	}
	return
}
