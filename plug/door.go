package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"bytesos/cable"
	"bytesos/door"
	"bytesos/programs/keep"
)

// doorway is how home works on this computer. The way in is the cable to the
// phone. The first phone that knocks is the one this computer was started from.
// Both show the same code, and the phone lets home in only after a person has
// compared the two. What home can do here: read what the kernel knows, ask what a
// Windows on the disk says about itself, get the files on it when somebody here says
// yes to that, and start another BytesOS in the memory.
// The disks stay locked.
type doorway struct {
	over func() bool                  // says that this door is closed for good
	old  bool                         // of a home that this computer had when it started
	made func(o Own, here, hand bool) // hears of an installation, see putOn
	how  func() cable.Way             // it started
	key  ed25519.PrivateKey
	root string
	// next starts another system
	next func(kernel, system, place string) error
	// hears what time it is at home, call gives this computer a name, and tag says what to
	// write down about both when it gets BytesOS from this home
	hears   func(said string, stays bool)
	tag     func(home string) tag
	call    func(name string) error
	rest    func(anyway bool) (listen []string, err error)             // switches this computer off
	obey    func(ctx context.Context, asker, home, phone string) error // from now on, see owner.go
	writing func() bool                                                // a disk is being written, so no other system may start now
	seen    func()                                                     // home was here
	news    func()                                                     // there is a code, or it has done its work
	// windows says how the Windows on its disk is
	windows func(ctx context.Context) (string, error)
	// files copies what people have on its disks, once somebody there has said yes
	files func(ctx context.Context, w io.Writer) (began bool, err error)
	// keep puts a new system on the disk of an installed computer
	keep func(kernel, system string) (place string, err error)
	// onDisk opens one disk for one job
	onDisk func(name, id string, do func(d disk, size int64) error) error

	// work is for programs of home, only on a computer on which BytesOS is installed
	work *workshop

	mu     sync.Mutex
	phone  ed25519.PublicKey
	busy   sync.Mutex
	disks  func() []Disk                      // of this computer, as it reports them
	bring  func() (s *workshop, never string) // for the phone's AI, see hand.go
	friend ed25519.PublicKey                  // the phone that put BytesOS there, see friends in lasting.go
	stays  bool                               // an installed computer: its key is on its disk and belongs to nobody else
	waits  bool                               // for a yes at the keyboard, see invite.go
	sent   map[string]bool                    // away, by the person there
	secret string                             // at the window, for the numbers of invite.go
	showed int                                // how many of them somebody has seen
	// for the code, see door.Code
	own, other, shown string
	in                bool // the person has said yes to the code
	said              bool // the same at the window, and now the other door opens
	runs              int
	air               *air                                                                         // the computer's own Wi-Fi
	far               *far                                                                         // and its stronger AI
	programs          *keep.Programs                                                               // and what an AI has written for somebody here
	receive           func(ctx context.Context, l keep.Program, most int) (name string, err error) // tries it and keeps it, when there are fewer than that
	join              func(n network, proved bool, home string) (trial bool, err error)            // see hardware.join
}

// lets in everybody as long as there was no first one, and then only that one.
// Who it is, is decided in first, when the other end has proved its key.
func (d *doorway) lets(k ed25519.PublicKey) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return (d.phone == nil || d.phone.Equal(k) || d.isFriend(k) || d.isHub(k)) && !d.sent[string(k)]
}

// mine is the key of this door, nil as long as it has none
func (d *doorway) mine() ed25519.PrivateKey {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.key
}

// whom names the one that has been let in
func (d *doorway) whom() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return door.Name(d.phone)
}

func (d *doorway) first(k ed25519.PublicKey) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.waits { // only digits on the screen take the place there, see meetOne
		return (d.phone == nil || d.phone.Equal(k)) && len(k) == ed25519.PublicKeySize && !d.sent[string(k)]
	}
	if d.phone == nil && len(k) == ed25519.PublicKeySize && !d.sent[string(k)] {
		d.phone = append(ed25519.PublicKey(nil), k...)
	}
	return d.phone != nil && d.phone.Equal(k)
}

// meet makes the code together with the phone. Without a number it answers with
// the promise, with one it shows what it had promised. The number of tries is
// small, so that nobody in between can go on until a code fits.
func (d *doorway) meet(who ed25519.PublicKey, number string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	me := door.Public(d.key)
	if d.waits {
		return d.meetOne(me, who, number)
	}
	switch {
	case !d.phone.Equal(who):
		return "", errors.New("one after the other")
	case number == "":
		if d.own == "" || d.other != "" {
			if d.runs++; d.runs > 5 {
				return "", errors.New("too many tries, restart this computer")
			}
			d.own, d.other = door.Random(), ""
		}
		return door.Commit(me, d.phone, d.own), nil
	case d.own == "" || d.other != "" && d.other != number || len(number) != 43:
		return "", errors.New("one after the other")
	}
	if d.other == "" {
		d.other, d.shown, d.in = number, door.Code(me, d.phone, d.own, number), false
		if d.news != nil {
			go d.news()
		}
	}
	return d.own, nil
}

// code is empty as long as no phone has knocked
func (d *doorway) code() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.shown
}

// agreed is what the first request for anything means: before a person has said yes
// to the code, neither the phone nor home asks for more than /hello and /meet
func (d *doorway) agreed() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.shown == "" {
		return
	}
	d.shown, d.in = "", true
	if d.news != nil {
		go d.news()
	}
}

// quiet says that nothing big is coming in through this door
func (d *doorway) quiet() bool {
	if d == nil {
		return true
	}
	if !d.busy.TryLock() {
		return false
	}
	d.busy.Unlock()
	return true
}

func (d *doorway) isIn() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.in
}

// What says which one of many this computer is, what belongs to its owner, what
// other programs have in their memory, and what disturbs a chip when it is read
var private = regexp.MustCompile(`^/proc/\d+(/|$)|/ata_device/[^/]+/id$|/(resource\d.*|rom|vpd|nvram|nvmem|mem|efivars|msr|eeprom|edid|pubek)(/|$)|/[^/]*(serial|uuid|wwid|wwn|eui|nguid|asset|machine_id|boot_id|uniq|ppin|vpd_pg|nqn|address(es|_mask)?$|phys_(port|switch)_id|cid$|MSDM|SLIC|iBFT|NBFT|smbios|DMI$)[^/]*$`)

const (
	mostKernel = 64 << 20
	mostSystem = 256 << 20
	mostFile   = 16 << 20
)

// open says whether home may read this: what the kernel tells about the
// machine, and nothing that lies on a disk.
func open(name string) bool {
	if name == "/sys/firmware/efi/efivars" || strings.HasPrefix(name, "/sys/firmware/efi/efivars/SecureBoot-") {
		return true
	}
	for _, top := range []string{"/proc/", "/sys/"} {
		if strings.HasPrefix(name+"/", top) {
			// No memory, no kernel messages that are gone after reading, no switches
			if private.MatchString(name) {
				return false
			}
			for _, no := range []string{"/proc/bus/pci", "/proc/kcore", "/proc/kmsg", "/proc/sysrq-trigger", "/proc/self", "/proc/thread-self", "/proc/1/", "/sys/kernel/debug", "/sys/kernel/tracing", "/sys/kernel/security", "/sys/firmware/dmi/entries"} {
				if strings.HasPrefix(name+"/", strings.TrimSuffix(no, "/")+"/") {
					return false
				}
			}
			return true
		}
	}
	return false
}

func (d *doorway) handler(report, log func() []byte, all func(io.Writer) error) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /meet", func(w http.ResponseWriter, r *http.Request) {
		s, err := d.meet(door.Other(r.TLS), r.URL.Query().Get("number"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		io.WriteString(w, s)
	})
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "BytesOS\n") })
	mux.HandleFunc("GET /report", func(w http.ResponseWriter, r *http.Request) { w.Write(report()) })
	mux.HandleFunc("GET /disks", func(w http.ResponseWriter, r *http.Request) {
		if d.disks == nil || r.Header.Get(door.Hand) == "" {
			http.Error(w, "only for the person at the phone", http.StatusForbidden)
			return
		}
		type asked struct { // with the end of its number, so that nobody takes one for the other
			Disk
			End string `json:"end,omitempty"`
		}
		all := []asked{}
		for _, x := range d.disks() {
			all = append(all, asked{x, x.End})
		}
		json.NewEncoder(w).Encode(all)
	})
	mux.HandleFunc("GET /log", func(w http.ResponseWriter, r *http.Request) { w.Write(nameless(log())) })
	mux.HandleFunc("GET /machine", func(w http.ResponseWriter, r *http.Request) {
		if err := all(w); err != nil {
			panic(http.ErrAbortHandler)
		}
	})
	mux.HandleFunc("GET /windows", func(w http.ResponseWriter, r *http.Request) {
		if d.windows == nil {
			http.NotFound(w, r)
			return
		}
		s, err := d.windows(r.Context())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		io.WriteString(w, s)
	})
	mux.HandleFunc("GET /files", func(w http.ResponseWriter, r *http.Request) {
		if d.files == nil {
			http.NotFound(w, r)
			return
		}
		if began, err := d.files(r.Context(), w); began && err != nil {
			panic(http.ErrAbortHandler) // home has to see that this was not all
		} else if err != nil {
			http.Error(w, err.Error(), http.StatusForbidden)
		}
	})
	mux.HandleFunc("GET /file", func(w http.ResponseWriter, r *http.Request) {
		name := path.Clean("/" + r.URL.Query().Get("path"))
		// A link may lead anywhere, so the end of it counts
		real, err := filepath.EvalSymlinks(filepath.Join(d.root, name))
		if err != nil {
			http.Error(w, "no such file", http.StatusNotFound)
			return
		}
		if !open(name) || !open("/"+strings.TrimLeft(strings.TrimPrefix(real, d.root), "/")) {
			http.Error(w, "home may read /proc and /sys, and not all of them", http.StatusForbidden)
			return
		}
		i, err := os.Stat(real)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		if i.IsDir() {
			es, _ := os.ReadDir(real)
			var ls []string
			for _, e := range es {
				l := e.Name()
				if to, err := os.Readlink(filepath.Join(real, l)); err == nil {
					l += " -> " + to
				} else if e.IsDir() {
					l += "/"
				}
				ls = append(ls, l)
			}
			sort.Strings(ls)
			io.WriteString(w, strings.Join(ls, "\n")+"\n")
			return
		}
		if !i.Mode().IsRegular() {
			http.Error(w, "that is no ordinary file", http.StatusForbidden)
			return
		}
		most := int64(mostFile)
		if filepath.Base(real) == "config" { // some chips hang when more is read
			most = 64
		}
		b, err := readFor(real, most, 5*time.Second)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		if filepath.Base(real) == "uevent" || strings.HasSuffix(real, "/bus/input/devices") {
			b = nameless(secret.ReplaceAll(b, nil)) // a keyboard may have a number of its own
		}
		w.Write(b)
	})
	mux.HandleFunc("PUT /disk", func(w http.ResponseWriter, r *http.Request) {
		if !d.busy.TryLock() {
			http.Error(w, "another one is on its way", http.StatusConflict)
			return
		}
		defer d.busy.Unlock()
		defer debug.FreeOSMemory() // the image is not needed any more, and an AI may come next
		name, err := d.settle(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		io.WriteString(w, name+"\n")
	})
	mux.HandleFunc("PUT /name", func(w http.ResponseWriter, r *http.Request) {
		if d.call == nil || !d.stays {
			http.Error(w, "only a computer on which BytesOS is installed can keep a name", http.StatusConflict)
			return
		}
		name := aLabel(r.URL.Query().Get("name"))
		if name == "" {
			http.Error(w, "that is no name", http.StatusBadRequest)
			return
		}
		if err := d.call(name); err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		io.WriteString(w, name+"\n")
	})
	mux.HandleFunc("PUT /off", func(w http.ResponseWriter, r *http.Request) {
		if d.rest == nil || !d.stays {
			http.Error(w, "only a computer on which BytesOS is installed can be switched off from home", http.StatusConflict)
			return
		}
		if !d.busy.TryLock() {
			http.Error(w, "another one is on its way", http.StatusConflict)
			return
		}
		listen, err := d.rest(r.URL.Query().Get("anyway") == "yes")
		if err != nil {
			d.busy.Unlock() // otherwise it is the last thing that this door does
			how := http.StatusConflict
			if errors.Is(err, errOnlyButton) {
				how = http.StatusPreconditionRequired
			}
			http.Error(w, err.Error(), how)
			return
		}
		io.WriteString(w, strings.Join(listen, "\n"))
	})
	mux.HandleFunc("PUT /system", func(w http.ResponseWriter, r *http.Request) {
		if !d.busy.TryLock() {
			http.Error(w, "another one is on its way", http.StatusConflict)
			return
		}
		defer d.busy.Unlock()
		if err := d.take(r); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		io.WriteString(w, "it starts\n")
	})
	if d.receive != nil {
		mux.HandleFunc("PUT /program", d.given)
	}
	if d.obey != nil && d.stays {
		mux.HandleFunc("PUT /owner", d.handOverTo)
	}
	if d.work != nil {
		d.work.handle(mux, &d.busy)
		d.handlePool(mux)
	} else if d.bring != nil {
		d.hand(mux)
	}
	if d.air != nil {
		d.air.handle(mux, d.join)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := door.Other(r.TLS)
		if d.isHub(who) { // one way is open to it, and nothing else, see pool.go
			if r.Method+" "+r.URL.Path != "GET "+carryPath || d.over != nil && d.over() {
				http.Error(w, "only its home may do that", http.StatusForbidden)
				return
			}
			d.carry(w, r)
			return
		}
		friend := d.isFriend(who)
		if !friend && !d.first(who) {
			http.Error(w, "another phone was here first", http.StatusForbidden)
			return
		}
		if friend && !friends[r.Method+" "+r.URL.Path] {
			http.Error(w, "only its home may do that", http.StatusForbidden)
			return
		}
		if d.stays && d.over != nil && d.over() { // somebody else has it since a moment ago
			http.Error(w, "this computer obeys another home now", http.StatusForbidden)
			return
		}
		if d.stays {
			w.Header().Set("Stays", "yes") // it will have this name after a restart too
			if !friend {
				w.Header().Set(door.Obeys, "yes")
			}
			if d.seen != nil && !friend { // a new system has to prove that home reaches it
				d.seen()
			}
		}
		if r.URL.Path != "/hello" && r.URL.Path != "/meet" {
			if d.waits {
				notYet(w)
				return
			}
			// The phone itself is not its home: what somebody wants there says nothing about the code
			if !friend && r.Header.Get(door.Hand) == "" {
				d.agreed()
			}
			if s := r.Header.Get(door.Clock); s != "" && d.hears != nil && !friend {
				d.hears(s, d.stays)
			}
		}
		mux.ServeHTTP(w, r)
	})
}

// readFor gives up on files that never answer
func readFor(name string, bytes int64, most time.Duration) ([]byte, error) {
	type got struct {
		b   []byte
		err error
	}
	c := make(chan got, 1)
	go func() {
		f, err := os.Open(name)
		if err != nil {
			c <- got{nil, err}
			return
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, bytes+1))
		if int64(len(b)) > bytes {
			if b = b[:bytes]; bytes == mostFile {
				err = errors.New("this file is too long")
			}
		}
		c <- got{b, err}
	}()
	select {
	case g := <-c:
		return g.b, g.err
	case <-time.After(most):
		return nil, errors.New("this file does not answer")
	}
}

// take reads a kernel and a system for it, one behind the other, and starts
// them only when every byte is the one that home has sent.
var errBusy = errors.New("a disk is being written")

func (d *doorway) take(r *http.Request) error {
	if d.writing != nil && d.writing() { // at the end it would be on the disk already, and come with the next start
		return errBusy
	}
	dir, err := os.MkdirTemp(filepath.Join(d.root, "run"), "next")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	part := func(name string, most int64) (string, error) { return receive(r, dir, name, most) }
	// It lies in memory three times for a moment
	if n := available(text(d.root, "proc/meminfo")); n > 0 && r.ContentLength > int64(n)<<20/4 {
		return fmt.Errorf("it is too large, only %d MB of memory are free", n)
	}
	kernel, err := part("kernel", mostKernel)
	if err != nil {
		return err
	}
	system, err := part("system", mostSystem)
	if err != nil {
		return err
	}
	if !d.stays { // else the next system finds the key where this one did
		if err := d.handOver(system); err != nil {
			return err
		}
	}
	place := "memory"
	if d.stays {
		place = byHome
	}
	if r.URL.Query().Get("keep") != "" {
		if d.keep == nil {
			return errors.New("BytesOS is not installed on this computer")
		}
		if d.writing != nil && d.writing() { // it began while the new system came
			return errBusy
		}
		if place, err = d.keep(kernel, system); err != nil {
			return err
		}
	}
	if d.over != nil && d.over() {
		return errMoved
	}
	return d.next(kernel, system, place)
}

var errOnlyButton = errors.New("no network card of it can listen while it is off, so only its button could start it again. To switch it off all the same, say: off anyway")

var errMoved = errors.New("this computer has got a new home. It has to start again first")

// settle installs BytesOS on one disk of this computer. The phone lets this
// through only after a person has said yes to this very disk. The answer is the
// name of the new device: it has a key of its own, and obeys the home that the
// phone names. The phone itself may see it later.
func (d *doorway) settle(r *http.Request) (string, error) {
	if d.onDisk == nil {
		return "", errors.New("only through the phone, after a yes")
	}
	home := r.URL.Query().Get("home")
	if k, err := base64.RawURLEncoding.DecodeString(home); err != nil || len(k) != ed25519.PublicKeySize {
		return "", errors.New("whom should it obey?")
	}
	if n := memory(text(d.root, "proc/meminfo")); n > 0 && r.ContentLength > int64(n)<<20/2 {
		return "", fmt.Errorf("it is too large for a computer with %d MB", n)
	}
	dir, err := os.MkdirTemp(filepath.Join(d.root, "run"), "next")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	file, err := receive(r, dir, "image", mostSystem)
	if err != nil {
		return "", err
	}
	image, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	os.Remove(file) // it lies in memory too
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	own, is := Own{Key: base64.RawURLEncoding.EncodeToString(key.Seed()), Home: home}, tag{}
	if p := d.whom(); p != home && r.Header.Get(door.Hand) != "" { // home has let nobody else in
		own.Phone = p
	}
	if d.tag != nil { // before the disk is erased
		is = d.tag(home)
	}
	return door.Name(pub), d.putOn(r.URL.Query().Get("disk"), r.URL.Query().Get("id"), image, own, is, false, r.Header.Get(door.Hand) != "")
}

// putOn takes the image of any BytesOS drive, also that of a stick. here says that
// somebody at this computer's own keyboard wants it, and hand that they have the phone in it.
func (d *doorway) putOn(name, id string, image []byte, own Own, is tag, here, hand bool) error {
	if err := forDisk(image); err != nil {
		return fmt.Errorf("%w. Nothing was changed", err)
	}
	how := cable.Way{Number: 1}
	if d.how != nil { // it starts from its disk as it has started now
		how = d.how()
	}
	if err := setWay(image, how); err != nil {
		return fmt.Errorf("%w. Nothing was changed", err)
	}
	var size int64
	took := false // the programs that somebody has made here
	also := func(to disk, keep int64) error {
		if is != (tag{}) {
			if err := putTag(to, keep, own, is); err != nil {
				return err
			}
		}
		if n, ok := d.air.brought(); ok { // so it stays in the Wi-Fi when the stick is gone
			if err := putAir(to, keep, own, n); err != nil {
				return err
			}
		}
		if s, ok := d.far.brought(); ok {
			if err := putFar(to, keep, own, s); err != nil {
				return err
			}
		}
		if all, ok := d.programs.Brought(); ok {
			if err := putLittles(to, size, keep, own, all); err == nil {
				took = true
			} else if !errors.Is(err, errSmall) {
				return err
			}
		}
		return nil
	}
	return d.onDisk(name, id, func(to disk, all int64) error {
		size = all
		err := install(to, size, bytes.NewReader(image), int64(len(image)), own, also)
		if err == nil && took {
			d.programs.Belong(own.Key, false)
		}
		if err == nil && d.made != nil {
			d.made(own, here, hand)
		}
		return err
	})
}

// receive reads one file and keeps it only when every byte is the one that was sent.
func receive(r *http.Request, dir, name string, most int64) (string, error) {
	n, err := strconv.ParseInt(r.URL.Query().Get(name), 10, 64)
	if err != nil || n < 1 || n > most {
		return "", fmt.Errorf("the size of the %s: %q", name, r.URL.Query().Get(name))
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(f, h), r.Body, n); err != nil {
		return "", fmt.Errorf("the %s ended early: %w", name, err)
	}
	if hex.EncodeToString(h.Sum(nil)) != r.URL.Query().Get(name+"-sum") {
		return "", errors.New("the " + name + " arrived damaged")
	}
	return f.Name(), nil
}

// handOver puts the key of this computer and the name of its phone behind the
// system that starts next. So it is the same computer for the phone, and nobody
// has to walk there and say yes once more.
func (d *doorway) handOver(system string) error {
	f, err := os.OpenFile(system, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	i, err := f.Stat()
	if err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	at := int(i.Size())
	b := door.Put(nil, at, "door.next", door.Name(ed25519.PublicKey(d.key.Seed()))+" "+door.Name(d.phone)+" "+strings.ReplaceAll(d.shown, " ", "-")+"\n", 0o100600)
	if n, ok := d.air.brought(); ok {
		w, err := json.Marshal(n)
		if err != nil {
			return err
		}
		b = door.Put(b, at, "wifi.next", string(w), 0o100600)
	}
	if s, ok := d.far.brought(); ok {
		w, err := json.Marshal(s)
		if err != nil {
			return err
		}
		b = door.Put(b, at, "far.next", string(w), 0o100600)
	}
	if all, ok := d.programs.Brought(); ok {
		w, err := json.Marshal(all)
		if err != nil {
			return err
		}
		b = door.Put(b, at, "programs.next", string(w), 0o100600)
	}
	b = door.End(b, at)
	_, err = f.Write(b)
	return err
}

// takeOver is the other side of it, and makes the file go away.
func (d *doorway) takeOver() {
	file := filepath.Join(d.root, "door.next")
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	os.Remove(file)
	f := append(strings.Fields(string(b)), "", "", "")
	s, err1 := base64.RawURLEncoding.DecodeString(f[0])
	p, err2 := base64.RawURLEncoding.DecodeString(f[1])
	if err1 == nil && err2 == nil && len(s) == ed25519.SeedSize && len(p) == ed25519.PublicKeySize {
		d.key, d.phone, d.shown = ed25519.NewKeyFromSeed(s), p, strings.ReplaceAll(f[2], "-", " ")
		d.in = d.shown == ""
	}
}

// serve runs until the network card is gone
func (d *doorway) serve(own *net.IPAddr, h http.Handler, end <-chan bool) error {
	l, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: own.IP, Zone: own.Zone, Port: door.Port})
	if err != nil {
		return err
	}
	return d.serveOn(l, h, end)
}

func (d *doorway) serveOn(l net.Listener, h http.Handler, end <-chan bool) error {
	defer l.Close()
	conf, err := door.Config(d.key, d.lets)
	if err != nil {
		return err
	}
	// A new system is large and an old port slow, so only the beginning has a limit
	idle := 2 * time.Minute
	if d.waits { // anybody may come in there, so nobody may just stand around
		l, idle = &crowd{Listener: l}, 10*time.Second
	}
	s := http.Server{Handler: h, TLSConfig: conf, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: idle, MaxHeaderBytes: 8 << 10, ErrorLog: quiet,
		TLSNextProto: map[string]func(*http.Server, *tls.Conn, http.Handler){}}
	go func() { <-end; s.Close() }()
	return s.ServeTLS(l, "", "")
}

const mostGuests = 100

// crowd lets in as many as there is room for. When it is full, the one that has been
// there longest goes, because the real home may be the newest.
type crowd struct {
	net.Listener
	mu  sync.Mutex
	all []net.Conn
}

func (c *crowd) Accept() (net.Conn, error) {
	n, err := c.Listener.Accept()
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.all) >= mostGuests {
		c.all[0].Close()
		c.all = c.all[1:]
	}
	g := &guest{Conn: n, from: c}
	c.all = append(c.all, g.Conn)
	return g, nil
}

type guest struct {
	net.Conn
	from *crowd
}

func (g *guest) Close() error {
	g.from.mu.Lock()
	if i := slices.Index(g.from.all, g.Conn); i >= 0 {
		g.from.all = slices.Delete(g.from.all, i, i+1)
	}
	g.from.mu.Unlock()
	return g.Conn.Close()
}
