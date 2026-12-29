package main

import "testing"

func TestSameHome(t *testing.T) {
	for _, c := range []struct {
		do    []string
		sudo  string
		given bool
		good  bool
	}{{[]string{"start", "x"}, "", false, true}, {[]string{"start", "x"}, "ann", false, false}, {[]string{"start", "x"}, "ann", true, true}, {[]string{"name"}, "ann", false, true}, {nil, "ann", false, true}} {
		if got := sameHome(c.do, c.sudo, c.given); (got == nil) != c.good {
			t.Errorf("%v: %v", c, got)
		}
	}
}
