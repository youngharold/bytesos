// Package drivers knows which driver a part of a computer needs, and what that one needs itself
package drivers

import (
	"bufio"
	"io"
	"path"
	"strings"
)

// The kernel of a computer is one for all of them. The drivers come as modules,
// and each says which hardware it is for. Index is what depmod wrote about them.
type Index struct {
	File  map[string]string   // module name -> file
	needs map[string][]string // module name -> names it needs, nearest first
	alias []alias
	All   []string // in the order of the list, which the phone has too
}

type alias struct{ pattern, module string }

// Name is that of a module, by its file
func Name(file string) string {
	n := path.Base(file)
	if i := strings.Index(n, ".ko"); i >= 0 {
		n = n[:i]
	}
	return strings.ReplaceAll(n, "-", "_")
}

// Read takes the two lists that lie beside the modules
func Read(dep, aliases io.Reader) Index {
	x := Index{File: map[string]string{}, needs: map[string][]string{}}
	in := bufio.NewScanner(dep)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		file, rest, ok := strings.Cut(in.Text(), ":")
		if !ok {
			continue
		}
		n := Name(file)
		x.File[n] = file
		x.All = append(x.All, n)
		for _, f := range strings.Fields(rest) {
			x.File[Name(f)] = f
			x.needs[n] = append(x.needs[n], Name(f))
		}
	}
	in = bufio.NewScanner(aliases)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		f := strings.Fields(in.Text())
		if len(f) == 3 && f[0] == "alias" {
			if m := strings.ReplaceAll(f[2], "-", "_"); x.File[m] != "" {
				x.alias = append(x.alias, alias{f[1], m})
			}
		}
	}
	return x
}

// For gives the drivers for one piece of hardware, in the order of the list
func (x Index) For(modalias string) (names []string) {
	seen := map[string]bool{}
	for _, a := range x.alias {
		if !seen[a.module] && match(a.pattern, modalias) {
			seen[a.module] = true
			names = append(names, a.module)
		}
	}
	return
}

// Order gives everything a module needs before the module itself
func (x Index) Order(name string) (files []string) {
	if x.File[name] == "" {
		return nil
	}
	n := x.needs[name]
	for i := len(n) - 1; i >= 0; i-- { // depmod puts the deepest last
		files = append(files, x.File[n[i]])
	}
	return append(files, x.File[name])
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

// Halves: some drivers have a second half that they would let a program fetch when they
// have looked at their chip. There is no such program here, so it comes along.
var Halves = map[string][]string{
	"iwlwifi":  {"iwldvm", "iwlmvm"},
	"brcmfmac": {"brcmfmac_wcc", "brcmfmac_cyw", "brcmfmac_bca"},
}
