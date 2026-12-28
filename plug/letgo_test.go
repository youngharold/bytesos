package main

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"
)

func TestLetGo(t *testing.T) {
	sys := t.TempDir()
	device := func(name, class string) string {
		d := filepath.Join(sys, "bus/pci/devices", name)
		b := filepath.Join(sys, "bus/pci/drivers", "for-"+name)
		os.MkdirAll(d, 0o755)
		os.MkdirAll(b, 0o755)
		os.WriteFile(filepath.Join(d, "class"), []byte("0x"+class+"\n"), 0o644)
		os.WriteFile(filepath.Join(b, "unbind"), nil, 0o644)
		os.Symlink(b, filepath.Join(d, "driver"))
		return filepath.Join(b, "unbind")
	}
	says := func(f string) string { b, _ := os.ReadFile(f); return string(b) }
	usb, lan := device("0000:00:14.0", "0c0330"), device("0000:02:00.0", "020000")
	screen, disks := device("0000:00:02.0", "030000"), device("0000:00:1f.2", "010601")
	odd := device("0000:00:0f.0", "068000") // a network card that calls itself a bridge
	os.MkdirAll(filepath.Join(sys, "bus/pci/devices/0000:00:0f.0/net/eth1"), 0o755)
	os.MkdirAll(filepath.Join(sys, "bus/pci/devices/0000:00:05.0"), 0o755) // nobody drives this one
	if left := letGo(sys, time.Second); len(left) != 0 {
		t.Fatal(left)
	}
	if says(usb) != "0000:00:14.0" || says(lan) != "0000:02:00.0" || says(odd) != "0000:00:0f.0" || says(screen) != "" || says(disks) != "" {
		t.Fatal(says(usb), says(lan), says(odd), says(screen), says(disks))
	}
	// One that never answers must not stop the others, nor the new system
	stuck := device("0000:03:00.0", "028000")
	os.Remove(stuck)
	if err := syscall.Mkfifo(stuck, 0o600); err != nil {
		t.Skip(err)
	}
	begin := time.Now()
	if left := letGo(sys, 200*time.Millisecond); !slices.Equal(left, []string{"0000:03:00.0"}) || time.Since(begin) > 3*time.Second {
		t.Fatal(left, time.Since(begin))
	}
}
