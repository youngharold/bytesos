package main

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// machine writes down everything the kernel knows about this computer, so that
// a missing driver can be found later, without the computer. It is what the
// makers built, not what the owner did with it: no serial numbers, no names,
// nothing from the disks. It goes to the phone and stays there.

var (
	// what says which one of many equal computers this is
	personal = regexp.MustCompile(`(?i)serial|uuid|wwid|wwn|eui|nguid|asset|address|machine_id|random|boot_id|unique|cid$|vpd|hostname|DMI$|MSDM|SLIC|iBFT|NBFT|smbios`)
	wanted   = regexp.MustCompile(`^(modalias|uevent|class|vendor|device|subsystem_vendor|subsystem_device|revision|irq|resource|config|driver_override|power_state|current_link_speed|current_link_width|idVendor|idProduct|bcdDevice|bDeviceClass|bInterfaceClass|bInterfaceSubClass|bInterfaceProtocol|bNumInterfaces|speed|version|product|manufacturer|model|rev|type|name|hid|path|status|edid|modes|enabled|size|ro|rotational|removable|queue_depth|logical_block_size|physical_block_size|bios_date|bios_vendor|bios_version|board_name|board_vendor|board_version|chassis_type|chassis_vendor|chassis_version|product_family|product_name|product_sku|product_version|sys_vendor|temp|energy_full|energy_full_design|charge_full|charge_full_design|technology|capacity|fw_platform_size|SecureBoot-.*)$`)
	secret   = regexp.MustCompile(`(?im)^.*(serial|uuid|wwid|HID_UNIQ|UNIQ|PHYS|MAC|address|PARTNAME).*$\n?`)
)

// The addresses of network cards stand in the kernel's log as well
var card = regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-][0-9a-f]{2}){5}\b`)
var serialNo = regexp.MustCompile(`(?i)\b(serial ?(number|no\.?)?|S/N|SN|uuid|wwn|eui)[ :=]+["']?[0-9a-z._-]{4,}["']?`)

// USB says it like this, and there it may be of several words
var usbSerial = regexp.MustCompile(`(?im)\b(SerialNumber:).*$`)

// The names of disks and their controllers, which no two of them share
var world = regexp.MustCompile(`(?i)\b(0x)?5[0-9a-f]{15}\b|\bnqn\.\S+`)
var worldNamed = regexp.MustCompile(`(?i)\b(sas_addr|sas address|device_name|enclosure logical id)([ :=]*\(?)(0x)?[0-9a-f]{8,16}`)

func nameless(b []byte) []byte {
	b = card.ReplaceAll(b, []byte("(card)"))
	b = usbSerial.ReplaceAll(b, []byte("$1 (number)"))
	b = worldNamed.ReplaceAll(b, []byte("$1$2(number)"))
	b = world.ReplaceAll(b, []byte("(number)"))
	return serialNo.ReplaceAll(b, []byte("$1 (number)"))
}

func machine(root string, w io.Writer, report, log []byte) error {
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	z := gzip.NewWriter(w)
	t := tar.NewWriter(z)
	left := int64(24 << 20) // enough for a large one, and an end for a strange one
	put := func(name string, b []byte) error {
		if left -= int64(len(b)) + 512; left < 0 {
			return errFull
		}
		if err := t.WriteHeader(&tar.Header{Name: strings.TrimPrefix(name, "/"), Mode: 0o644, Size: int64(len(b)), ModTime: time.Unix(0, 0), Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := t.Write(b)
		return err
	}
	read := func(p string, most int64) []byte {
		f, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer f.Close()
		b, _ := io.ReadAll(io.LimitReader(f, most))
		return b
	}
	err := put("report.json", unnamed(report))
	if err == nil {
		err = put("kernel-log.txt", nameless(log))
	}
	for _, p := range []string{"cpuinfo", "meminfo", "iomem", "ioports", "interrupts", "modules", "cmdline", "version", "devices", "partitions", "bus/input/devices"} {
		if b := read(filepath.Join(root, "proc", p), 256<<10); err == nil && len(b) > 0 {
			if p == "bus/input/devices" {
				b = secret.ReplaceAll(b, nil)
			}
			err = put("proc/"+p, nameless(b))
		}
	}
	for _, top := range []string{"sys/devices", "sys/firmware/acpi/tables", "sys/firmware/efi", "sys/class/dmi/id"} {
		if err != nil {
			break
		}
		start := filepath.Join(root, top)
		if real, e := filepath.EvalSymlinks(start); e == nil {
			start = real // /sys/class/dmi/id leads to /sys/devices/virtual/dmi/id
		}
		err = filepath.WalkDir(start, func(p string, d fs.DirEntry, e error) error {
			name := d2name(d)
			if e != nil || d.IsDir() && (name == "power" && strings.Contains(p, "/devices/") || name == "tracing" || name == "memory") {
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			acpi := top == "sys/firmware/acpi/tables"
			if d.Type()&fs.ModeSymlink != 0 && name == "driver" && !acpi { // which one takes care of it
				if to, e := os.Readlink(p); e == nil {
					return put(strings.TrimPrefix(p, root), []byte(filepath.Base(to)+"\n"))
				}
			}
			if !d.Type().IsRegular() || personal.MatchString(name) || !acpi && !wanted.MatchString(name) {
				return nil
			}
			most := int64(256 << 10)
			switch {
			case acpi: // half a table is of no use
				most = 4 << 20
			case name == "config":
				// Some chips hang when more is read than everybody may read, and the
				// number of this one device comes later as well
				most = 64
			}
			b := read(p, most)
			if len(b) == 0 {
				return nil
			}
			if name == "uevent" {
				b = nameless(secret.ReplaceAll(b, nil))
			}
			if name == "edid" && len(b) >= 128 {
				b = noSerial(b)
			}
			return put(strings.TrimPrefix(p, root), b)
		})
	}
	if err == errFull {
		err = nil
	}
	if e := t.Close(); err == nil {
		err = e
	}
	if e := z.Close(); err == nil {
		err = e
	}
	return err
}

type full struct{}

func (full) Error() string { return "too much" }

var errFull = full{}

func d2name(d fs.DirEntry) string {
	if d == nil {
		return ""
	}
	return d.Name()
}

// noSerial takes the number of this one screen out of what a screen says about
// itself: bytes 12 to 17, and the text blocks that carry it once more.
func noSerial(b []byte) []byte {
	b = append([]byte(nil), b...)
	clear(b[12:18])
	for i := 54; i+18 <= 126; i += 18 {
		if b[i] == 0 && b[i+1] == 0 && b[i+3] == 0xff {
			clear(b[i+5 : i+18])
		}
	}
	var s byte
	for _, c := range b[:127] {
		s += c
	}
	b[127] = -s
	return b
}
