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
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"bytesos/door"
)

// New programs from home, over the Wi-Fi of the house. Without this, each new version of what runs
// here needs somebody with a cable. Home gives this device a file from a short list, and nothing
// else. Nobody but home gets in, and this is off until the settings say "updates".
//
// A new start screen lies in data/new until the next one begins. Who begins it, and goes back to the
// built-in one when it is no good, is job-start of Second Shift. The part of this program is to say
// at each beginning that it has run well for five minutes, to end when home wants the new one and
// nobody needs the old one, and to end when it hangs.
type overAir struct {
	writes sync.WaitGroup // what is being written down beside the main loop
	root   string
	way    *Way   // its key, and the record. nil when there is none
	open   bool   // home may come
	sum    string // of the start screen that runs, when it is one from home
	built  int64  // when that was built
	bad    bool   // there is a newer one from home, and it did not work
	aside  bool   // there is one, it did once, and not any more

	one    sync.Mutex // one visitor at a time. It also guards the next two
	looked time.Time  // when it was written down last that home asks how things are
	sums   map[string]measured

	// only for the goroutine of the screen
	from, beat time.Time // since when it runs without standing still, and when it last went round
	born       time.Time // its first round
	lived      bool      // it has run for five minutes, and job-start knows
	told       time.Time // when it last tried to write that down on the storage
	sought     time.Time
	at         string // where it listens
	server     *http.Server
	over       chan bool // closed when that has ended
	why        string    // it cannot listen

	ring chan bool // something has changed that the screen should look at

	since time.Time
	round atomic.Int64 // how long after that the main loop went round last

	mu     sync.Mutex
	once   bool   // the one that runs has proved itself, now or at another beginning
	sure   bool   // now
	seen   bool   // by home, since it began
	rests  bool   // the screen
	needed string // why the one that runs cannot end now
	wants  bool   // home wants the new one to be used
}

// fromHome is where job-start says which one from home this is: its sum
const fromHome = "FROM_HOME"

// gift is a file that home may give, and where it belongs
type gift struct {
	dir, say string
	most     int64
}

var gifts = map[string]gift{
	"start":       {"data/new", "a new start screen", 64 << 20},
	"plug.img":    {"data/plug", "a new drive to start computers from", 512 << 20},
	"llama-pc-v2": {"data/model", "a new AI program for old computers", 128 << 20},
	"llama-pc-v3": {"data/model", "a new AI program for newer computers", 128 << 20},
}

const (
	coming     = ".coming" // behind the name of a file that is not there yet
	spare      = 64 << 20  // of the storage stay free, for settings and notes
	mostState  = 64 << 10  // of the log are read, and the last lines of that are told
	mostTold   = 40
	mostPart   = 30 * time.Minute // for one file
	mostAnswer = 30 * time.Second
)

// They are shorter in tests
var (
	proven     = 5 * time.Minute   // then a new one is a good one
	stoodStill = 150 * time.Second // the main loop goes round at least once a minute
	stuck      = 10 * time.Minute  // then it never will again. All that takes long runs beside it
	unseen     = 15 * time.Minute  // so long a new one waits for home to look at it
	unused     = 2 * time.Minute   // since the last finger
	silent     = 30 * time.Second  // in the middle of a file
	seekHouse  = 10 * time.Second

	today     = time.Now
	lasting   = stored
	airListen = listenAtHome
	freeAt    = func(dir string) (int64, error) {
		var s syscall.Statfs_t
		err := syscall.Statfs(dir, &s)
		return int64(uint64(s.Bavail) * uint64(s.Bsize)), err
	}
	// makeDrive does what has to be done before a computer can start from a new plug.img
	makeDrive = func() error {
		ctx, end := context.WithTimeout(context.Background(), 3*time.Minute)
		defer end()
		if b, err := exec.CommandContext(ctx, "/bin/plug", "check").CombinedOutput(); err != nil {
			return errors.New(printable(string(b)))
		}
		return nil
	}
	// endSelf ends this program as switching off does: what has just been pressed is written down
	// first, see newShelf
	endSelf = func() {
		syscall.Kill(os.Getpid(), syscall.SIGTERM)
		time.Sleep(10 * time.Second)
		os.Exit(1)
	}
)

func newOverAir(root string, conf Config, w *Way, sum string) *overAir {
	a := &overAir{root: root, way: w, built: door.When(built), open: conf.Updates && w != nil && w.home != "",
		sums: map[string]measured{}, ring: make(chan bool, 1), since: time.Now()}
	if conf.Updates && !a.open {
		log.Print("no programs from home: I know no home")
	}
	if aSum.MatchString(sum) {
		a.sum, a.once = sum, a.reads("data/new/start.good") == sum
	} else if s, _ := a.given(); s != "" {
		a.bad, a.aside = a.failed(s), a.putAside(s)
	}
	if a.open { // what was on its way when the power went
		for name, p := range gifts {
			os.Remove(filepath.Join(root, p.dir, name+coming))
		}
	}
	return a
}

var aSum = regexp.MustCompile(`^[0-9a-f]{64}$`)

func (a *overAir) reads(name string) string {
	b, _ := os.ReadFile(filepath.Join(a.root, name))
	return strings.TrimSpace(string(b))
}

// given is the start screen from home that lies here
func (a *overAir) given() (sum string, built int64) {
	fmt.Sscan(a.reads("data/new/start.sum"), &sum, &built)
	if !aSum.MatchString(sum) {
		return "", 0
	}
	return
}

// failed: job-start has gone back from it, and it never ran well. The last twenty are written down
func (a *overAir) failed(sum string) bool {
	return slices.Contains(strings.Fields(a.reads("data/new/start.bad")), sum)
}

// putAside: it ran well once and does not now, or home has never looked at it. Home may give it again
func (a *overAir) putAside(sum string) bool { return a.reads("data/new/start.aside") == sum }

func (a *overAir) note(what string) error {
	if a.way == nil {
		return errors.New("there is no record")
	}
	return a.way.note(what)
}

func day(built int64) string { return time.Unix(built, 0).Format("Jan 2, 2006") }

// says is the line on the page about this device
func (a *overAir) says() string {
	if a == nil || a.built == 0 {
		return ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case a.sum != "" && a.once:
		return "Its programs: from home, " + day(a.built)
	case a.sum != "":
		return "Its programs: from home, " + day(a.built) + ", on trial"
	case a.bad:
		return "Its programs: built in, " + day(a.built) + ". The new ones from home did not work."
	case a.aside:
		return "Its programs: built in, " + day(a.built) + ". The ones from home are put aside."
	}
	return "Its programs: built in, " + day(a.built)
}

func (a *overAir) rings() <-chan bool {
	if a == nil {
		return nil
	}
	return a.ring
}

// ---- what the screen does for it

// tendAir comes each time the main loop goes round. It says yes when this program ends
func (s *Screen) tendAir(now, touched time.Time) bool {
	a := s.air
	if a == nil {
		return false
	}
	a.lives(now)
	alone := a.alone(now)
	if a.open {
		a.listen(now)
	} else if !alone {
		return false
	}
	why := s.needed(now, touched)
	a.mu.Lock()
	a.rests, a.needed = s.resting, why
	wants := a.wants
	a.mu.Unlock()
	if !wants && !alone || why != "" || !a.one.TryLock() { // a file may be on its way
		return false
	}
	// From here on no visitor gets in
	if s.readCable(s.root); s.needed(now, touched) != "" {
		a.one.Unlock()
		return false
	}
	if wants {
		a.note("I end, so that the start screen from home can begin")
	} else if err := writeSafely(filepath.Join(a.root, "data/new/start.aside"), []byte(a.sum+"\n")); err != nil {
		log.Print("I cannot put this start screen aside: ", err)
		a.born = now // and again later
		a.one.Unlock()
		return false
	} else {
		a.note("home has not asked for me since I began, so I do not know whether it could ever replace me. I put myself aside, and the built-in start screen begins")
	}
	// job-start counts the ends. This one is no failure
	if err := os.WriteFile(filepath.Join(a.root, "tmp/start-over"), nil, 0o600); err != nil {
		log.Print("new programs: ", err)
	}
	if a.server != nil { // home still gets the answer that is on its way
		ctx, end := context.WithTimeout(context.Background(), 2*time.Second)
		defer end()
		a.server.Shutdown(ctx)
	}
	endSelf()
	return true
}

// lives: one from home proves itself anew at each beginning, when its main loop has gone round for
// five minutes without standing still. A clock outside would not see that it hangs. job-start ends
// one that does not get so far, and goes back when that happens twice.
func (a *overAir) lives(now time.Time) {
	if a.sum == "" {
		return
	}
	a.round.Store(int64(time.Since(a.since)))
	if a.born.IsZero() {
		a.born = now
		go a.watch(stuck, endSelf)
	}
	a.mu.Lock()
	sure, once, seen := a.sure, a.once, a.seen
	a.mu.Unlock()
	if sure {
		return
	}
	if a.beat.IsZero() || now.Sub(a.beat) > stoodStill {
		a.from = now
	}
	a.beat = now
	if !a.lived {
		if now.Sub(a.from) < proven {
			return
		}
		if err := os.WriteFile(filepath.Join(a.root, "tmp/start-lives"), []byte(a.sum+"\n"), 0o644); err != nil {
			log.Print("I cannot say that I live: ", err)
			return
		}
		a.lived = true
	}
	// One that home cannot reach could never be replaced over the Wi-Fi. So the first time home must
	// have looked at it. Later it may be anywhere: people carry it around
	if !once && !seen || now.Sub(a.told) < proven {
		return
	}
	a.told = now // when it cannot be written down now, then five minutes later
	a.writes.Go(func() { a.proves(once) })
}

// proves writes down that this one is good, and that the next beginning is again the first of two
func (a *overAir) proves(once bool) {
	var err error
	if !once {
		err = writeSafely(filepath.Join(a.root, "data/new/start.good"), []byte(a.sum+"\n"))
	}
	if err == nil {
		err = writeSafely(filepath.Join(a.root, "data/new/start.tries"), []byte(a.sum+" 0\n"))
	}
	if err != nil {
		log.Print("I cannot write down that this start screen is good: ", err)
		return
	}
	a.mu.Lock()
	a.once, a.sure = true, true
	a.mu.Unlock()
	if !once {
		a.note("the start screen from home, built " + day(a.built) + ", has run for five minutes, and home has seen it: it stays")
	}
}

// leaves: somebody switches this device off on its screen. So the screen works, and a short use now
// and then is no failure
func (a *overAir) leaves() {
	if a == nil || a.sum == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.once && !a.sure {
		a.writes.Go(func() { a.proves(true) })
	}
}

// alone: it runs well, but it is new, and home does not come to look at it
func (a *overAir) alone(now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lived && !a.once && !a.seen && now.Sub(a.born) >= unseen
}

// watch ends this program when its main loop stands still for ever. job-start begins it again.
// While the device sleeps, this clock stands still, too
func (a *overAir) watch(stuck time.Duration, end func()) {
	for range time.Tick(stuck / 10) {
		if time.Since(a.since)-time.Duration(a.round.Load()) > stuck {
			log.Print("the start screen hangs, so it ends")
			end()
			return
		}
	}
}

// needed says why this program cannot end now, or nothing
func (s *Screen) needed(now, touched time.Time) string {
	switch {
	case s.plug.Card != "" || s.plug.Off || s.helper.Card != "" || now.Sub(s.switching) < unused, s.air.onCable(): // or it is still looking at its drive
		return "I am on the cable of a computer"
	case s.copy.busy || len(s.fleet.hands) > 0:
		return "I am working on another computer"
	case s.making.busy():
		return "a program is being written"
	case s.once.busy():
		return "I am switching something"
	case s.lamps.busy != "":
		return "I am looking for a lamp"
	case s.tvs.works():
		return "I am speaking to a TV"
	case !s.asking.IsZero():
		return "somebody has asked something"
	case s.resting:
		return ""
	case now.Sub(touched) < unused:
		return "somebody is using me"
	case s.window.seen() && !s.atKept(), s.moves(now, time.Duration(s.conf.Rest)*time.Second): // a film or a timer. That ends when nobody touches it for long
		return "somebody may be looking at what moves on my screen"
	}
	return ""
}

// ---- the way in

// listenAtHome listens on the card with which this device is in the house, and on no other one:
// "plug" and "help" are the names of the cards towards a computer on the cable
func listenAtHome() (at string, listen func() (net.Listener, error), err error) {
	card, ip, err := inHouse(func(card string) bool {
		return strings.HasPrefix(card, "plug") || strings.HasPrefix(card, "help")
	})
	if err != nil {
		return "", nil, err
	}
	at = net.JoinHostPort(ip, strconv.Itoa(door.AirPort))
	return at, func() (net.Listener, error) {
		c := net.ListenConfig{Control: onlyOn(card)}
		return c.Listen(context.Background(), "tcp4", at)
	}, nil
}

// listen begins when the Wi-Fi is there, and again when the house gives this device another address
func (a *overAir) listen(now time.Time) {
	if now.Sub(a.sought) < seekHouse {
		return
	}
	a.sought = now
	at, listen, err := airListen()
	if a.server != nil {
		select {
		case <-a.over:
		default:
			if err == nil && at == a.at {
				return
			}
		}
		a.server.Close()
		a.server = nil
	}
	if err == nil {
		err = a.serve(listen)
	}
	if err == nil {
		a.at, a.why = at, ""
	} else if a.why != err.Error() { // the Wi-Fi can be away for long
		a.why = err.Error()
		log.Print("no programs from home: ", err)
	}
}

func (a *overAir) serve(listen func() (net.Listener, error)) error {
	conf, err := door.Config(a.way.key, door.Known(a.way.home))
	if err != nil {
		return err
	}
	l, err := listen()
	if err != nil {
		return err
	}
	h := &http.Server{ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 5 * time.Second, MaxHeaderBytes: 8 << 10, Handler: a,
		ErrorLog: log.New(io.Discard, "", 0)} // else a stranger who knocks again and again fills the log
	h.SetKeepAlivesEnabled(false)
	visitors := onlyFew(l, h, conf)
	over := make(chan bool)
	a.server, a.over = h, over
	go func() {
		defer close(over)
		if err := h.Serve(visitors); !errors.Is(err, http.ErrServerClosed) {
			log.Print("programs from home: ", err)
		}
	}()
	return nil
}

// refusal is an answer to home that says why not
type refusal struct {
	code int
	say  string
}

func (r refusal) Error() string { return r.say }

func (a *overAir) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	if !a.one.TryLock() {
		http.Error(rw, "I have another visitor", http.StatusConflict)
		return
	}
	defer func() {
		a.one.Unlock()
		select {
		case a.ring <- true:
		default: // it rings already
		}
	}()
	c := http.NewResponseController(rw)
	what := r.Method + " " + r.URL.Path
	c.SetReadDeadline(time.Now().Add(mostAnswer))
	if what != "PUT /part" && r.ContentLength != 0 || r.Header.Get("Upgrade") != "" {
		what = ""
	}
	say, err := "", error(refusal{http.StatusForbidden, "not through this door"})
	switch what {
	case "GET /state":
		say, err = a.state()
	case "PUT /part":
		r.Body = &patient{r.Body, c, time.Now().Add(mostPart)}
		say, err = a.take(r)
	case "POST /use":
		say, err = a.use()
	}
	c.SetWriteDeadline(time.Now().Add(mostAnswer))
	if err != nil {
		code := http.StatusInternalServerError
		if no := (refusal{}); errors.As(err, &no) {
			code = no.code
		}
		http.Error(rw, err.Error(), code)
		return
	}
	io.WriteString(rw, say)
}

// patient waits for a slow sender, but not for one that has gone
type patient struct {
	io.ReadCloser
	c   *http.ResponseController
	end time.Time
}

func (p *patient) Read(b []byte) (int, error) {
	t := time.Now().Add(silent)
	if t.After(p.end) {
		t = p.end
	}
	p.c.SetReadDeadline(t)
	n, err := p.ReadCloser.Read(b)
	if err == io.EOF { // all is here, and now home waits for me
		p.c.SetReadDeadline(time.Time{})
	}
	return n, err
}

// ---- a file from home

var errFull = refusal{http.StatusInsufficientStorage, "my storage is full"}

func (a *overAir) take(r *http.Request) (string, error) {
	name := r.URL.Query().Get("name")
	p, ok := gifts[name]
	if !ok {
		a.note(fmt.Sprintf("home wanted to give me a file that is not on my list: %.60q", name))
		return "", refusal{http.StatusForbidden, "I take no such file"}
	}
	sum, size := r.Header.Get("Sum"), r.ContentLength
	built, _ := strconv.ParseInt(r.Header.Get("Version"), 10, 64)
	dir := filepath.Join(a.root, p.dir)
	what := p.say
	if name == "start" {
		what += ", built " + day(built)
	}
	if err := a.may(name, sum, built, size, dir); err != nil {
		a.note("home wanted to give me " + what + ". I did not take it: " + err.Error())
		return "", err
	}
	if a.note("home gives me "+what) != nil {
		return "", refusal{http.StatusInsufficientStorage, "I cannot write down what I do, so I do not do it"}
	}
	file := filepath.Join(dir, name)
	defer os.Remove(file + coming)
	err := receive(file+coming, r.Body, size, sum)
	if err == nil && name == "start" {
		if at, e := door.Built(file + coming); e != nil {
			err = refusal{http.StatusBadRequest, e.Error()}
		} else if at != built {
			err = refusal{http.StatusBadRequest, "the program says that it was built at another time"}
		}
	}
	if err == nil {
		err = a.place(name, file, sum, built)
	}
	if errors.Is(err, syscall.ENOSPC) {
		err = errFull
		os.Remove(file + coming)    // settings and notes need the room now, and home may take minutes
		io.Copy(io.Discard, r.Body) // it hears the answer when it has sent all of it
	}
	if err != nil {
		a.note("that did not work: " + err.Error())
		return "", err
	}
	a.note("it is there")
	return "it is there\n", nil
}

// may says why this file is not taken, before anything is written
func (a *overAir) may(name, sum string, built, size int64, dir string) error {
	p := gifts[name]
	if !aSum.MatchString(sum) {
		return refusal{http.StatusBadRequest, "I need its sum"}
	}
	if size <= 0 || size > p.most {
		return refusal{http.StatusRequestEntityTooLarge, "that is no size for it"}
	}
	need := size + spare
	switch {
	case name == "start":
		if err := a.newer(sum, built); err != nil {
			return err
		}
	case a.onCable():
		return errOnCable
	case name == "plug.img":
		need += size // the drive is made from it
	default: // one that goes along with the model of this device, see mind.go
		if !strings.Contains(a.reads("data/model/sums")+"\n", ".gguf\n") {
			return refusal{http.StatusConflict, "I have no language model for that program yet"}
		}
	}
	if err := lasting(dir); err != nil {
		return refusal{http.StatusInsufficientStorage, err.Error()}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if free, err := freeAt(dir); err != nil {
		return err
	} else if free < need {
		return refusal{errFull.code, fmt.Sprintf("my storage is full: %d MB are free, and I need %d", free>>20, need>>20)}
	}
	return nil
}

var errOnCable = refusal{http.StatusConflict, "I am the drive of a computer just now"}

// onCable: a computer may read the drive, or is about to. See plug in Second Shift
func (a *overAir) onCable() bool {
	for _, n := range []string{"tmp/plug-on", "tmp/plug-off"} {
		if _, err := os.Stat(filepath.Join(a.root, n)); err == nil {
			return true
		}
	}
	busy := a.reads("tmp/plug.lock/pid")
	if busy == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(a.root, "proc", filepath.Base(busy)))
	return err == nil
}

// newer says why this start screen would never be used here
func (a *overAir) newer(sum string, built int64) error {
	own, err := door.Built(filepath.Join(a.root, "bin/start"))
	switch now := today(); {
	case err != nil:
		return refusal{http.StatusConflict, "I cannot tell which one is newer: my built-in one does not say when it was built"}
	case built <= own:
		return refusal{http.StatusConflict, "my built-in one is not older, it was built " + day(own)}
	case !knows(now): // then nobody can tell whether it comes from the future
		return refusal{http.StatusConflict, "I do not know yet what day it is"}
	case built > now.Add(24*time.Hour).Unix(): // it would win against every later one
		return refusal{http.StatusConflict, "it says that it was built in the future"}
	case a.failed(sum):
		return refusal{http.StatusConflict, "I have tried this one, and it did not work"}
	}
	return nil
}

func receive(file string, from io.Reader, size int64, sum string) error {
	f, err := os.OpenFile(file, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	in := &sender{Reader: io.LimitReader(from, size)}
	_, err = io.Copy(io.MultiWriter(f, h), in)
	if err == nil {
		err = f.Sync()
	}
	switch {
	case in.err != nil || err == nil && in.n != size:
		return refusal{http.StatusBadRequest, "it broke off in the middle"}
	case err != nil:
		return err
	case hex.EncodeToString(h.Sum(nil)) != sum:
		return refusal{http.StatusBadRequest, "it has another sum, so it is not what home has sent"}
	}
	return f.Close()
}

// sender remembers whether it was the sender that failed, and not the storage
type sender struct {
	io.Reader
	n   int64
	err error
}

func (c *sender) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	if c.n += int64(n); err != nil && err != io.EOF {
		c.err = err
	}
	return n, err
}

// place puts the file where it belongs, with the sum in the form in which others look for it
func (a *overAir) place(name, file, sum string, built int64) error {
	dir := filepath.Dir(file)
	switch name {
	case "start":
		if err := both(file, file+".sum", fmt.Sprintf("%s %d\n", sum, built)); err != nil {
			return err
		}
		for _, old := range []string{".aside", ".tries"} { // it may be the same one again
			if err := os.Remove(file + old); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
		return nil
	case "plug.img":
		if a.onCable() { // since a moment ago
			return errOnCable
		}
		if err := both(file, filepath.Join(dir, "plug.sha256"), sum+"  plug.img\n"); err != nil {
			return err
		}
		if err := makeDrive(); err != nil {
			return fmt.Errorf("it is there, but no computer can start from it: %w", err)
		}
		return nil
	}
	list := filepath.Join(dir, "sums")
	b, err := os.ReadFile(list)
	if err != nil {
		return err
	}
	all := ""
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if f := strings.Fields(l); len(f) != 2 || f[1] != name {
			all += l + "\n"
		}
	}
	return both(file, list, all+sum+"  "+name+"\n")
}

// both puts a file and the note with its sum in their places. Before that, all of it is on the
// storage, so a full one leaves everything as it was. When the power goes between the two, the sum
// is a wrong one, and nobody uses the file.
func both(file, note, say string) error {
	defer os.Remove(note + coming)
	f, err := os.OpenFile(note+coming, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.WriteString(f, say)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := errors.Join(os.Rename(file+coming, file), os.Rename(note+coming, note)); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(file))
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// use: home wants the start screen that it gave to run now. When this device starts again before
// that, it is used, too
func (a *overAir) use() (string, error) {
	err := func() error {
		sum, built := a.given()
		switch is, e := a.measure("data/new/start"); {
		case sum == "" || e != nil:
			return refusal{http.StatusConflict, "there is no new one"}
		case sum == a.sum:
			return refusal{http.StatusConflict, "it runs already"}
		case is != sum:
			return refusal{http.StatusConflict, "the new one is damaged"}
		case a.putAside(sum):
			return refusal{http.StatusConflict, "I have put it aside. Give it to me again"}
		default:
			return a.newer(sum, built)
		}
	}()
	if err != nil {
		a.note("home wants me to use its start screen. I do not: " + err.Error())
		return "", err
	}
	if a.note("home wants me to use its start screen as soon as nobody needs this one") != nil {
		return "", refusal{http.StatusInsufficientStorage, "I cannot write down what I do, so I do not do it"}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.wants = true
	if a.needed != "" {
		return "I will, but not yet: " + a.needed + "\n", nil
	}
	return "I will\n", nil
}

// ---- how things are

type measured struct {
	size int64
	at   time.Time
	sum  string
}

// measure gives the true sum of a file, and not only the one that somebody has written down. Home
// asks again and again, so it is done once for each file
func (a *overAir) measure(name string) (string, error) {
	f, err := os.Open(filepath.Join(a.root, name))
	if err != nil {
		return "", err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil || !i.Mode().IsRegular() {
		return "", errors.Join(err, fs.ErrInvalid)
	}
	if m := a.sums[name]; m.sum != "" && m.size == i.Size() && m.at.Equal(i.ModTime()) {
		return m.sum, nil
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	m := measured{i.Size(), i.ModTime(), hex.EncodeToString(h.Sum(nil))}
	a.sums[name] = m
	return m.sum, nil
}

// How this device is, for home
type airState struct {
	Built     int64             `json:"built"`      // the start screen that runs, in seconds since 1970
	FromHome  bool              `json:"from_home"`  // it is not the built-in one
	Confirmed bool              `json:"confirmed"`  // and has proved itself since it began
	BuiltIn   int64             `json:"built_in"`   // the one to go back to, 0 when it does not say
	New       int64             `json:"new"`        // the one that lies here, 0 when there is none
	NewFailed bool              `json:"new_failed"` // it did not work, so it is not used
	NewAside  bool              `json:"new_aside"`  // it is not used before home gives it again
	Wanted    bool              `json:"wanted"`     // home wants it to be used
	Needed    string            `json:"needed"`     // why that cannot be now
	Up        int64             `json:"up"`         // seconds since this device was started
	FreeMB    int64             `json:"free_mb"`    // of its storage, -1 when it is not there
	Battery   int               `json:"battery"`    // percent, -1 when it has none
	Rests     bool              `json:"rests"`      // the screen
	Sums      map[string]string `json:"sums"`       // of the files from the list that are here
	Log       []string          `json:"log"`
}

func (a *overAir) state() (string, error) {
	if time.Since(a.looked) > time.Hour { // it asks every few seconds while it waits for a new one
		if a.note("home asks how I am") != nil {
			log.Print("I cannot write down that home asks how I am")
		}
		a.looked = time.Now()
	}
	o := readOwn(a.root)
	s := airState{Built: a.built, FromHome: a.sum != "", Up: int64(o.Up / time.Second), Battery: o.Battery, FreeMB: -1, Sums: map[string]string{}, Log: a.lastWords()}
	s.BuiltIn, _ = door.Built(filepath.Join(a.root, "bin/start"))
	if free, err := freeAt(filepath.Join(a.root, "data")); err == nil && lasting(filepath.Join(a.root, "data")) == nil {
		s.FreeMB = free >> 20
	}
	for name, p := range gifts {
		if sum, err := a.measure(p.dir + "/" + name); err == nil {
			s.Sums[name] = sum
		}
	}
	if sum, built := a.given(); sum != "" {
		s.New, s.NewFailed, s.NewAside = built, a.failed(sum), a.putAside(sum)
	}
	a.mu.Lock()
	a.seen = true
	s.Confirmed, s.Rests, s.Wanted, s.Needed = a.sum != "" && a.sure, a.rests, a.wants, a.needed
	a.mu.Unlock()
	b, err := json.MarshalIndent(s, "", "  ")
	return string(b) + "\n", err
}

// lastWords is the end of the log, without the Wi-Fi of this device
func (a *overAir) lastWords() []string {
	f, err := os.Open(filepath.Join(a.root, "tmp/start.log"))
	if err != nil {
		return nil
	}
	defer f.Close()
	cut := false
	if i, err := f.Stat(); err == nil && i.Size() > mostState {
		f.Seek(-mostState, io.SeekEnd)
		cut = true
	}
	b, _ := io.ReadAll(io.LimitReader(f, mostState))
	said := string(b)
	if cut { // half a line could hide half a key
		_, said, _ = strings.Cut(said, "\n")
	}
	if a.way != nil {
		said = a.way.clean(said)
	}
	name, _, _ := strings.Cut(a.reads("data/settings/wifi.key"), "\n")
	all := strings.Split(strings.TrimSpace(said), "\n")
	all = all[max(0, len(all)-mostTold):]
	for i, l := range all {
		if hides(l, strings.TrimSpace(name)) {
			l = "a line with the name of my Wi-Fi"
		}
		all[i] = printable(l)
	}
	return all
}

// hides says whether the name of a network is in this line, as it is or in signs that stand for it
func hides(line, name string) bool {
	if name == "" {
		return false
	}
	line = strings.ToLower(line)
	quoted := strconv.QuoteToASCII(name)
	for _, n := range []string{name, quoted[1 : len(quoted)-1], hex.EncodeToString([]byte(name)), fmt.Sprintf("% x", name)} {
		if strings.Contains(line, strings.ToLower(n)) {
			return true
		}
	}
	return false
}
