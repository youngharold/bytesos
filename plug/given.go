// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"errors"
	"io"
	"net/http"

	"bytesos/programs/keep"
)

// A small program can come from the phone on the cable, or from home. It is tried here like one
// that an AI has just written, and stands in the list then. Nothing starts it but a person at
// this computer. The door says nothing about the programs that are here already.

func (d *doorway) given(w http.ResponseWriter, r *http.Request) {
	if !d.trying.TryLock() {
		http.Error(w, "this computer is still trying the one before", http.StatusConflict)
		return
	}
	defer d.trying.Unlock()
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, keep.MostSent))
	if err != nil {
		http.Error(w, "this program is too long, or did not arrive", http.StatusBadRequest)
		return
	}
	l, err := keep.Received(b)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	name, err := d.receive(r.Context(), l)
	if err != nil {
		code := http.StatusUnprocessableEntity
		if ours := (keep.NotIts{}); errors.As(err, &ours) {
			code = http.StatusServiceUnavailable
		}
		http.Error(w, err.Error(), code)
		return
	}
	io.WriteString(w, name+"\n")
}
