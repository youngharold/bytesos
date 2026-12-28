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

// switchService waits until the service has done it. Services that need this one
// are stopped before it. They start again by themselves when they are needed.
func (windowsComputer) switchService(ctx context.Context, name string, on bool) error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	want, names := svc.Running, []string{name}
	if !on {
		s, err := m.OpenService(name)
		if err != nil {
			return err
		}
		others, err := s.ListDependentServices(svc.Active)
		s.Close()
		if err != nil {
			return err
		}
		want, names = svc.Stopped, append(others, name)
	}
	for _, n := range names {
		s, err := m.OpenService(n)
		if err != nil {
			return err
		}
		err = into(ctx, s, want)
		s.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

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

// atScreen is the token of whoever sits at the screen. That can be somebody else
// than the administrator whose password Windows asked for. It is taken from the
// desktop, which is their program.
func atScreen() (windows.Token, error) {
	all, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(all)
	var own uint32
	if err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &own); err != nil {
		return 0, err
	}
	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(all, &e); err == nil; err = windows.Process32Next(all, &e) {
		var session uint32
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), "explorer.exe") || windows.ProcessIdToSessionId(e.ProcessID, &session) != nil || session != own {
			continue
		}
		p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID)
		if err != nil {
			continue
		}
		var t windows.Token
		err = windows.OpenProcessToken(p, windows.TOKEN_QUERY|windows.TOKEN_IMPERSONATE|windows.TOKEN_DUPLICATE, &t)
		windows.CloseHandle(p)
		if err == nil {
			return t, nil
		}
	}
	return 0, errors.New("nobody is at the screen")
}

func (windowsComputer) person() string {
	t, err := atScreen()
	if err != nil {
		return ""
	}
	defer t.Close()
	u, err := t.GetTokenUser()
	if err != nil {
		return ""
	}
	return u.User.Sid.String()
}

func (w windowsComputer) folder(which string) string {
	base := func(id *windows.KNOWNFOLDERID, more ...string) string {
		t, err := atScreen()
		if err != nil {
			return ""
		}
		defer t.Close()
		p, err := t.KnownFolderPath(id, 0)
		if err != nil {
			return ""
		}
		return filepath.Join(append([]string{p}, more...)...)
	}
	switch which {
	case "temp":
		return base(windows.FOLDERID_LocalAppData, "Temp")
	case "desktop":
		return base(windows.FOLDERID_Desktop)
	case "startup":
		return base(windows.FOLDERID_Startup)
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
		if filepath.IsAbs(p) && filepath.VolumeName(p) != "" {
			return p
		}
		return filepath.Join(win, "System32", "spool", "PRINTERS")
	}
	return ""
}

func (windowsComputer) reach(ctx context.Context) (bool, string) { return reach(ctx, testPage) }
