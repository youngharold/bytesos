package main

import (
	"strings"
	"testing"

	"bytesos/energy"
)

// The look at the wishes belongs to the answer that follows, and to no other one
func TestSpends(t *testing.T) {
	f := &face{news: make(chan struct{}, 1)}
	says := func(want string) {
		t.Helper()
		got := ""
		if n := f.spent.Swap(nil); n != nil {
			got = *n
		}
		if !strings.Contains(got, want) || want == "" && got != "" {
			t.Errorf("%q, not %q", got, want)
		}
	}
	j := func(n float64) *energy.Spent { return &energy.Spent{Joules: n, Seconds: 5} }
	f.spends("wish", j(30))
	says("")
	f.spends("ask", j(400))
	says("about 430 joules")
	select {
	case <-f.news:
	default:
		t.Error("the start screen does not hear of it")
	}
	f.spends("ask", j(400)) // one that was no wish
	says("about 400 joules")
	f.spends("wish", nil) // the meter did not know, and then nobody does
	f.spends("ask", j(400))
	says("")
	f.spends("wish", j(30))
	f.spends("recall", j(9))
	f.spends("ask", j(400))
	says("about 400 joules")
	f.spends("ask", nil)
	says("")
}
