package route

import (
	"net/url"
	"strings"
)

// Normalize returns the path to match for u. Every segment is decoded, except
// that "%" and "/" inside a segment stay encoded as "%25" and "%2F", so an
// encoded slash never separates segments. Unescape decodes the values found.
//
// ok is false for paths that no route may match: paths that do not start with
// a slash, and paths with empty or dot segments, encoded or not.
func Normalize(u *url.URL) (path string, ok bool) {
	path = u.Path
	if path == "" || path[0] != '/' {
		return "", false
	}
	plain := u.RawPath == ""
	for i := range len(path) {
		switch path[i] {
		case '%':
			plain = false
		case '/':
			if i+1 == len(path) {
				break
			}
			if path[i+1] == '/' && u.RawPath == "" || path[i+1] == '.' && isDotSegment(path[i+1:]) {
				return "", false
			}
		}
	}
	if plain {
		return path, true
	}
	escaped := u.EscapedPath()
	if strings.Contains(escaped, "//") {
		return "", false
	}
	var b strings.Builder
	b.Grow(len(escaped))
	for seg := range strings.SplitSeq(escaped[1:], "/") {
		s, err := url.PathUnescape(seg)
		if err != nil {
			return "", false
		}
		b.WriteByte('/')
		for i := range len(s) {
			switch s[i] {
			case '%':
				b.WriteString("%25")
			case '/':
				b.WriteString("%2F")
			default:
				b.WriteByte(s[i])
			}
		}
	}
	return b.String(), true
}

// isDotSegment reports whether s starts with the segment "." or "..". It is
// applied to the decoded path, so it also finds dot segments that are only
// visible after decoding a slash, as in "..%2Fetc".
func isDotSegment(s string) bool {
	s = strings.TrimPrefix(s, ".")
	s = strings.TrimPrefix(s, ".")
	return s == "" || s[0] == '/'
}

// Unescape decodes a value matched in a normalized path.
func Unescape(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	return strings.NewReplacer("%25", "%", "%2F", "/").Replace(s)
}
