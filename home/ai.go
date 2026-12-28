package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// aiJob is the job for a small AI model on this very computer: the version of
// the program that its processor understands, one thread for each real core,
// and as much memory as the model needs. The programs come from
// tools/build-llama-pc.sh and lie in dir.
func aiJob(cpuinfo, report, dir, model string) ([]byte, error) {
	var r struct {
		Cores    int `json:"cores"`
		MemoryMB int `json:"memory_mb"`
	}
	if err := json.Unmarshal([]byte(report), &r); err != nil {
		return nil, err
	}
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
	v := ""
	switch {
	case all("avx2", "fma", "f16c", "bmi1", "bmi2", "abm", "movbe"):
		v = "v3"
	case all("sse4_2", "popcnt", "ssse3", "cx16"):
		v = "v2"
	default:
		return nil, errors.New("its processor is too old for the AI program, which needs SSE4.2 (from about 2009 on)")
	}
	i, err := os.Stat(model)
	if err != nil {
		return nil, err
	}
	size := int(i.Size() >> 20)
	// The weights lie in the memory once, as the file that home has sent. The
	// limit is for what the program needs besides
	own := 400 + size/4
	if need := size + own + 200; need > r.MemoryMB {
		return nil, fmt.Errorf("the model needs about %d MB of memory, and it has %d", need, r.MemoryMB)
	}
	program, err1 := filepath.Abs(filepath.Join(dir, "llama-pc-"+v))
	model, err2 := filepath.Abs(model)
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"files": map[string]string{"llama-server": program, "model.gguf": model},
		"run": []string{"llama-server", "-m", "/job/model.gguf", "--host", "/talk/door.sock", "-c", "4096", "--parallel", "1",
			"-t", fmt.Sprint(max(1, r.Cores)), "--cache-ram", "0", "--no-warmup"},
		"memory_mb": own, "percent": 100, "again": true, "keep": true,
	})
}
