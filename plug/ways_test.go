package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"bytesos/cable"
)

// A computer that starts only in a careful way has to start from its disk like that too
func TestSetWay(t *testing.T) {
	plain, err := os.ReadFile(os.Getenv("PLUG_IMAGE"))
	if err != nil {
		t.Skip("needs PLUG_IMAGE")
	}
	for _, want := range []cable.Way{{Number: 1}, {Number: 2}, {Number: 3, Without: []string{"e1000e"}}} {
		b := bytes.Clone(plain)
		if err := setWay(b, cable.Way{Number: 3, Without: []string{"ahci"}}); err != nil { // of the computer that it came from
			t.Fatal(err)
		}
		if err := forDisk(b); err != nil {
			t.Fatal(err)
		}
		if err := setWay(b, want); err != nil {
			t.Fatal(err)
		}
		if _, is, err := cable.WayAt(bytes.NewReader(b)); err != nil || !is.Is(want) {
			t.Errorf("%v became %v, %v", want, is, err)
		}
	}
	// One without that file starts always the same way, and may not be put on a computer that needs another
	old := bytes.Replace(bytes.Clone(plain), []byte("WAY     CFG"), []byte("WOY     CFG"), 1)
	if err := setWay(old, cable.Way{Number: 1}); err != nil {
		t.Error(err)
	}
	if err := setWay(old, cable.Way{Number: 2}); err == nil {
		t.Error("it said nothing")
	}
}

// The next system in the memory starts the same way
func TestNextLineKeepsTheWay(t *testing.T) {
	is := nextLine("quiet plug.build=1 plug.way=3 acpi=off nosmp plug.without=ahci,e1000e plug.carried", "1", "")
	if w := cable.WayOf(is); !w.Is(cable.Way{Number: 3, Without: []string{"ahci", "e1000e"}}) || !strings.Contains(is, " acpi=off nosmp ") {
		t.Error(is)
	}
}

// The phone is a drive, a keyboard and a network card at once, and its drive has to be found all the same
func TestDrivesFindsTheWholePlug(t *testing.T) {
	sys := t.TempDir()
	put := func(name, what string) {
		f := filepath.Join(sys, "bus/usb/devices/1-1", name)
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte(what+"\n"), 0o644)
	}
	put("idVendor", "1d6b")
	put("idProduct", "0104")
	put("manufacturer", "BytesOS")
	put("bNumInterfaces", " 4")
	put("busnum", "1")
	put("devnum", "7")
	for i, class := range []string{"08", "03", "02", "0a"} {
		n := string(rune('0' + i))
		put("1-1:1."+n+"/bInterfaceClass", class)
		put("1-1:1."+n+"/bInterfaceNumber", "0"+n)
		for _, e := range []string{"81", "02"} {
			put("1-1:1."+n+"/ep_"+e+"/bEndpointAddress", e)
			put("1-1:1."+n+"/ep_"+e+"/type", "Bulk")
		}
	}
	all := drives(sys, "1d6b:0104", "BytesOS")
	if len(all) != 1 || all[0].number != 0 || all[0].in != 0x81 || all[0].out != 2 || !strings.HasSuffix(all[0].file, "/001/007") {
		t.Errorf("%+v", all)
	}
	if only := onlyDrives(sys, "1d6b:0104", "BytesOS"); len(only) != 0 { // or it would be ejected
		t.Errorf("%+v", only)
	}
}

func TestStartedBySaysHow(t *testing.T) {
	for want, r := range map[string]Report{
		"BIOS": {Start: "BIOS"},
		"BIOS, in a careful way, without ahci: it stands still there": {Start: "BIOS", Way: 2, Without: []string{"ahci"}},
		"UEFI, with as little as possible":                            {Start: "UEFI", Way: 3},
	} {
		if got := rows(r)[1][1]; got != want {
			t.Errorf("%q, not %q", got, want)
		}
	}
}

// Only the first driver that hangs is to blame, and only after its whole minute
func TestWithout(t *testing.T) {
	at := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	first, second := stuck{"ahci", at}, stuck{"e1000e", at.Add(longest)}
	way := cable.Way{Number: 2, Without: []string{"psmouse"}}
	for _, one := range []struct {
		all  []stuck
		ago  time.Duration
		want []string
	}{
		{nil, time.Hour, []string{"psmouse"}},
		{[]stuck{first}, longest, []string{"psmouse", "ahci"}},
		{[]stuck{first, second}, longest + shorter, []string{"psmouse", "ahci"}},
		{[]stuck{second}, longest + shorter, []string{"psmouse"}}, // the first one came back late, and this one had to wait for it
		{[]stuck{second}, 2 * longest, []string{"psmouse", "e1000e"}},
	} {
		if got := without(way, one.all, at.Add(one.ago)); !got.Is(cable.Way{Number: 2, Without: one.want}) {
			t.Error(one.all, "after", one.ago, "gives", got)
		}
	}
}
