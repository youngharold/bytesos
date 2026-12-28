package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A program that cannot be started must give a reason and nothing else. Once it
// ended process 1, and with it the whole computer.
func TestBeginFails(t *testing.T) {
	dir := t.TempDir()
	groups = dir // files in place of limits
	defer func() { groups = "/sys/fs/cgroup" }()
	os.MkdirAll(filepath.Join(dir, "work"), 0o755)
	room := filepath.Join(dir, "room")
	os.MkdirAll(room, 0o755)
	in := inside{Dir: room, Files: map[string]string{"p": "/nowhere"}, Run: []string{"p"}, User: 60001, MemoryMB: 9}
	_, end, err := beginLocked("a", Job{Files: in.Files, Run: in.Run, MemoryMB: 9, Percent: 1}, in, io.Discard)
	if err == nil || end != nil {
		t.Fatal("it says that it has started")
	}
	if s := err.Error(); !strings.Contains(s, "its talk") && !strings.Contains(s, "locked in") {
		t.Fatal("not one of the two reasons that this test makes: ", s)
	}
	if b, _ := os.ReadFile("/proc/self/mounts"); strings.Contains(string(b), room) {
		t.Fatal("something is still mounted")
	}
}

func TestDialDoor(t *testing.T) {
	dir, _ := os.MkdirTemp("/tmp", "door")
	defer os.RemoveAll(dir)
	real, link, file := filepath.Join(dir, "real"), filepath.Join(dir, "link"), filepath.Join(dir, "file")
	l, err := net.Listen("unix", real)
	if err != nil {
		t.Fatal(err)
	}
	go http.Serve(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "right") }))
	os.Symlink(real, link)
	os.WriteFile(file, nil, 0o600)
	c, err := dialDoor(context.Background(), real)
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprint(c, "GET / HTTP/1.0\r\n\r\n")
	if b, _ := io.ReadAll(c); !strings.HasSuffix(string(b), "right") {
		t.Fatal(string(b))
	}
	for _, bad := range []string{link, file, dir, filepath.Join(dir, "no")} {
		if _, err := dialDoor(context.Background(), bad); err == nil {
			t.Fatal("it speaks to", bad)
		}
	}
}
