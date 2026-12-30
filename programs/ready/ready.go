// SPDX-License-Identifier: GPL-2.0-only

// Package ready has small programs that are there from the beginning, so a device without any AI
// has something to use, and nobody waits for an AI to write a timer once more. They are texts like
// those that an AI writes, run in the same locked room, and can be changed by an AI later.
package ready

import (
	"embed"
	"strings"
	"sync"
)

//go:embed *.star
var files embed.FS

// One is such a program. Its first two lines are its name and what somebody would have asked for
type One struct{ Name, Wish, Text string }

// All of them, in the order of their names
var All = sync.OnceValue(func() (all []One) {
	list, _ := files.ReadDir(".")
	for _, f := range list {
		b, _ := files.ReadFile(f.Name())
		l := strings.SplitN(string(b), "\n", 3)
		all = append(all, One{strings.TrimPrefix(l[0], "# "), strings.TrimPrefix(l[1], "# "), string(b)})
	}
	return
})
