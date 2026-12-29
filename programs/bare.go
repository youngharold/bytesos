// SPDX-License-Identifier: GPL-2.0-only
package programs

import (
	"regexp"
	"strings"
)

// Short makes one line of a mistake, which is not longer than anybody wants to read it
func Short(mistake string) string {
	return cut(strings.Join(strings.Fields(mistake), " "), 300)
}

func cut(s string, most int) string {
	if r := []rune(s); len(r) > most {
		return string(r[:most]) + "..."
	}
	return s
}

var (
	where = regexp.MustCompile(`^(line \d+, in \w+: )?`)
	value = regexp.MustCompile(`(invalid [^:]*literal[^:]*:|has no \.|format: keyword ).*`)
	part  = regexp.MustCompile(`"(?:[^"\\]|\\.)*"?|[\pL_][\pL\d_]*|\d[\d.,]*|(?s).`)
)

// Bare is a mistake with as little as possible of what the program remembers or somebody has
// typed. An error can hold such words, "invalid literal: my secret", and it goes to whoever
// repairs the program. So only words stay that are in the program itself, or that errors are
// made of. Such a word can still be a private one: whoever sends it reads it first.
func Bare(mistake, program string) string {
	at := where.FindString(mistake)
	rest := mistake[len(at):]
	if strings.HasPrefix(rest, "fail:") {
		return at + "fail(...) was called"
	}
	rest = value.ReplaceAllString(rest, "$1 \x00")
	b, gone := strings.Builder{}, false
	for _, w := range part.FindAllString(cut(rest, 1000), -1) {
		ok := len(w) == 1 && w[0] >= ' ' && w[0] <= '~'
		switch {
		case w[0] == '"' && len(w) > 1:
			ok = len(w) > 4 && (strings.Contains(program, w) || strings.Contains(program, "'"+strings.Trim(w, `"`)+"'"))
		case w[0] >= '0' && w[0] <= '9', len(w) == 1 && (w[0]|32 >= 'a' && w[0]|32 <= 'z' || w[0] == '_'): // letters one by one are words too
			ok = false
		case len(w) > 1:
			ok = common[strings.ToLower(w)] || regexp.MustCompile(`\b`+regexp.QuoteMeta(w)+`\b`).MatchString(program)
		}
		switch {
		case ok && (w != " " || !gone):
			b.WriteString(w)
			gone = false
		case !ok && !gone:
			b.WriteString("... ")
			gone = true
		}
	}
	return at + cut(strings.TrimSpace(b.String()), 200)
}

// common are the words of which errors are made
var common = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`
a accept accepts after already an and application are arg argument arguments as assign assignment associate at attribute automatic backslash bar base
be before big binary bit bool builtin button by bytes call callable called can cancelled cannot cell cells character chr clause code columns comma
comparison computation conditional conversion convert count def depth dict dictionary dicts did dir division do does duplicate during each element
elements else empty encodes end ends enough eof error escape every exactly exceeded excessive explicit expr expression f false features few ffff field
fields first fixed float floating floored for form format found from frozen function get getattr given global go good got grid has hash hashable have
how i id identifier if implemented import in incomplete inconsistent index infinite infinity input inside int integer internal into ints invalid is it
item iterable iterate iteration join kept key keyword keywords knows large least left len length line lines list lists literal load local long manual
many mapping maximum mean method missing module modulo moment most msg much multiple must name names nan negative nested nesting never nil no nobody
non none nonetype not number numbering numbers o obsolete octal of one only op operand operation or ord originalname other out overflow page parameter
parens passed point points positional predeclared presses primary profiler program quotes range recursion recursively referenced remembers remove
repeat replacement requires return returned round row run running s said separator sequence set shift short show signed single slice somebody source
spec specification split stack starlark start statement step str stray string strings substring support supported switch symbol syntax t table takes
tap text that the there things this time title to too trailing true tuple type types u unary undefined unexpected unhandled unhashable unicode
unimplemented uninitialized unknown unmatched unpack unparenthesized unsigned unsupported update use valid value values variable want wants was what
when with without x y you zero zip
`) {
		m[w] = true
	}
	return m
}()
