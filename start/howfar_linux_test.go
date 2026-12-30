package main

import (
	"io"
	"os"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"bytesos/cable"
)

// The other end of the cable, for tools/virtual.sh of Second Shift: COMPUTER is the drive that a
// kernel sees there. This reads it as the start programs do, stands still, starts again, and then
// gives the signs of BytesOS. What it reads comes over the pretended cable each time. It is a new
// computer, so it never reads the start program for old ones
func TestComputerForReal(t *testing.T) {
	name := os.Getenv("COMPUTER")
	if name == "" {
		t.Skip("no COMPUTER")
	}
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_DIRECT, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	// Straight from the drive, and not from what this kernel remembers of it
	whole := make([]byte, 128<<10)
	room := whole[4096-int(uintptr(unsafe.Pointer(&whole[0]))%4096):][:64<<10]
	read := func(from, to int64) (b []byte) {
		for at := from &^ 511; at < to; at += int64(len(room)) {
			n, err := f.ReadAt(room[:min(int64(len(room)), (to-at+511)&^511)], at)
			if err != nil && err != io.EOF {
				t.Fatal(at, err)
			}
			b = append(b, room[:n]...)
		}
		return b[from&511:][:to-from]
	}
	disk := io.NewSectionReader(fromDrive(func(b []byte, at int64) (int, error) { return copy(b, read(at, at+int64(len(b)))), nil }), 0, 1<<30)
	drivers, err := cable.Drivers(disk)
	if err != nil || len(drivers) < 100 {
		t.Fatal(len(drivers), err)
	}
	starts := func() (w cable.Way) {
		read(0, 512) // the computer itself looks what this is
		read(1<<20, 1<<20+512)
		time.Sleep(2500 * time.Millisecond)
		for _, file := range []string{"EFI/BOOT/BOOTX64.EFI", "EFI/BOOT/grubx64.efi", "EFI/debian/grub.cfg", "way.cfg", "plug/kernel", "plug/system"} {
			if file == "way.cfg" {
				if _, w, err = cable.WayAt(disk); err != nil {
					t.Fatal(err)
				}
			}
			all, err := cable.Where(disk, file)
			if err != nil {
				t.Fatal(file, err)
			}
			for _, a := range all {
				read(a.From, a.To)
			}
		}
		return w
	}
	say := func(sign int) {
		at := int64(cable.SignsAt + sign*cable.SignStep)
		read(at, at+512)
		time.Sleep(1500 * time.Millisecond)
	}

	time.Sleep(6 * time.Second) // the phone looks for quiet first
	if w := starts(); !w.Is(cable.Way{Number: 1}) {
		t.Error("the first start goes the way", w)
	}
	time.Sleep(waySilent + 6*time.Second) // it says nothing
	if w := starts(); !w.Is(cable.Way{Number: 2}) {
		t.Error("it stood still, and the next start goes the way", w)
	}
	time.Sleep(3 * time.Second)
	say(cable.SignRuns)
	for n := range 3 {
		say(cable.SignBegins(n))
		say(cable.SignDone(n))
	}
	say(cable.SignBegins(5)) // and there it stands still
	time.Sleep(wayStill + 6*time.Second)
	if w := starts(); !w.Is(cable.Way{Number: 2, Without: []string{drivers[5]}}) {
		t.Errorf("it stood still at %s, and the next start goes the way %v", drivers[5], w)
	}
	time.Sleep(3 * time.Second)
	say(cable.SignRuns)
	say(cable.SignAwake)
	say(cable.SignSeen)
	time.Sleep(5 * time.Second)
}

type fromDrive func([]byte, int64) (int, error)

func (r fromDrive) ReadAt(b []byte, at int64) (int, error) { return r(b, at) }
