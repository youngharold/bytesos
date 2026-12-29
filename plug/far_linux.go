package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"bytesos/internet"
	"bytesos/outside"
)

const (
	onAsk   = "on-ask"
	askUser = 60202
	askRoom = "/run/ask"
	roots   = "/etc/ssl/certs/ca-certificates.crt" // who says that somebody is who he says he is
)

// farOrder is one question for the helper that carries it outside
type farOrder struct {
	Strong        strong
	Names, Clocks []netip.Addr
	Text          string
	Most          time.Duration // how long the answer may take
}

type farAnswer struct{ Text, Error string }

// askFar sends a text that a person has seen and said yes to
func askFar(ctx context.Context, w *way, s strong, text string) (string, error) {
	said, err := askRaw(ctx, w, s, text)
	return plainText(said), err
}

// askRaw gives back every letter of the answer. That is not for a screen.
func askRaw(ctx context.Context, w *way, s strong, text string) (string, error) {
	o := farOrder{Strong: s, Text: text}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(300 * time.Millisecond) {
		yes := false
		if o.Names, o.Clocks, yes = w.out(); yes {
			break
		}
		if time.Now().After(end) || ctx.Err() != nil {
			return "", errors.New("This computer has no way into the internet. Is its cable in, or has it joined a Wi-Fi?")
		}
	}
	o.Most = 5 * time.Minute
	if end, ok := ctx.Deadline(); ok {
		o.Most = max(time.Until(end)-10*time.Second, time.Second) // so that it can still say that this took too long
	}
	b, err := json.Marshal(o)
	if err != nil {
		return "", err
	}
	h := helper{mode: onAsk, room: askRoom, user: askUser, group: "ask", share: "100000 100000"}
	if err := h.lend(roots); err != nil {
		return "", err
	}
	c, group, err := h.ready(b)
	if err != nil {
		return "", err
	}
	defer group.Close()
	out, err := c.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := c.Start(); err != nil {
		return "", err
	}
	stop := context.AfterFunc(ctx, func() { c.Process.Kill() })
	defer stop()
	var a farAnswer
	err = json.NewDecoder(io.LimitReader(out, 1<<20)).Decode(&a)
	c.Process.Kill()
	c.Wait()
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		return "", errors.New("The part that asks has ended without an answer.")
	case a.Error != "":
		return "", errors.New(plainText(a.Error))
	}
	return a.Text, nil
}

// lend puts a copy of one file into the helper's world
func (h helper) lend(file string) error {
	to := h.room + file
	if _, err := os.Stat(to); err == nil {
		return nil
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(to[:strings.LastIndexByte(to, '/')], 0o755); err != nil {
		return err
	}
	return os.WriteFile(to, b, 0o444)
}

// farMain is the helper. It has no right at all, but it may speak to the internet.
func farMain() {
	var a farAnswer
	end := func(err error) {
		if err != nil {
			a.Error = err.Error()
		}
		json.NewEncoder(os.Stdout).Encode(a)
		os.Exit(0)
	}
	var o farOrder
	if err := json.NewDecoder(os.Stdin).Decode(&o); err != nil {
		end(err)
	}
	if err := lockHelper(askUser, slices.Concat(airAsks, []int{syscall.SYS_CONNECT, syscall.SYS_OPENAT, syscall.SYS_FSTAT, syscall.SYS_NEWFSTATAT, syscall.SYS_PREAD64, syscall.SYS_LSEEK, syscall.SYS_GETPEERNAME, syscall.SYS_UNAME}),
		[]kind{{of: syscall.AF_INET}}, nil); err != nil {
		end(fmt.Errorf("it could not be locked in: %w", err))
	}
	m, err := o.Strong.model()
	if err != nil {
		end(err)
	}
	m.Dialer = &net.Dialer{Timeout: 10 * time.Second, Resolver: internet.Resolver(o.Names)}
	off := time.Duration(0)
	m.Now = func() time.Time { return time.Now().Add(off) }
	ctx, stop := context.WithTimeout(context.Background(), o.Most)
	defer stop()
	ask := func() error {
		var err error
		a.Text, err = m.Ask(ctx, o.Text)
		return err
	}
	// An old computer may think that it is the year 2009. Then nobody can prove who he
	// is, so it asks for the time. That is only for this question: the clock stays.
	clock := func() error {
		whom := []string{}
		for _, c := range o.Clocks {
			if c.IsValid() {
				whom = append(whom, c.String())
			}
		}
		t, err := internet.Time(context.Background(), m.Dialer, append(whom, internet.PublicClock), notBefore(time.Now()), born().AddDate(20, 0, 0))
		if err != nil {
			return outside.NoTime
		}
		off = time.Until(t)
		return nil
	}
	secure := strings.HasPrefix(m.URL, "https:")
	if secure && time.Now().Before(born()) {
		if err := clock(); err != nil {
			end(err)
		}
	}
	if err = ask(); errors.Is(err, outside.NoTime) && off == 0 && clock() == nil {
		err = ask()
	}
	end(err)
}

// strongHere lets somebody choose a stronger AI and type its key
func (h *hardware) strongHere(f *face, x *far, w *way) error {
	now := x.now()
	n := f.ask(whichStrong(now.name()), patience, nil)
	if n == escape || n == "" {
		return nil
	}
	if strings.TrimSpace(n) == "0" && now != (strong{}) {
		if _, err := h.keepFar(x, strong{}); err != nil {
			return err
		}
		w.set(false)
		h.again()
		f.ask(sheet("It is forgotten", "The key is gone from this computer.", "Press Enter to go on."), patience, nil)
		return nil
	}
	i, ok := chosen(n, len(outside.Companies)+1)
	if !ok {
		return nil
	}
	var s strong
	name, model := "", "" // of the company, and one that it has
	if i < len(outside.Companies) {
		c := outside.Companies[i]
		s.Company, name, model = c.ID, c.Name, c.Model
	} else {
		for why := ""; s.URL == ""; {
			a := f.ask(whichAddress(why), patience, nil)
			if a == escape || a == "" {
				return nil
			}
			var err error
			if s.URL, err = typedURL(a); err != nil {
				why = capital(err.Error()) + "."
			}
		}
	}
	for why := ""; model == ""; {
		a := strings.TrimSpace(f.ask(whichModel(name, why), patience, nil))
		if a == escape || a == "" {
			return nil
		}
		if named(a) {
			s.Model, model = a, a
		} else {
			why = "That is no name of a model."
		}
	}
	for why := ""; ; {
		a := f.ask(whichKey(name, why, s.Company != ""), patience, nil)
		if a == escape || a == "" && s.Company != "" {
			return nil
		}
		s.Key = strings.TrimSpace(a)
		err := s.check()
		if err == nil {
			break
		}
		why = capital(err.Error()) + "."
	}
	name = s.name()
	w.set(true)
	_, err := waiting(f, name, "I ask "+name+".", func(ctx context.Context) (string, error) { return askFar(ctx, w, s, tryIt) })
	if errors.Is(err, context.Canceled) {
		w.set(x.now() != strong{})
		return nil
	}
	if err != nil {
		w.set(x.now() != strong{})
		return fmt.Errorf("%s has not answered the test question. %w Nothing was kept", name, err)
	}
	stays, err := h.keepFar(x, s)
	if err != nil {
		w.set(x.now() != strong{})
		return err
	}
	h.again()
	what := "The choice"
	if s.Key != "" {
		what = "The key"
	}
	how := what + " stays on the disk of this computer until you press K again and choose 0."
	if !stays {
		how = what + " is only in the memory, until this computer is switched off. If you put BytesOS on its disk before that, it goes there too."
	}
	f.ask(sheet("It works", name+" has answered a test question. "+how, "Press Enter to go on, and then S to ask it something."), patience, nil)
	return nil
}

// waiting shows that something takes a while. Esc ends it.
func waiting(f *face, name, what string, do func(ctx context.Context) (string, error)) (string, error) {
	return waitingFor(6*time.Minute, f, name, what+" That can take a minute or two.", do)
}

func waitingFor(most time.Duration, f *face, name, what string, do func(ctx context.Context) (string, error)) (string, error) {
	ctx, stop := context.WithTimeout(context.Background(), most)
	defer stop()
	var over atomic.Bool
	var said string
	var err error
	go func() {
		defer over.Store(true)
		defer func() { // nothing here may end the first program
			if r := recover(); r != nil {
				note("waiting for %s: %v", name, r)
				err = errors.New("something here is broken. The log has more about it")
			}
		}()
		said, err = do(ctx)
	}()
	for !over.Load() {
		if f.ask(sheet("One moment", what+" Esc stops it."), most+time.Minute, over.Load) == escape {
			stop()
			for !over.Load() {
				time.Sleep(50 * time.Millisecond)
			}
			return "", context.Canceled
		}
	}
	return said, err
}

// askHere is a talk with it. first may be a question that was typed on the start screen.
func (h *hardware) askHere(f *face, x *far, w *way, facts, first string) error {
	s := x.now()
	m, err := s.model()
	if err != nil || s == (strong{}) {
		return nil
	}
	t := talk{facts: plainText(facts)}
	q := typed(first)
	if q == "" {
		q = typed(f.ask(sheet("Ask "+s.name(), "What do you want to know? Type it and press Enter. Esc goes back."), patience, nil))
	}
	for q != "" && q != escape {
		if r := []rune(q); len(r) > mostAsked {
			q = string(r[:mostAsked])
		}
		text := mayGo(f.at, t, q, s.name(), m)
		if text == "" {
			return nil
		}
		said, err := waiting(f, s.name(), "I ask "+s.name()+".", func(ctx context.Context) (string, error) { return askFar(ctx, w, s, text) })
		if errors.Is(err, context.Canceled) {
			return nil
		}
		if err != nil {
			return errors.New(strings.TrimSuffix(err.Error(), "."))
		}
		t.all = append(t.all, [2]string{q, said})
		all := leaves(said)
		for i, p := range all {
			if q = typed(f.ask(theAnswer(s.name(), p, i+1, len(all)), patience, nil)); q == escape {
				return nil
			}
		}
	}
	return nil
}

// at asks one of these questions. gone says that nobody is there any more.
func (f *face) at(question string) (answer string, gone bool) {
	began := time.Now()
	a := f.ask(question, patience, nil)
	return a, a == "" && time.Since(began) >= patience
}

// guestOf says that the phone or a stick started this computer, and that it did not
// make this installation. Then the choice on that disk is none of its business: it does
// not use it, and does not change it either.
func (h *hardware) guestOf(own Own) bool {
	made := h.made.Load()
	return h.led.Load() && (made == nil || *made != own.Key)
}

// keepFar writes it to the disk of an installation, like keepAir
func (h *hardware) keepFar(x *far, s strong) (stays bool, err error) {
	_, own, err := ownHome("/sys", "/dev")
	if err != nil {
		return false, err
	}
	if own.Key == "" || h.guestOf(own) {
		x.put("", s, true)
		return false, nil
	}
	wrote, name, err := h.ownDisk(func(o Own) bool { return o.Key == own.Key }, func(d disk, _, at int64, own Own) error {
		return putFar(d, at, own, s)
	})
	if wrote {
		h.did.Store(&name)
	}
	if err == nil {
		x.put(own.Key, s, false)
	}
	return true, err
}

func farOf(disk string, own Own) (strong, error) {
	f, err := os.Open("/dev/" + disk)
	if err != nil {
		return strong{}, err
	}
	defer f.Close()
	at, err := keepsAt(f)
	if err != nil {
		return strong{}, err
	}
	return getFar(f, at, own)
}
