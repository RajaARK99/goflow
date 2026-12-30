package z

import "regexp"

// StringSchema accepts text. Rules run in the order they were added, so
// String().Trim().Min(1) checks the trimmed text.
type StringSchema struct{ common[StringSchema] }

func wrapString(n *node) *StringSchema { return &StringSchema{common[StringSchema]{n, wrapString}} }

// String accepts text.
func String(msg ...string) *StringSchema {
	return wrapString(&node{kind: kindString, msg: text(msg)})
}

func format(name string, msg []string) *StringSchema {
	return wrapString(&node{kind: kindString, msg: text(msg), checks: []check{{op: opFormat, str: name}}})
}

// Email accepts practical email addresses, with the pattern Zod uses. It does
// not check that the address exists.
func Email(msg ...string) *StringSchema { return format("email", msg) }

// UUID accepts UUIDs of RFC 9562, including the nil and max UUIDs.
func UUID(msg ...string) *StringSchema { return format("uuid", msg) }

// URL accepts absolute URLs with any scheme and removes surrounding space.
func URL(msg ...string) *StringSchema { return format("url", msg) }

// ISODate accepts existing dates written as YYYY-MM-DD.
func ISODate(msg ...string) *StringSchema { return format("date", msg) }

// ISOTime accepts HH:MM with optional seconds and fraction.
func ISOTime(msg ...string) *StringSchema { return format("time", msg) }

// ISODateTime accepts UTC timestamps that end in "Z". Use ISODateTimeOffset
// for time.Time values that may be in another zone.
func ISODateTime(msg ...string) *StringSchema { return format("datetime", msg) }

// ISODateTimeOffset accepts timestamps that end in "Z" or an offset such as
// "+01:00".
func ISODateTimeOffset(msg ...string) *StringSchema { return format("datetimeoffset", msg) }

// IPv4 accepts dotted IPv4 addresses.
func IPv4(msg ...string) *StringSchema { return format("ipv4", msg) }

// IPv6 accepts IPv6 addresses without a zone.
func IPv6(msg ...string) *StringSchema { return format("ipv6", msg) }

// Base64 accepts padded standard base64.
func Base64(msg ...string) *StringSchema { return format("base64", msg) }

// Min sets the smallest length in Unicode code points.
func (s *StringSchema) Min(n int, msg ...string) *StringSchema {
	return s.check(check{op: opMin, num: float64(n)}, msg)
}

// Max sets the largest length in Unicode code points.
func (s *StringSchema) Max(n int, msg ...string) *StringSchema {
	return s.check(check{op: opMax, num: float64(n)}, msg)
}

// Length sets the exact length in Unicode code points.
func (s *StringSchema) Length(n int, msg ...string) *StringSchema {
	return s.check(check{op: opLength, num: float64(n)}, msg)
}

// Nonempty is Min(1).
func (s *StringSchema) Nonempty(msg ...string) *StringSchema { return s.Min(1, msg...) }

// Regex requires a match of an RE2 expression. Anchor it with ^ and $ to
// match the whole text.
func (s *StringSchema) Regex(expr string, msg ...string) *StringSchema {
	re, err := regexp.Compile(expr)
	out := s.check(check{op: opRegex, str: expr, re: re}, msg)
	if err != nil {
		return out.with(func(n *node) { n.problem("invalid pattern: %w", err) })
	}
	return out
}

// StartsWith requires a prefix.
func (s *StringSchema) StartsWith(prefix string, msg ...string) *StringSchema {
	return s.check(check{op: opStartsWith, str: prefix}, msg)
}

// EndsWith requires a suffix.
func (s *StringSchema) EndsWith(suffix string, msg ...string) *StringSchema {
	return s.check(check{op: opEndsWith, str: suffix}, msg)
}

// Includes requires a substring.
func (s *StringSchema) Includes(part string, msg ...string) *StringSchema {
	return s.check(check{op: opIncludes, str: part}, msg)
}

// Trim removes surrounding white space.
func (s *StringSchema) Trim() *StringSchema { return s.check(check{op: opTrim}, nil) }

// ToLowerCase changes the text to lower case.
func (s *StringSchema) ToLowerCase() *StringSchema { return s.check(check{op: opLower}, nil) }

// ToUpperCase changes the text to upper case.
func (s *StringSchema) ToUpperCase() *StringSchema { return s.check(check{op: opUpper}, nil) }

// Default is used when an object field is absent.
func (s *StringSchema) Default(v string) *StringSchema { return s.setDefault(v) }

// Refine adds a custom rule.
func (s *StringSchema) Refine(fn func(string) bool, msg ...string) *StringSchema {
	return s.check(refineScalar(fn), msg)
}
