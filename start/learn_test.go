package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCapsule(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "learned")
	b := []byte(`{"maker":"Dell Inc.","model":"Latitude E6430\u001b[2J` + strings.Repeat("x", 90) + `","serial":"SECRET1","hostname":"SECRET2","year":"2013","bios":"../../A07",
		"start":"UEFI, Secure Boot","cpu":"Intel Core i5-3320M","memory_mb":7900,"rows":[["Owner","SECRET3"]],
		"disks":[{"kind":"hard disk","model":"SECRET4","serial":"SECRET5","contents":"Windows"}],
		"network":[{"kind":"plug","driver":"cdc_ncm"},{"name":"eth0","kind":"cable","driver":"e1000e","id":"8086:1502","address":"SECRET6"}],"missing":[{"kind":"Wi-Fi","bus":"pci","id":"14e4:4315","serial":"SECRET7"}]}`)
	c, err := newCapsule(b, "F12", 14*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.keep(dir); err != nil {
		t.Fatal(err)
	}
	c, _ = newCapsule(b, "", 0) // started by hand the second time
	if err := c.keep(dir); err != nil {
		t.Fatal(err)
	}
	all, _ := os.ReadDir(dir)
	if len(all) != 1 || strings.Contains(all[0].Name(), "..") {
		t.Fatalf("%v", all)
	}
	s, _ := os.ReadFile(filepath.Join(dir, all[0].Name()))
	got := string(s)
	for _, w := range []string{`"key": "F12"`, `"after": 14`, `"times": 2`, `"memory_gb": 8`, `"cable e1000e 8086:1502"`, `"Wi-Fi pci 14e4:4315"`, `"hard disk"`} {
		if !strings.Contains(got, w) {
			t.Errorf("no %s in %s", w, got)
		}
	}
	if strings.Contains(got, "SECRET") || strings.Contains(got, "Windows") || strings.Contains(got, `\u`) || strings.Contains(got, "plug") || len(got) > 900 {
		t.Errorf("too much in it: %s", got)
	}
	// Nothing of one single machine or person, wherever a strange computer puts it
	c, err = newCapsule([]byte(`{"maker":"pat@example.org","model":"XPS 13 9360 00:1a:2b:3c:4d:5e","bios":"A07 123456789012","year":"born 1970","start":"SECRET","cpu":"i5-3320M @ 2.60GHz",
		"disks":[{"kind":"SECRET"},{"kind":"SSD"}],"network":[{"kind":"Wi-Fi","driver":"SECRET x","id":"00:1a:2b:3c:4d:5e"},{"kind":"SECRET"}],"missing":[{"kind":"SECRET","bus":"pci","id":"14e4:4315"},{"kind":"part on USB","bus":"usb","id":"0bda:8176"},{"kind":"Wi-Fi","bus":"SECRET","id":"14e4:4315"},{"kind":"Wi-Fi","bus":"usb","id":"00:1a:2b:3c:4d:5e"}]}`), "F12", 200*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Capsule{Form: 1, Model: "XPS 13 9360", BIOS: "A07", CPU: "i5-3320M 2.60GHz", Times: 1, Disks: []string{"SSD"}, Network: []string{"Wi-Fi"}}); !reflect.DeepEqual(*c, want) {
		t.Errorf("%+v", *c)
	}
	for _, bad := range []string{"", "[]", `{"disks":5}`} {
		if _, err := newCapsule([]byte(bad), "", 0); err == nil {
			t.Errorf("believed %q", bad)
		}
	}
}
