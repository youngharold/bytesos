// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"bytesos/door"
)

// "Copy yourself." This device puts BytesOS on the disk of the computer on its cable, with
// nobody else's help: it has the drive, and the computer lets the first phone in. A person
// says yes to one disk here, after they have read what is on it. See ../docs/plug.md.

// aDisk is one of the computer, as that says it
type aDisk struct {
	ID, Name, Model, Kind, Contents, Health, Why, End string

	GB         int
	Raid, Fits bool
}

func (d aDisk) is() string {
	s := fmt.Sprintf("%d GB %s", d.GB, d.Kind)
	if d.Model != "" {
		s += ", " + d.Model
	}
	return printable(s)
}

func (d aDisk) on() string {
	if d.Contents == "" {
		return "nothing that I know"
	}
	return printable(d.Contents)
}

// which tells it from another one of the same kind
func (d aDisk) which() string {
	if d.End == "" {
		return printable(d.Name)
	}
	return printable(d.Name + ", its number ends with " + d.End)
}

// ails is what somebody should know before they choose it
func (d aDisk) ails() string {
	var all []string
	if d.Health == "failing" || d.Health == "worn" {
		all = append(all, printable("This disk is "+d.Health+": "+strings.TrimRight(d.Why, ".")+"."))
	}
	if d.Raid {
		all = append(all, "It belongs together with other disks. Without it the files on them may be lost, too.")
	}
	return strings.Join(all, " ")
}

// calls is what a person calls a computer of this maker and model
func calls(maker, model string) string {
	if s := strings.TrimSpace(printable(maker + " " + model)); s != "" {
		return s
	}
	return "A computer"
}

type copying struct {
	who     string // the computer
	label   string // what a person calls it
	called  string // and in the list, where there may be another one like it
	other   string // which has got a new name now
	disks   []aDisk
	asked   *aDisk    // on this one?
	at      time.Time // since when the question is there
	busy    bool
	size    int64
	sent    *atomic.Int64
	radio   bool         // it could join a Wi-Fi
	wifi    wifi         // which one
	air     int          // wifiYes or wifiNo, when somebody has been asked
	joining *atomic.Bool // BytesOS is on it, and now it tries
	joined  string       // "joined", or why not
	stays   string       // why the small AI does not go along
	mind    mind         // the small AI goes along, when it can live there
	job     []byte
	files   []string
	moving  *moving // on its way
	minded  string  // "yes", or why not
	say     string  // what came of it
	lost    bool    // it is not in the list of this device
	done    bool
	name    string // who it is now
	stop    context.CancelCauseFunc
	moved   int64 // so much, the last time that somebody looked
	movedAt time.Time
}

const mostCopying = 30 * time.Minute // an old computer writes and reads some fifty megabytes

// near is the way to the computer on the cable, for this device itself
func (w *Way) near(who string) (*http.Client, error) {
	w.mu.Lock()
	known := who != "" && w.computer == who
	w.mu.Unlock()
	if !known {
		return nil, errors.New("that is another computer than a moment ago")
	}
	c, err := w.to(func() string { w.mu.Lock(); defer w.mu.Unlock(); return w.at }, door.Known(who))
	if err == nil {
		c.Transport = byHand{c.Transport}
	}
	return c, err
}

// byHand says that this comes from whoever holds this device, and not from home through it
type byHand struct{ http.RoundTripper }

func (b byHand) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set(door.Hand, "yes")
	return b.RoundTripper.RoundTrip(r)
}

func (b byHand) CloseIdleConnections() {
	if c, ok := b.RoundTripper.(interface{ CloseIdleConnections() }); ok {
		c.CloseIdleConnections()
	}
}

// disksOf asks the computer itself
func disksOf(ctx context.Context, c *http.Client) (all []aDisk, err error) {
	ctx, end := context.WithTimeout(ctx, 30*time.Second)
	defer end()
	q, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://plug/disks", nil)
	if err != nil {
		return nil, err
	}
	res, err := c.Do(q)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, errors.New("it answers " + res.Status)
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&all)
	return all, err
}

// obeys is the home of a computer that gets BytesOS from here: without one, this device is all that it has
func (w *Way) obeys() string {
	if w.home == "" {
		return door.Name(door.Public(w.key))
	}
	return w.home
}

// copyTo puts the drive on this disk and returns the name of the new device. A person here has
// said yes to it. When anything about the disk is different from what they have read, nothing happens.
// others are the names of the computers that it knows already: a new one has a new name.
func (w *Way) copyTo(ctx context.Context, who string, d aDisk, drive string, others []string, sent *atomic.Int64) (name string, err error) {
	c, err := w.near(who)
	if err != nil {
		return "", err
	}
	defer c.CloseIdleConnections()
	now, err := disksOf(ctx, c)
	if err != nil {
		return "", err
	}
	if !d.Fits || !slices.Contains(now, d) {
		return "", errors.New("something about that disk has changed since you read about it. Nothing was written")
	}
	f, err := os.Open(drive)
	if err != nil {
		return "", errors.New("I have no drive to copy")
	}
	defer f.Close()
	h := sha256.New()
	size, err := io.Copy(h, f)
	if err != nil {
		return "", err
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	// See tools/put-plug.sh of Second Shift
	if b, err := os.ReadFile(strings.TrimSuffix(drive, ".img") + ".sha256"); err != nil {
		log.Print("copy: nothing says how the drive should be: ", err)
	} else if !strings.HasPrefix(string(b), hex.EncodeToString(h.Sum(nil))) {
		return "", errors.New("my drive is damaged. Nothing was written")
	}
	about := "the disk " + d.is() + " (" + printable(d.Name) + "), on it " + d.on()
	if err := w.note("a person said YES here to " + about); err != nil {
		return "", errors.New("I cannot write down what I do, so I do not do it")
	}
	its := false
	defer func() {
		if err != nil {
			if why := err.Error(); its {
				w.note("BytesOS did not get onto it") // what the computer has said is for the page only
			} else {
				w.note("BytesOS did not get onto it: " + why)
			}
			return
		}
		w.note("BytesOS is on it now, as " + name)
	}()
	v := url.Values{"disk": {d.Name}, "id": {d.ID}, "home": {w.obeys()}, "image": {strconv.FormatInt(size, 10)}, "image-sum": {hex.EncodeToString(h.Sum(nil))}}
	r, err := http.NewRequestWithContext(ctx, http.MethodPut, "https://plug/disk?"+v.Encode(), counted{f, sent})
	if err != nil {
		return "", err
	}
	r.ContentLength = size
	res, err := c.Do(r)
	if err != nil {
		log.Print("copy: ", err)
		return "", errors.New("it does not answer any more. Its disk may be half written, so do it once more")
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 500))
	said := strings.TrimSpace(printable(string(b)))
	switch {
	case err != nil:
		return "", errors.New("it has not finished its answer")
	case res.StatusCode != http.StatusOK:
		its = true
		return "", errors.New("it says: " + w.clean(said))
	case !door.Good(said):
		return "", errors.New("it does not say who it is now")
	case slices.Contains(others, said):
		return "", errors.New("it says that it is another one of your computers, and that cannot be")
	}
	return said, nil
}

type counted struct {
	io.Reader
	n *atomic.Int64
}

func (c counted) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	c.n.Add(int64(n))
	return n, err
}

// later is where whatever takes its time tells the screen what came of it
func (s *Screen) later() chan func(*Screen) {
	if s.help.later == nil {
		s.help.later = make(chan func(*Screen), 64)
	}
	return s.help.later
}

func (s *Screen) drive() string { return filepath.Join(s.root, "data/plug/plug.img") }

// copies says whether BytesOS can go from here onto the computer on the cable
func (s *Screen) copies() bool {
	if s.computer == nil || s.door == nil {
		return false
	}
	_, who, _ := s.door.state()
	return who != "" && (s.computer.fits || s.copy.who == who && (s.copy.busy || s.copy.done))
}

// beginCopy opens the page and asks the computer for its disks
func (s *Screen) beginCopy() {
	_, who, _ := s.door.state()
	if s.at().page != "copy" {
		s.open(visit{page: "copy"})
	}
	if who == "" || s.copy.busy || s.copy.who == who && s.copy.done {
		return
	}
	s.copy = copying{who: who, label: s.computer.label}
	if n, ok := s.ownWifi(); ok {
		s.copy.wifi, s.copy.radio = n, s.computer.radio
	}
	w, later := s.door, s.later()
	m, has := s.ownMind()
	cores, mb := s.computer.cores, s.computer.mb
	go func() {
		var all []aDisk
		c, err := w.near(who)
		if err == nil {
			all, err = disksOf(context.Background(), c)
			c.CloseIdleConnections()
		}
		var job []byte
		var files []string
		stays := ""
		if err == nil && has {
			var no error
			if job, files, no = w.thinks(context.Background(), who, m, cores, mb); no != nil {
				log.Print("copy: the AI stays here: ", no)
				stays = no.Error()
			}
		}
		later <- func(s *Screen) {
			if s.copy.who != who || s.copy.busy || s.copy.disks != nil {
				return
			}
			if err != nil {
				log.Print("copy: ", err)
				s.copy.say = "The computer does not tell me about its disks. Go back and try again."
				return
			}
			s.copy.mind, s.copy.job, s.copy.files, s.copy.stays = m, job, files, stays
			s.copy.disks = slices.DeleteFunc(all, func(d aDisk) bool { return !d.Fits })
			if len(s.copy.disks) == 0 {
				s.copy.say = "It has no disk that BytesOS can go on."
			}
		}
	}()
}

// copyNow is the yes of a person
func (s *Screen) copyNow(d aDisk) {
	i, err := os.Stat(s.drive())
	if err != nil {
		s.copy.say = "I have no drive to copy."
		return
	}
	most, end := context.WithTimeout(context.Background(), mostCopying)
	ctx, stop := context.WithCancelCause(most)
	k := copying{who: s.copy.who, label: s.copy.label, asked: &d, busy: true, size: i.Size(), sent: new(atomic.Int64), stop: stop,
		wifi: s.copy.wifi, air: s.copy.air, joining: new(atomic.Bool), mind: s.copy.mind, job: s.copy.job, files: s.copy.files, moving: new(moving), movedAt: time.Now()}
	s.copy = k
	w, later, drive := s.door, s.later(), s.drive()
	var others []string
	for _, m := range s.ours() {
		others = append(others, m.Name)
	}
	go func() {
		defer end()
		name, err := w.copyTo(ctx, k.who, d, drive, others, k.sent)
		joined, minded := "", ""
		if err == nil {
			later <- func(s *Screen) { // whatever comes now, it is one of ours
				var err error
				if s.copy.called, s.copy.other, err = s.adds(mine{Name: name, Label: k.label, Since: time.Now().Unix()}); err != nil {
					log.Print("computers: ", err)
					s.copy.lost = true
				}
			}
			joined = w.joins(ctx, k)
			if k.job != nil {
				minded = "yes"
				if err := w.giveMind(ctx, k); err != nil {
					minded = "My small AI did not get onto it: " + upper(strings.TrimRight(err.Error(), ". ")) + "."
					if errors.Is(err, errEnds) || errors.Is(err, errAsleep) {
						minded = upper(err.Error()) + "."
					}
					w.note("my small AI does not work there")
				}
			}
		}
		later <- func(s *Screen) {
			s.copy.busy, s.help.wake = false, true
			if s.at().page != "copy" {
				s.open(visit{page: "copy"})
			}
			if err != nil {
				s.copy.say = upper(strings.TrimRight(err.Error(), ". ")) + "."
				return
			}
			s.copy.done, s.copy.name, s.copy.joined, s.copy.minded = true, name, joined, minded
			// Without the drive the computer starts again by itself, from its own disk. So nobody
			// has to come back for that. While home works there, a person takes this device off
			if _, who, open := s.door.state(); !open && who == k.who { // and not another one that has come meanwhile
				s.setPlug("off")
			}
		}
	}()
}

const mostSilent = 45 * time.Second

// tendCopy ends it when this device is no plug any more, or when the computer has gone: it does
// not answer, and nothing has moved since then for a while. A slow one that writes has not gone
func (s *Screen) tendCopy(gone bool) {
	if k := &s.copy; k.busy {
		if n := k.sent.Load() + k.moving.sent.Load(); n != k.moved || s.computer != nil {
			k.moved, k.movedAt = n, time.Now()
		}
		if !gone && s.computer == nil && time.Since(k.movedAt) > mostSilent {
			k.stop(errAway)
		}
	}
	switch {
	case gone && s.copy.busy:
		s.copy.stop(errStopped)
	case gone && s.at().page != "copy":
		s.copy = copying{}
	}
}

func (s *Screen) copyButton(c *canvas) {
	r := rect{margin + 924, c.h - 450, min(c.w-2*margin-924, 900), 150}
	if c.w < c.h {
		r = rect{margin, c.h - 1000, min(c.w-2*margin, 900), 150}
	}
	say, about := "Put BytesOS on it", false
	what := "BytesOS"
	if s.copy.brings() {
		what = "Its AI"
	}
	if s.door != nil {
		_, who, _ := s.door.state()
		about = who != "" && who == s.copy.who // and not one that was on the cable before
	}
	switch {
	case about && s.copy.busy:
		say = what + " goes on it: " + s.copy.percent()
	case about && s.copy.done:
		say = "BytesOS is on it"
	}
	s.choice(c, r, say, about && (s.copy.busy || s.copy.done), func(s *Screen) { s.beginCopy() })
}

func (k copying) percent() string {
	sent, size := k.far()
	return fmt.Sprintf("%d %%", min(100, sent*100/max(1, size)))
}

// far is how much of what is on its way now has arrived: BytesOS first, then the AI
func (k copying) far() (sent, size int64) {
	if k.brings() {
		return k.moving.sent.Load(), k.moving.size.Load()
	}
	if k.sent != nil {
		sent = k.sent.Load()
	}
	return sent, k.size
}

func (k copying) brings() bool { return k.moving != nil && k.moving.size.Load() > 0 }

func (s *Screen) copyPage(c *canvas) {
	wide, y := c.w-2*margin, 0
	write := func(k rgb, t string) {
		for _, l := range c.lines("body", t, wide, 5) {
			c.text("body", margin, y, k, l)
			y += 72
		}
		y += 24
	}
	main := rect{margin, c.h - 270, min(wide, 900), 150}
	k := &s.copy
	switch {
	case s.computer == nil && !k.busy && !k.done || k.who == "":
		y = s.head(c, "Put BytesOS on it", "", grey) + 120
		write(white, "There is no computer on my cable that runs BytesOS.")
	case k.done:
		y = s.head(c, "BytesOS is on it", "done", paint["ok"]) + 120
		// It answers in the house already while the system from this device still runs there
		v, on := s.fleet.seen[k.name]
		on = on && !v.is.led
		if on {
			write(paint["ok"], "It has started from its own disk and answers me. It needs me no more.")
			if s.plug.Card == "" {
				s.second(c, "Look at it", func(s *Screen) {
					s.fleet.sure = ""
					s.open(visit{page: "our", check: s.copy.name})
				})
			}
		} else if s.plug.Card != "" { // home still works there
			write(white, "Take me off the computer. After some seconds it starts by itself, from its own disk.")
		} else {
			write(white, "It starts again by itself now, from its own disk and without me. You can take me off.")
		}
		if k.called != "" && !k.lost && !strings.EqualFold(k.called, strings.TrimSpace(k.label)) {
			if k.other != "" {
				write(white, "\""+strings.TrimSpace(k.label)+"\" is on my list already. That one is \""+k.other+"\" from now on, and this one is \""+k.called+"\".")
			} else {
				write(white, "I know more of this kind. In my list this one is \""+k.called+"\".")
			}
		}
		if k.joined == "joined" {
			write(paint["ok"], "It is in my Wi-Fi, too.")
		} else if k.joined == "unseen" {
			write(grey, "I could not see whether it joined my Wi-Fi. If it has the key, it may still do that after its start.")
		} else if k.joined != "" {
			write(paint["down"], "It could not join my Wi-Fi: "+k.joined+" On a network cable I find it all the same.")
		}
		if k.minded == "yes" {
			write(paint["ok"], "My small AI is on it, too. Ask it at its own screen.")
		} else if k.minded != "" {
			write(paint["down"], k.minded)
		}
		if again := "Should another system or an empty screen show up there, plug me in once more."; k.lost {
			write(paint["down"], "I could not write it into my list, so I will not find it by myself. "+again)
		} else if !on {
			write(grey, "I say so here when it answers in my network. "+again)
		}
		// Its own USB shell comes back only then: that computer must not get it
		if s.plug.Card == "" && s.plug.Power && !s.loose {
			break
		}
		s.choice(c, main, "You are off", true, func(s *Screen) {
			if s.plug.Card != "" {
				s.setPlug("off")
			} else {
				s.setPlug("home")
			}
			s.copy = copying{}
			s.way = []visit{{page: "home"}, {page: "plug"}}
		})
	case k.busy:
		y = s.head(c, "Put BytesOS on it", k.percent(), white) + 120
		write(white, "It goes on this disk: "+k.asked.is()+".")
		if n := k.sent.Load(); k.brings() {
			write(white, "BytesOS is on it. Now my small AI goes there, too.")
			if k.moving.sent.Load() >= k.moving.size.Load() {
				write(white, "The computer writes it onto its disk. On an old one that takes some minutes.")
			}
		} else if k.joining.Load() {
			write(white, "BytesOS is on it. Now it joins my Wi-Fi.")
		} else if n < k.size {
			write(white, "I am sending it.")
		} else {
			write(white, "The computer writes it and reads every byte of it again. On an old one that takes some minutes.")
		}
		sent, size := k.far()
		c.fill(rect{margin, y, wide, 12}, faint)
		c.fill(rect{margin, y, int(int64(wide) * min(size, sent) / max(1, size)), 12}, accent)
		y += 120
		write(paint["down"], "Leave me on its cable.")
	case k.say != "":
		y = s.head(c, "Put BytesOS on it", "", grey) + 120
		write(paint["down"], k.say)
		s.choice(c, main, "Go back", true, func(s *Screen) {
			s.copy = copying{}
			s.back()
		})
	case k.disks == nil:
		y = s.head(c, "Put BytesOS on it", "", grey) + 120
		write(grey, "One moment…")
	case k.asked != nil && k.radio && k.air == 0:
		y = s.head(c, "Its Wi-Fi?", "", white) + 120
		s.wifiPage(c, k.wifi, main, write)
	case k.asked != nil:
		d := *k.asked
		y = s.head(c, "Erase this disk?", "", white) + 120
		write(white, "BytesOS goes on this disk: "+d.is()+" ("+d.which()+").")
		write(white, "On it now: "+d.on()+".")
		write(paint["down"], "Everything on it will be gone for good.")
		if a := d.ails(); a != "" {
			write(paint["down"], a)
		}
		if k.job != nil {
			write(grey, "My small AI goes along.")
		} else if k.stays != "" {
			write(grey, "My small AI stays here: "+strings.TrimRight(k.stays, ". ")+".")
		}
		if d.Contents == "BytesOS" { // see contents in ../plug/look.go
			write(grey, "BytesOS was put on it before. If you go on, it forgets its home, if it has one, and the small programs on it.")
		} else if d.Contents != "" {
			write(grey, "To keep files from it, save them first: \"Its screen\", and there \"Save its files\".")
		}
		s.choice(c, main, "No, leave it", true, func(s *Screen) {
			if s.copy.air != 0 && time.Since(s.copy.at) < 700*time.Millisecond { // the second half of a double tap on the page before
				return
			}
			s.copy = copying{}
			s.back()
		})
		// The same place as for the question of home, where no other page has anything
		s.choice(c, rect{margin, c.h - pick(c.w < c.h, 630, 450), min(wide, 900), 150}, "Yes, erase it", false, func(s *Screen) {
			if time.Since(s.copy.at) > time.Second {
				s.copyNow(d)
			}
		})
	default:
		y = s.head(c, "Which disk?", s.copy.label, grey) + 30
		columns, high := 1, 200
		if c.w > c.h {
			columns = 2
		}
		w := (wide - 40*(columns-1)) / columns
		room := (c.h - pick(c.w < c.h, 630, 450) - 60 - y) / high * columns // nothing lies where the yes will be
		for i, d := range k.disks {
			if i == room {
				break
			}
			r := rect{margin + i%columns*(w+40), y + i/columns*high, w, high - 20}
			c.text("title", r.x, r.y+80, white, c.cut("title", d.is(), w))
			at, k := d.which()+". ", grey
			if a := d.ails(); a != "" {
				at, k = at+a, paint["down"]
			} else {
				at += "On it: " + d.on()
			}
			c.text("small", r.x, r.y+140, k, c.cut("small", at, w))
			c.fill(rect{r.x, r.y + r.h, w, 2}, faint)
			s.touchable(c, r, func(s *Screen) { s.copy.asked, s.copy.at = &d, time.Now() })
		}
		if len(k.disks) > room {
			for i, l := range c.lines("small", "It has more disks. You can choose them at its own screen: \"Its screen\", and there \"Install BytesOS\".", wide, 3) {
				c.text("small", margin, c.h-pick(c.w < c.h, 630, 450)+i*52, grey, l)
			}
		}
	}
}
