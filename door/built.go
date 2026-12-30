// SPDX-License-Identifier: GPL-2.0-only

package door

import (
	"encoding/binary"
	"errors"
	"os"
	"regexp"
	"strconv"
)

// AirPort is where a device takes new versions of its programs from home, see ../start/overair.go
const AirPort = 4245

// A start screen for a device carries the second in which it was built, behind these words. So
// home and the device can read it in the file, without starting a program that they do not know yet.
var builtAt = regexp.MustCompile(`bytesos-start-built-(\d{10})\.`)

// When reads those words, and is 0 when nobody has written them down
func When(words string) int64 {
	m := builtAt.FindStringSubmatch(words)
	if m == nil {
		return 0
	}
	n, _ := strconv.ParseInt(m[1], 10, 64)
	return n
}

// Built says when the start screen in this file was built, in seconds since 1970. It must be one
// for a device: a Linux program for a 64-bit ARM processor.
func Built(file string) (int64, error) {
	b, err := os.ReadFile(file)
	if err != nil {
		return 0, err
	}
	const arm64 = 183
	if len(b) < 64 || string(b[:4]) != "\x7fELF" || b[4] != 2 || b[5] != 1 || b[7] != 0 || binary.LittleEndian.Uint16(b[18:]) != arm64 {
		return 0, errors.New("that is no Linux program for a 64-bit ARM processor")
	}
	at := int64(0)
	for _, m := range builtAt.FindAll(b, -1) {
		n := When(string(m))
		if at != 0 && n != at {
			return 0, errors.New("that program says two times when it was built")
		}
		at = n
	}
	if at == 0 {
		return 0, errors.New("that program does not say when it was built, see tools/build-start.sh")
	}
	return at, nil
}
