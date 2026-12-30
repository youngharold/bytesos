// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// A laptop that stands where no network cable is needs this device's Wi-Fi when BytesOS is on
// its disk. It gets the name of the network and the key, never the password, after a yes to
// just that. See "Its own Wi-Fi" in ../docs/plug.md.

type wifi struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// ownWifi is the network that this device is in: two lines, see wifi-key.py of Second Shift
func (s *Screen) ownWifi() (n wifi, ok bool) { return wifiAt(s.root) }

func wifiAt(root string) (n wifi, ok bool) {
	b, err := os.ReadFile(filepath.Join(root, "data/settings/wifi.key"))
	if err != nil {
		return n, false
	}
	name, key, _ := strings.Cut(string(b), "\n")
	n = wifi{name, strings.TrimSpace(key)}
	return n, n.Name != "" && len(n.Key) == 64
}

// unseen: nobody knows whether it has joined
var errUnseen = errors.New("I could not see whether it joined")

const (
	wifiYes = 1 + iota
	wifiNo
)

var (
	mostJoining = 75 * time.Second // two tries of its station
	joinLook    = 2 * time.Second
)

// giveWifi hands it to the computer on the cable, on whose disk BytesOS has just come, and waits
// until that has joined. home is whom it obeys.
func (w *Way) giveWifi(whole context.Context, who, home string, n wifi) error {
	ctx, stop := context.WithTimeout(whole, mostJoining)
	defer stop()
	c, err := w.near(who)
	if err != nil {
		return err
	}
	defer c.CloseIdleConnections()
	if err := w.note("a person said YES here: it gets the Wi-Fi of this device"); err != nil {
		return errors.New("I cannot write down what I do, so I do not do it")
	}
	ask := func(method, what string, body []byte) (string, error) {
		r, err := http.NewRequestWithContext(ctx, method, "https://plug"+what, bytes.NewReader(body))
		if err != nil {
			return "", err
		}
		// The computer may have the key now. So what comes back in a strange way is not told
		res, err := c.Do(r)
		if err != nil {
			return "", errUnseen
		}
		defer res.Body.Close()
		b, err := io.ReadAll(io.LimitReader(res.Body, 500))
		if err != nil {
			return "", errUnseen
		}
		said := n.without(string(b))
		if res.StatusCode != http.StatusOK {
			return "", errors.New("it says: " + strings.TrimSpace(printable(said)))
		}
		return said, nil
	}
	b, err := json.Marshal(n)
	if err != nil {
		return err
	}
	whose := "/wifi?" + url.Values{"home": {home}}.Encode()
	if _, err := ask(http.MethodPut, whose, b); err != nil {
		return err
	}
	why, blind := "it does not hear my network", false
	for {
		s, err := ask(http.MethodGet, whose, nil)
		if ctx.Err() == nil {
			blind = err != nil
		}
		if err == nil {
			state, more, _ := strings.Cut(s, "\n")
			if more = strings.TrimSpace(printable(strings.ReplaceAll(strings.TrimSpace(more), "\n", ", "))); more != "" {
				why = more
			}
			back := strings.Contains(more, "went back") // to the Wi-Fi that it had before
			if state == "joined" && !back {
				return nil
			} else if back {
				return errors.New(why)
			}
		}
		select {
		case <-ctx.Done():
			if blind || whole.Err() != nil {
				return errUnseen
			}
			return errors.New(why)
		case <-time.After(joinLook):
		}
	}
}

// without is what the computer has said, but never with the key: this device shows it
func (n wifi) without(said string) string {
	hex := strings.Map(func(c rune) rune {
		if strings.ContainsRune("0123456789abcdef", c) {
			return c
		}
		return -1
	}, strings.NewReplacer("0x", "", "\\x", "").Replace(strings.ToLower(said)))
	key := strings.ToLower(n.Key)
	for i := 0; i+12 <= len(key); i++ { // also in pieces
		if strings.Contains(hex, key[i:i+12]) {
			return "a strange answer"
		}
	}
	return said
}

// quietLog is where this program writes what happens. A computer that got the key could send it
// back in the place of an answer, and then it would stand in an error
type quietLog struct {
	to   io.Writer
	root string
}

func (q quietLog) Write(b []byte) (int, error) {
	if n, ok := wifiAt(q.root); ok && n.without(string(b)) != string(b) {
		_, err := io.WriteString(q.to, "a strange answer that is not written down\n")
		return len(b), err
	}
	return q.to.Write(b)
}

// wifiPage asks whether the computer shall join
func (s *Screen) wifiPage(c *canvas, n wifi, main rect, write func(rgb, string)) {
	write(white, "It has a Wi-Fi card that I can use. Shall it join my Wi-Fi, "+printable(n.Name)+"?")
	write(grey, "It keeps the key on its disk, and that is not encrypted: whoever takes the disk out can use my Wi-Fi. When it hangs on a network cable, it does not need this.")
	s.choice(c, main, "No, it has a cable", true, func(s *Screen) { s.copy.air, s.copy.at = wifiNo, time.Now() })
	// Not where the next page has its yes
	r := rect{margin + 924, main.y, min(c.w-2*margin-924, 900), 150}
	if c.w < c.h {
		r = rect{margin, main.y - 180, main.w, 150}
	}
	s.choice(c, r, "Yes, let it join", false, func(s *Screen) { s.copy.air, s.copy.at = wifiYes, time.Now() })
}

// joins gives it the Wi-Fi when somebody has said yes, and says what came of it
func (w *Way) joins(ctx context.Context, k copying) string {
	if k.air != wifiYes {
		return ""
	}
	k.joining.Store(true)
	if err := w.giveWifi(ctx, k.who, w.obeys(), k.wifi); err != nil {
		// The computer has the key now, so its words go no further than the page
		if err == errUnseen {
			w.note("nobody has seen whether it joined the Wi-Fi")
			return "unseen"
		}
		w.note("it has not joined the Wi-Fi")
		return upper(strings.TrimRight(err.Error(), ". ")) + "."
	}
	return "joined"
}
