package main

import (
	"context"
	"io/fs"
	"os"
	"path"
	"time"
)

// tempAge is the age from which Windows' own Disk Cleanup takes a temporary file
// away. Younger ones may belong to an installation that waits for a restart.
const tempAge = 7 * 24 * time.Hour

const mostFiles = 500000 // looked at in one go

type swept struct {
	files, stay int // stay: in use, or not ours to delete
	bytes       int64
	more        bool // there was no time to look at all of them
	astray      int  // folders for temporary files that really lead somewhere else
}

// sweep counts the files in dir that are older than before, and deletes them if
// remove is set. It never leaves dir: a folder that is really a way to somewhere
// else is left alone, also when it is put there while this runs. That matters,
// because every program can write here and the helper may delete everywhere. For
// the same reason dir itself has to be what it says.
func sweep(ctx context.Context, dir string, before time.Time, remove bool) (s swept) {
	if _, err := os.Lstat(dir); err != nil {
		return
	}
	if !straight(dir) {
		s.astray++
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	if !itself(root, dir) {
		s.astray++
		return
	}
	looked := 0
	var in func(string, int) bool // says whether the folder is empty now
	in = func(p string, deep int) bool {
		f, err := root.Open(p)
		if err != nil {
			return false
		}
		all, _ := f.ReadDir(-1)
		f.Close()
		empty := true
		for _, e := range all {
			if looked++; looked > mostFiles || ctx.Err() != nil || deep > 60 {
				s.more = true
				return false
			}
			q := path.Join(p, e.Name())
			i, err := root.Lstat(q)
			if err != nil {
				empty = false
				continue
			}
			young := newest(i).After(before)
			switch {
			case i.IsDir():
				if !in(q, deep+1) || young || !remove || root.Remove(q) != nil { // Remove takes only an empty one
					empty = false
				}
			case !i.Mode().IsRegular() || young:
				empty = false
			case remove && root.Remove(q) != nil:
				s.stay++
				empty = false
			default:
				s.files++
				s.bytes += i.Size()
			}
		}
		return empty
	}
	in(".", 0)
	return
}

// newest: an unpacked file can carry an old date, but it was made here only now
func newest(i fs.FileInfo) time.Time {
	t := i.ModTime()
	if b := born(i); b.After(t) {
		return b
	}
	return t
}

func (h *helper) sweepAll(ctx context.Context, before time.Time, remove bool) (all swept) {
	for _, n := range []string{"temp", "windows temp"} {
		if dir := h.c.folder(n); dir != "" {
			s := sweep(ctx, dir, before, remove)
			all.files, all.stay, all.bytes, all.astray = all.files+s.files, all.stay+s.stay, all.bytes+s.bytes, all.astray+s.astray
			all.more = all.more || s.more
		}
	}
	return
}
