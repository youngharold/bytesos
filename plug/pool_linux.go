// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"net"
	"strconv"

	"bytesos/door"
	"bytesos/view"
)

// dialNear calls another computer of the house. Its address counts on one network only, and
// home has seen it from another machine, so every network card of this one tries.
func dialNear(ctx context.Context, at string) (net.Conn, error) {
	d := net.Dialer{Timeout: mostDialling, KeepAliveConfig: stillThere, Control: view.Impatient}
	for _, c := range cards("/sys") {
		if c.Name == "" || c.Kind == "plug" {
			continue
		}
		own, err := ownAddress(c.Name)
		if err != nil {
			continue
		}
		if n, err := d.DialContext(ctx, "tcp6", net.JoinHostPort(at+"%"+own.Zone, strconv.Itoa(door.Port))); err == nil {
			return n, nil
		}
	}
	return nil, errGone
}
