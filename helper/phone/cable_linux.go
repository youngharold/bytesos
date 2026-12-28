package phone

import "syscall"

// only ties a listener to one card: Linux then gives it nothing that comes in
// through another one, whatever address it is for
func only(card string) func(_, _ string, c syscall.RawConn) error {
	return func(_, _ string, c syscall.RawConn) (err error) {
		if e := c.Control(func(fd uintptr) {
			err = syscall.SetsockoptString(int(fd), syscall.SOL_SOCKET, syscall.SO_BINDTODEVICE, card)
		}); e != nil {
			return e
		}
		return
	}
}
