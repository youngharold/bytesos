package main

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"time"

	"bytesos/wifi"
)

// networkOf is what a computer gets: the name and the key, not the password
func networkOf(name, password string) ([]byte, error) {
	k, err := wifi.Key(password, name)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]string{"name": name, "key": hex.EncodeToString(k)})
}

// isIn says whether this answer means that the network has been joined for good
func isIn(s string) bool { return strings.HasPrefix(s, "joined\n") }

// joinWifi gives a computer the key of a network and waits until it is there.
// The password stays here, the computer gets only what is made from it.
func joinWifi(ask asker, name, password string, out, say io.Writer, wait, step time.Duration) error {
	b, err := networkOf(name, password)
	if err != nil {
		return err
	}
	var how strings.Builder
	if err := ask("PUT", "/wifi", strings.NewReader(string(b)), int64(len(b)), &how); err != nil {
		return err
	}
	trial := strings.HasPrefix(how.String(), "on trial")
	if trial {
		fmt.Fprintln(say, "It leaves its Wi-Fi and tries this one. If I do not reach it there in 3 minutes, it goes back.")
	} else {
		fmt.Fprintln(say, "It is written down there. Does it join?")
	}
	last := ""
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(step) {
		var s strings.Builder
		if err := ask("GET", "/wifi", nil, 0, &s); err != nil {
			if trial { // it is on its way
				continue
			}
			return err
		}
		state, why, _ := strings.Cut(strings.TrimSpace(s.String()), "\n")
		if strings.Contains(why, "went back") {
			return errors.New(why)
		}
		if isIn(s.String()) {
			fmt.Fprintln(out, strings.TrimSpace(state+"\n"+why))
			return nil
		}
		if why != "" && why != last {
			last = why
			fmt.Fprintln(say, why)
		}
		if !trial && strings.Contains(why, wifi.WrongPassword) {
			return errors.New("it keeps trying, but say it once more with the right password")
		}
	}
	if trial {
		return errors.New("it does not answer. Is it in another network now, or on its way back? See: reach wifi")
	}
	return errors.New("it has not joined yet and keeps trying. See: reach wifi")
}

// askPassword reads one line. On a terminal it is not shown.
func askPassword(what string) (string, error) {
	hide := func(how string) { c := exec.Command("stty", how); c.Stdin = os.Stdin; c.Run() }
	if i, err := os.Stdin.Stat(); err == nil && i.Mode()&os.ModeCharDevice != 0 {
		fmt.Fprint(os.Stderr, what)
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		go func() {
			if _, ok := <-stop; ok {
				hide("echo")
				fmt.Fprintln(os.Stderr)
				os.Exit(1)
			}
		}()
		hide("-echo")
		defer func() { hide("echo"); signal.Stop(stop); close(stop); fmt.Fprintln(os.Stderr) }()
	}
	s, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if s = strings.TrimRight(s, "\r\n"); s == "" {
		return "", errors.Join(errors.New("no password"), err)
	}
	return s, nil
}
