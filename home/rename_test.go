package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRename(t *testing.T) {
	file := filepath.Join(t.TempDir(), "home.key.computers")
	a, b := one{name: strings.Repeat("a", 43), label: "Dell Latitude"}, one{name: strings.Repeat("b", 43), label: "Dell Latitude"}
	if a.keep(file) != nil || b.keep(file) != nil {
		t.Fatal("it is not written down")
	}
	if err := rename(file, b.name, "Kitchen\nlaptop\x1b[2J "); err != nil {
		t.Fatal(err)
	}
	all := book(file)
	if len(all) != 2 || all[0] != a || all[1].name != b.name || all[1].label != "Kitchen laptop?[2J" {
		t.Errorf("%+v", all)
	}
	if i, err := os.Stat(file); err != nil || i.Mode().Perm() != 0o600 {
		t.Error(i, err)
	}
	if len(which(all, "kitchen")) != 1 {
		t.Error("it is not found by its new name")
	}
}
