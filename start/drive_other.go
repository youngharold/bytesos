// SPDX-License-Identifier: GPL-2.0-only

//go:build !linux

package main

import "errors"

type drive struct{}

func openDrive(string, int) (*drive, error) { return nil, errors.New("only Linux tells that") }

func (*drive) look() ([]byte, error) { return nil, errors.New("only Linux tells that") }
func (*drive) close()                {}
