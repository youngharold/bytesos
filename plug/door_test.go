package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bytesos/door"
)

func TestDoorway(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	put := func(p, s string) {
		p = filepath.Join(root, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
	}
	put("proc/cpuinfo", "Core i5")
	put("proc/kcore", "MEMORY")
	put("proc/1/environ", "MEMORY")
	put("sys/devices/a/vendor", "0x8086")
	put("etc/shadow", "SECRET")
	put("run/x", "")
	os.Symlink("devices/a", filepath.Join(root, "sys/a"))
	os.Symlink("../etc/shadow", filepath.Join(root, "sys/way-out"))
	os.Symlink("../../etc", filepath.Join(root, "sys/devices/out"))
	started := ""
	k, err := door.Load(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	d := &doorway{root: root, key: k, phone: door.Public(k), next: func(k, s string) error {
		a, _ := os.ReadFile(k)
		b, _ := os.ReadFile(s)
		started = string(a) + "|" + string(b)
		return nil
	}}
	h := d.handler(func() []byte { return []byte("{}") }, func() []byte { return []byte("Linux version") }, func(w io.Writer) error { return nil })
	ask := func(method, what string, body string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, what, strings.NewReader(body)))
		return w.Code, w.Body.String()
	}
	file := func(p string) (int, string) { return ask("GET", "/file?path="+url.QueryEscape(p), "") }
	for p, want := range map[string]string{"/proc/cpuinfo": "Core i5", "/sys/a/vendor": "0x8086", "/sys": "a -> devices/a\ndevices/\nway-out"} {
		if c, b := file(p); c != 200 || !strings.HasPrefix(b, want) {
			t.Errorf("%s: %d %q", p, c, b)
		}
	}
	for _, p := range []string{"/etc/shadow", "/proc/kcore", "/proc/1/environ", "/sys/way-out", "/sys/devices/out/shadow", "/sys/../etc/shadow", "/proc/../etc/shadow", "", "/", "/procedure", "/sys/nothing", "../../../../etc/passwd"} {
		if c, b := file(p); c == 200 || strings.Contains(b, "SECRET") || strings.Contains(b, "MEMORY") {
			t.Errorf("%q: %d %q", p, c, b)
		}
	}
	if c, _ := ask("POST", "/file?path=/proc/cpuinfo", "x"); c == 200 {
		t.Error("something can be written")
	}
	sum := func(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
	system := func(k, s int, body string) (int, string) {
		return ask("PUT", fmt.Sprintf("/system?kernel=%d&kernel-sum=%s&system=%d&system-sum=%s", k, sum("KERNEL"), s, sum("system")), body)
	}
	for _, bad := range []struct {
		k, s int
		body string
	}{{6, 6, "KERNELsyste"}, {6, 6, "KERNELsysteM"}, {5, 6, "KERNEsystem"}, {0, 6, "system"}, {6, -1, "KERNEL"}, {1 << 40, 6, "KERNEL"}} {
		if c, b := system(bad.k, bad.s, bad.body); c == 200 || started != "" {
			t.Errorf("%+v: %d %s, started %q", bad, c, b, started)
		}
	}
	if c, b := system(6, 6, "KERNELsystem"); c != 200 || !strings.HasPrefix(started, "KERNEL|system\x00") || !strings.Contains(started, "door.next") {
		t.Errorf("%d %s, started %q", c, b, started)
	}
	if all, _ := filepath.Glob(root + "/run/next*"); len(all) > 0 {
		t.Error("left in the memory: ", all)
	}
}

func TestHandOver(t *testing.T) {
	k, err := door.Load(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	system := filepath.Join(dir, "system")
	os.WriteFile(system, []byte("12345"), 0o600)
	old := &doorway{key: k, phone: door.Public(k)}
	if err := old.handOver(system); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(system)
	if string(b[:8]) != "12345\x00\x00\x00" || len(b)%4 != 0 || string(b[8:14]) != "070701" || !bytes.Contains(b, []byte("TRAILER!!!")) {
		t.Fatalf("no archive behind it: %q", b)
	}
	// what the kernel makes of it
	i := bytes.Index(b, []byte("door.next\x00")) + len("door.next\x00")
	i += (4 - (i-8)%4) % 4
	n := bytes.Index(b[i:], []byte("070701"))
	os.WriteFile(filepath.Join(dir, "door.next"), bytes.TrimRight(b[i:i+n], "\x00"), 0o600)
	young := &doorway{root: dir}
	young.takeOver()
	if !young.key.Equal(k) || !young.phone.Equal(old.phone) || young.code() != old.code() {
		t.Error("the next system is somebody else")
	}
	if _, err := os.Stat(filepath.Join(dir, "door.next")); err == nil {
		t.Error("the key stays where everybody finds it")
	}
	(&doorway{root: dir}).takeOver() // an ordinary start
}

// The first phone stays the only one
func TestFirstPhone(t *testing.T) {
	load := func(n string) *doorway {
		k, err := door.Load(filepath.Join(t.TempDir(), n))
		if err != nil {
			t.Fatal(err)
		}
		return &doorway{key: k}
	}
	d, one, two := load("computer"), load("one"), load("two")
	seen := make(chan bool, 3)
	d.seen = func() { seen <- true }
	if d.code() != "" {
		t.Error("a code without a phone")
	}
	a, b := door.Public(one.key), door.Public(two.key)
	if !d.lets(a) || d.lets(b) || !d.lets(a) {
		t.Error("the first one must be in, and nobody else")
	}
	<-seen
	if c := d.code(); c != door.Code(a, door.Public(d.key)) || bytes.Equal(a, b) {
		t.Error("another code than the phone shows: ", c)
	}
	if len(seen) > 0 {
		t.Error("the screen is drawn again for nothing")
	}
}
