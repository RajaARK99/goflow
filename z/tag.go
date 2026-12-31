package z

import (
	"errors"
	"fmt"
	"strings"
)

// tagRule is one rule of a struct tag: name=arg 'message'.
type tagRule struct {
	name, arg string
	hasArg    bool
	msg       []string
}

// parseTag splits the z tag of a struct field. Rules are separated by commas.
// Texts in single quotes may contain anything; a quote is written twice there.
func parseTag(tag string) ([]tagRule, error) {
	var rules []tagRule
	rest := strings.TrimSpace(tag)
	quoted := func() (string, error) {
		var b strings.Builder
		for i := 1; i < len(rest); i++ {
			if rest[i] != '\'' {
				b.WriteByte(rest[i])
				continue
			}
			if i+1 < len(rest) && rest[i+1] == '\'' {
				b.WriteByte('\'')
				i++
				continue
			}
			rest = strings.TrimSpace(rest[i+1:])
			return b.String(), nil
		}
		return "", errors.New("a quote is not closed")
	}
	for {
		var r tagRule
		if i := strings.IndexAny(rest, "=,'"); i < 0 {
			r.name, rest = rest, ""
		} else {
			r.name, rest = rest[:i], rest[i:]
		}
		r.name = strings.TrimSpace(r.name)
		var err error
		if strings.HasPrefix(rest, "=") {
			rest, r.hasArg = strings.TrimSpace(rest[1:]), true
			if strings.HasPrefix(rest, "'") {
				if r.arg, err = quoted(); err != nil {
					return nil, err
				}
			} else {
				i := strings.IndexAny(rest, ",'")
				if i < 0 {
					i = len(rest)
				}
				r.arg, rest = strings.TrimSpace(rest[:i]), rest[i:]
			}
		}
		if strings.HasPrefix(rest, "'") {
			msg, err := quoted()
			if err != nil {
				return nil, err
			}
			r.msg = []string{msg}
		}
		if r.name == "" && (r.hasArg || r.msg == nil) {
			return nil, errors.New("a rule has no name")
		}
		rules = append(rules, r)
		if rest == "" {
			return rules, nil
		}
		if rest[0] != ',' {
			return nil, fmt.Errorf("there must be a comma before %q", rest)
		}
		rest = strings.TrimSpace(rest[1:])
	}
}

// applyTag adds the rules of a struct tag to the schema of a field. They have
// the names of the methods and functions of this package.
func applyTag(n *node, tag string) (*node, error) {
	rules, err := parseTag(tag)
	if err != nil {
		return nil, err
	}
	for i, r := range rules {
		first := i == 0
		if n, err = r.apply(n, first); err != nil {
			name := r.name
			if name == "" {
				name = "the message"
			}
			return nil, fmt.Errorf("%s: %w", name, err)
		}
	}
	return n, nil
}
