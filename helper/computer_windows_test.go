package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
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

// This test program is also the program in the box: it starts another one, which
// would write a file after two seconds, and ends itself or waits
func TestRealBox(t *testing.T) {
	switch os.Getenv("BOX") {
	case "wait":
		time.Sleep(time.Minute)
	case "late":
		time.Sleep(2 * time.Second)
		os.WriteFile(os.Getenv("BOX_FILE"), nil, 0o600)
		os.Exit(0)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if do := os.Getenv("BOX"); do != "" {
		c := exec.Command(self, "-test.run", "^TestRealBox$")
		c.Env = append(os.Environ(), "BOX=late")
		c.Stdout = os.Stdout // it even holds the pipe
		if err := c.Start(); err != nil {
			os.Exit(9)
		}
		os.Stdout.WriteString("begun\n")
		if do == "stay" {
			time.Sleep(time.Minute)
		}
		os.Exit(3)
	}
	for do, code := range map[string]uint32{"leave": 3, "stay": 0} {
		file := filepath.Join(t.TempDir(), "late")
		t.Setenv("BOX", do)
		t.Setenv("BOX_FILE", file)
		most := time.Second
		if do == "leave" {
			most = 20 * time.Second
		}
		ctx, cancel := context.WithTimeout(t.Context(), most)
		began := time.Now()
		o, err := together(ctx, t.TempDir(), os.Environ(), self, "-test.run", "^TestRealBox$")
		took := time.Since(began)
		cancel()
		if (do == "stay") != (err != nil) || o.Code != code || !strings.Contains(o.Text, "begun") || took > 10*time.Second {
			t.Error(do, o, err, took)
		}
		time.Sleep(3 * time.Second)
		if _, err := os.Stat(file); err == nil {
			t.Error(do, "what it had started went on")
		}
		t.Log(do, took)
	}
}

// PowerShell itself. Wine only has an empty one.
func TestRealScript(t *testing.T) {
	if windows.NewLazySystemDLL("ntdll.dll").NewProc("wine_get_version").Find() == nil {
		t.Skip("no PowerShell in Wine")
	}
	dir := t.TempDir()
	var c windowsComputer
	for text, want := range map[string]output{
		"Write-Output ('a' + [char]252)\nexit 4": {Text: "a\u00fc", Code: 4},
		"Write-Error 'b'\nWrite-Output 'c'":      {Text: "c", Errors: true},
		"Write-Output ('d' * 300)":               {Text: strings.Repeat("d", 300)},
		"throw 'e'":                              {Text: "e", Code: 1, Errors: true},
		"cmd.exe /c exit 7":                      {Code: 7},
		"Write-Output $env:PSModulePath":         {Text: `\WindowsPowerShell\v1.0\Modules;`},
		"Write-Output $env:LOCALAPPDATA":         {Text: `C:\Somebody\AppData\Local`},
		"Get-Module -ListAvailable | Out-Null; Get-NetAdapter | Out-Null": {},
	} {
		os.WriteFile(filepath.Join(dir, "script.ps1"), []byte(text), 0o600)
		os.WriteFile(filepath.Join(dir, "begin.ps1"), []byte(beginScript), 0o600)
		o, err := c.script(soon(t), dir, `C:\Somebody`)
		if err != nil || o.Code != want.Code || o.Errors != want.Errors || !strings.Contains(o.Text, want.Text) || strings.Contains(o.Text, `Documents\WindowsPowerShell`) {
			t.Errorf("%s: %+v %v", text, o, err)
		}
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
	trap := filepath.Join(dir, "trap")
	err := exec.Command(filepath.Join(windowsComputer{}.folder("windows"), "System32", "cmd.exe"), "/c", "mklink", "/J", trap, outside).Run()
	_, none := os.Stat(filepath.Join(trap, "precious.txt"))
	if t.Log("a junction:", none == nil, err); none != nil {
		os.Symlink(outside, trap)
		_, none = os.Stat(filepath.Join(trap, "precious.txt"))
		t.Log("a link:", none == nil)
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
	// The folder itself is a way to somewhere else
	if s := sweep(t.Context(), trap, time.Now().Add(time.Hour), true); none == nil && s.astray != 1 {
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

// A folder that only administrators can open, whatever the one above it allows
func TestRealPrivate(t *testing.T) {
	var c windowsComputer
	dir, err := c.private(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(dir)
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	// Two may: Windows itself and administrators. Wine calls those by its own number.
	list := sd.String()
	if t.Log(list); strings.Count(list, "(") != 2 || !strings.Contains(list, ";;;SY)") || strings.Contains(list, ";;;BU)") || strings.Contains(list, ";;;WD)") || strings.Contains(list, ";;;AU)") {
		t.Error("others can open it")
	}
	if err := os.WriteFile(filepath.Join(dir, "x"), []byte("x"), 0o600); err != nil {
		t.Error("the helper cannot use it", err)
	}
	os.RemoveAll(dir)
	if _, err := c.private(`nowhere`); err == nil {
		t.Error("a place that is not a full one")
	}
}

// Nothing that a person or a program has put into the environment is left
func TestRealSurroundings(t *testing.T) {
	old := os.Environ()
	defer func() {
		os.Clearenv()
		for _, s := range old {
			k, v, _ := strings.Cut(s, "=")
			os.Setenv(k, v)
		}
	}()
	os.Setenv("SystemRoot", `C:\Users\bad`)
	os.Setenv("COR_PROFILER", `C:\Users\bad\x.dll`)
	if err := surroundings(); err != nil {
		t.Fatal(err)
	}
	win := windowsComputer{}.folder("windows")
	for k, want := range map[string]string{"SystemRoot": win, "windir": win, "COR_PROFILER": ""} {
		if got := os.Getenv(k); got != want {
			t.Error(k, got)
		}
	}
	for _, s := range os.Environ() {
		if t.Log(s); strings.Contains(s, `\bad`) {
			t.Error(s)
		}
	}
	if _, err := (windowsComputer{}).ask(soon(t), cimv2, "SELECT Caption FROM Win32_OperatingSystem"); err != nil {
		t.Error("WMI does not work any more", err)
	}
	if o, err := (windowsComputer{}).run(soon(t), nil, "ipconfig"); err != nil || o.Text == "" {
		t.Error("programs do not start any more", err)
	}
	windowsComputer{}.awake()()
}

// The two ways to find out who sits at the screen say the same
func TestRealPerson(t *testing.T) {
	var c windowsComputer
	var own uint32
	windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own)
	a, b := c.person(), signedIn(own)
	t.Log("same:", a == b, "both:", a != "" && b != "", "home:", c.home() != "")
	if a != "" && b != "" && a != b {
		t.Error("two different people")
	}
	for p, want := range map[string]bool{`\\server\x`: false, `x`: false, `C:x`: false, `C:\x`: true, ``: false} {
		if local(p) != want {
			t.Error(p)
		}
	}
}

// Signing out: a program with other windows gets no other word of it
func TestRealSignOut(t *testing.T) {
	told := make(chan bool, 2)
	w := signOut(func() { told <- true })
	if w == 0 {
		t.Fatal("no window")
	}
	send := user32.NewProc("SendMessageW")
	if r, _, _ := send.Call(w, askEndSession, 0, 0); r != 1 {
		t.Error("it stands in the way of the end", r)
	}
	send.Call(w, endSession, 0, 0) // somebody has thought better of it
	if len(told) != 0 {
		t.Error("too early")
	}
	send.Call(w, endSession, 1, 0)
	if len(told) != 1 {
		t.Error("the helper does not hear that Windows ends")
	}
}

func TestRealStraight(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "file"), nil, 0o600)
	for p, want := range map[string]bool{dir: true, dir + `\`: true, filepath.Join(dir, "file"): false, filepath.Join(dir, "none"): false, `\\server\x\y`: false, `x`: false, ``: false} {
		if straight(p) != want {
			t.Error(p)
		}
	}
}
