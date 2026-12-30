package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"bytesos/drivers"
)

// TestAllDrivers loads every driver of the drive, each in the order in which BytesOS does it. There is no
// computer that has all this hardware, but a driver that cannot be loaded, or that misses its second half,
// shows here. It runs as the first program of a virtual computer: tools/drivers-test.sh
func TestAllDrivers(t *testing.T) {
	if os.Getpid() != 1 || os.Args[0] != "/drivers.test" { // the first one in a container is not alone in a computer
		t.Skip("only as the first program of a virtual computer")
	}
	defer syscall.Reboot(syscall.LINUX_REBOOT_CMD_RESTART)
	for _, m := range [][2]string{{"proc", "/proc"}, {"sysfs", "/sys"}, {"devtmpfs", "/dev"}} {
		if err := syscall.Mount(m[0], m[1], m[0], 0, ""); err != nil && err != syscall.EBUSY {
			fmt.Println("BAD", m, err)
		}
	}
	all, _ := filepath.Glob("/lib/modules/*/modules.dep")
	if len(all) != 1 {
		fmt.Println("BAD no list of drivers", all)
		return
	}
	base := filepath.Dir(all[0])
	dep, _ := os.Open(all[0])
	al, _ := os.Open(base + "/modules.alias")
	x := drivers.Read(dep, al)
	loaded, bad := map[string]bool{}, 0
	halves := func(kind string) int {
		l, _ := filepath.Glob("/sys/bus/mdio_bus/drivers/*" + kind + "*")
		return len(l)
	}
	for _, name := range append([]string{"r8169"}, x.All...) { // that one first, before others have brought its half
		for _, file := range x.Order(name) {
			if loaded[file] {
				continue
			}
			loaded[file] = true
			if n := drivers.Name(file); n == "r8169" || n == "tg3" || n == "asix" {
				fmt.Println("before", n+":", halves("RTL8"), "of Realtek,", halves("Broadcom"), "of Broadcom,", halves("Asix"), "of Asix")
				if halves("RTL8") == 0 || halves("Broadcom") == 0 || halves("Asix") == 0 {
					bad++
					fmt.Println("BAD", n, "would not find the second half of its chip")
				}
			}
			f, err := os.Open(filepath.Join(base, file))
			if err != nil {
				bad++
				fmt.Println("BAD", err)
				continue
			}
			flags := 0
			if strings.HasSuffix(file, ".xz") {
				flags = compressedModule
			}
			_, _, e := syscall.Syscall(sysFinitModule, f.Fd(), uintptr(unsafe.Pointer(&[]byte{0}[0])), uintptr(flags))
			f.Close()
			// Two that say in another way that there is nothing for them here: a processor that cannot rest, and a picture that was not asked for
			nothing := map[string]syscall.Errno{"acpi_pad": syscall.EINVAL, "vfb": syscall.ENXIO}[drivers.Name(file)]
			if e != 0 && e != nothing && !slices.Contains([]syscall.Errno{syscall.EEXIST, syscall.ENODEV}, e) {
				bad++
				fmt.Println("BAD", file, e)
			}
		}
	}
	fmt.Println("ALL DRIVERS:", len(loaded), "loaded,", bad, "bad")
}
