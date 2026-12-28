package main

import (
	"errors"
	"flag"
	"net"
	"os"
	"strconv"
	"time"
	"unsafe"

	"bytesos/phone/link"

	"golang.org/x/sys/windows"
)

func main() {
	only := flag.Bool("look", false, "look at everything once, without a phone, and change nothing")
	flag.Parse()
	w := &window{Writer: os.Stdout}
	h := newHelper(windowsComputer{}, w.say)
	if err := prepare(); err != nil {
		w.say(err.Error())
		time.Sleep(5 * time.Second)
		os.Exit(1)
	}
	if *only {
		if err := lookAtAll(h, os.Stdout); err != nil {
			w.say(err.Error())
			os.Exit(1)
		}
		return
	}
	w.plain("%s", greeting)
	conn, err := callPhone(w)
	if err == nil {
		err = visit(h, conn, w, func() bool { return yes(os.Stdin) })
	}
	w.say(ended(err))
	time.Sleep(5 * time.Second) // so that somebody can read it before the window closes
}

func prepare() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("Windows did not allow this program to look. Start it again and say yes when Windows asks")
	}
	// Only one at a time. The name is gone when the program ends.
	name, err := windows.UTF16PtrFromString(`Global\BytesOS helper`)
	if err != nil {
		return err
	}
	if _, err := windows.CreateMutex(nil, false, name); err == windows.ERROR_ALREADY_EXISTS {
		return errors.New("The helper is already running on this computer")
	}
	// What the helper starts ends together with it, however it ends
	job, err := windows.CreateJobObject(nil, nil)
	if err == nil {
		var i windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
		i.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
		if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&i)), uint32(unsafe.Sizeof(i))); err == nil {
			err = windows.AssignProcessToJobObject(job, windows.CurrentProcess())
		}
	}
	if err != nil {
		return errors.New("Windows does not let me promise to clean up after myself: " + err.Error())
	}
	// A click into the window would otherwise stop the program until a key is pressed
	in := windows.Handle(os.Stdin.Fd())
	var mode uint32
	if windows.GetConsoleMode(in, &mode) == nil {
		windows.SetConsoleMode(in, mode&^windows.ENABLE_QUICK_EDIT_MODE|windows.ENABLE_EXTENDED_FLAGS)
	}
	return nil
}

// callPhone waits for the phone on the cable. The helper calls and the phone
// listens: a program that listens would need a hole in the firewall of Windows,
// and that hole would stay.
func callPhone(w *window) (net.Conn, error) {
	told := false
	for end := time.Now().Add(3 * time.Minute); time.Now().Before(end); time.Sleep(500 * time.Millisecond) {
		card := phoneCard()
		if card == nil {
			if !told {
				told = true
				w.say("Waiting for the phone on the cable.")
			}
			continue
		}
		port := strconv.Itoa(link.Port)
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, err := d.Dial("tcp6", net.JoinHostPort(link.PhoneAddress+"%"+strconv.Itoa(card.index), port))
		if err != nil && card.own4 != nil { // a few computers have IPv6 switched off
			d.LocalAddr = &net.TCPAddr{IP: card.own4}
			conn, err = d.Dial("tcp4", net.JoinHostPort(link.PhoneAddress4, port))
		}
		if err == nil {
			go watch(card.index, conn)
			return conn, nil
		}
	}
	return nil, errors.New("there is no phone on the cable")
}

// watch ends the talk when the phone is pulled out
func watch(index int, conn net.Conn) {
	for {
		time.Sleep(time.Second)
		if c := phoneCard(); c == nil || c.index != index {
			conn.Close()
			return
		}
	}
}
