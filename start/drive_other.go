// SPDX-License-Identifier: GPL-2.0-only

//go:build !linux

package main

import (
	"errors"

	"bytesos/cable"
)

type drive struct{}

func openDrive(string, int64, int) (*drive, error) { return nil, errors.New("only Linux tells that") }

func (*drive) look() ([]byte, error) { return nil, errors.New("only Linux tells that") }
func (*drive) close()                {}

func putWay(string, int64, cable.Way) error { return errors.New("only Linux does that") }
