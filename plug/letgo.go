package main

import (
	"os"
	"path/filepath"
	"strings"
	"time"
)

// letGo takes the drivers off all network cards and USB controllers, the devices
// that write into memory when somebody else begins.
//
// A new system that is started in memory finds every device as the old one has
// left it, without the reset that a restart brings. Many network cards are left
// listening, so that a call from the network can wake the computer. The next
// packet then goes to where the old system had room for it, and that memory
// belongs to somebody else by now: about every sixth new system broke in its
// first seconds. So each driver stops its device itself, while it still knows
// where everything is. The disks only write when they are asked, so they stay as
// they are: some would stop turning. Whatever does not answer in time stays too.
func letGo(sys string, most time.Duration) (left []string) {
	drivers, _ := filepath.Glob(filepath.Join(sys, "bus/pci/devices/*/driver"))
	done := make(chan string, len(drivers))
	waits := map[string]bool{}
	for _, d := range drivers {
		device := filepath.Dir(d)
		class := strings.TrimPrefix(text(device, "class"), "0x")
		_, none := os.Stat(filepath.Join(device, "net")) // some old network cards call themselves a bridge
		if !strings.HasPrefix(class, "02") && !strings.HasPrefix(class, "0c03") && none != nil {
			continue
		}
		waits[filepath.Base(device)] = true
		go func() {
			os.WriteFile(filepath.Join(d, "unbind"), []byte(filepath.Base(device)), 0)
			done <- filepath.Base(device)
		}()
	}
	end := time.After(most)
	for len(waits) > 0 {
		select {
		case d := <-done:
			delete(waits, d)
		case <-end:
			for d := range waits {
				left = append(left, d)
			}
			return left
		}
	}
	return nil
}
