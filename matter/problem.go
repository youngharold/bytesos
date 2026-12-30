// SPDX-License-Identifier: GPL-2.0-only

package matter

import "errors"

// The errors a person sees. Each is one plain sentence; Reason shows the
// technical part below it.
var (
	ErrCode      = errors.New("This code is not right.")
	ErrNotFound  = errors.New("No device with this code answers. Open the sharing page of its app once more.")
	ErrNoAnswer  = errors.New("The device does not answer. Check that it has power and is in the same network.")
	ErrBusy      = errors.New("The device is busy with another app. Try again in a few minutes.")
	ErrFull      = errors.New("The device is already shared with as many apps as it can hold. Remove one of them first.")
	ErrTwice     = errors.New("The device already belongs to this controller.")
	ErrForgotten = errors.New("The device no longer knows this controller. Share it once more from its app.")
	ErrTrust     = errors.New("The device could not prove who it is.")
	ErrRefused   = errors.New("The device did not do it.")
	ErrStrange   = errors.New("The device gave an answer that makes no sense.")
	ErrNetwork   = errors.New("This computer cannot use the network.")
	ErrStopped   = errors.New("This took too long or was stopped.")
	ErrKeys      = errors.New("The stored keys of this controller are damaged.")
)

type problem struct{ plain, reason error }

func (p *problem) Error() string   { return p.plain.Error() }
func (p *problem) Unwrap() []error { return []error{p.plain, p.reason} }

// because puts a plain sentence over a technical reason. An error that already
// has its sentence keeps it: the innermost one knows best.
func because(plain, reason error) error {
	var p *problem
	if errors.As(reason, &p) {
		return reason
	}
	return &problem{plain, reason}
}

// Reason returns an error with its technical part, for a log. It holds no keys
// and no codes.
func Reason(err error) string {
	var p *problem
	if errors.As(err, &p) {
		return p.plain.Error() + " (" + p.reason.Error() + ")"
	}
	if err == nil {
		return ""
	}
	return err.Error()
}
