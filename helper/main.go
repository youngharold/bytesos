// The helper: a small program for the computer of somebody who asked for help.
// It comes from the phone over the cable, looks, repairs what a person has
// agreed to on the phone, and leaves. See docs/helper.md.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"time"

	"bytesos/phone/link"
)

// window is the computer's own screen
type window struct {
	sync.Mutex
	io.Writer
}

func (w *window) say(s string) {
	w.Lock()
	defer w.Unlock()
	fmt.Fprintf(w.Writer, "%s  %s\n", time.Now().Format("15:04"), s)
}

func (w *window) plain(s string, a ...any) {
	w.Lock()
	defer w.Unlock()
	fmt.Fprintf(w.Writer, s, a...)
}

const greeting = `
  BytesOS helper

  This program came from the phone on the cable. It looks for what is wrong with
  this computer. It changes something only after a yes on the phone, and it shows
  here everything that it does.

  To stop it, say goodbye on the phone or pull the cable. Nothing of it stays.
  Please do not close this window while a repair is running.

`

// visit is one talk with one phone. same asks the person at this computer
// whether both screens show the same digits.
func visit(h *helper, conn net.Conn, w *window, same func() bool) error {
	defer conn.Close()
	defer h.clear()
	l, err := link.Meet(conn, false)
	if err != nil {
		return err
	}
	w.plain("  Both screens show four digits. Here they are:\n\n      %c %c %c %c\n\n  Does the phone show the same? Type Y for yes, N for no, then Enter: ", l.Code[0], l.Code[1], l.Code[2], l.Code[3])
	if err := l.Same(same); err != nil {
		return err
	}
	w.plain("\n")
	w.say("Connected with the phone.")
	return h.serve(l)
}

// lookAtAll is for trying the helper without a phone. It only looks.
func lookAtAll(h *helper, out io.Writer) error {
	for i := range actions {
		if x := &actions[i]; !x.Fix {
			ctx, cancel := context.WithTimeout(context.Background(), lookTime)
			began := time.Now()
			f := h.look(ctx, x)
			cancel()
			b, err := json.MarshalIndent(struct {
				link.Found
				Seconds float64 `json:"seconds"`
			}{f, float64(time.Since(began).Milliseconds()) / 1000}, "", "  ")
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "%s\n", b)
		}
	}
	return nil
}

// yes reads the answer of a person: only a clear yes counts. Enter alone is no
// answer.
func yes(in io.Reader) bool {
	for l := bufio.NewScanner(in); l.Scan(); {
		switch strings.ToLower(strings.TrimSpace(l.Text())) {
		case "":
			continue
		case "y", "yes", "j", "ja", "o", "oui", "s", "si", "sí":
			return true
		}
		return false
	}
	return false
}

func ended(err error) string {
	switch {
	case err == nil:
		return "Finished. Nothing of me stays here."
	case errors.Is(err, io.EOF), errors.Is(err, net.ErrClosed):
		return "The phone is gone, so I end. Nothing of me stays here."
	}
	return "I end: " + err.Error() + "."
}
