// SPDX-License-Identifier: GPL-2.0-only

// reach is how home works on a computer that was started from the plug. It goes
// through the phone, and only after somebody there has said yes.
package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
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
	"unicode"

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
  reach install DISK PLUG.IMG put BytesOS on one of its disks, for example sda.
                              EVERYTHING ON THAT DISK IS GONE THEN. The phone
                              asks first, and somebody there has to say yes

  -at    where the phone is, for example 192.0.2.7:4244 (or BYTESOS_PHONE)
  -phone the name of the phone, asked for once and then remembered
  -key   the file with the key of home`

const most = 64 << 20 // of one answer

type letters struct{ w io.Writer }

func (l letters) Write(b []byte) (int, error) {
	c := bytes.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, b)
	if _, err := l.w.Write(c); err != nil {
		return 0, err
	}
	return len(b), nil
}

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
	}
	who := ""
	conf, err := door.Config(key, func(k ed25519.PublicKey) bool {
		who = door.Name(k)
		return who == phone
	})
	if err != nil {
		return err
	}
	d := tls.Dialer{NetDialer: &net.Dialer{Timeout: 5 * time.Second}, Config: conf}
	c := door.Straight(func(ctx context.Context) (net.Conn, error) { return d.DialContext(ctx, "tcp", at) })
	ask := func(method, what string, body io.Reader, size int64, w io.Writer) error {
		r, err := http.NewRequest(method, "https://plug"+what, body)
		if err != nil {
			return err
		}
		r.ContentLength = size
		res, err := c.Do(r)
		if err != nil {
			if who != "" && who != phone {
				return fmt.Errorf("the phone there is %s. If the file door.name in its settings says the same, say -phone %s once", who, who)
			}
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			b, _ := io.ReadAll(io.LimitReader(res.Body, 500))
			return fmt.Errorf("%s: %s", res.Status, strings.TrimSpace(string(b)))
		}
		if b, _ := os.ReadFile(known); strings.TrimSpace(string(b)) != phone { // it is there and has its key
			if err := os.WriteFile(known, []byte(phone+"\n"), 0o600); err != nil {
				return err
			}
		}
		n, err := io.Copy(w, io.LimitReader(res.Body, most+1))
		if err == nil && n > most {
			err = errors.New("the answer does not end")
		}
		return err
	}
	// What the computer says goes to a person's terminal only as letters. A
	// strange one could do things there with control characters.
	text := out
	if f, ok := out.(*os.File); ok {
		if i, err := f.Stat(); err == nil && i.Mode()&os.ModeCharDevice != 0 {
			text = letters{out}
		}
	}
	send := func(to string, v url.Values, files [][2]string) error {
		var all []io.Reader
		var size int64
		for _, one := range files {
			f, err := os.Open(one[1])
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
			v.Set(one[0], fmt.Sprint(n))
			v.Set(one[0]+"-sum", hex.EncodeToString(h.Sum(nil)))
			all, size = append(all, f), size+n
		}
		return ask("PUT", to+"?"+v.Encode(), io.MultiReader(all...), size, text)
	}
	switch {
	case (do[0] == "hello" || do[0] == "report" || do[0] == "log") && len(do) == 1:
		return ask("GET", "/"+do[0], nil, 0, text)
	case do[0] == "file" && len(do) == 2:
		return ask("GET", "/file?path="+url.QueryEscape(do[1]), nil, 0, text)
	case do[0] == "machine" && len(do) == 2:
		f, err := os.Create(do[1] + ".new")
		if err != nil {
			return err
		}
		err = ask("GET", "/machine", nil, 0, f)
		if err == nil { // its own sum at the end says whether all of it came
			_, err = f.Seek(0, io.SeekStart)
			if z, e := gzip.NewReader(f); e != nil {
				err = errors.Join(err, e)
			} else if n, e := io.Copy(io.Discard, io.LimitReader(z, 8*most)); e != nil || n == 8*most {
				err = fmt.Errorf("half a description: %d bytes, %v", n, e)
			}
		}
		err = errors.Join(err, f.Close())
		if err != nil {
			os.Remove(do[1] + ".new")
			return err
		}
		return os.Rename(do[1]+".new", do[1])
	case do[0] == "system" && len(do) == 3:
		return send("/system", url.Values{}, [][2]string{{"kernel", do[1]}, {"system", do[2]}})
	case do[0] == "install" && len(do) == 3:
		// The computer says what this disk is, and it must still be the same later
		var b strings.Builder
		if err := ask("GET", "/report", nil, 0, &b); err != nil {
			return err
		}
		var r struct {
			Disks []struct {
				Name, Model, Kind, Contents string
				GB                          int
			}
		}
		if err := json.Unmarshal([]byte(b.String()), &r); err != nil {
			return err
		}
		for _, d := range r.Disks {
			if d.Name != do[1] {
				continue
			}
			v := url.Values{"disk": {d.Name}, "model": {d.Model}, "gb": {fmt.Sprint(d.GB)}, "home": {door.Name(door.Public(key))}}
			fmt.Fprintf(os.Stderr, "%s: %d GB %s, %s. On it now: %s\nThe phone asks.\n", d.Name, d.GB, d.Kind, d.Model, d.Contents)
			// Without a phone in between, this is the plug, and nobody is there to ask
			if err := ask("POST", "/wish?"+v.Encode(), nil, 0, io.Discard); err != nil && !strings.HasPrefix(err.Error(), "404") {
				return err
			}
			return send("/disk", v, [][2]string{{"image", do[2]}})
		}
		return fmt.Errorf("that computer has no disk %q", do[1])
	}
	return errors.New("I do not know \"" + strings.Join(do, " ") + "\"\n" + help)
}
