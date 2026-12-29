package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"bytesos/ai"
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
	v, err := ai.Version(cpuinfo)
	if err != nil {
		return nil, err
	}
	i, err := os.Stat(model)
	if err != nil {
		return nil, err
	}
	own, err := ai.Memory(int(i.Size()>>20), r.MemoryMB)
	if err != nil {
		return nil, err
	}
	program, err1 := filepath.Abs(filepath.Join(dir, "llama-pc-"+v))
	model, err2 := filepath.Abs(model)
	if err := errors.Join(err1, err2); err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{
		"files": map[string]string{ai.Program: program, ai.Model: model}, "run": ai.Run(r.Cores),
		"memory_mb": own, "percent": 100, "again": true, "keep": true,
	})
}
