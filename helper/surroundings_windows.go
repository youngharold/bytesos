package main

import (
	"crypto/rand"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// surroundings throws away the environment that the helper was started with.
// Every program of the person at the screen can write into it, and with it say
// where Windows looks for parts of itself. The helper has more rights than those
// programs, so it takes only what the computer itself says.
func surroundings() error {
	if err := windows.SetDefaultDllDirectories(windows.LOAD_LIBRARY_SEARCH_SYSTEM32); err != nil {
		return err
	}
	win, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return err
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	sure := func() {
		for k, v := range map[string]string{"SystemRoot": win, "windir": win, "SystemDrive": filepath.VolumeName(win),
			"PATH": system + ";" + win, "ComSpec": filepath.Join(system, "cmd.exe")} {
			os.Setenv(k, v)
		}
	}
	os.Clearenv()
	sure()
	all, _ := windows.Token(0).Environ(false) // of the computer, not of a person
	for _, s := range all {
		if k, v, ok := strings.Cut(s, "="); ok && k != "" {
			os.Setenv(k, v)
		}
	}
	sure()
	return nil
}

// private makes a new folder that only administrators and Windows itself can
// open or change. A folder that Go makes would take over the rights of the one
// above it, and that one may be open to everybody.
func (windowsComputer) private(in string) (string, error) {
	if !filepath.IsAbs(in) {
		return "", errors.New("there is no place for it")
	}
	sd, err := windows.SecurityDescriptorFromString("O:BAG:BAD:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	dir := filepath.Join(in, keptName+strings.ToLower(rand.Text()[:16]))
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	return dir, windows.CreateDirectory(p, &sa) // fails if it is there already
}

var executionState = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// awake keeps the computer from falling asleep until rest is called. Its screen
// may go dark.
func (windowsComputer) awake() (rest func()) {
	const continuous, system = 0x80000000, 1
	done, gone := make(chan bool), make(chan bool)
	go func() {
		runtime.LockOSThread() // Windows remembers it for this thread
		defer runtime.UnlockOSThread()
		executionState.Call(continuous | system)
		<-done
		executionState.Call(continuous)
		close(gone)
	}()
	return func() { close(done); <-gone }
}
