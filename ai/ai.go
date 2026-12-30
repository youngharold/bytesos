// Package ai says how a small AI model runs on an ordinary computer. Home uses it
// when it sends a model, and the computer itself when its stick has brought one.
package ai

import (
	"errors"
	"fmt"
	"strings"
)

// Versions of the program, see ../tools/build-llama-pc.sh
var Versions = []string{Old, New}

const (
	Old = "v2"
	New = "v3" // it can also do with the older program
)

// Other is the name of the program for this kind of processor, on a computer that has another
// kind and only keeps it for the next one
func Other(version string) string { return Program + "-" + version }

// Version is the one that a processor understands. cpuinfo is what the kernel
// says about it.
func Version(cpuinfo string) (string, error) {
	has := map[string]bool{}
	for _, l := range strings.Split(cpuinfo, "\n") {
		if name, all, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(name) == "flags" {
			for _, f := range strings.Fields(all) {
				has[f] = true
			}
			break
		}
	}
	all := func(names ...string) bool {
		for _, n := range names {
			if !has[n] {
				return false
			}
		}
		return true
	}
	switch {
	case all("avx2", "fma", "f16c", "bmi1", "bmi2", "abm", "movbe"):
		return New, nil
	case all("sse4_2", "popcnt", "ssse3", "cx16"):
		return Old, nil
	}
	return "", errors.New("its processor is too old for the AI program, which needs SSE4.2 (from about 2009 on)")
}

// Memory is what the program may take besides the model, in MB. The weights lie
// in the memory once, as the file that has come.
func Memory(modelMB, hasMB int) (own int, err error) {
	own = 510 + modelMB/4
	if need := modelMB + own + 200; need > hasMB {
		return 0, fmt.Errorf("the model needs about %d MB of memory, and it has %d", need, hasMB)
	}
	return own, nil
}

// The names of the two files in the folder of the program
const (
	Program = "llama-server"
	Model   = "model.gguf"
	Wishes  = "wishes.state" // what it remembers of ../start/wishes.txt, if that has come along
)

// Run is the program with its words, one thread for each real core. It remembers the beginning
// of two talks: the list of what somebody can want, which stays the same, and the last question.
// So the list is read only once, and that is worth 110 MB
func Run(cores int) []string {
	return []string{Program, "-m", "/job/" + Model, "--host", "/talk/door.sock", "-c", "8192", "--parallel", "2",
		"-b", "64", // it says after each portion how much it has read, and that costs 1 % of its speed
		"-t", fmt.Sprint(max(1, cores)), "--cache-ram", "0", "--no-warmup", "--slot-save-path", "/job"}
}
