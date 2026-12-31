package z

import (
	"encoding/json/v2"
	"math"
	"net/netip"
	"net/url"
	"reflect"
	"regexp"
	"strings"
)

type op uint8

const (
	opMin op = iota
	opMax
	opLength
	opGt
	opLt
	opMultipleOf
	opFormat
	opRegex
	opStartsWith
	opEndsWith
	opIncludes
	opTrim
	opLower
	opUpper
	opTypes
	opRefine
)

// check is one rule. Which operand is used depends on op and on the schema.
type check struct {
	op     op
	num    float64
	i      int64
	str    string
	re     *regexp.Regexp
	refine *refinement
	msg    message
	path   []any
	values []any // opTypes
}

// refinement is a custom rule.
type refinement struct {
	typ  reflect.Type // the type fn needs; nil for scalars
	nilF bool
	// decode builds the argument of run from JSON; nil for scalars.
	decode func(data []byte, opts json.Options) (any, error)
	// run reports the issues that fn finds, or one empty issue.
	run func(v any) []Issue
}

func refineScalar[T any](fn func(T) bool) check {
	return check{op: opRefine, refine: &refinement{nilF: fn == nil, run: runBool(fn)}}
}

func runBool[T any](fn func(T) bool) func(any) []Issue {
	return func(v any) []Issue {
		if t, _ := v.(T); fn(t) {
			return nil
		}
		return []Issue{{Code: Custom}}
	}
}

func refineDecoded[T any](fn func(T) bool) check {
	return check{op: opRefine, refine: &refinement{
		typ: reflect.TypeFor[T](), nilF: fn == nil, decode: decodeTo[T], run: runBool(fn),
	}}
}

func decodeTo[T any](data []byte, opts json.Options) (any, error) {
	var v T
	err := json.Unmarshal(data, &v, opts)
	return v, err
}

// RefineCtx collects the issues of a SuperRefine function.
type RefineCtx struct{ issues []Issue }

// AddIssue reports a problem. The path is relative to the refined value. An
// empty code becomes [Custom], and an empty message the default text.
func (c *RefineCtx) AddIssue(iss Issue) { c.issues = append(c.issues, iss) }

func superRefine[T any](fn func(T, *RefineCtx)) check {
	return check{op: opRefine, refine: &refinement{
		typ: reflect.TypeFor[T](), nilF: fn == nil, decode: decodeTo[T],
		run: func(v any) []Issue {
			var c RefineCtx
			t, _ := v.(T)
			fn(t, &c)
			for i := range c.issues {
				if c.issues[i].Code == "" {
					c.issues[i].Code = Custom
				}
			}
			return c.issues
		},
	}}
}

// The patterns are those of Zod v4. Its "date" pattern is replaced by a check
// that is easier to read.
var (
	uuidRE     = regexp.MustCompile(`^(?:[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[1-8][0-9a-fA-F]{3}-[89abAB][0-9a-fA-F]{3}-[0-9a-fA-F]{12}|00000000-0000-0000-0000-000000000000|ffffffff-ffff-ffff-ffff-ffffffffffff)$`)
	base64RE   = regexp.MustCompile(`^(?:[0-9a-zA-Z+/]{4})*(?:[0-9a-zA-Z+/]{2}==|[0-9a-zA-Z+/]{3}=)?$`)
	timeRE     = regexp.MustCompile(`^(?:[01]\d|2[0-3]):[0-5]\d(?::[0-5]\d(?:\.\d+)?)?$`)
	fullTimeRE = regexp.MustCompile(`^(?:[01]\d|2[0-3]):[0-5]\d:[0-5]\d(?:\.\d+)?$`)
	offsetRE   = regexp.MustCompile(`^[+-](?:[01]\d|2[0-3]):[0-5]\d$`)
)

// checkFormat returns the text, which some formats clean up, and whether it
// is valid.
func checkFormat(name, s string) (string, bool) {
	switch name {
	case "email":
		return s, isEmail(s)
	case "uuid":
		return s, uuidRE.MatchString(s)
	case "base64":
		return s, base64RE.MatchString(s)
	case "time":
		return s, timeRE.MatchString(s)
	case "date":
		return s, isDate(s)
	case "datetime", "datetimeoffset":
		date, rest, ok := strings.Cut(s, "T")
		if !ok || !isDate(date) {
			return s, false
		}
		if t, ok := strings.CutSuffix(rest, "Z"); ok {
			return s, fullTimeRE.MatchString(t)
		}
		i := strings.LastIndexAny(rest, "+-")
		return s, name == "datetimeoffset" && i >= 0 && offsetRE.MatchString(rest[i:]) && fullTimeRE.MatchString(rest[:i])
	case "ipv4":
		a, err := netip.ParseAddr(s)
		return s, err == nil && a.Is4()
	case "ipv6":
		a, err := netip.ParseAddr(s)
		return s, err == nil && a.Is6() && a.Zone() == ""
	case "url":
		t := trim(s)
		u, err := url.Parse(t)
		if err != nil || u.Scheme == "" || strings.ContainsAny(t, " \t\r\n") {
			return s, false
		}
		web := strings.EqualFold(u.Scheme, "http") || strings.EqualFold(u.Scheme, "https")
		return t, !web || u.Hostname() != ""
	}
	return s, false
}

// isEmail matches Zod's pattern
//
//	^(?:[A-Za-z0-9_'+\-]+\.)*[A-Za-z0-9_'+\-]*[A-Za-z0-9_+-]@(?:[A-Za-z0-9][A-Za-z0-9\-]*\.)+[A-Za-z]{2,}$
//
// without the cost of a regular expression.
func isEmail[S string | []byte](s S) bool {
	at := 0
	for ; at < len(s) && s[at] != '@'; at++ {
		c := s[at]
		switch {
		case isAlnum(c), c == '_', c == '+', c == '-', c == '\'':
		case c == '.' && at > 0 && s[at-1] != '.':
		default:
			return false
		}
	}
	if at == 0 || at == len(s) || s[at-1] == '.' || s[at-1] == '\'' {
		return false
	}
	label, dots := at+1, 0
	letters := true
	for i := label; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '.' && i > label:
			label, dots, letters = i+1, dots+1, true
		case isAlnum(c):
			letters = letters && c > '9'
		case c == '-' && i > label:
			letters = false
		default:
			return false
		}
	}
	return dots > 0 && letters && len(s)-label >= 2
}

func isAlnum(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

func isDate(s string) bool {
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return false
	}
	num := func(s string) int {
		n := 0
		for _, c := range []byte(s) {
			if c < '0' || c > '9' {
				return -1
			}
			n = n*10 + int(c-'0')
		}
		return n
	}
	y, m, d := num(s[:4]), num(s[5:7]), num(s[8:])
	if y < 0 || m < 1 || m > 12 || d < 1 {
		return false
	}
	days := [...]int{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}[m-1]
	if m == 2 && y%4 == 0 && (y%100 != 0 || y%400 == 0) {
		days = 29
	}
	return d <= days
}

// trim removes the characters that JavaScript's trim removes.
func trim(s string) string {
	return strings.Trim(s, "\t\n\v\f\r \u00a0\u1680\u2000\u2001\u2002\u2003\u2004\u2005\u2006\u2007\u2008\u2009\u200a\u2028\u2029\u202f\u205f\u3000\ufeff")
}

// isMultiple allows the rounding errors that Zod allows, so that 0.3 and even
// 0.1+0.2 are multiples of 0.1.
func isMultiple(v, step float64) bool {
	ratio := v / step
	const epsilon = 1.0 / (1 << 52)
	return math.Abs(ratio-math.Round(ratio)) < 4*epsilon*max(math.Abs(ratio), 1)
}
