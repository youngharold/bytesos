package main

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"strings"
	"time"

	"bytesos/door"
)

const invited = 10 * time.Minute

// guestNow is the home that this start belongs to when there is no phone: a stick
// has its name, or somebody has let it in at the keyboard.
func (h *hardware) guestNow() ed25519.PublicKey {
	if k := h.guest.Load(); k != nil {
		return *k
	}
	return nil
}

// letIn opens the window
func (h *hardware) letIn(f *face, d *doorway) error {
	name, own, err := ownHome("/sys", "/dev")
	if err != nil {
		return err
	}
	key := d.mine()
	if name != "" {
		if key, err = own.unowned(); err != nil {
			return err
		}
	} else if key == nil {
		return errors.New("this computer has just been started. Try it again in a minute")
	}
	w := invitation(key, name != "")
	h.window.Store(w)
	defer h.window.Store(nil)
	for end := time.Now().Add(invited); time.Now().Before(end); {
		if code := w.code(); code != "" {
			// Only what somebody has typed is a no. An empty Enter may still have been
			// for the page before
			a := f.ask(isItYours(code), max(time.Until(end), time.Minute), func() bool { return w.code() != code })
			if strings.TrimSpace(a) == "" {
				continue
			}
			if !isYes(a, "yes") {
				w.noTo(code)
				continue
			}
			who, ok := w.yesTo(code)
			if !ok {
				continue
			}
			if name == "" {
				if err := d.welcome(who); err != nil {
					return err
				}
				h.guest.Store(&who)
			} else {
				if err := h.rememberOf(func(o Own) bool { return o.Key == own.Key }, func(o Own) Own {
					if o.Key == own.Key && o.Home == "" {
						o.Home = door.Name(who)
					}
					return o
				}); err != nil {
					return fmt.Errorf("its name could not be written down: %w", err)
				}
				h.made.Store(&own.Key) // and so it may come in at once, not only after the next start
			}
			h.again()
			return nil
		}
		how := ways()
		if f.ask(comeIn(how, w.sentAway()), time.Until(end), func() bool { return w.code() != "" || ways() != how || time.Now().After(end) }) == escape {
			return nil
		}
	}
	return errors.New("nobody came in ten minutes")
}

// ways says how a home could reach this computer
func ways() string {
	some := ""
	for _, c := range cards("/sys") {
		if c.Name == "" || c.Kind == "plug" {
			continue
		}
		if text("/sys/class/net", c.Name, "carrier") == "1" {
			return "It is on the network."
		}
		some = c.Kind
	}
	switch some {
	case "":
		return "THERE IS NO NETWORK CARD that I have a driver for, so nobody can come in."
	case "Wi-Fi":
		return "IT IS IN NO WI-FI, so nobody can come in. Press Esc and then W."
	}
	return "THERE IS NO CABLE IN ITS NETWORK CARD, or nothing at the other end."
}
