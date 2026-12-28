// SPDX-License-Identifier: GPL-2.0-only

// reach is how home works on a computer that was started from the plug. It goes
// through the phone, and only after somebody there has said yes.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"bytesos/door"
)

const help = `reach  works on a computer that was started from the plug, through the phone

  reach name                  who home is: write this into the phone's
                              start.json as "door"
  reach hello                 is the door open?
  reach report                what the computer says about itself
  reach log                   what its kernel says
  reach file /sys/...         one file or folder of what the kernel knows
  reach machine FILE.tgz      all of that, without serial numbers
  reach system KERNEL SYSTEM  start another BytesOS in its memory

  -at    where the phone is, for example 192.0.2.7:4244 (or BYTESOS_PHONE)
  -phone the name of the phone, asked for once and then remembered
  -key   the file with the key of home`

func main() {
	at := flag.String("at", os.Getenv("BYTESOS_PHONE"), "")
	phone := flag.String("phone", "", "")
	dir, _ := os.UserConfigDir()
	file := flag.String("key", filepath.Join(dir, "bytesos", "home.key"), "")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, help) }
	flag.Parse()
	if err := run(os.Stdout, *at, *phone, *file, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, "reach:", err)
		os.Exit(1)
	}
}

func run(out io.Writer, at, phone, file string, do []string) error {
	key, err := door.Load(file)
	if err != nil {
		return err
	}
	if len(do) == 0 {
		return errors.New("what should I do?\n" + help)
	}
	if do[0] == "name" {
		fmt.Fprintln(out, door.Name(door.Public(key)))
		return nil
	}
	if at == "" {
		return errors.New("where is the phone? Say -at ADDRESS:4244")
	}
	known := file + ".phone"
	if phone == "" {
		b, _ := os.ReadFile(known)
		phone = strings.TrimSpace(string(b))
	} else if err := os.WriteFile(known, []byte(phone+"\n"), 0o600); err != nil {
		return err
	}
	who := ""
	conf, err := door.Config(key, func(k ed25519.PublicKey) bool {
		who = door.Name(k)
		return who == phone
	})
	if err != nil {
		return err
	}
	c := &http.Client{Transport: &http.Transport{Proxy: nil, DisableCompression: true, TLSHandshakeTimeout: 10 * time.Second, TLSClientConfig: conf,
		DialContext: (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		DialTLSContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: conf}).DialContext(ctx, "tcp", at)
		}}}
	ask := func(method, what string, body io.Reader, size int64, w io.Writer) error {
		r, err := http.NewRequest(method, "https://plug"+what, body)
		if err != nil {
			return err
		}
		r.ContentLength = size
		res, err := c.Do(r)
		if err != nil {
			if who != "" && who != phone {
				return fmt.Errorf("the phone there is %s. If that is the right one, say -phone %s once", who, who)
			}
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(io.LimitReader(res.Body, 500))
			return fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(b)))
		}
		_, err = io.Copy(w, res.Body)
		return err
	}
	switch {
	case (do[0] == "hello" || do[0] == "report" || do[0] == "log") && len(do) == 1:
		return ask("GET", "/"+do[0], nil, 0, out)
	case do[0] == "file" && len(do) == 2:
		return ask("GET", "/file?path="+url.QueryEscape(do[1]), nil, 0, out)
	case do[0] == "machine" && len(do) == 2:
		f, err := os.Create(do[1] + ".new")
		if err != nil {
			return err
		}
		err = errors.Join(ask("GET", "/machine", nil, 0, f), f.Close())
		if err != nil {
			os.Remove(do[1] + ".new")
			return err
		}
		return os.Rename(do[1]+".new", do[1])
	case do[0] == "system" && len(do) == 3:
		v := url.Values{}
		var all []io.Reader
		var size int64
		for i, name := range []string{"kernel", "system"} {
			f, err := os.Open(do[i+1])
			if err != nil {
				return err
			}
			defer f.Close()
			h := sha256.New()
			n, err := io.Copy(h, f)
			if err != nil {
				return err
			}
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return err
			}
			v.Set(name, fmt.Sprint(n))
			v.Set(name+"-sum", hex.EncodeToString(h.Sum(nil)))
			all, size = append(all, f), size+n
		}
		return ask("PUT", "/system?"+v.Encode(), io.MultiReader(all...), size, out)
	}
	return errors.New("I do not know \"" + strings.Join(do, " ") + "\"\n" + help)
}
