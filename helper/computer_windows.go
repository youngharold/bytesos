package main

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// windowsComputer is the computer this program runs on
type windowsComputer struct{}

// programs are all that the helper can start, each with its full place, so that
// nothing with the same name somewhere else can take over
func program(name string) string {
	if name == "MpCmdRun" {
		p, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
		if err != nil {
			return ""
		}
		return filepath.Join(p, "Windows Defender", "MpCmdRun.exe")
	}
	switch name {
	case "dism", "sfc", "wevtutil", "ipconfig", "powercfg":
		s, err := windows.GetSystemDirectory()
		if err != nil {
			return ""
		}
		return filepath.Join(s, name+".exe")
	}
	return ""
}

const mostOutput = 8 << 20

type listener struct {
	sync.Mutex
	b     []byte
	heard func(string)
}

func (l *listener) Write(b []byte) (int, error) {
	l.Lock()
	defer l.Unlock()
	if len(l.b) < mostOutput {
		l.b = append(l.b, b[:min(len(b), mostOutput-len(l.b))]...)
	}
	if l.heard != nil {
		l.heard(decode(l.b[max(0, len(l.b)-400)&^1:]))
	}
	return len(b), nil
}

func (windowsComputer) run(ctx context.Context, heard func(string), name string, arg ...string) (output, error) {
	file := program(name)
	if file == "" {
		return output{}, errors.New("no such program")
	}
	c := exec.CommandContext(ctx, file, arg...)
	l := &listener{heard: heard}
	c.Stdout, c.Stderr = l, l
	c.Dir = filepath.Dir(file) // not the phone's drive, which can be pulled out
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	c.WaitDelay = 5 * time.Second
	err := c.Run()
	o := output{Text: decode(l.b)}
	var e *exec.ExitError
	if errors.As(err, &e) && ctx.Err() == nil {
		o.Code, err = uint32(e.ExitCode()), nil
	}
	return o, err
}

// place splits "HKLM\..." into the part that Windows knows and the rest
func place(key string) (registry.Key, string, error) {
	root, rest, _ := strings.Cut(key, `\`)
	switch {
	case rest == "" || strings.HasPrefix(rest, `\`): // nobody is at the screen
	case root == "HKLM":
		return registry.LOCAL_MACHINE, rest, nil
	case root == "HKU":
		return registry.USERS, rest, nil
	}
	return 0, "", fmt.Errorf("no such place: %s", root)
}

func (windowsComputer) values(key string) map[string]value {
	root, rest, err := place(key)
	if err != nil {
		return nil
	}
	k, err := registry.OpenKey(root, rest, registry.QUERY_VALUE)
	if err != nil {
		return nil
	}
	defer k.Close()
	names, _ := k.ReadValueNames(1000)
	all := map[string]value{}
	for _, n := range names {
		b := make([]byte, 16<<10)
		if size, kind, err := k.GetValue(n, b); err == nil {
			all[n] = value{kind, b[:size]}
		}
	}
	return all
}

func (windowsComputer) set(key, name string, v value) error {
	root, rest, err := place(key)
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(root, rest, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	switch v.Kind {
	case 3:
		return k.SetBinaryValue(name, v.Data)
	case 4:
		return k.SetDWordValue(name, uint32(v.number()))
	}
	return errors.New("only bytes and numbers are ever written")
}

func (windowsComputer) unset(key, name string) error {
	root, rest, err := place(key)
	if err != nil {
		return err
	}
	k, err := registry.OpenKey(root, rest, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.DeleteValue(name)
}

func (windowsComputer) service(name string) string {
	m, err := mgr.Connect()
	if err != nil {
		return ""
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return ""
	}
	defer s.Close()
	q, err := s.Query()
	if err != nil {
		return ""
	}
	switch q.State {
	case svc.Running:
		return "running"
	case svc.Stopped:
		return "stopped"
	}
	return "moving"
}

func open(name string, do func(*mgr.Service) error) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(name)
	if err != nil {
		return err
	}
	defer s.Close()
	return do(s)
}

// Services that need another one do not start again by themselves with it, so
// whoever stops it has to know them.
func (windowsComputer) needing(name string) (all []string, err error) {
	err = open(name, func(s *mgr.Service) (err error) {
		all, err = s.ListDependentServices(svc.Active)
		return
	})
	return
}

func (windowsComputer) stop(ctx context.Context, name string) error {
	return open(name, func(s *mgr.Service) error { return into(ctx, s, svc.Stopped) })
}

func (windowsComputer) start(ctx context.Context, name string) error {
	return open(name, func(s *mgr.Service) error { return into(ctx, s, svc.Running) })
}

// into waits until the service has come so far
func into(ctx context.Context, s *mgr.Service, want svc.State) error {
	asked := false
	for range 120 { // half a minute
		q, err := s.Query()
		if err != nil {
			return err
		}
		if q.State == want {
			return nil
		}
		if !asked && (q.State == svc.Running || q.State == svc.Stopped) {
			if asked = true; want == svc.Running {
				err = s.Start()
			} else {
				_, err = s.Control(svc.Stop)
			}
			if err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
	return errors.New("it does not answer")
}

// person is whoever sits at the screen. That can be somebody else than the
// administrator whose password Windows asked for. The desktop is their program.
// Windows may refuse to show whose program it is; then the name helps with which
// they have signed in.
func (windowsComputer) person() string {
	var own uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own) != nil {
		return ""
	}
	all, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(all)
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(all, &e); err == nil; err = windows.Process32Next(all, &e) {
		var session uint32
		if strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), "explorer.exe") && windows.ProcessIdToSessionId(e.ProcessID, &session) == nil && session == own {
			if s := ownerOf(e.ProcessID); s != "" {
				return s
			}
		}
	}
	return signedIn(own)
}

func ownerOf(process uint32) string {
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, process)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(p)
	var t windows.Token
	if windows.OpenProcessToken(p, windows.TOKEN_QUERY, &t) != nil {
		return ""
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return ""
	}
	return u.User.Sid.String()
}

var sessionInformation = windows.NewLazySystemDLL("wtsapi32.dll").NewProc("WTSQuerySessionInformationW")

func signedIn(session uint32) string {
	ask := func(what uintptr) string {
		var b *uint16
		var n uint32
		if ok, _, _ := sessionInformation.Call(0, uintptr(session), what, uintptr(unsafe.Pointer(&b)), uintptr(unsafe.Pointer(&n))); ok == 0 || b == nil {
			return ""
		}
		defer windows.WTSFreeMemory(uintptr(unsafe.Pointer(b)))
		return windows.UTF16PtrToString(b)
	}
	const userName, domainName = 5, 7
	name := ask(userName)
	if name == "" {
		return ""
	}
	if d := ask(domainName); d != "" {
		name = d + `\` + name
	}
	sid, _, _, err := windows.LookupSID("", name)
	if err != nil {
		return ""
	}
	return sid.String()
}

// local says whether p is on a drive of this computer. The helper never goes to
// a place on the network: it would sign in there as an administrator.
func local(p string) bool {
	v := filepath.VolumeName(p)
	if len(v) != 2 || !filepath.IsAbs(p) {
		return false
	}
	root, err := windows.UTF16PtrFromString(v + `\`)
	return err == nil && windows.GetDriveType(root) == windows.DRIVE_FIXED
}

// home is the folder of the person at the screen. Only administrators can change
// where it is, so the folders in it that matter are found from here.
func (w windowsComputer) home() string {
	who := w.person()
	if who == "" {
		return ""
	}
	p, err := registry.ExpandString(w.values(`HKLM\SOFTWARE\Microsoft\Windows NT\CurrentVersion\ProfileList\` + who)["ProfileImagePath"].text())
	if err != nil || !local(p) {
		return ""
	}
	return p
}

// shown is a folder that a person can move, like the desktop into a cloud
func (w windowsComputer) shown(name, usual string) string {
	home := w.home()
	if home == "" {
		return ""
	}
	p := w.values(`HKU\` + w.person() + `\Software\Microsoft\Windows\CurrentVersion\Explorer\User Shell Folders`)[name].text()
	const mark = "%USERPROFILE%"
	switch {
	case p == "":
		p = filepath.Join(home, usual)
	case len(p) > len(mark) && strings.EqualFold(p[:len(mark)], mark):
		p = filepath.Join(home, p[len(mark):])
	}
	if strings.Contains(p, "%") || !local(p) || !straight(p) {
		return ""
	}
	return p
}

func (w windowsComputer) folder(which string) string {
	switch which {
	case "temp":
		if home := w.home(); home != "" {
			return filepath.Join(home, `AppData\Local\Temp`)
		}
		return ""
	case "desktop":
		return w.shown("Desktop", "Desktop")
	case "startup":
		return w.shown("Startup", `AppData\Roaming\Microsoft\Windows\Start Menu\Programs\Startup`)
	case "startup for all":
		p, _ := windows.KnownFolderPath(windows.FOLDERID_CommonStartup, 0)
		return p
	}
	win, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return ""
	}
	switch which {
	case "windows":
		return win
	case "windows temp":
		return filepath.Join(win, "Temp")
	case "print jobs":
		p := w.values(`HKLM\SYSTEM\CurrentControlSet\Control\Print\Printers`)["DefaultSpoolDirectory"].text()
		if local(p) {
			return p
		}
		return filepath.Join(win, "System32", "spool", "PRINTERS")
	}
	return ""
}

func (windowsComputer) reach(ctx context.Context) (bool, string) { return reach(ctx, testPage) }
