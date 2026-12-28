package main

import (
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32          = windows.NewLazySystemDLL("user32.dll")
	registerClass   = user32.NewProc("RegisterClassExW")
	createWindow    = user32.NewProc("CreateWindowExW")
	destroyWindow   = user32.NewProc("DestroyWindow")
	defaultWindow   = user32.NewProc("DefWindowProcW")
	getMessage      = user32.NewProc("GetMessageW")
	dispatchMessage = user32.NewProc("DispatchMessageW")
)

type windowClass struct {
	size, style                        uint32
	proc                               uintptr
	classExtra, windowExtra            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	smallIcon                          uintptr
}

type message struct {
	window        uintptr
	what          uint32
	first, second uintptr
	time          uint32
	x, y          int32
	private       uint32
}

const (
	askEndSession = 0x11 // WM_QUERYENDSESSION: may the session end?
	endSession    = 0x16 // WM_ENDSESSION: it ends now, or not after all
)

var onSignOut struct {
	sync.Once
	proc uintptr
	do   func()
}

// signOut calls do when somebody signs out or switches the computer off. Windows
// tells a program with a black window about that only if it has nothing to do with
// other windows, and parts of Windows that the helper uses have. So it gets one
// that nobody sees. Programs with fewer rights cannot send it anything. It gives
// back the window, 0 if there is none.
func signOut(do func()) uintptr {
	made := make(chan uintptr)
	go func() {
		runtime.LockOSThread() // a window belongs to the thread that has made it
		defer runtime.UnlockOSThread()
		name, _ := windows.UTF16PtrFromString("BytesOS helper end of session")
		onSignOut.Do(func() {
			onSignOut.do = do
			onSignOut.proc = syscall.NewCallback(func(window, what, first, second uintptr) uintptr {
				switch uint32(what) {
				case askEndSession:
					return 1
				case endSession:
					if first != 0 {
						onSignOut.do()
					}
					return 0
				}
				r, _, _ := defaultWindow.Call(window, what, first, second)
				return r
			})
			c := windowClass{proc: onSignOut.proc, name: name}
			c.size = uint32(unsafe.Sizeof(c))
			registerClass.Call(uintptr(unsafe.Pointer(&c)))
		})
		w, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(name)), 0, 0, 0, 0, 0, 0, 0, 0, 0)
		if made <- w; w == 0 {
			return
		}
		defer destroyWindow.Call(w)
		for {
			var m message
			if r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
				return
			}
			dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
		}
	}()
	return <-made
}
