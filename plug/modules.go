package main

import (
	"bufio"
	"io"
	"path"
	"strings"
)

// The kernel of a computer is one for all of them. The drivers come as modules,
// and each says which hardware it is for. index is what depmod wrote about them.
type index struct {
	file  map[string]string   // module name -> file
	needs map[string][]string // module name -> names it needs, nearest first
	alias []alias
	all   []string // in the order of the list, which the phone has too
}

type alias struct{ pattern, module string }

func moduleName(file string) string {
	n := path.Base(file)
	if i := strings.Index(n, ".ko"); i >= 0 {
		n = n[:i]
	}
	return strings.ReplaceAll(n, "-", "_")
}

func readIndex(dep, aliases io.Reader) index {
	x := index{file: map[string]string{}, needs: map[string][]string{}}
	in := bufio.NewScanner(dep)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		file, rest, ok := strings.Cut(in.Text(), ":")
		if !ok {
			continue
		}
		n := moduleName(file)
		x.file[n] = file
		x.all = append(x.all, n)
		for _, f := range strings.Fields(rest) {
			x.file[moduleName(f)] = f
			x.needs[n] = append(x.needs[n], moduleName(f))
		}
	}
	in = bufio.NewScanner(aliases)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		f := strings.Fields(in.Text())
		if len(f) == 3 && f[0] == "alias" {
			if m := strings.ReplaceAll(f[2], "-", "_"); x.file[m] != "" {
				x.alias = append(x.alias, alias{f[1], m})
			}
		}
	}
	return x
}

// drivers for one piece of hardware, in the order of the list
func (x index) drivers(modalias string) (names []string) {
	seen := map[string]bool{}
	for _, a := range x.alias {
		if !seen[a.module] && match(a.pattern, modalias) {
			seen[a.module] = true
			names = append(names, a.module)
		}
	}
	return
}

// order gives everything a module needs before the module itself
func (x index) order(name string) (files []string) {
	if x.file[name] == "" {
		return nil
	}
	n := x.needs[name]
	for i := len(n) - 1; i >= 0; i-- { // depmod puts the deepest last
		files = append(files, x.file[n[i]])
	}
	return append(files, x.file[name])
}

// match knows *, ? and [a-f], as the kernel's own patterns use them
func match(p, s string) bool {
	star, back := -1, 0
	i, j := 0, 0
	for j < len(s) {
		if i < len(p) && p[i] == '*' {
			star, back = i, j
			i++
			continue
		}
		if n, ok := one(p[i:], s[j]); ok {
			i += n
			j++
			continue
		}
		if star < 0 {
			return false
		}
		back++
		i, j = star+1, back
	}
	for i < len(p) && p[i] == '*' {
		i++
	}
	return i == len(p)
}

func one(p string, c byte) (int, bool) {
	if p == "" {
		return 0, false
	}
	switch p[0] {
	case '?':
		return 1, true
	case '[':
		end := strings.IndexByte(p, ']')
		if end < 0 {
			return 0, false
		}
		in := p[1:end]
		for k := 0; k < len(in); k++ {
			if k+2 < len(in) && in[k+1] == '-' {
				if in[k] <= c && c <= in[k+2] {
					return end + 1, true
				}
				k += 2
			} else if in[k] == c {
				return end + 1, true
			}
		}
		return 0, false
	}
	return 1, p[0] == c
}
