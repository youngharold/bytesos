// SPDX-License-Identifier: GPL-2.0-only

package door

import (
	"runtime"
	"syscall"
	"unsafe"
)

// WaitForChance returns when the kernel has collected enough chance for keys.
// Right after a start that can take a while. Whoever makes a key before must not
// just ask crypto/rand: Go calls the kernel there without telling its own
// scheduler, so while the kernel waits, the next garbage collection stops the
// whole program. And the signals with which Go tries to stop that one thread
// interrupt the kernel, which begins to collect from the start each time. Then
// neither ever ends. This call tells the scheduler.
func WaitForChance() {
	number := map[string]uintptr{"amd64": 318, "arm64": 278, "arm": 384, "386": 355}[runtime.GOARCH]
	if number == 0 {
		return
	}
	var b [1]byte
	for {
		if _, _, e := syscall.Syscall(number, uintptr(unsafe.Pointer(&b)), 1, 0); e != syscall.EINTR {
			return
		}
	}
}
