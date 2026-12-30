package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// a plug that is only a drive
type alone struct {
	name    string // where the kernel lists it, with its number: another one each time
	file    string
	number  int // of its only interface
	in, out uint32
	tag     uint32
	f       *os.File
}

// onlyDrives finds them. want is vendor:product and by the maker, as the plug
// says it. Other small boards have the same numbers. An empty by is for tests.
func onlyDrives(sys, want, by string) (all []alone) {
	for _, a := range drives(sys, want, by) {
		if text(sys, "bus/usb/devices", a.port(), "bNumInterfaces") == "1" {
			all = append(all, a)
		}
	}
	return
}

func (a alone) port() string { p, _, _ := strings.Cut(a.name, "#"); return p }

// drives finds those too that are more than a drive
func drives(sys, want, by string) (all []alone) {
	list, _ := filepath.Glob(sys + "/bus/usb/devices/*/idVendor")
	for _, v := range list {
		d := filepath.Dir(v)
		if text(v)+":"+text(d, "idProduct") != want || by != "" && text(d, "manufacturer") != by {
			continue
		}
		bus, _ := strconv.Atoi(text(d, "busnum"))
		dev, _ := strconv.Atoi(text(d, "devnum"))
		a := alone{name: filepath.Base(d) + "#" + text(d, "devnum"), file: fmt.Sprintf("/dev/bus/usb/%03d/%03d", bus, dev)}
		is, _ := filepath.Glob(d + "/*:*/bInterfaceClass")
		is = slices.DeleteFunc(is, func(f string) bool { return text(f) != "08" })
		if len(is) != 1 {
			continue
		}
		i := filepath.Dir(is[0])
		n, _ := strconv.ParseUint(text(i, "bInterfaceNumber"), 16, 8)
		a.number = int(n)
		es, _ := filepath.Glob(i + "/ep_*/bEndpointAddress")
		for _, e := range es {
			n, _ := strconv.ParseUint(text(e), 16, 8)
			if text(filepath.Dir(e), "type") != "Bulk" {
				continue
			}
			if n&0x80 != 0 {
				a.in = uint32(n)
			} else {
				a.out = uint32(n)
			}
		}
		if a.in != 0 && a.out != 0 {
			all = append(all, a)
		}
	}
	return
}
