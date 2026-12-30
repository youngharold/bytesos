// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"net/http"
	"sync"
	"sync/atomic"

	"bytesos/door"
)

// The one that a computer obeys can hand it over to another home, and says which phone may still do
// the little that friends in lasting.go lists. So a phone that has put BytesOS on a computer gives it
// to the home of the house, and home can take the right of the phone away later. Nothing else on
// the disk changes: the computer keeps its name, its Wi-Fi, its AI and its programs.

// aKey says whether somebody can be called that
func aKey(name string) bool {
	k, err := base64.RawURLEncoding.DecodeString(name)
	return err == nil && len(k) == ed25519.PublicKeySize && door.Name(k) == name
}

// under is this installation with another home, and with this phone or none
func (o Own) under(home, phone string) (Own, error) {
	if !aKey(home) || phone != "" && !aKey(phone) || phone == home {
		return o, errors.New("that is no home")
	}
	o.Home, o.Phone = home, phone
	return o, nil
}

func (o Own) owners() string { return o.Home + " " + o.Phone }

// change writes down what is new. Another owner is written twice, so that both copies say the same.
// Otherwise one bad spot on the disk could bring the old one back.
func (o Own) change(d disk, at int64, now Own) error {
	if now == o {
		return nil
	}
	err := putOwn(d, at, now)
	if err == nil && now.owners() != o.owners() {
		err = putOwn(d, at, now)
	}
	return err
}

// handOver does it when asker is the one that this computer obeys, and still waits for the answer.
// It writes also when nothing is new: then an older copy that says something else is gone.
func (o Own) handOver(ctx context.Context, d disk, at int64, asker, home, phone string) (Own, error) {
	if o.Home != asker {
		return o, errMoved
	}
	now, err := o.under(home, phone)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return o, err
	}
	for range 2 {
		if err := putOwn(d, at, now); err != nil {
			return now, err
		}
	}
	return now, nil
}

// whose is the home and the phone of this computer, see owner.go
type whose struct {
	mu   sync.Mutex
	turn int // of the last one that was handed over
	now  atomic.Pointer[string]
}

func (w *whose) at() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.turn
}

func (w *whose) set(own Own) {
	w.mu.Lock()
	defer w.mu.Unlock()
	is := own.owners()
	w.turn++
	w.now.Store(&is)
}

// read takes over what the disk said, unless somebody has handed the computer over since then
func (w *whose) read(own Own, turn int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if is := own.owners(); w.turn == turn {
		w.now.Store(&is)
	}
}

func (w *whose) is(owners string) bool { o := w.now.Load(); return o != nil && *o == owners }

func (d *doorway) handOverTo(w http.ResponseWriter, r *http.Request) {
	if !d.busy.TryLock() { // no installation and no new system in between
		http.Error(w, "another one is on its way", http.StatusConflict)
		return
	}
	defer d.busy.Unlock()
	home, phone := r.URL.Query().Get("home"), r.URL.Query().Get("phone")
	if _, err := (Own{}).under(home, phone); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := d.obey(r.Context(), door.Name(door.Other(r.TLS)), home, phone); err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	w.Write([]byte("it obeys that home now\n"))
}
