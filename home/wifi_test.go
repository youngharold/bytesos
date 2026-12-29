package main

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestWifi(t *testing.T) {
	said := []string{"looking\n\n", "looking\nnot found\n", "joined\njoined, signal -50 dBm\n"}
	var sent string
	ask := func(method, what string, body io.Reader, size int64, w io.Writer) error {
		if what != "/wifi" {
			return errors.New(what)
		}
		if method == "PUT" {
			b, _ := io.ReadAll(body)
			sent = string(b)
			return nil
		}
		io.WriteString(w, said[0])
		if len(said) > 1 {
			said = said[1:]
		}
		return nil
	}
	var out, say strings.Builder
	if err := joinWifi(ask, "IEEE", "password", &out, &say, time.Second, time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sent, "password") || !strings.Contains(sent, "f42c6fc52df0ebef9ebb4b90b38a5f902e83fe1b135a70e23aed762e9710a12e") {
		t.Fatal(sent)
	}
	if !strings.HasPrefix(out.String(), "joined\n") || !strings.Contains(say.String(), "not found") {
		t.Fatal(out.String(), say.String())
	}
	said = []string{"looking\nnot found\n"}
	if err := joinWifi(ask, "IEEE", "password", &out, &say, 20*time.Millisecond, 5*time.Millisecond); err == nil {
		t.Fatal("it never joined")
	}
	said = []string{"looking\nnot joined: the network did not accept our key, the password may be wrong\n"}
	if err := joinWifi(ask, "IEEE", "password", &out, &say, time.Minute, time.Millisecond); err == nil || !strings.Contains(err.Error(), "right password") {
		t.Fatal(err)
	}
	if err := joinWifi(ask, "IEEE", "short", &out, &say, time.Second, time.Millisecond); err == nil {
		t.Fatal("a short password was taken")
	}
}
