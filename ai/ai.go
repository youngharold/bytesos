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

// Several computers can calculate one model together, see ../docs/pool.md. The hub runs the program
// above and calculates the first layers. Each member runs a smaller one that calculates some of the
// others. It comes from the same script

const (
	Part       = "part"        // the job of a member, and its program
	PartSocket = "part.sock"   // where that one listens, in its folder
	PartMB     = 150           // what it may take besides its layers
	HubMB      = 220           // and the hub, besides the state of its layers
	Talk       = 4096          // word pieces that one talk can have
	Members    = 8             // at most
	atHub      = "part%d.sock" // where the hub's program finds the first, the second and so on
)

// AtHub is the name of the socket behind which the hub's program finds this member, from 0 on
func AtHub(member int) string { return fmt.Sprintf(atHub, member+1) }

// RunPart is the program of a member with its words
func RunPart(cores int) []string {
	return []string{Part, "-H", "/talk/" + PartSocket, "-t", fmt.Sprint(max(1, cores))}
}

// RunPool is the program of the hub. layers says how many each member calculates, in the order of the
// model, and the last of them the ones at its end
func RunPool(cores int, layers []int) []string {
	ways, split, all := []string{}, []string{}, 1
	for i, n := range layers {
		if all += n; i == len(layers)-1 {
			n++ // the program counts the last step as one more layer. The weights for it stay here all the same, see -ot
		}
		ways, split = append(ways, "/talk/"+AtHub(i)+":1"), append(split, fmt.Sprint(n))
	}
	return []string{Program, "-m", "/job/" + Model, "--host", "/talk/door.sock", "-c", fmt.Sprint(Talk), "--parallel", "1",
		"-b", "64", "-t", fmt.Sprint(max(1, cores)), "--no-warmup",
		"--rpc", strings.Join(ways, ","), "-ngl", fmt.Sprint(all), "-ts", strings.Join(split, ","), "-fit", "off",
		"-ot", "^output.*=CPU,^token_embd.*=CPU", // else the list of all candidates comes back for each word, 1 MB
		"--ctx-checkpoints", "0", "--cache-ram", "0", // else the state of the members comes here for each question
		"-lm", "mmap", "--no-repack"} // the weights of the hub lie in its memory once, as the file
}
