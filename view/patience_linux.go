// SPDX-License-Identifier: GPL-2.0-only
package view

import "syscall"

const userTimeout = 18 // TCP_USER_TIMEOUT, RFC 5482

// Impatient ends a connection when what was sent there finds nobody for so long. While something
// is on its way the kernel asks no "are you there", and it would go on trying for a quarter of an hour.
func Impatient(_, _ string, c syscall.RawConn) error {
	return c.Control(func(fd uintptr) {
		syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, userTimeout, 40_000) // without it, it only takes longer
	})
}
