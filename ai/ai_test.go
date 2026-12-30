// SPDX-License-Identifier: GPL-2.0-only

package ai

import (
	"strings"
	"testing"
)

func TestRunPool(t *testing.T) {
	s := strings.Join(RunPool(0, []int{8, 9}), " ")
	for _, want := range []string{" --rpc /talk/part1.sock:1,/talk/part2.sock:1 ", " -ngl 18 ", " -ts 8,10 ", " -t 1 ", " --ctx-checkpoints 0 ", " --cache-ram 0 ", " -ot ^output.*=CPU,^token_embd.*=CPU "} {
		if !strings.Contains(s+" ", want) {
			t.Error(want, "is not in", s)
		}
	}
	if AtHub(1) != "part2.sock" || strings.Join(RunPart(4), " ") != "part -H /talk/part.sock -t 4" {
		t.Error(AtHub(1), RunPart(4))
	}
}
