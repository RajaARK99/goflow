// Package route parses route patterns and matches request paths against them.
// It knows nothing about HTTP handlers, schemas, or JSON.
package route

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Pattern is a parsed route pattern such as "/users/:id".
type Pattern struct {
	// Names holds the parameter names in path order.
	Names []string

	tokens []token
	shape  string
}

type tokenKind uint8

const (
	literal tokenKind = iota
	param
	wildcard
)

// token is a run of literal text, or one parameter or wildcard segment.
type token struct {
	kind tokenKind
	text string
}

// Shape is the pattern with its parameter names removed. Two patterns with
// the same shape match exactly the same paths.
func (p Pattern) Shape() string { return p.shape }

// Parse checks and parses a pattern.
func Parse(s string) (Pattern, error) {
	if !strings.HasPrefix(s, "/") {
		return Pattern{}, fmt.Errorf("pattern %q must start with %q", s, "/")
	}
	var p Pattern
	var shape, lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			p.tokens = append(p.tokens, token{literal, lit.String()})
			lit.Reset()
		}
	}
	segs := strings.Split(s[1:], "/")
	for i, seg := range segs {
		lit.WriteByte('/')
		shape.WriteByte('/')
		last := i == len(segs)-1
		if seg == "" {
			if !last || s == "//" {
				return Pattern{}, fmt.Errorf("pattern %q has an empty segment", s)
			}
			continue
		}
		if kind := seg[0]; kind == ':' || kind == '*' {
			name := seg[1:]
			if !validName(name) {
				return Pattern{}, fmt.Errorf("pattern %q: %q is not a valid parameter; a parameter is a whole segment named with letters, digits, and underscores", s, seg)
			}
			if slices.Contains(p.Names, name) {
				return Pattern{}, fmt.Errorf("pattern %q repeats the parameter name %q", s, name)
			}
			if kind == '*' && !last {
				return Pattern{}, fmt.Errorf("pattern %q: wildcard %q must be the last segment", s, seg)
			}
			flush()
			tk := token{kind: param}
			if kind == '*' {
				tk.kind = wildcard
			}
			p.tokens = append(p.tokens, tk)
			p.Names = append(p.Names, name)
			shape.WriteByte(kind)
			continue
		}
		if err := checkLiteral(seg); err != nil {
			return Pattern{}, fmt.Errorf("pattern %q: %w", s, err)
		}
		lit.WriteString(seg)
		shape.WriteString(seg)
	}
	flush()
	p.shape = shape.String()
	return p, nil
}

func validName(s string) bool {
	for i, c := range []byte(s) {
		letter := c == '_' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
		if !letter && (i == 0 || c < '0' || c > '9') {
			return false
		}
	}
	return s != ""
}

func checkLiteral(seg string) error {
	if seg == "." || seg == ".." {
		return errors.New("dot segments are not allowed")
	}
	if !utf8.ValidString(seg) {
		return errors.New("literal is not valid UTF-8")
	}
	for _, r := range seg {
		if strings.ContainsRune("?#{}%:*", r) || unicode.IsSpace(r) || unicode.IsControl(r) {
			return fmt.Errorf("character %q is not allowed in the literal %q", r, seg)
		}
	}
	return nil
}
