package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"bytesos/door"
)

// A computer that was started from a stick opens its door to the home whose
// name is on that stick. Home does not know it yet: it has a new key at every
// start. So a person compares six digits, as with the phone. It is the same with
// one on which somebody has put BytesOS at its own screen: that one keeps its key.

var (
	errNotYet   = errors.New("nobody has said yes at that computer")
	errSentAway = errors.New("that computer does not let us in: somebody there has said no, or another one was faster")
)

const mostStrangers = 64

// strangers are the computers that answer to this home and are not in the book
func strangers(home ed25519.PublicKey, known []one, wait time.Duration) (all []one) {
	u, err := net.ListenUDP("udp6", nil)
	if err != nil {
		return nil
	}
	defer u.Close()
	seen := map[string]bool{}
	for _, o := range known {
		seen[o.name] = true
	}
	b := make([]byte, 128)
	for end := time.Now().Add(wait); time.Now().Before(end); {
		knock(u, home)
		u.SetReadDeadline(time.Now().Add(time.Second))
		for {
			n, from, err := u.ReadFromUDP(b)
			if err != nil {
				break
			}
			name, ok := strings.CutPrefix(string(b[:n]), "BytesOS ")
			if ok && door.Good(name) && !seen[name] && len(all) < mostStrangers && from.IP.IsLinkLocalUnicast() {
				seen[name] = true
				all = append(all, one{name: name, at: net.JoinHostPort(from.IP.String()+"%"+from.Zone, fmt.Sprint(door.Port))})
			}
		}
	}
	return all
}

// addOne writes a computer into the book that a phone of this home has put BytesOS on. The person
// has its key from the phone, so there is no code to compare.
func addOne(out io.Writer, key ed25519.PrivateKey, known []one, computers, begins, label string, wait time.Duration) error {
	if len(begins) < 10 {
		return errors.New("say at least the first 10 letters of its key, as reach find shows them")
	}
	if label = strings.Join(strings.Fields(plain(label)), " "); label == "" {
		return errors.New("what is it called?")
	}
	var some []one
	for _, o := range strangers(door.Public(key), known, wait) {
		if strings.HasPrefix(o.name, begins) {
			some = append(some, o)
		}
	}
	if len(some) != 1 {
		return fmt.Errorf("%d new computers with this key answer, see reach find", len(some))
	}
	o := some[0]
	conf, err := door.Config(key, door.Known(o.name))
	if err != nil {
		return err
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: conf}
	c := door.Straight(func(ctx context.Context) (net.Conn, error) { return d.DialContext(ctx, "tcp", o.at) })
	defer c.CloseIdleConnections()
	c.Timeout = 30 * time.Second
	r, err := c.Get("https://plug/hello")
	if err != nil {
		return err
	}
	r.Body.Close()
	if r.StatusCode != http.StatusOK || r.Header.Get("Stays") == "" {
		return errors.New("BytesOS is not installed there")
	}
	o.label = label
	if err := o.keep(computers); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s belongs to this home now. Try: reach -on %q report\n", label, label)
	return nil
}

const mostSilence = 45 * time.Second // of a computer whose door is changing

// meetNew makes the code with the one new computer, asks the person, and
// remembers it, or for as long as it runs when it has a new key at every start
func meetNew(out io.Writer, in io.Reader, key ed25519.PrivateKey, known []one, computers, guest string, wait time.Duration) error {
	me := door.Public(key)
	all := strangers(me, known, wait)
	if len(all) != 1 {
		return fmt.Errorf("%d new computers answer. One must run from your stick, or have got BytesOS from it, with a network cable in it, and only one at a time. At one that has its own keyboard and no home yet, press H first", len(all))
	}
	o := all[0]
	var who ed25519.PublicKey
	conf, err := door.Config(key, func(k ed25519.PublicKey) bool { who = k; return door.Name(k) == o.name })
	if err != nil {
		return err
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: conf}
	c := door.Straight(func(ctx context.Context) (net.Conn, error) { return d.DialContext(ctx, "tcp", o.at) })
	c.Timeout = 30 * time.Second
	stays := false
	ask := func(what string, most int64) (string, error) {
		r, err := c.Get("https://plug" + what)
		if err != nil {
			return "", err
		}
		defer r.Body.Close()
		stays = r.Header.Get("Stays") != ""
		b, err := io.ReadAll(io.LimitReader(r.Body, most))
		if err == nil && r.StatusCode == http.StatusTooEarly {
			return "", errNotYet
		}
		if err == nil && r.StatusCode == http.StatusForbidden {
			return "", errSentAway
		}
		if err == nil && r.StatusCode != http.StatusOK {
			err = errors.New(strings.TrimSpace(string(b)))
		}
		return string(b), err
	}
	promise, err := ask("/meet", 100)
	if err != nil {
		return err
	}
	mine := door.Random()
	theirs, err := ask("/meet?number="+mine, 100)
	if err != nil {
		return err
	}
	if door.Commit(who, me, theirs) != promise {
		return errors.New("it does not keep its promise. Somebody may be in between. Do not go on")
	}
	fmt.Fprintf(out, "Its screen must show %s. Does it? Type yes: ", door.Code(who, me, theirs, mine))
	if s, _ := bufio.NewReader(in).ReadString('\n'); strings.TrimSpace(strings.ToLower(s)) != "yes" {
		return errors.New("then it stays a stranger. Switch it off")
	}
	// One that is let in at its own keyboard waits for a yes there too, and then its
	// door is another one: for a moment nobody answers
	report, err := ask("/report", 1<<20)
	if errors.Is(err, errNotYet) {
		fmt.Fprintln(out, "Now type yes at that computer as well.")
		heard := time.Now()
		for end := time.Now().Add(15 * time.Minute); err != nil && !errors.Is(err, errSentAway) && time.Now().Before(end); {
			time.Sleep(time.Second)
			if report, err = ask("/report", 1<<20); errors.Is(err, errNotYet) {
				heard = time.Now()
			} else if err != nil && time.Since(heard) > mostSilence {
				return errors.New("it does not answer any more. If its window has closed, press H there and begin again")
			}
		}
	}
	if err != nil {
		return err
	}
	var r struct{ Maker, Model, Called string }
	if err := json.Unmarshal([]byte(report), &r); err != nil {
		return err
	}
	if o.label = strings.TrimSpace(plain(r.Called)); o.label == "" {
		o.label = strings.TrimSpace(r.Maker + " " + r.Model)
	}
	if o.label == "" {
		o.label = "computer"
	}
	if !stays {
		computers = guest
		os.Remove(guest) // only the newest one: the others are gone after their next start
	}
	if err := o.keep(computers); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s. Speak to it with a piece of this name, for example: reach -on %q report\n", plain(o.label), strings.ToLower(strings.Fields(plain(o.label))[0]))
	return nil
}
