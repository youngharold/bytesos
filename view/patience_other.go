// SPDX-License-Identifier: GPL-2.0-only
//go:build !linux

package view

import "syscall"

func impatient(_, _ string, _ syscall.RawConn) error { return nil }
