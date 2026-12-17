// Package slug normalizes user input into URL slugs.
//
// It is a port of composables/useSlugHelper.ts from the original Nuxt app and must stay
// behavior-compatible so existing slugs keep resolving.
package slug

import (
	"regexp"
	"strings"
)

// jsSpace mirrors JavaScript's \s class (RE2's \s is ASCII-only).
const jsSpace = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

var (
	invalidChars = regexp.MustCompile(`[^-\w` + jsSpace + `]`)
	separators   = regexp.MustCompile(`[-` + jsSpace + `]+`)
)

// Create transliterates known non-ASCII characters, strips anything that is not a word
// character, dash or whitespace, collapses runs of dashes/whitespace into a single dash
// and lowercases the result.
func Create(input string) string {
	var b strings.Builder
	b.Grow(len(input))
	for _, r := range input {
		if repl, ok := charMap[r]; ok {
			b.WriteString(repl)
		} else {
			b.WriteRune(r)
		}
	}
	s := invalidChars.ReplaceAllString(b.String(), "")
	s = separators.ReplaceAllString(s, "-")
	return strings.TrimSpace(strings.ToLower(s))
}
