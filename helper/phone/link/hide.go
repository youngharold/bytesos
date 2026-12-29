package link

import (
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Hide takes out of a text what belongs to a person: places of their files,
// addresses, numbers that name one device, keys. It works by the form of things.
// A name that stands somewhere without such a form it cannot know, see HideNames,
// and nobody can know it in a plain list of files.
// So a person still reads the text before it goes anywhere.
func Hide(s string) string {
	all := strings.Split(s, "\n")
	for i, l := range all {
		if secret.MatchString(l) {
			all[i] = "[a line about a password or key is left out]"
			continue
		}
		for _, f := range forms {
			l = f.find.ReplaceAllString(l, f.put)
		}
		l = places(l)
		l = four.ReplaceAllStringFunc(l, func(a string) string {
			// The version of a driver looks the same. It is called one, or stands in a title like "Example - System - 10.1.24.3"
			if _, err := netip.ParseAddr(a); err != nil || strings.HasPrefix(strings.ToLower(a), "v") || strings.HasPrefix(a, " - ") {
				return a
			}
			return "[address]"
		})
		l = six.ReplaceAllStringFunc(l, func(a string) string {
			if _, err := netip.ParseAddr(a); err != nil || !strings.ContainsAny(a, "0123456789") {
				return a
			}
			return "[address]"
		})
		all[i] = long.ReplaceAllStringFunc(l, func(k string) string {
			if strings.ContainsAny(k, "0123456789") && strings.IndexFunc(k, unicode.IsLetter) >= 0 {
				return "[key]"
			}
			return k
		})
	}
	return strings.Join(all, "\n")
}

// places leaves only those places that every Windows has
func places(l string) string {
	var b strings.Builder
	for {
		m := place.FindStringIndex(l)
		if m == nil {
			b.WriteString(l)
			return b.String()
		}
		p, end := l[m[0]:m[1]], m[1]
		if n := len(p); n > 2 && p[n-2] == ' ' && strings.HasPrefix(l[end:], ":") {
			p, end = p[:n-2], end-1 // that is already the drive of the next one
		}
		b.WriteString(l[:m[0]])
		if k := known.FindString(p); k != "" && !strings.Contains(p, "..") {
			b.WriteString(k) // what follows is looked at on its own
			l = l[m[0]+len(k):]
			continue
		}
		b.WriteString("[place of a file]" + strings.Repeat(" ", end-m[0]-len(p)))
		l = l[end:]
	}
}

var (
	secret = regexp.MustCompile(`(?i)(pass(word|wort|phrase|code)?s?|kennw(o|ö)rt(er)?|pwd|mots? de passe|contrase(ñ|n)as?|secret|token|api.?key|key content|schl(ü|u|ue)sselinhalt|psk)\s*("|')?\s*[:=]`)
	forms  = []struct {
		find *regexp.Regexp
		put  string
	}{
		{regexp.MustCompile(`[\pL\pN._%+-]+@[\pL\pN-]+(\.[\pL\pN-]+)+`), "[mail address]"},
		{regexp.MustCompile(`\bS-1-(5-21|12-1)(-\d+)+\b`), "[number of a person]"},
		{regexp.MustCompile(`(?i)\b[0-9a-f]{2}([:-][0-9a-f]{2}){5}\b`), "[address of a card]"},
		{regexp.MustCompile(`\b\d{6}(-\d{6}){7}\b`), "[key]"},
		{regexp.MustCompile(`(?i)\b[0-9a-z]{5}(-[0-9a-z]{5}){4}\b`), "[key]"},
		{regexp.MustCompile(`(^|[\s"'(=])\\\\[^\s\\"'|<>]+\\[^\t"'|<>]*`), "${1}[place in a network]"},
	}
	// A place ends where a line, a quotation or a column ends. Blanks belong to it.
	place = regexp.MustCompile(`(?i)\b[a-z]:[\\/]([^\s"<>|*?:]([^\s"<>|*?:]| {1,2}[^\s"<>|*?:])*)?`)
	known = regexp.MustCompile(`(?i)^[a-z]:[\\/]+((windows|program files \(x86\)|program files|programdata)([\\/ ]|$)|$)`)
	four  = regexp.MustCompile(`(?i)(\bversion | - |\bv)?\b\d{1,3}(\.\d{1,3}){3}\b`)
	six   = regexp.MustCompile(`(?i)\b[0-9a-f]{1,4}:[0-9a-f:]*:[0-9a-f:]*\b`)
	long  = regexp.MustCompile(`[A-Za-z0-9+/_=-]{40,}`)
)

// HideNames takes out names that the helper knows on this computer: of people,
// of the computer, of networks. The names themselves never leave it.
func HideNames(s string, names []string) string {
	names = slices.Clone(names)
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) }) // "Anna Example" before "Anna"
	for _, n := range names {
		n = strings.TrimSpace(n)
		size, tight := utf8.RuneCountInString(n), strings.IndexFunc(n, noGaps) >= 0
		if size < 2 {
			continue
		}
		any := "(?i)"
		if size == 2 && !tight { // "Jo", but not every "jo"
			any = ""
		}
		find, err := regexp.Compile(any + regexp.QuoteMeta(n))
		if err != nil {
			continue
		}
		var b strings.Builder
		at := 0
		for _, m := range find.FindAllStringIndex(s, -1) {
			before, _ := utf8.DecodeLastRuneInString(s[:m[0]])
			after, _ := utf8.DecodeRuneInString(s[m[1]:])
			if !tight && (letter(before) || letter(after)) { // a part of another word
				continue
			}
			b.WriteString(s[at:m[0]] + "[name]")
			at = m[1]
		}
		s = b.String() + s[at:]
	}
	return s
}

// noGaps: letters of languages that write words without a blank between them
func noGaps(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hangul, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

func letter(r rune) bool { return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
