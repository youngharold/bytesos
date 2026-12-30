//go:build !linux

// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"time"
)

func hearBoxes(context.Context, []net.Interface, func(advice) bool) error {
	return errors.New("only a device with BytesOS looks for such ways")
}

func takeRoad(string, road, netip.Addr, time.Duration) error { return errors.ErrUnsupported }
