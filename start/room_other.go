// SPDX-License-Identifier: GPL-2.0-only
//go:build !linux || !arm64

package main

import "bytesos/programs/keep"

// An ordinary computer has the rooms in its first program, see ../plug/little_linux.go
func inRoom() {}

func newRooms() keep.Runner { return nil }
