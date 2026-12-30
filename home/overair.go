// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"bytesos/door"
)

// New programs for a phone, over the Wi-Fi. This speaks to the phone itself, and not to a computer
// on its cable. See ../start/overair.go for the other side.

// The phone takes nothing else
var forPhone = []string{"start", "plug.img", "llama-pc-v2", "llama-pc-v3"}

const phoneHelp = `what should I do with the phone?
  reach phone state           how it is, and which start screen it runs
  reach phone give FILE...    give it a new one: out/start, plug.img, llama-pc-v2 or llama-pc-v3
  reach phone use             use the new start screen, as soon as nobody needs the old one
  reach phone built FILE      when was this start screen built? Asks no phone`

func whenBuilt(out io.Writer, file string) error {
	n, err := door.Built(file)
	if err == nil {
		fmt.Fprintln(out, n)
	}
	return err
}

func toPhone(out io.Writer, key ed25519.PrivateKey, at, phone, last string, do []string) error {
	if one := len(do) == 1 && (do[0] == "state" || do[0] == "use"); !one && (len(do) < 2 || do[0] != "give") {
		return errors.New(phoneHelp)
	}
	host, port, err := net.SplitHostPort(at)
	if err != nil {
		host, port = at, ""
	}
	if host == "" {
		return errors.New("where is the phone? Say -at ADDRESS")
	}
	if port == "" || port == strconv.Itoa(door.Port) { // that is the way to the computer on its cable
		port = strconv.Itoa(door.AirPort)
	}
	b, _ := os.ReadFile(last)
	before := strings.TrimSpace(string(b))
	phone = cmp.Or(phone, before)
	who := ""
	conf, err := door.Config(key, func(k ed25519.PublicKey) bool {
		who = door.Name(k)
		return who == phone
	})
	if err != nil {
		return err
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: conf}
	t := door.Transport(func(ctx context.Context) (net.Conn, error) {
		return d.DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	})
	t.ExpectContinueTimeout = 30 * time.Second // what the phone does not want is not sent
	c := &http.Client{Transport: t, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("it sends us elsewhere") }}
	ask := func(long time.Duration, method, what string, head map[string]string, body io.Reader, size int64) error {
		ctx, end := context.WithTimeout(context.Background(), long)
		defer end()
		r, err := http.NewRequestWithContext(ctx, method, "https://phone"+what, body)
		if err != nil {
			return err
		}
		r.ContentLength = size
		for k, v := range head {
			r.Header.Set(k, v)
		}
		res, err := c.Do(r)
		if err != nil {
			if who != "" && who != phone {
				return fmt.Errorf("the phone there is %s. If the file door.name in its settings says the same, say -phone %s once", who, who)
			}
			return err
		}
		defer res.Body.Close()
		said, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
		if err != nil {
			return err
		}
		if res.StatusCode != http.StatusOK {
			return errors.New("the phone says: " + strings.TrimSpace(string(said)))
		}
		if phone != before { // it is there and has its key
			if err := os.WriteFile(last, []byte(phone+"\n"), 0o600); err != nil {
				return err
			}
			before = phone
		}
		_, err = io.WriteString(out, plain(string(said)))
		return err
	}
	switch do[0] {
	case "state":
		return ask(time.Minute, "GET", "/state", nil, nil, 0)
	case "use":
		return ask(time.Minute, "POST", "/use", nil, nil, 0)
	}
	type gift struct {
		file, name, sum string
		built, size     int64
	}
	var all []gift
	for _, file := range do[1:] { // all of them are looked at first
		g := gift{file: file, name: filepath.Base(file)}
		if !slices.Contains(forPhone, g.name) {
			return fmt.Errorf("the phone does not take %s, only %s", g.name, strings.Join(forPhone, ", "))
		}
		if g.name == "start" {
			if g.built, err = door.Built(file); err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		h := sha256.New()
		g.size, err = io.Copy(h, f)
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
		if g.size == 0 {
			return fmt.Errorf("%s: there is nothing in it", file)
		}
		g.sum = hex.EncodeToString(h.Sum(nil))
		all = append(all, g)
	}
	for _, g := range all {
		f, err := os.Open(g.file)
		if err != nil {
			return err
		}
		head := map[string]string{"Sum": g.sum, "Expect": "100-continue"}
		if g.name == "start" {
			head["Version"] = fmt.Sprint(g.built)
		}
		fmt.Fprintf(out, "%s: ", g.name)
		err = ask(35*time.Minute, "PUT", "/part?"+url.Values{"name": {g.name}}.Encode(), head, f, g.size)
		f.Close()
		if err != nil {
			fmt.Fprintln(out)
			return err
		}
	}
	return nil
}
