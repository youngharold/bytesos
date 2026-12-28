//go:build !linux

package phone

import (
	"errors"
	"syscall"
)

// The phone runs Linux. Elsewhere nothing listens rather than too much.
func only(string) func(_, _ string, _ syscall.RawConn) error {
	return func(_, _ string, _ syscall.RawConn) error { return errors.New("only the phone can do this") }
}
