// SPDX-License-Identifier: GPL-2.0-only

package door

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuilt(t *testing.T) {
	head := "\x7fELF\x02\x01\x01" + strings.Repeat("\x00", 9) + "\x02\x00\xb7\x00" + strings.Repeat("\x00", 60)
	const at = "bytesos-start-built-1767000000."
	for _, c := range []struct {
		what, file string
		at         int64
		err        string
	}{
		{"right", head + "x" + at + "y", 1767000000, ""},
		{"twice the same", head + at + at, 1767000000, ""},
		{"two times", head + at + "bytesos-start-built-1767000001.", 0, "two times"},
		{"none", head, 0, "does not say when"},
		{"not a whole one", head + "bytesos-start-built-1767000000", 0, "does not say when"},
		{"another processor", strings.Replace(head, "\xb7", "\x3e", 1) + at, 0, "64-bit ARM"},
		{"a script", "#!/bin/sh\n# " + at + strings.Repeat(" ", 60), 0, "64-bit ARM"},
		{"nothing", "", 0, "64-bit ARM"},
	} {
		f := filepath.Join(t.TempDir(), "start")
		if err := os.WriteFile(f, []byte(c.file), 0o600); err != nil {
			t.Fatal(err)
		}
		n, err := Built(f)
		if n != c.at || (err == nil) != (c.err == "") || err != nil && !strings.Contains(err.Error(), c.err) {
			t.Errorf("%s: %d %v", c.what, n, err)
		}
	}
	if When("") != 0 || When(at) != 1767000000 {
		t.Error("when")
	}
}
