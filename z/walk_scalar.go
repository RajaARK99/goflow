package z

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (w *walker) enum(n *compiled, v any, raw []byte) {
	match := slices.ContainsFunc(n.values, func(e any) bool {
		if i, ok := e.(int64); ok {
			f, isNum := v.(float64)
			return isNum && f == float64(i)
		}
		return e == v
	})
	if !match {
		w.mismatch(n, "", v, false)
		return
	}
	if f, ok := v.(float64); ok && f == math.Trunc(f) && math.Abs(f) <= maxSafeInt {
		w.out = strconv.AppendInt(w.out, int64(f), decimal) // 5.0 must decode into an integer
		return
	}
	w.write(raw)
}

func (w *walker) string(n *compiled, s string, raw []byte) {
	original := s
	for i := range n.checks {
		c := &n.checks[i]
		switch c.op {
		case opTrim:
			s = trim(s)
		case opLower:
			s = strings.ToLower(s)
		case opUpper:
			s = strings.ToUpper(s)
		case opMin, opMax, opLength:
			if iss, ok := size(c, utf8.RuneCountInString(s)); !ok {
				iss.Origin, iss.Input = "string", s
				w.add(n, c.msg, iss, false)
			}
		case opRefine:
			w.runRefinement(n, c, s)
		default:
			clean, ok := c.format(s)
			if !ok {
				w.add(n, c.msg, c.formatIssue(s), false)
			}
			s = clean
		}
	}
	if s == original {
		w.write(raw)
		return
	}
	w.out, _ = jsontext.AppendQuote(w.out, s) // s came from valid JSON
}

// format applies a rule about the form of text. It returns the text, which
// some formats clean up.
func (c *check) format(s string) (string, bool) {
	switch c.op {
	case opFormat:
		return checkFormat(c.str, s)
	case opRegex:
		return s, c.re.MatchString(s)
	case opStartsWith:
		return s, strings.HasPrefix(s, c.str)
	case opEndsWith:
		return s, strings.HasSuffix(s, c.str)
	default:
		return s, strings.Contains(s, c.str)
	}
}

func (c *check) formatIssue(s string) Issue {
	iss := Issue{Code: InvalidFormat, Input: s}
	switch c.op {
	case opFormat:
		iss.Format = strings.TrimSuffix(c.str, "offset")
	case opRegex:
		iss.Format, iss.Pattern = "regex", "/"+c.str+"/"
	case opStartsWith:
		iss.Format, iss.Prefix = "starts_with", c.str
	case opEndsWith:
		iss.Format, iss.Suffix = "ends_with", c.str
	default:
		iss.Format, iss.Includes = "includes", c.str
	}
	return iss
}

// size checks the length of text or an array.
func size(c *check, got int) (iss Issue, ok bool) {
	limit := int(c.num)
	switch {
	case got < limit && c.op != opMax:
		return Issue{Code: TooSmall, Minimum: limit, Inclusive: true, Exact: c.op == opLength}, false
	case got > limit && c.op != opMin:
		return Issue{Code: TooBig, Maximum: limit, Inclusive: true, Exact: c.op == opLength}, false
	}
	return Issue{}, true
}

func (w *walker) number(n *compiled, raw []byte) {
	if n.kind == kindInt {
		if v, err := strconv.ParseInt(string(raw), decimal, bits64); err == nil && v >= n.min && v <= n.max {
			w.intChecks(n, v)
			return
		}
	}
	f, _ := strconv.ParseFloat(string(raw), bits64) // overflow gives an infinity
	switch {
	case n.kind != kindInt && n.kind != kindNumber && n.kind != kindEnum:
		w.mismatch(n, "number", f, false)
	case math.IsInf(f, 0) && n.kind != kindInt:
		w.mismatch(n, infinity(f), f, false)
	case n.kind == kindEnum:
		w.enum(n, f, raw)
	case n.kind == kindNumber:
		w.write(raw)
		w.float(n, f)
	default:
		w.int(n, f, raw)
	}
}

func infinity(f float64) string {
	if f < 0 {
		return "-Infinity"
	}
	return "Infinity"
}

func (w *walker) float(n *compiled, f float64) {
	for i := range n.checks {
		c := &n.checks[i]
		var iss Issue
		switch {
		case c.op == opRefine:
			w.runRefinement(n, c, f)
			continue
		case c.op == opMin && f < c.num, c.op == opGt && f <= c.num:
			iss.Code, iss.Minimum = TooSmall, c.num
		case c.op == opMax && f > c.num, c.op == opLt && f >= c.num:
			iss.Code, iss.Maximum = TooBig, c.num
		case c.op == opMultipleOf && !isMultiple(f, c.num):
			iss.Code, iss.Divisor = NotMultipleOf, c.num
		default:
			continue
		}
		iss.Origin, iss.Inclusive, iss.Input = "number", c.op == opMin || c.op == opMax, f
		w.add(n, c.msg, iss, false)
	}
}

func (w *walker) int(n *compiled, f float64, raw []byte) {
	v, err := strconv.ParseInt(string(raw), decimal, bits64)
	if err != nil && !errors.Is(err, strconv.ErrRange) {
		// Written with a fraction or exponent. Beyond the safe range f may
		// not be the number that was written.
		if f != math.Trunc(f) || math.Abs(f) > maxSafeInt && n.max > maxSafeInt {
			w.add(n, message{}, Issue{Code: InvalidType, Expected: "int", received: "number", Input: f}, true)
			w.write(zero)
			return
		}
		v, err = int64(f), nil
		if math.Abs(f) > maxSafeInt {
			err = strconv.ErrRange
		}
	}
	var iss Issue
	switch {
	case err != nil && f > 0, err == nil && v > n.max:
		iss.Code, iss.Maximum = TooBig, n.max
	case err != nil, v < n.min:
		iss.Code, iss.Minimum = TooSmall, n.min
	}
	iss.Origin, iss.Inclusive = n.origin, true
	if err != nil { // no int64 can hold the value
		iss.Input = f
		w.add(n, message{}, iss, true)
		w.write(zero)
		return
	}
	if iss.Code != "" {
		iss.Input = v
		w.add(n, message{}, iss, false)
	}
	w.intChecks(n, v)
}

// intChecks writes v and applies the rules added to the schema.
func (w *walker) intChecks(n *compiled, v int64) {
	if !w.quiet {
		w.out = strconv.AppendInt(w.out, v, decimal)
	}

	for i := range n.checks {
		c := &n.checks[i]
		var iss Issue
		switch {
		case c.op == opRefine:
			w.runRefinement(n, c, v)
			continue
		case c.op == opMin && v < c.i, c.op == opGt && v <= c.i:
			iss.Code, iss.Minimum = TooSmall, c.i
		case c.op == opMax && v > c.i, c.op == opLt && v >= c.i:
			iss.Code, iss.Maximum = TooBig, c.i
		case c.op == opMultipleOf && v%c.i != 0:
			iss.Code, iss.Divisor = NotMultipleOf, c.i
		default:
			continue
		}
		iss.Origin, iss.Inclusive, iss.Input = "number", c.op == opMin || c.op == opMax, v
		w.add(n, c.msg, iss, false)
	}
}

// listsRaw reports, without allocating, whether raw is one of the texts of an
// enum. It may miss texts that are written with escapes.
func (n *compiled) listsRaw(raw []byte) bool {
	for _, v := range n.values {
		if s, ok := v.(string); ok && s == string(raw[1:len(raw)-1]) && bytes.IndexByte(raw, '\\') < 0 {
			return true
		}
	}
	return false
}

// accepts applies the rules of a schema with bytesOnly. It avoids a copy of
// the text in the common case that the text is valid.
func (n *compiled) accepts(b []byte) bool {
	for i := range n.checks {
		c := &n.checks[i]
		ok := false
		switch c.op {
		case opMin, opMax, opLength:
			_, ok = size(c, utf8.RuneCount(b))
		case opFormat:
			ok = isEmail(b)
		case opRegex:
			ok = c.re.Match(b)
		}
		if !ok {
			return false
		}
	}
	return true
}

func unquote(raw []byte) (string, error) {
	if bytes.IndexByte(raw, '\\') < 0 {
		return string(raw[1 : len(raw)-1]), nil
	}
	b, err := jsontext.AppendUnquote(nil, raw)
	return string(b), err
}
