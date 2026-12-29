// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"os"
	"os/exec"

	"bytesos/programs/keep"
	"bytesos/programs/room"
	steps "bytesos/programs/run"
)

// On a device that is no computer this program is also the locked room of the small
// programs, when it is started with this word.
const roomWord = "a-room-for-a-program"

func inRoom() {
	if len(os.Args) == 2 && os.Args[1] == roomWord {
		room.Serve(room.Lock, steps.Do)
	}
}

func newRooms() keep.Runner {
	return &room.Rooms{New: func() (*exec.Cmd, func(), error) {
		c, err := room.Own("/run/bytesos-room", roomWord)
		return c, func() {}, err
	}}
}
