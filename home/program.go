// SPDX-License-Identifier: GPL-2.0-only
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// putProgram sends a small program, see ../programs. The computer tries it before it takes it,
// and that can take an old one some minutes.
func putProgram(ask asker, file string, say io.Writer) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return err
	}
	if len(b) > 32<<10 || len(bytes.TrimSpace(b)) == 0 {
		return errors.New("that is no small program: it has one page of text, and at most 32 KB")
	}
	j, err := json.Marshal(map[string]string{"text": string(b)})
	if err != nil {
		return err
	}
	name := strings.Builder{}
	if err := ask("PUT", "/program", bytes.NewReader(j), int64(len(j)), &name); err != nil {
		if strings.HasPrefix(err.Error(), "404") {
			return errors.New("the BytesOS there is an older one, which takes no programs")
		}
		return err
	}
	fmt.Fprintf(say, "It is in the list there, as %q.\n", strings.TrimSpace(name.String()))
	return nil
}
