package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"

	"bytesos/cable"
)

// startOne starts another computer over its network cable, see ../cable
func startOne(out io.Writer, name, drive string, only net.HardwareAddr) error {
	f, err := os.Open(drive)
	if err != nil {
		return err
	}
	defer f.Close()
	is, err := f.Stat()
	if err != nil {
		return err
	}
	if only == nil {
		fmt.Fprintln(out, "Put the old computer on the network cable, switch it on, and choose the network in its start menu.\nThe next computer that asks gets BytesOS, and no other one.")
	} else {
		fmt.Fprintf(out, "Switch it on, and choose the network in its start menu. Only %s gets BytesOS.\n", only)
	}
	ours, err := cable.Ours(f, is.Size())
	if err != nil {
		return err
	}
	ai, parts, err := cable.AIOn(f, is.Size())
	if err != nil {
		return err
	}
	return cable.Give{AI: ai, Parts: parts, Drive: bytes.NewReader(ours), Size: int64(len(ours)), Home: name, Only: only, Tell: func(s string) { fmt.Fprintln(out, s) }, Done: func(whole bool) {
		fmt.Fprintln(out, "It has everything. BytesOS starts there now, and all its disks stay locked. In a minute say: reach new")
		if whole {
			also := ""
			if ai != "" {
				also = ", and it can fetch its AI"
			}
			fmt.Fprintf(out, "For half an hour it can also be put on a disk at its own screen%s. Ctrl+C ends that.\nIf it stands still, switch it off and on, and choose the network again. Then it starts in another way.\n", also)
		}
	}}.Start(context.Background())
}
