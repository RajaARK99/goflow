// Package regexsyntax compares the regular expressions of Go and JSON Schema.
package regexsyntax

import "strings"

// IsPortable reports whether an RE2 expression means the same in ECMA-262
// with the "u" flag, which JSON Schema recommends. It is conservative.
func IsPortable(expr string) bool {
	for i := 0; i < len(expr); i++ {
		rest := expr[i:]
		switch {
		case strings.HasPrefix(rest, "[["), strings.HasPrefix(rest, "[^["):
			return false // may be a class such as [[:alpha:]]
		case strings.HasPrefix(rest, "[:"):
			return false
		case strings.HasPrefix(rest, "(?"):
			if !strings.HasPrefix(rest, "(?:") && !strings.HasPrefix(rest, "(?<") {
				return false
			}
		case expr[i] == '\\':
			i++
			if i == len(expr) {
				return false
			}
			switch next := expr[i]; {
			case strings.IndexByte("dDwWsSbBnrtfv", next) >= 0:
			case next == 'x' || next == 'p' || next == 'P':
				// \x41 and \p{L} are common to both; \x{41} and \pL are not.
				if brace := i+1 < len(expr) && expr[i+1] == '{'; brace == (next == 'x') {
					return false
				}
			case isAlnum(next):
				return false
			}
		}
	}
	return true
}

func isAlnum(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}
