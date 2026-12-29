package main

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"bytesos/door"
)

// A computer that has no home yet can let one in. Somebody at its keyboard opens
// a window of ten minutes. In it the computer answers whoever asks for new ones,
// and makes six digits with the first one that comes. That one can do nothing
// else before the person has compared the digits and typed yes.

// invitation is the door of such a window. It has no handler for anything but the digits.
func invitation(key ed25519.PrivateKey, installed bool) *doorway {
	return &doorway{root: "/", key: key, stays: installed, waits: true, sent: map[string]bool{}, secret: door.Random()}
}

// ours is our number for somebody. It is worked out and not kept, so that a crowd of
// strangers cannot push out what we have promised to the real home. It is another one
// as soon as any number was shown. d.mu is locked.
func (d *doorway) ours(who ed25519.PublicKey) string {
	h := hmac.New(sha256.New, []byte(d.secret))
	fmt.Fprintf(h, "%d\n%s", d.showed, door.Name(who))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// meetOne is meet at the window. Many may ask for a promise, and it costs nobody the
// place. Only who shows a number gets it: then the digits are on the screen, and the
// person can say no. d.mu is locked.
func (d *doorway) meetOne(me, who ed25519.PublicKey, number string) (string, error) {
	if len(who) != ed25519.PublicKeySize || d.sent[string(who)] || d.said || d.phone != nil && !d.phone.Equal(who) {
		return "", errors.New("one after the other")
	}
	if number == "" {
		return door.Commit(me, who, d.ours(who)), nil
	}
	if d.phone != nil && d.other == number { // the same once more, the answer was lost
		return d.own, nil
	}
	if len(number) != 43 {
		return "", errors.New("one after the other")
	}
	if d.runs++; d.runs > 5 {
		return "", errors.New("too many tries. Press Esc there, and then H once more")
	}
	d.phone, d.own, d.other, d.in = append(ed25519.PublicKey(nil), who...), d.ours(who), number, false
	d.showed++ // one number for each promise
	d.shown = door.Code(me, d.phone, d.own, number)
	if d.news != nil {
		go d.news()
	}
	return d.own, nil
}

// unowned is the key of an installation that has no home
func (o Own) unowned() (ed25519.PrivateKey, error) {
	if o.Home != "" {
		return nil, errors.New("this computer has a home already")
	}
	seed, err := base64.RawURLEncoding.DecodeString(o.Key)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("the disk does not say who this is")
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

// asksForNew says which home asks for computers. Its name is in the question
func asksForNew(question string) ed25519.PublicKey {
	s, ok := strings.CutPrefix(question, "BytesOS? ")
	k, err := base64.RawURLEncoding.DecodeString(s)
	if !ok || err != nil || len(k) != ed25519.PublicKeySize || door.Name(k) != s {
		return nil
	}
	return k
}

// yesTo is what the person says to these digits. They may be others by now
func (d *doorway) yesTo(code string) (who ed25519.PublicKey, ok bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if code == "" || d.shown != code || d.phone == nil {
		return nil, false
	}
	d.shown, d.said = "", true
	return d.phone, true
}

// noTo sends the one with these digits away. The next one may come
func (d *doorway) noTo(code string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shown != code || d.phone == nil {
		return
	}
	if len(d.sent) < 100 {
		d.sent[string(d.phone)] = true
	}
	d.phone, d.own, d.other, d.shown, d.runs = nil, "", "", "", 0
}

// sentAway says whether somebody was
func (d *doorway) sentAway() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.sent) > 0
}

// welcome makes who the only one that this door lets in
func (d *doorway) welcome(who ed25519.PublicKey) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.phone != nil && !d.phone.Equal(who) {
		return errors.New("a phone was here before")
	}
	d.phone, d.in = who, true
	return nil
}

// notYet answers everything but the digits
func notYet(w http.ResponseWriter) {
	http.Error(w, "the person at this computer has not said yes yet", http.StatusTooEarly)
}
