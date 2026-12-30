package route

import (
	"net/url"
	"strings"
)

// Normalize returns the path to match for u. Usually that is u.Path, and
// escaped is false.
//
// If the client used an unusual spelling, every segment is decoded, except
// that "%" and "/" inside a segment stay encoded as "%25" and "%2F", so that an
// encoded slash never separates segments. Then escaped is true, and the values
// found in the path must be decoded with Unescape.
//
// ok is false for paths that no route may match.
func Normalize(u *url.URL) (path string, escaped, ok bool) {
	if u.RawPath == "" {
		// Path is what the client sent, or its decoded form without any
		// encoded slash. The tree refuses empty and dot segments.
		return u.Path, false, u.Path != "" && u.Path[0] == '/'
	}
	if u.Path == "" || u.Path[0] != '/' || hasDotSegment(u.Path) {
		return "", false, false
	}
	spelled := u.EscapedPath()
	var b strings.Builder
	b.Grow(len(spelled))
	for seg := range strings.SplitSeq(spelled[1:], "/") {
		s, err := url.PathUnescape(seg)
		if err != nil {
			return "", false, false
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
	return b.String(), true, true
}

// hasDotSegment looks at the decoded path, so it also finds dot segments that
// are only visible after decoding a slash, as in "..%2Fetc".
func hasDotSegment(path string) bool {
	for s := range strings.SplitSeq(path, "/") {
		if isDots(s) {
			return true
		}
	}
	return false
}

// Unescape decodes a value matched in a normalized path.
func Unescape(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	return strings.NewReplacer("%25", "%", "%2F", "/").Replace(s)
}
