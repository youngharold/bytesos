package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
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
	put("proc/9/environ", "MEMORY")
	put("sys/class/dmi/id/product_serial", "SECRET")
	put("sys/class/dmi/id/product_name", "Latitude")
	put("sys/firmware/acpi/tables/MSDM", "SECRET")
	put("sys/firmware/efi/efivars/Wifi-1", "SECRET")
	put("sys/firmware/efi/efivars/SecureBoot-1", "on")
	put("sys/devices/a/resource0", "SECRET")
	put("sys/devices/a/config", strings.Repeat("c", 64)+"SECRET")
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
	d := &doorway{root: root, key: k, phone: door.Public(k), next: func(k, s, place string) error {
		a, _ := os.ReadFile(k)
		b, _ := os.ReadFile(s)
		started = string(a) + "|" + string(b)
		return nil
	}}
	h := d.handler(func() []byte { return []byte("{}") }, func() []byte { return []byte("Linux version") }, func(w io.Writer) error { return nil })
	from := func(k ed25519.PrivateKey) *tls.ConnectionState {
		c, err := door.Config(k, nil)
		if err != nil {
			t.Fatal(err)
		}
		x, err := x509.ParseCertificate(c.Certificates[0].Certificate[0])
		if err != nil {
			t.Fatal(err)
		}
		return &tls.ConnectionState{PeerCertificates: []*x509.Certificate{x}}
	}
	ask := func(method, what string, body string) (int, string) {
		w, r := httptest.NewRecorder(), httptest.NewRequest(method, what, strings.NewReader(body))
		r.TLS = from(k)
		h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	file := func(p string) (int, string) { return ask("GET", "/file?path="+url.QueryEscape(p), "") }
	for p, want := range map[string]string{"/proc/cpuinfo": "Core i5", "/sys/a/vendor": "0x8086", "/sys/class/dmi/id/product_name": "Latitude", "/sys/firmware/efi/efivars/SecureBoot-1": "on", "/sys/devices/a/config": "cccc", "/sys/firmware/efi/efivars": "SecureBoot", "/sys": "a -> devices/a\nclass/\ndevices/\nfirmware/\nway-out"} {
		if c, b := file(p); c != 200 || !strings.HasPrefix(b, want) {
			t.Errorf("%s: %d %q", p, c, b)
		}
	}
	for _, p := range []string{"/etc/shadow", "/proc/kcore", "/proc/1/environ", "/proc/9/environ", "/proc/9", "/sys/class/dmi/id/product_serial", "/sys/firmware/acpi/tables/MSDM", "/sys/firmware/efi/efivars/Wifi-1", "/sys/devices/a/resource0", "/sys/way-out", "/sys/devices/out/shadow", "/sys/../etc/shadow", "/proc/../etc/shadow", "", "/", "/procedure", "/sys/nothing", "../../../../etc/passwd"} {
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
	// Nothing is taken as long as a disk is being written, and nothing comes onto the disk
	started = ""
	d.writing = func() bool { return true }
	d.keep = func(string, string) (string, error) { t.Error("it was put on the disk"); return "", nil }
	if c, b := system(6, 6, "KERNELsystem"); c == 200 || !strings.Contains(b, "being written") || started != "" {
		t.Errorf("while a disk is being written: %d %s, started %q", c, b, started)
	}
	d.writing, d.keep = nil, nil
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
	old := &doorway{key: k, phone: door.Public(k), shown: "482 113"}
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
	if !young.key.Equal(k) || !young.phone.Equal(old.phone) || young.code() != "482 113" {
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
	d.news = func() { seen <- true }
	if d.code() != "" {
		t.Error("a code without a phone")
	}
	a, b := door.Public(one.key), door.Public(two.key)
	if !d.lets(a) || !d.lets(b) {
		t.Error("nobody was here yet")
	}
	// Whoever only says that it has a key is not the first one
	if !d.first(b) || d.first(a) || d.lets(a) || !d.lets(b) || !d.first(b) || (&doorway{}).first(nil) {
		t.Error("the first one must be in, and nobody else")
	}
	if len(seen) > 0 || d.code() != "" {
		t.Error("a code before both have said their number")
	}
	me, mine := door.Public(d.key), door.Random()
	if _, err := d.meet(d.phone, mine); err == nil {
		t.Error("shows its number before it has promised one")
	}
	promise, err := d.meet(d.phone, "")
	if err != nil {
		t.Fatal(err)
	}
	if p, err := d.meet(d.phone, ""); err != nil || p != promise {
		t.Error("two promises: ", err)
	}
	own, err := d.meet(d.phone, mine)
	if err != nil || door.Commit(me, b, own) != promise {
		t.Error("a broken promise: ", err)
	}
	<-seen
	if c := d.code(); c != door.Code(me, b, own, mine) {
		t.Error("another code than the phone shows: ", c)
	}
	// Nobody finds out what another number would have given
	if _, err := d.meet(d.phone, door.Random()); err == nil {
		t.Error("a second number for the same promise")
	}
	if o, err := d.meet(d.phone, mine); err != nil || o != own || len(seen) > 0 {
		t.Error("the same once more: ", err)
	}
	for range 4 {
		p, err := d.meet(d.phone, "")
		if err != nil || p == promise {
			t.Error("a new talk: ", err)
		}
		d.meet(d.phone, mine)
		<-seen
	}
	if _, err := d.meet(d.phone, ""); err == nil {
		t.Error("it can be tried for ever")
	}
}

// The code is gone when the person has said yes, and that is when home asks for the first thing
func TestCodeGoes(t *testing.T) {
	k, err := door.Load(filepath.Join(t.TempDir(), "k"))
	if err != nil {
		t.Fatal(err)
	}
	b, seen := door.Public(k), make(chan bool, 2)
	d := &doorway{key: k, phone: b, shown: "482 113", news: func() { seen <- true }}
	h := d.handler(func() []byte { return []byte("{}") }, nil, nil)
	for _, path := range []string{"/hello", "/meet", "/report"} {
		r := httptest.NewRequest("GET", path, nil)
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{PublicKey: b}}}
		h.ServeHTTP(httptest.NewRecorder(), r)
		if yes := path == "/report"; d.isIn() != yes || (d.code() == "") != yes {
			t.Error(path, "and home is in:", d.isIn(), d.code())
		}
	}
	<-seen
	// What a person does at the phone itself says nothing about its home
	d.shown, d.in, d.disks = "482 113", false, func() []Disk { return []Disk{{Name: "sda", End: "K2LF"}} }
	for _, hand := range []string{"yes", ""} {
		r := httptest.NewRequest("GET", "/disks", nil)
		r.Header.Set(door.Hand, hand)
		r.TLS = &tls.ConnectionState{PeerCertificates: []*x509.Certificate{{PublicKey: b}}}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if hand != "" && (d.isIn() || d.code() == "" || w.Code != 200 || !strings.Contains(w.Body.String(), `"end":"K2LF"`)) {
			t.Error("the phone wants to know something for itself:", d.isIn(), d.code(), w)
		}
		if hand == "" && w.Code != 403 {
			t.Error("home gets the numbers of the disks:", w)
		}
	}
	<-seen
	// Somebody asks for a code again, so a person has to see one again
	if _, err := d.meet(d.phone, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := d.meet(d.phone, door.Random()); err != nil || d.isIn() || d.code() == "" {
		t.Error("a second meeting:", err, d.isIn(), d.code())
	}
}

func TestPresses(t *testing.T) {
	p := presses{c: make(chan byte, 1)}
	for in, want := range map[string]byte{"llll": 'l', "lOl": 'o', "Rl": 'r', "xolr[A": 'o', "k": 'k', "s": 's', "ks": 'k'} {
		for _, k := range []byte(in) {
			p.add(k)
		}
		if got := <-p.c; got != want {
			t.Errorf("%s: %c", in, got)
		}
	}
	p.add('x')
	if len(p.c) != 0 {
		t.Error("x is no order")
	}
}

func TestWholeKeys(t *testing.T) {
	for _, x := range []struct {
		in        string
		full      bool
		now, rest string
	}{{"ab", true, "ab", ""}, {"\x1b", false, "\x1b", ""}, {"a\x1b", true, "a", "\x1b"}, {"\x1b[A\x1b[", true, "\x1b[A", "\x1b["}, {"\x1b[A", false, "\x1b[A", ""},
		{"\x1b[15", false, "", "\x1b[15"}, {"\x1b[[", false, "", "\x1b[["}, {"\x1b[[A", false, "\x1b[[A", ""}, {"\x1b[1234567890123456", false, "\x1b[1234567890123456", ""}} {
		if now, rest := whole([]byte(x.in), x.full); string(now) != x.now || string(rest) != x.rest {
			t.Errorf("%q: %q and %q", x.in, now, rest)
		}
	}
	// An arrow that is held down
	var got, rest []byte
	for s := bytes.Repeat([]byte("\x1b[A"), 100); len(s) > 0; {
		n := min(64, len(s))
		var now []byte
		now, rest = whole(append(rest, s[:n]...), n == 64)
		if len(now)%3 != 0 {
			t.Fatalf("%q", now)
		}
		got, s = append(got, now...), s[n:]
	}
	if len(got) != 300 {
		t.Error(len(got))
	}
}

func TestNumbersOfTheirOwn(t *testing.T) {
	for _, p := range []string{"/sys/devices/pci0000:00/0000:00:1f.2/ata1/link1/dev1.0/ata_device/dev1.0/id", "/sys/devices/system/cpu/cpu0/topology/ppin", "/sys/class/input/input3/uniq"} {
		if open(p) {
			t.Error(p)
		}
	}
	for _, p := range []string{"/sys/class/input/input3/name", "/sys/class/input/input3/id/vendor", "/proc/cpuinfo"} {
		if !open(p) {
			t.Error(p)
		}
	}
}
