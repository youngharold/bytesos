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
	"slices"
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

// visit is one talk with one phone. The person at this computer is asked whether
// both screens show the same digits.
func visit(h *helper, conn net.Conn, w *window, k person) error {
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), link.PersonTime)
	defer cancel()
	h.agree = func(ctx context.Context) bool { return k.scripts(ctx, w) }
	defer h.clear()
	l, err := link.Meet(conn, false)
	if err != nil {
		return err
	}
	w.plain("  Both screens show four digits. Here they are:\n\n      %c %c %c %c\n\n  Does the phone show the same? Type Y for yes, N for no, then Enter: ", l.Code[0], l.Code[1], l.Code[2], l.Code[3])
	if err := l.Same(func() bool { return k.yes(ctx) }); err != nil {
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

// person is whoever sits at this computer
type person interface {
	yes(ctx context.Context) bool                // whether both screens show the same digits
	scripts(ctx context.Context, w *window) bool // whether scripts may be used
}

// keyboard is what that person types
type keyboard struct {
	sync.Mutex
	lines []typed
	come  chan bool
	over  chan bool // there is nothing more to come
}

type typed struct {
	line string
	at   time.Time
}

func listenTo(in io.Reader) *keyboard {
	k := &keyboard{come: make(chan bool, 1), over: make(chan bool)}
	go func() {
		defer close(k.over)
		for l := bufio.NewScanner(in); l.Scan(); {
			k.Lock()
			if len(k.lines) < 100 {
				k.lines = append(k.lines, typed{strings.TrimSpace(l.Text()), time.Now()})
			}
			k.Unlock()
			select {
			case k.come <- true:
			default:
			}
		}
	}()
	return k
}

// after waits for the next line that was typed after a question was asked. What
// somebody has typed before is no answer to it.
func (k *keyboard) after(ctx context.Context, asked time.Time) (string, bool) {
	next := func() (string, bool) {
		k.Lock()
		defer k.Unlock()
		for len(k.lines) > 0 {
			l := k.lines[0]
			if k.lines = k.lines[1:]; !l.at.Before(asked) {
				return l.line, true
			}
		}
		return "", false
	}
	for {
		if s, ok := next(); ok {
			return s, true
		}
		select {
		case <-k.come:
		case <-k.over: // perhaps with a last line
			return next()
		case <-ctx.Done():
			return "", false
		}
	}
}

// yes: only a clear yes counts. Enter alone is no answer.
func (k *keyboard) yes(ctx context.Context) bool {
	asked := time.Now()
	for {
		s, ok := k.after(ctx, asked)
		if s != "" || !ok {
			return slices.Contains([]string{"y", "yes", "j", "ja", "o", "oui", "s", "si", "sí"}, strings.ToLower(s))
		}
	}
}

// scripts asks for a whole word, so that nobody allows this by chance
func (k *keyboard) scripts(ctx context.Context, w *window) bool {
	w.plain("%s", askScripts)
	asked := time.Now()
	s, _ := k.after(ctx, asked)
	w.plain("\n")
	return strings.EqualFold(s, "scripts")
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
