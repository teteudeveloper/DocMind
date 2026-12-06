package engine

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Terms returns the lowercase, accent-free word tokens of text. Tokens that start with a symbol
// are skipped. The memory lexical index and the hashing embeddings use it (an approximation of
// unaccent + tsvector).
func Terms(text string) []string {
	r := []rune(text)
	var out []string
	for _, sp := range TokenSpans(text) {
		if sp.End <= sp.Start {
			continue
		}
		first := r[sp.Start]
		if !unicode.IsLetter(first) && !unicode.IsNumber(first) {
			continue
		}
		out = append(out, Unaccent(strings.ToLower(string(r[sp.Start:sp.End]))))
	}
	return out
}

// Unaccent removes combining marks after canonical decomposition.
func Unaccent(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		return s
	}
	return out
}
