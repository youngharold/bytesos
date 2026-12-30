// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"errors"
	"io"
	"net/http"
	"time"

	"bytesos/door"
	"bytesos/programs/keep"
)

// A small program can come from the phone on the cable, or from home. It is tried here like one
// that an AI has just written, and stands in the list then. Nothing starts it but a person at
// this computer. The door does not list the programs that are here already.

var errTrying = errors.New("this computer is still trying the one before")

const (
	mostArriving = 30 * time.Second
	mostByFriend = keep.Most - 10 // the phone leaves room for home, and for whoever sits here
)

func (d *doorway) given(w http.ResponseWriter, r *http.Request) {
	// It is small. A sender that stops in the middle must not keep anybody waiting
	until := http.NewResponseController(w)
	until.SetReadDeadline(time.Now().Add(mostArriving))
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, keep.MostSent))
	if err != nil {
		http.Error(w, "this program is too long, or did not arrive", http.StatusBadRequest)
		return
	}
	until.SetReadDeadline(time.Time{}) // the trial can take longer, and ends when the sender goes
	l, err := keep.Received(b)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	most := keep.Most
	if d.isFriend(door.Other(r.TLS)) {
		most = mostByFriend
	}
	name, err := d.receive(r.Context(), l, most)
	if err != nil {
		code := http.StatusUnprocessableEntity
		if ours := (keep.NotIts{}); errors.As(err, &ours) {
			code = http.StatusServiceUnavailable
		} else if errors.Is(err, errTrying) {
			code = http.StatusConflict
		}
		http.Error(w, err.Error(), code)
		return
	}
	io.WriteString(w, name+"\n")
}
