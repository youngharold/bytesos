package main

import (
	"net/http"

	"bytesos/door"
)

// hand lets the person at the phone bring its small AI along when it has just put BytesOS on the
// disk, before this computer starts from there: the files of it, and one job with one name. That job
// is locked in like any other, see work.go. bring says whose programs there are now, or that it is
// too early.
func (d *doorway) hand(mux *http.ServeMux) {
	give := func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(door.Hand) == "" {
			http.Error(w, "BytesOS is not installed there", http.StatusForbidden)
			return
		}
		s, never := d.bring()
		if never != "" {
			http.Error(w, never, http.StatusGone)
			return
		}
		if s == nil {
			http.Error(w, "BytesOS has to be on its disk first", http.StatusTooEarly)
			return
		}
		if r.URL.Path == "/work" && r.URL.Query().Get("name") != aiName {
			http.Error(w, "only its AI", http.StatusForbidden)
			return
		}
		its := http.NewServeMux()
		s.handle(its, &d.busy)
		its.ServeHTTP(w, r)
	}
	for _, p := range []string{"GET /part", "PUT /part", "GET /work", "PUT /work"} {
		mux.HandleFunc(p, give)
	}
}

// mayBring says whether that is possible now, or why it never will be in this start. The place
// where programs run comes only some seconds after the installation, so without one it is too
// early, unless that has failed. made is the new installation, key the one whose home has the say
// now, and shelved the one with which the first program works already.
func mayBring(byPhone, shop, noShop bool, made, key, shelved string) (ok bool, never string) {
	switch {
	case !byPhone || made == "":
		return false, ""
	case key != "" && key != made: // see belongs
		return false, "only after its next start"
	case noShop:
		return false, "no program can run here"
	}
	return shop && shelved == made, ""
}
