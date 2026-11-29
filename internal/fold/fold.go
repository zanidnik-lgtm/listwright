// Package fold makes text comparable without caring about case or accents:
// "Björk", "BJORK" and "bjork" fold to the same string, and so do "Ágætis" and
// "agaetis". It is the one place that decides what "the same" means, so the
// library search, the rule operators and the taste matcher agree.
package fold

import (
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// letters are the few letters that have no combining-mark form, so
// decomposition alone leaves them alone.
var letters = map[rune]string{
	'æ': "ae", 'œ': "oe", 'ø': "o", 'ß': "ss", 'đ': "d", 'ł': "l", 'ð': "d", 'þ': "th", 'ı': "i",
}

// String lower-cases s, removes accents (marks left after Unicode NFD
// decomposition) and spells out æ→ae, ø→o, ß→ss, đ→d, ł→l (and œ, ð, þ, ı).
// Letters from other scripts (Greek, Cyrillic) are lower-cased but kept; Greek
// tonos is a mark, so "Ελλάδα" and "ελλαδα" are the same.
func String(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if rep, ok := letters[r]; ok {
			b.WriteString(rep)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Contains reports whether folded s contains folded sub.
func Contains(s, sub string) bool { return strings.Contains(String(s), String(sub)) }

// Equal reports whether a and b fold to the same string.
func Equal(a, b string) bool { return String(a) == String(b) }
