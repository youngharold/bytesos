package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// These ask a real Windows, or Wine, and change nothing that was there before.
// They run on such a computer only:
//
//	GOOS=windows go test -c -o helper-test.exe . && helper-test.exe -test.v -test.run Real

func soon(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestRealWMI(t *testing.T) {
	var c windowsComputer
	r, err := c.ask(soon(t), cimv2, "SELECT Caption, BuildNumber, LastBootUpTime, TotalVisibleMemorySize FROM Win32_OperatingSystem")
	if err != nil || len(r) != 1 {
		t.Fatal(r, err)
	}
	t.Log(r)
	if r[0].text("Caption") == "" || r[0].number("BuildNumber") < 9000 || r[0].time("LastBootUpTime").IsZero() || r[0].number("TotalVisibleMemorySize") < 1000 {
		t.Error("not understood")
	}
	r, err = c.ask(soon(t), cimv2, "SELECT DeviceID, Size, FreeSpace FROM Win32_LogicalDisk WHERE DriveType = 3")
	if t.Log(r, err); err != nil || len(r) == 0 || r[0].number("Size") <= 0 {
		t.Error("no drives")
	}
	r, err = c.ask(soon(t), cimv2, "SELECT Index, Description, MACAddress, IPAddress, DefaultIPGateway FROM Win32_NetworkAdapterConfiguration")
	if t.Log(len(r), err); err != nil {
		t.Error("no network cards")
	}
	lists := 0
	for _, x := range r {
		lists += len(x.list("IPAddress"))
	}
	t.Log(lists, "addresses in lists")
	if r, err := c.ask(soon(t), cimv2, "SELECT Nothing FROM Win32_DoesNotExist"); err == nil && len(r) > 0 { // Wine finds nothing and does not complain
		t.Error("a class that does not exist")
	}
	if _, err := c.ask(soon(t), `root\nowhere`, "SELECT * FROM X"); err == nil {
		t.Error("a place that does not exist")
	}
}

// Asked many times, nothing breaks and nothing piles up
func TestRealWMIOften(t *testing.T) {
	var c windowsComputer
	n, _ := strconv.Atoi(os.Getenv("OFTEN"))
	for i := range max(n, 60) {
		if _, err := c.ask(soon(t), cimv2, "SELECT Name, NumberOfCores FROM Win32_Processor"); err != nil {
			t.Fatal(i, err)
		}
	}
}

func TestRealRegistry(t *testing.T) {
	var c windowsComputer
	v := c.values(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion`)
	if t.Log(v["CurrentBuild"].text(), v["ProductName"].text()); v["CurrentBuild"].text() == "" {
		t.Error("nothing read")
	}
	if c.values(`HKLM\SOFTWARE\BytesOS not there`) != nil || c.values(`HKU\\x`) != nil || c.values(`C:\x`) != nil {
		t.Error("something where nothing is")
	}
	key := `HKLM\SOFTWARE\BytesOS helper test`
	for _, want := range []value{switched(false, time.Now()), number(5)} {
		if err := c.set(key, "x", want); err != nil {
			t.Fatal(err)
		}
		if got := c.values(key)["x"]; got.Kind != want.Kind || string(got.Data) != string(want.Data) {
			t.Error(got, want)
		}
	}
	if c.set(key, "x", text("words")) == nil {
		t.Error("it writes words")
	}
	if err := c.unset(key, "x"); err != nil || len(c.values(key)) != 0 {
		t.Error("not gone", err)
	}
	if err := deleteTestKey(); err != nil {
		t.Error(err)
	}
}

func TestRealFolders(t *testing.T) {
	var c windowsComputer
	t.Log("somebody at the screen:", c.person() != "")
	for _, f := range []string{"windows", "windows temp", "print jobs", "startup for all", "temp", "desktop", "startup"} {
		p := c.folder(f)
		if t.Log(f, "=", p != ""); p != "" && !filepath.IsAbs(p) {
			t.Error(p)
		}
	}
	if c.folder("anything else") != "" {
		t.Error("a folder that is not on the list")
	}
}

func TestRealPrograms(t *testing.T) {
	var c windowsComputer
	for _, p := range []string{"dism", "sfc", "wevtutil", "ipconfig", "powercfg", "MpCmdRun"} {
		file := program(p)
		_, err := os.Stat(file)
		if t.Log(p, file, err == nil); !filepath.IsAbs(file) {
			t.Error("not a full place")
		}
	}
	if program("cmd") != "" || program(`..\x`) != "" {
		t.Error("a program that is not on the list")
	}
	if _, err := c.run(soon(t), nil, "cmd", "/c", "dir"); err == nil {
		t.Error("a program that is not on the list was started")
	}
	o, err := c.run(soon(t), nil, "ipconfig")
	if t.Log(len(o.Text), o.Code, err); err != nil {
		t.Error(err)
	}
}

func TestRealService(t *testing.T) {
	var c windowsComputer
	if s := c.service("Spooler"); s != "running" && s != "stopped" && s != "" {
		t.Error(s)
	}
	if c.service("BytesOS not there") != "" {
		t.Error("a service that is not there")
	}
}

// A way to somewhere else, laid as a junction like a bad program would
func TestRealSweep(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	old := time.Now().Add(-30 * 24 * time.Hour)
	for _, f := range []string{filepath.Join(dir, "a.tmp"), filepath.Join(outside, "precious.txt")} {
		os.WriteFile(f, []byte("x"), 0o644)
		os.Chtimes(f, old, old)
	}
	err := os.Symlink(outside, filepath.Join(dir, "trap"))
	if _, none := os.Lstat(filepath.Join(dir, "trap")); none != nil {
		t.Log("no link here:", err) // Wine says that it has made one
	}
	// Both files were made just now, whatever their other date says. Wine does not know when.
	if i, _ := os.Lstat(filepath.Join(dir, "a.tmp")); born(i).Equal(i.ModTime()) {
		t.Log("no dates of birth here")
	} else if s := sweep(t.Context(), dir, time.Now().Add(-tempAge), true); s.files != 0 {
		t.Error("a file with an old date that was made now", s)
	}
	if s := sweep(t.Context(), dir, time.Now().Add(time.Hour), true); s.files != 1 {
		t.Error(s)
	}
	if _, err := os.Stat(filepath.Join(outside, "precious.txt")); err != nil {
		t.Error("it went out of the folder")
	}
	// The folder itself is a way to somewhere else, or one above it
	if s := sweep(t.Context(), filepath.Join(dir, "trap"), time.Now().Add(time.Hour), true); s.files != 0 {
		t.Error("it followed a folder that is a link", s)
	}
}

// Everything in the list of looks ends in time and has something to say
func TestRealLooks(t *testing.T) {
	var b strings.Builder
	h := newHelper(windowsComputer{}, func(string) {})
	if err := lookAtAll(h, &b); err != nil || len(h.found) < 12 {
		t.Error(len(h.found), err)
	}
}
