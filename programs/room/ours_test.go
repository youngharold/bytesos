// SPDX-License-Identifier: GPL-2.0-only
package room

import (
	"context"
	"errors"
	"os/exec"
	"testing"

	"bytesos/programs"
	"bytesos/programs/keep"
)

// A room that cannot be locked says so once and ends. Each time that is ours, and never the
// program's fault.
func TestOurs(t *testing.T) {
	r := &Rooms{New: func() (*exec.Cmd, func(), error) {
		return exec.Command("/bin/sh", "-c", `read x; echo '{"error":"its room could not be locked: no","ours":true}'`), func() {}, nil
	}}
	for range 4 {
		if s := r.Step("A", programs.Step{}); !s.Ours || s.Error != "its room could not be locked: no" {
			t.Errorf("%+v", s)
		}
	}
	if ours := (keep.NotIts{}); !errors.As(r.Check(context.Background(), ""), &ours) {
		t.Error("the program is blamed")
	}
}
