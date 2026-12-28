package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAIJob(t *testing.T) {
	m := filepath.Join(t.TempDir(), "m.gguf")
	os.WriteFile(m, nil, 0o644)
	os.Truncate(m, 600<<20)
	old := "processor : 0\nflags\t\t: fpu sse2 ssse3 cx16 sse4_1 sse4_2 popcnt\n"
	new := "flags : ssse3 cx16 sse4_2 popcnt avx avx2 fma f16c bmi1 bmi2 abm movbe\n"
	for _, c := range []struct{ cpu, report, program, bad string }{
		{old, `{"cores":2,"memory_mb":2000}`, "llama-pc-v2", ""},
		{new, `{"cores":4,"memory_mb":2000}`, "llama-pc-v3", ""},
		{strings.Replace(new, "bmi2", "", 1), `{"cores":4,"memory_mb":2000}`, "llama-pc-v2", ""},
		{"flags : sse2 ssse3 cx16\n", `{"cores":2,"memory_mb":2000}`, "", "too old"},
		{"", `{"cores":2,"memory_mb":2000}`, "", "too old"},
		{old, `{"cores":2,"memory_mb":900}`, "", "memory"},
	} {
		b, err := aiJob(c.cpu, c.report, "out", m)
		if c.bad != "" {
			if err == nil || !strings.Contains(err.Error(), c.bad) {
				t.Error(c, err)
			}
			continue
		}
		var j struct {
			Files    map[string]string
			Run      []string
			MemoryMB int `json:"memory_mb"`
		}
		if err != nil || json.Unmarshal(b, &j) != nil || filepath.Base(j.Files["llama-server"]) != c.program || j.Files["model.gguf"] != m || j.MemoryMB != 550 {
			t.Error(c, string(b), err)
		}
	}
}
