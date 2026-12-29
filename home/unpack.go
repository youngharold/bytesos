package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"bytesos/windows"
)

// save asks for a copy of what people have on the disks of that computer, and puts it
// into a new folder. Somebody at that computer has to say yes.
func save(ask func(method, what string, body io.Reader, size int64, w io.Writer) error, folder string, say io.Writer) error {
	if err := os.Mkdir(folder, 0o700); err != nil {
		if all, e := os.ReadDir(folder); e != nil || len(all) > 0 {
			return errors.Join(err, errors.New("the copy needs a folder that is new or empty"))
		}
	}
	top, err := os.OpenRoot(folder)
	if err != nil {
		return err
	}
	defer top.Close()
	fmt.Fprintln(say, "Somebody has to say yes at that computer now.")
	in, out := io.Pipe()
	done := make(chan error, 1)
	p := windows.Put{Top: top, Say: func(files int, bytes int64) { fmt.Fprintf(say, "%d files, %s\n", files, windows.Amount(bytes)) }}
	go func() {
		err := p.From(in)
		in.CloseWithError(errors.Join(err, io.ErrClosedPipe)) // nobody reads on
		done <- err
	}()
	asked := ask("GET", "/files", nil, 0, out)
	out.CloseWithError(asked)
	err = <-done
	if asked != nil && !errors.Is(asked, io.ErrClosedPipe) {
		p.Forget()
		if os.Remove(folder) == nil { // only if it is still empty
			if errors.Is(asked, io.ErrUnexpectedEOF) {
				return errors.New("the copy has ended before the first file was here")
			}
			return asked
		}
		err = asked
	}
	about := ""
	if err == nil {
		about, err = p.Finish()
	}
	if err != nil {
		return fmt.Errorf("the copy is not complete: %w. What came until then is in %s", err, folder)
	}
	fmt.Fprintf(say, "%d files, %s are in %s.\n", p.Files, windows.Amount(p.Bytes), folder)
	if !p.Whole() {
		fmt.Fprintf(say, "Something is missing. %q there says what, and why. Read it before you erase anything on that computer.\n", about)
	}
	return nil
}
