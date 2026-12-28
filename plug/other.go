//go:build !linux

package main

import (
	"fmt"
	"os"
)

// On anything but the computer it was made for, plug can only pretend to be
// that computer, to try out the phone: plug NETWORK-CARD REPORT.json
func main() {
	if len(os.Args) != 3 {
		fmt.Println("plug runs on the computer it was started on, with Linux")
		os.Exit(2)
	}
	b, err := os.ReadFile(os.Args[2])
	if err == nil {
		err = serve(os.Args[1], func() []byte { return b }, func() { fmt.Println("the phone has read the report") })
	}
	fmt.Println(err)
	os.Exit(1)
}

func health(string) (wear, bool) { return wear{}, false }
