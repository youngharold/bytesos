// SPDX-License-Identifier: GPL-2.0-only

// reach is how home works on a computer that was started from the plug. It goes
// through the phone, and only after somebody there has said yes.
package main

import (
	"bufio"
	"bytes"
	"cmp"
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
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"bytesos/cable"
	"bytesos/door"
)

const help = `reach  works on a computer that was started from the plug, through the phone

  reach find                  which computers with BytesOS are there now
  reach new                   get to know a computer that was started from a
                              stick of this home, see tools/make-stick.sh, or
                              has got BytesOS from it at its own screen
  reach add KEY "Kitchen laptop"   get to know a computer that a phone of this
                              home has put BytesOS on. KEY is what reach find
                              shows for it, and the page "Your computers" of
                              that phone
  reach name                  who home is: write this into the phone's
                              start.json as "door"
  reach start DRIVE.IMG       start an old computer over its network cable, without
                              the phone and without a stick: out/plug.img. The
                              next one that asks its network for a start gets
                              it, or only the one whose card you name:
                              reach start DRIVE.IMG 00:11:22:33:44:55
  reach wake "Kitchen laptop" start it over the network cable, when it is off
                              and its BIOS allows that
  reach off                   switch it off. BytesOS must be installed there. When
                              home cannot start it again it stays on, and needs:
                              reach off anyway
  reach hello                 is the door open?
  reach report                what the computer says about itself
  reach log                   what its kernel says
  reach windows               what a Windows on its disk says about itself:
                              blue screens, trouble with the disk, and so on.
                              It only reads
  reach save FOLDER           a copy of what people have on the disks of an old
                              Windows. Somebody there has to say yes
  reach program FILE          a small program, for example from programs/try. The
                              computer tries it and puts it into its list
  reach file /sys/...         one file or folder of what the kernel knows
  reach machine FILE.tgz      all of that, without serial numbers
  reach system KERNEL SYSTEM  start another BytesOS in its memory
  reach update KERNEL SYSTEM  the same, and keep it, on a computer on which
                              BytesOS is installed. If home does not reach the
                              new one, the one before comes back by itself
  reach drivers DRIVERS.ZIP   it has a part without a driver, see reach report:
                              bring the driver, from out/drivers.zip, and see
                              whether the part works. With the word keep at the
                              end it stays, on a computer on which BytesOS is
                              installed
  reach work                  which programs of home run on it. BytesOS must be
                              installed there, also for the next five
  reach work NAME JOB.json    send a program with its files and start it
  reach work NAME             how it is, and what it has written last
  reach ai MODEL.gguf         the job "ai": a small AI model, with the program
                              and the limits that fit this very computer
  reach end NAME              end it
  reach pool MODEL.gguf HUB MEMBER...   several computers calculate one model
                              together. The hub holds the file, the others hold
                              some of its layers. All of them are named as with
                              -on. It says first who gets what, or that it does
                              not fit
  reach pool-off HUB MEMBER...   end that
  reach call "Kitchen laptop" give it this name. BytesOS must be installed there
  reach open NAME 127.0.0.1:8091   speak to it through a port of this machine
  reach wifi NAME             BytesOS is installed there and shall join this
                              Wi-Fi. Asks for the password, which stays here
  reach wifi                  has it joined?
  reach wifi-off              forget the Wi-Fi
  reach phone-off             the phone that put BytesOS there may do nothing
                              more with it
  reach phone give FILE...    new programs for the phone itself, over the Wi-Fi:
                              out/start, plug.img and others. Then
                              reach phone use, and reach phone state
  reach wifi-file NAME FILE   a file with this Wi-Fi for a stick, see
                              tools/make-stick.sh
  reach install DISK PLUG.IMG put BytesOS on one of its disks, for example sda.
                              EVERYTHING ON THAT DISK IS GONE THEN. The phone
                              asks first, and somebody there has to say yes

  -on    a computer on which BytesOS is installed, by its label or the
         beginning of its name, without the phone
  -at    where the phone is, for example 192.0.2.7:4244 (or BYTESOS_PHONE)
  -phone the name of the phone, asked for once and then remembered
  -key   the file with the key of home`

const most = 64 << 20 // of one answer

type letters struct{ w io.Writer }

func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && r != '\t' && !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, s)
}

// aName is how a computer is called: its public key
var aName = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// has says whether these words are somewhere in a file
func has(file, words string) (bool, error) {
	b, err := os.ReadFile(file)
	return bytes.Contains(b, []byte(words)), err
}

// forDisk makes an image for a disk out of the one of a drive that is carried
// around: without the file that says so. A new system does that itself, but the
// computer may still run from an older drive, see ../plug/clean.go. The name lies in
// the table of the top folder, 32 bytes for each file.
func forDisk(image []byte) error {
	name, found := []byte("CARRIED    \x20"), 0
	for i := 0; ; i += 32 {
		n := bytes.Index(image[i:], name)
		if n < 0 {
			break
		}
		if i += n; i%32 == 0 {
			image[i] = 0xe5
			found++
		} else {
			i -= i % 32
		}
	}
	if found > 1 {
		return errors.New("that is no image of BytesOS")
	}
	return nil
}

func (l letters) Write(b []byte) (int, error) {
	if _, err := io.WriteString(l.w, plain(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

func main() {
	at := flag.String("at", os.Getenv("BYTESOS_PHONE"), "")
	phone := flag.String("phone", "", "")
	on := flag.String("on", "", "")
	dir, _ := os.UserConfigDir()
	file := flag.String("key", filepath.Join(dir, "bytesos", "home.key"), "")
	flag.Usage = func() { fmt.Fprintln(os.Stderr, help) }
	flag.Parse()
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == "key" })
	if err := sameHome(flag.Args(), os.Getenv("SUDO_USER"), given); err != nil {
		fmt.Fprintln(os.Stderr, "reach:", err)
		os.Exit(1)
	}
	if err := run(os.Stdout, *at, *phone, *on, *file, flag.Args()); err != nil {
		fmt.Fprintln(letters{os.Stderr}, "reach:", err)
		os.Exit(1)
	}
}

// sameHome keeps an administrator from making another home without noticing it: it would
// have its own key, and the old computer would then open its door only to that one
func sameHome(do []string, sudo string, given bool) error {
	if len(do) > 0 && do[0] == "start" && sudo != "" && !given {
		how := cable.LowDoors
		if runtime.GOOS == "darwin" { // everybody may open them there
			how = "Start it without sudo"
		}
		return errors.New("with sudo you would be another home, with another key. " + how)
	}
	return nil
}

func run(out io.Writer, at, phone, on, file string, do []string) error {
	if len(do) == 3 && do[0] == "phone" && do[1] == "built" { // that needs no key
		return whenBuilt(out, do[2])
	}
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
	computers, guest := file+".computers", file+".guest"
	known := append(book(computers), book(guest)...)
	if do[0] == "wifi-file" && len(do) == 3 {
		password, err := askPassword("Password of this Wi-Fi: ")
		if err != nil {
			return err
		}
		n, err := networkOf(do[1], password)
		if err != nil {
			return err
		}
		return os.WriteFile(do[2], door.End(door.Put(nil, 0, "wifi.next", string(n), 0o100600), 0), 0o600)
	}
	if do[0] == "new" && len(do) == 1 {
		return meetNew(out, os.Stdin, key, book(computers), computers, guest, 5*time.Second)
	}
	if do[0] == "start" && (len(do) == 2 || len(do) == 3) {
		var only net.HardwareAddr
		if len(do) == 3 {
			if only, err = net.ParseMAC(do[2]); err != nil || len(only) != 6 {
				return fmt.Errorf("%q is no network card, it looks like 00:11:22:33:44:55", do[2])
			}
		}
		return startOne(out, door.Name(door.Public(key)), do[1], only)
	}
	if do[0] == "phone" {
		return toPhone(out, key, at, phone, file+".phone", do[1:])
	}
	cards := file + ".cards"
	if do[0] == "wake" && len(do) == 2 {
		return wake(out, door.Public(key), which(known, do[1]), do[1], cards, 3*time.Minute)
	}
	if do[0] == "find" && len(do) == 1 {
		for _, o := range find(door.Public(key), known, 3*time.Second, false) {
			if o.at == "" {
				o.at = "does not answer"
			}
			fmt.Fprintf(out, "%.10s  %-40s %s\n", o.name, o.label, o.at)
		}
		for _, o := range strangers(door.Public(key), known, 2*time.Second) {
			fmt.Fprintf(out, "%.10s  %-40s %s\n", o.name, "new here, see reach add", o.at)
		}
		return nil
	}
	if do[0] == "add" && len(do) == 3 {
		return addOne(out, key, known, computers, do[1], do[2], 3*time.Second)
	}
	if do[0] == "pool" && len(do) >= 4 {
		me, err := os.Executable()
		if err != nil {
			return err
		}
		all, err := matesOf(key, known, do[2:])
		if err != nil {
			return err
		}
		return poolOn(all, do[1], filepath.Dir(me), letters{out}, 15*time.Minute)
	}
	if do[0] == "pool-off" && len(do) >= 3 {
		return poolOff(key, known, do[1:], letters{out})
	}
	var card net.HardwareAddr
	if on != "" {
		some := which(known, on)
		if at == "" || at == os.Getenv("BYTESOS_PHONE") {
			o, err := reachOne(door.Public(key), some, on, 15*time.Second)
			if err != nil {
				return err
			}
			at, phone, card = o.at, o.name, cardOf(o.at)
		} else if len(some) == 1 {
			phone = some[0].name
		} else {
			return fmt.Errorf("%d computers are called %q, see reach find", len(some), on)
		}
	}
	if at == "" {
		return errors.New("where is the phone? Say -at ADDRESS:4244")
	}
	last := file + ".phone"
	if phone == "" {
		b, _ := os.ReadFile(last)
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
		if card != nil {
			meetCards(cards, phone, card)
		}
		if b, _ := os.ReadFile(last); on == "" && strings.TrimSpace(string(b)) != phone { // it is there and has its key
			if err := os.WriteFile(last, []byte(phone+"\n"), 0o600); err != nil {
				return err
			}
		}
		most := int64(most)
		if what == "/files" { // all that somebody has collected in his life
			most = 1 << 50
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
	send := func(to string, v url.Values, files [][2]string, out io.Writer) error {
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
		return ask("PUT", to+"?"+v.Encode(), io.MultiReader(all...), size, out)
	}
	switch {
	case (do[0] == "hello" || do[0] == "report" || do[0] == "log" || do[0] == "windows") && len(do) == 1:
		return ask("GET", "/"+do[0], nil, 0, text)
	case do[0] == "call" && len(do) == 2:
		var name strings.Builder
		if err := ask("PUT", "/name?"+url.Values{"name": {do[1]}}.Encode(), nil, 0, &name); err != nil {
			return err
		}
		fmt.Fprintf(text, "It is called %s now.\n", strings.TrimSpace(name.String()))
		for _, f := range []string{computers, guest} {
			if slices.ContainsFunc(book(f), func(o one) bool { return o.name == phone }) {
				if err := rename(f, phone, name.String()); err != nil {
					return err
				}
			}
		}
		return nil
	case do[0] == "off" && (len(do) == 1 || len(do) == 2 && do[1] == "anyway"):
		if on == "" {
			return errors.New("which one? Say -on NAME, see reach find")
		}
		how, said := "/off", strings.Builder{}
		if len(do) == 2 {
			how += "?anyway=yes"
		}
		if err := ask("PUT", how, nil, 0, &said); err != nil {
			return err
		}
		var listen []net.HardwareAddr
		for _, s := range strings.Fields(said.String()) {
			if m, err := net.ParseMAC(s); err == nil && len(m) == 6 {
				listen = append(listen, m)
			}
		}
		meetCards(cards, phone, listen...)
		if !gone(door.Public(key), phone, 90*time.Second) {
			return errors.New("it said yes, but it still answers")
		}
		if len(listen) == 0 {
			fmt.Fprintln(text, "It is off. Only its button can start it again.")
			return nil
		}
		fmt.Fprintf(text, "It is off. Its network card listens, so home can try to start it with: reach wake %q\nIts BIOS must allow that too.\n", on)
		return nil
	case do[0] == "save" && len(do) == 2:
		return save(ask, do[1], letters{os.Stderr})
	case do[0] == "file" && len(do) == 2:
		return ask("GET", "/file?path="+url.QueryEscape(do[1]), nil, 0, text)
	case do[0] == "program" && len(do) == 2:
		return putProgram(ask, do[1], text)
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
	case do[0] == "work" && len(do) == 3:
		b, err := os.ReadFile(do[2])
		if err != nil {
			return err
		}
		return putWork(ask, do[1], b, filepath.Dir(do[2]), letters{os.Stderr})
	case do[0] == "ai" && len(do) == 2:
		var cpu, report strings.Builder
		if err := errors.Join(ask("GET", "/file?path=/proc/cpuinfo", nil, 0, &cpu), ask("GET", "/report", nil, 0, &report)); err != nil {
			return err
		}
		me, err := os.Executable()
		if err != nil {
			return err
		}
		b, err := aiJob(cpu.String(), report.String(), filepath.Dir(me), do[1])
		if err != nil {
			return err
		}
		return putWork(ask, "ai", b, "/", letters{os.Stderr})
	case do[0] == "work" && len(do) < 3:
		return showWork(ask, strings.Join(do[1:], ""), text)
	case do[0] == "end" && len(do) == 2:
		return ask("DELETE", "/work?name="+url.QueryEscape(do[1]), nil, 0, text)
	case do[0] == "open" && len(do) == 3:
		if err := ask("GET", "/work?name="+url.QueryEscape(do[1]), nil, 0, io.Discard); err != nil {
			return err
		}
		return openWork(c.Transport, do[1], do[2], os.Stderr)
	case do[0] == "wifi" && len(do) == 1:
		return ask("GET", "/wifi", nil, 0, text)
	case do[0] == "wifi" && len(do) == 2:
		password, err := askPassword("Password of this Wi-Fi: ")
		if err != nil {
			return err
		}
		// A new network counts only when home comes through it, so the question goes
		// there on every way that leads to this computer
		every := ask
		if on != "" {
			every = func(method, what string, body io.Reader, size int64, w io.Writer) error {
				if method != "GET" {
					return ask(method, what, body, size, w)
				}
				best, last := "", error(nil)
				for _, way := range append([]string{at}, ways(door.Public(key), phone, time.Second)...) {
					at = way
					c.CloseIdleConnections()
					var s strings.Builder
					if err := ask(method, what, nil, 0, &s); err != nil {
						last = err
					} else if best = s.String(); isIn(best) {
						break
					}
				}
				if best == "" {
					return cmp.Or(last, errors.New("no answer"))
				}
				_, err := io.WriteString(w, best)
				return err
			}
		}
		return joinWifi(every, do[1], password, text, letters{os.Stderr}, 4*time.Minute, 2*time.Second)
	case do[0] == "phone-off" && len(do) == 1:
		err := ask("PUT", "/owner?"+url.Values{"home": {door.Name(door.Public(key))}}.Encode(), nil, 0, io.Discard)
		if err == nil {
			fmt.Fprintln(out, "the phone may do nothing more with it")
		}
		return err
	case do[0] == "wifi-off" && len(do) == 1:
		return ask("DELETE", "/wifi", nil, 0, text)
	case do[0] == "system" && len(do) == 3:
		return send("/system", url.Values{}, [][2]string{{"kernel", do[1]}, {"system", do[2]}}, text)
	case do[0] == "drivers" && (len(do) == 2 || len(do) == 3 && do[2] == "keep"):
		look := func() {
			c.CloseIdleConnections()
			if on != "" {
				if o := find(door.Public(key), []one{{name: phone}}, 3*time.Second, false)[0]; o.at != "" {
					at = o.at
				}
			}
		}
		return bring(there{ask, send, look, 3 * time.Second}, do[1], len(do) == 3, text)
	case do[0] == "update" && len(do) == 3 && on != "":
		var before strings.Builder // which place it runs from: the new one is in the other
		if err := ask("GET", "/file?path=/proc/cmdline", nil, 0, &before); err != nil {
			return err
		}
		if err := send("/system", url.Values{"keep": {"1"}}, [][2]string{{"kernel", do[1]}, {"system", do[2]}}, io.Discard); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "It is on the disk and starts now. Is it fine?")
		// The old one may still answer for a moment
		for end := time.Now().Add(5 * time.Minute); time.Now().Before(end); time.Sleep(3 * time.Second) {
			time.Sleep(3 * time.Second)
			c.CloseIdleConnections()
			if o := find(door.Public(key), []one{{name: phone}}, 3*time.Second, false)[0]; o.at != "" {
				at = o.at
			}
			var up strings.Builder
			if err := ask("GET", "/file?path=/proc/cmdline", nil, 0, &up); err == nil && up.String() != before.String() {
				fmt.Fprintln(out, "it runs the new one")
				return nil
			}
		}
		return errors.New("it does not answer. If the new one is no good, the one before comes back in 15 minutes")
	case do[0] == "install" && len(do) == 3:
		// The computer says what this disk is, and it must still be the same later
		var b strings.Builder
		if err := ask("GET", "/report", nil, 0, &b); err != nil {
			return err
		}
		var r struct {
			Maker, Model string
			Called       string
			Disks        []struct {
				ID, Name, Model, Kind, Contents string
				GB                              int
			}
		}
		if err := json.Unmarshal([]byte(b.String()), &r); err != nil {
			return err
		}
		for _, d := range r.Disks {
			if d.Name != do[1] {
				continue
			}
			v := url.Values{"disk": {d.Name}, "id": {d.ID}, "home": {door.Name(door.Public(key))}}
			fmt.Fprintf(letters{os.Stderr}, "%s: %d GB %s, %s. On it now: %s\n", d.Name, d.GB, d.Kind, d.Model, d.Contents)
			if ofStick, err := has(do[2], "set whose=plug.home="); err != nil {
				return err
			} else if ofStick {
				return errors.New("that is the image of a stick. A disk needs the drive itself, out/plug.img")
			}
			if !slices.ContainsFunc(book(guest), func(o one) bool { return o.name == phone }) { // it came from a stick
				fmt.Fprintln(os.Stderr, "The phone asks, if there is one.")
			}
			if err := ask("POST", "/wish?"+v.Encode(), nil, 0, io.Discard); err != nil && !strings.HasPrefix(err.Error(), "404") {
				return err
			} else if err != nil { // no phone in between that could ask a person, so the question is here
				fmt.Fprintf(os.Stderr, "BytesOS takes this whole disk, and everything on it is lost. Type %s to go on: ", plain(d.Name))
				if s, _ := bufio.NewReader(os.Stdin).ReadString('\n'); strings.TrimSpace(s) != d.Name {
					return errors.New("nothing was changed")
				}
			}
			image, err := os.ReadFile(do[2])
			if err != nil {
				return err
			}
			if err := forDisk(image); err != nil {
				return err
			}
			f, err := os.CreateTemp("", "bytesos-")
			if err != nil {
				return err
			}
			defer os.Remove(f.Name())
			_, err = f.Write(image)
			if err = errors.Join(err, f.Close()); err != nil {
				return err
			}
			var name strings.Builder
			if err := send("/disk", v, [][2]string{{"image", f.Name()}}, &name); err != nil {
				return err
			}
			o := one{name: strings.TrimSpace(name.String()), label: cmp.Or(strings.TrimSpace(plain(r.Called)), r.Maker+" "+r.Model)}
			if !aName.MatchString(o.name) {
				return errors.New("it does not say who it is now")
			}
			fmt.Fprintln(out, o.name)
			return o.keep(computers)
		}
		return fmt.Errorf("that computer has no disk %q", do[1])
	}
	return errors.New("I do not know \"" + strings.Join(do, " ") + "\"\n" + help)
}
