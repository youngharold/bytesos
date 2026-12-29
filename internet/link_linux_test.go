// SPDX-License-Identifier: GPL-2.0-only
package internet

import (
	"bytes"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"testing"
	"time"
)

// TestLink needs a kernel and the right to change its cards: tools/internet-test.sh
// runs it in a world of its own, where lan0 and lan1 are the two ends of one cable and
// a router answers at lan1.
func TestLink(t *testing.T) {
	if os.Getenv("LINK") == "" {
		t.Skip("only in tools/internet-test.sh")
	}
	c, err := net.InterfaceByName("lan0")
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan Lease, 10)
	k, err := Join(c.Name, c.Index, [6]byte(c.HardwareAddr), func(l Lease) { got <- l })
	if err != nil {
		t.Fatal(err)
	}
	go func() { t.Error("it has ended", k.Run()) }()
	select {
	case l := <-got:
		if !l.Address.IsValid() || !netip.MustParsePrefix("192.168.7.0/24").Contains(l.Address.Addr()) {
			t.Fatal(l)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("no address")
	}
	b, _ := exec.Command("ip", "-4", "addr", "show", "lan0").CombinedOutput()
	r, _ := exec.Command("ip", "-4", "route").CombinedOutput()
	if !bytes.Contains(b, []byte("brd 192.168.7.255")) || !bytes.Contains(b, []byte("valid_lft")) || bytes.Contains(b, []byte("valid_lft forever")) ||
		!bytes.Contains(r, []byte("default via 192.168.7.1 dev lan0")) {
		t.Errorf("%s\n%s", b, r)
	}
	if err := Leave("lan0"); err != nil {
		t.Error(err)
	}
	if b, _ := exec.Command("ip", "-4", "addr", "show", "lan0").CombinedOutput(); bytes.Contains(b, []byte("192.168.7")) {
		t.Errorf("the address stays: %s", b)
	}
	if err := Leave("lan0"); err != nil {
		t.Error("where there is none: ", err)
	}
}
