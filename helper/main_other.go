//go:build !windows

package main

import (
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"time"
)

// Where there is no Windows, the helper can only pretend to be on a computer,
// with recorded answers. That is enough to build and try the phone's side.
func main() {
	phone := flag.String("phone", "127.0.0.1:4243", "address of the phone")
	file := flag.String("pretend", "testdata/sick.json", "recorded computer")
	only := flag.Bool("look", false, "look at everything once, without a phone")
	flag.Parse()
	dir, err := os.MkdirTemp("", "pretend-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	c, err := newPretend(*file, dir)
	if err != nil {
		log.Fatal(err)
	}
	w := &window{Writer: os.Stdout}
	h := newHelper(c, w.say)
	h.now = func() time.Time { return c.Now }
	if *only {
		if err := lookAtAll(h, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return
	}
	fmt.Print(greeting)
	conn, err := net.Dial("tcp", *phone)
	if err != nil {
		log.Fatal(err)
	}
	w.say(ended(visit(h, conn, w, func() bool { return yes(os.Stdin) })))
}
