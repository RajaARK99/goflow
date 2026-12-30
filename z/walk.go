package z

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// ErrInvalidJSON is wrapped by errors about data that is not valid JSON, or
// that is nested too deeply.
var ErrInvalidJSON = errors.New("invalid JSON")

const (
	maxIssues = 100
	maxDepth  = 128
)

// walker checks JSON text against a compiled schema in one pass. It also
// writes the canonical form of the text, in which defaults are filled in,
// values are cleaned up, and only accepted keys remain. Decoding that form
// instead of the original means that a value which was not checked cannot
// reach the result.
type walker struct {
	dec      jsontext.Decoder
	src      bytes.Buffer
	out      []byte
	path     []step
	issues   []Issue
	aborted  int  // issues after which the value cannot be decoded
	output   bool // checking a Go value: do not insert defaults
	quiet    bool // nobody reads the canonical form, so do not write it
	root     *compiled
	rootRaw  []byte
	messages func(Issue) string
	sources  *sources // nil without WithTextFields
	text     TextSource
	in       string // Issue.In at the current place
	name     []byte
	seen     []bool // stack of field flags, one segment per open object
}

// step is a path element. Boxing it only for issues avoids allocations.
type step struct {
	name  string
	index int // -1 for a name
}

func (w *walker) run(root *compiled, data []byte) error {
	w.src = *bytes.NewBuffer(data) // read in place, without a copy
	if w.output {
		// The encoder refused duplicate names, so there is no need to look for
		// them again.
		w.dec.Reset(&w.src, jsontext.AllowDuplicateNames(true))
		w.quiet = !root.readsRaw
	} else {
		w.dec.Reset(&w.src)
		w.out = slices.Grow(w.out, len(data))
	}
	w.root = root
	err := w.value(root)
	if err == nil {
		if _, err = w.dec.ReadToken(); err == io.EOF {
			return nil
		} else if err == nil {
			err = errors.New("unexpected data after the value")
		}
	}
	if errors.Is(err, io.EOF) {
		err = io.ErrUnexpectedEOF
	}
	return fmt.Errorf("%w: %w", ErrInvalidJSON, err)
}

var null, zero = []byte("null"), []byte("0")

func (w *walker) write(b []byte) {
	if !w.quiet {
		w.out = append(w.out, b...)
	}
}

func (w *walker) writeByte(b byte) {
	if !w.quiet {
		w.out = append(w.out, b)
	}
}

func (w *walker) boxPath(extra ...any) []any {
	p := make([]any, 0, len(w.path)+len(extra))
	for _, s := range w.path {
		if s.index >= 0 {
			p = append(p, s.index)
		} else {
			p = append(p, s.name)
		}
	}
	return append(p, extra...)
}

// add reports an issue at the current path. abort means that the value cannot
// be decoded, so refinements of the values around it must not run.
func (w *walker) add(n *compiled, msg message, iss Issue, abort bool) {
	if abort {
		w.aborted++
	}
	if len(w.issues) >= maxIssues {
		return
	}
	w.locate(&iss)
	iss.Path = w.boxPath(iss.Path...)
	for _, get := range []func(Issue) string{msg.resolve, n.msg.resolve, w.messages} {
		if iss.Message == "" && get != nil {
			iss.Message = get(iss)
		}
	}
	if iss.Message == "" {
		iss.Message = defaultMessage(&iss)
	}
	w.issues = append(w.issues, iss)
}

// expected is the type name in Zod's messages.
func (n *compiled) expected() string {
	switch n.kind {
	case kindString:
		return "string"
	case kindInt, kindNumber:
		return "number"
	case kindBool:
		return "boolean"
	case kindArray:
		return "array"
	case kindObject:
		return "object"
	case kindRecord:
		return "record"
	}
	return "nonoptional"
}

func (w *walker) mismatch(n *compiled, received string, input any, missing bool) {
	iss := Issue{Code: InvalidType, received: received, Input: input, Missing: missing}
	if n.kind == kindEnum {
		iss.Code, iss.Values = InvalidValue, n.values
	} else {
		iss.Expected = n.expected()
	}
	w.add(n, message{}, iss, true)
	w.write(null)
}

func (w *walker) value(n *compiled) error {
	for n.kind == kindLazy {
		if n.nullable && w.dec.PeekKind() == jsontext.KindNull {
			break
		}
		n = n.item
	}
	k := w.dec.PeekKind()
	switch {
	case k == jsontext.KindInvalid:
		_, err := w.dec.ReadToken()
		return err
	case n.kind == kindAny:
		return w.any(n)
	case k == jsontext.KindNull:
		if _, err := w.dec.ReadToken(); err != nil {
			return err
		}
		if n.nullable {
			w.write(null)
		} else {
			w.mismatch(n, "null", nil, false)
		}
		return nil
	case k == jsontext.KindBeginObject:
		switch n.kind {
		case kindObject:
			return w.object(n)
		case kindRecord:
			return w.record(n)
		}
		w.mismatch(n, "object", nil, false)
		return w.dec.SkipValue()
	case k == jsontext.KindBeginArray:
		if n.kind == kindArray {
			return w.array(n)
		}
		w.mismatch(n, "array", nil, false)
		return w.dec.SkipValue()
	}

	raw, err := w.dec.ReadValue()
	if err != nil {
		return err
	}
	switch k {
	case jsontext.KindString:
		if n.kind == kindString && len(n.checks) == 0 || n.kind == kindEnum && n.listsRaw(raw) {
			w.write(raw)
			return nil
		}
		if n.kind == kindString && n.bytesOnly && bytes.IndexByte(raw, '\\') < 0 && n.accepts(raw[1:len(raw)-1]) {
			w.write(raw)
			return nil
		}
		s, err := unquote(raw)
		if err != nil {
			return err
		}
		switch n.kind {
		case kindString:
			w.string(n, s, raw)
		case kindEnum:
			w.enum(n, s, raw)
		default:
			w.mismatch(n, "string", s, false)
		}
	case jsontext.KindNumber:
		w.number(n, raw)
	default: // true or false
		b := k == jsontext.KindTrue
		switch n.kind {
		case kindBool:
			w.write(raw)
			if n.refined {
				w.refine(n, b)
			}
		case kindEnum:
			w.enum(n, b, raw)
		default:
			w.mismatch(n, "boolean", b, false)
		}
	}
	return nil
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

func (w *walker) any(n *compiled) error {
	raw, err := w.dec.ReadValue()
	if err != nil {
		return err
	}
	start := len(w.out)
	w.write(raw)
	w.refineRaw(n, start, w.aborted)
	return nil
}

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
		w.out = strconv.AppendInt(w.out, int64(f), 10) // 5.0 must decode into an integer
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
		if v, err := strconv.ParseInt(string(raw), 10, 64); err == nil && v >= n.min && v <= n.max {
			w.intChecks(n, v)
			return
		}
	}
	f, _ := strconv.ParseFloat(string(raw), 64) // overflow gives an infinity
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
	v, err := strconv.ParseInt(string(raw), 10, 64)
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
		w.out = strconv.AppendInt(w.out, v, 10)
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

var errDepth = fmt.Errorf("nested more than %d levels deep", maxDepth)

func (w *walker) push(s step) error {
	if len(w.path) >= maxDepth {
		return errDepth
	}
	w.path = append(w.path, s)
	return nil
}

func (w *walker) pop() { w.path = w.path[:len(w.path)-1] }

func (w *walker) array(n *compiled) error {
	if _, err := w.dec.ReadToken(); err != nil {
		return err
	}
	start, aborted, issues := len(w.out), w.aborted, len(w.issues)
	w.writeByte('[')
	count := 0
	for ; w.dec.PeekKind() != jsontext.KindEndArray; count++ {
		if count >= n.maxItems {
			if err := w.dec.SkipValue(); err != nil {
				return err
			}
			continue
		}
		if count > 0 {
			w.writeByte(',')
		}
		if err := w.push(step{index: count}); err != nil {
			return err
		}
		if err := w.value(n.item); err != nil {
			return err
		}
		w.pop()
	}
	if _, err := w.dec.ReadToken(); err != nil {
		return err
	}
	w.closeArray(n, count, start, aborted, issues)
	return nil
}

// closeArray checks an array of count items after they were written. The
// other arguments are the state before the array.
func (w *walker) closeArray(n *compiled, count, start, aborted, issues int) {
	w.writeByte(']')
	if count > n.maxItems { // the size is all that is reported
		w.issues, w.aborted = w.issues[:issues], aborted
	}
	for i := range n.checks {
		c := &n.checks[i]
		if c.op == opRefine {
			continue
		}
		if iss, ok := size(c, count); !ok {
			iss.Origin = "array"
			w.add(n, c.msg, iss, count > n.maxItems)
		}
	}
	w.refineRaw(n, start, aborted)
}

// readName reads an object key. The result is valid until the next call.
func (w *walker) readName() ([]byte, error) {
	raw, err := w.dec.ReadValue()
	if err != nil {
		return nil, err
	}
	return w.unquoteName(raw)
}

func (w *walker) unquoteName(raw []byte) (name []byte, err error) {
	w.name, err = jsontext.AppendUnquote(w.name[:0], raw)
	return w.name, err
}

// quoted returns the name as it is usually written in JSON.
func (f *compiledField) quoted() []byte { return f.label[:len(f.label)-1] }

// member starts a member of the object that begins at start. label is the
// quoted name with a colon.
func (w *walker) member(start int, label []byte) {
	if len(w.out) > start+1 {
		w.writeByte(',')
	}
	w.write(label)
}

func labelOf(name string) []byte {
	b, _ := jsontext.AppendQuote(nil, name) // names are valid text
	return append(b, ':')
}

// span is the range of the issues of one field.
type span struct{ field, from, to int }

func (w *walker) object(n *compiled) error {
	if _, err := w.dec.ReadToken(); err != nil {
		return err
	}
	start, aborted, issues := len(w.out), w.aborted, len(w.issues)
	w.writeByte('{')
	flags := len(w.seen)
	w.seen = append(w.seen, n.unseen...)
	var spans []span // issues per field, to report them in field order
	var unknown []string

	next := 0 // most data has the fields in the order of the schema
	for w.dec.PeekKind() != jsontext.KindEndObject {
		raw, err := w.dec.ReadValue()
		if err != nil {
			return err
		}
		i, ok := next, next < len(n.fields) && bytes.Equal(raw, n.fields[next].quoted())
		name := raw
		if !ok {
			if name, err = w.unquoteName(raw); err != nil {
				return err
			}
			i, ok = n.index[string(name)]
		}
		if ok {
			next = i + 1
		}
		text := ok && w.textIndex(n, i) >= 0
		if !ok || text {
			if n.extra == keepExtra && !text {
				w.member(start, labelOf(string(name)))
				raw, err := w.dec.ReadValue()
				if err != nil {
					return err
				}
				w.write(raw)
				continue
			}
			if n.extra == rejectExtra && len(unknown) < maxIssues {
				unknown = append(unknown, string(name))
			}
			if err := w.dec.SkipValue(); err != nil {
				return err
			}
			continue
		}
		w.seen[flags+i] = true
		w.member(start, n.fields[i].label)
		from := len(w.issues)
		if err := w.push(step{n.fields[i].name, -1}); err != nil {
			return err
		}
		if err := w.value(n.fields[i].node); err != nil {
			return err
		}
		w.pop()
		if len(w.issues) > from {
			spans = append(spans, span{i, from, len(w.issues)})
		}
	}
	if _, err := w.dec.ReadToken(); err != nil {
		return err
	}

	for i := range n.fields {
		if w.seen[flags+i] {
			continue
		}
		f := n.fields[i].node
		at, in := step{n.fields[i].name, -1}, w.in
		if k := w.textIndex(n, i); k >= 0 {
			at.name, w.in = w.sources.fields[k].Key, w.sources.fields[k].In
			if w.text != nil {
				if values := w.text.Text(k); values != nil {
					from := len(w.issues)
					w.member(start, n.fields[i].label)
					w.path = append(w.path, at)
					if err := w.textValue(f, values); err != nil {
						return err
					}
					w.pop()
					if len(w.issues) > from {
						spans = append(spans, span{i, from, len(w.issues)})
					}
					w.in = in
					continue
				}
			}
		}
		switch {
		case f.fallback != nil:
			if !w.output {
				w.member(start, n.fields[i].label)
				w.out = append(w.out, f.fallback...)
			}
		case !f.isOptional():
			from := len(w.issues)
			w.member(start, n.fields[i].label)
			w.path = append(w.path, at)
			w.mismatch(f.target(), "undefined", nil, true)
			w.pop()
			if len(w.issues) > from {
				spans = append(spans, span{i, from, len(w.issues)})
			}
		}
		w.in = in
	}
	w.seen = w.seen[:flags]
	w.writeByte('}')

	if len(spans) > 1 && !slices.IsSortedFunc(spans, func(a, b span) int { return a.field - b.field }) {
		slices.SortFunc(spans, func(a, b span) int { return a.field - b.field })
		sorted := make([]Issue, 0, len(w.issues)-issues)
		for _, s := range spans {
			sorted = append(sorted, w.issues[s.from:s.to]...)
		}
		copy(w.issues[issues:], sorted)
	}
	if len(unknown) > 0 {
		w.add(n, message{}, Issue{Code: UnrecognizedKeys, Keys: unknown}, false)
	}
	if w.text != nil && n == w.root && len(w.path) == 0 && n.extra == rejectExtra {
		in := w.in
		var keys []string
		if w.in, keys = w.text.ExtraKeys(); len(keys) > 0 {
			w.add(n, message{}, Issue{Code: UnrecognizedKeys, Keys: keys[:min(len(keys), maxIssues)]}, false)
		}
		w.in = in
	}
	w.refineRaw(n, start, aborted)
	return nil
}

func (w *walker) record(n *compiled) error {
	if _, err := w.dec.ReadToken(); err != nil {
		return err
	}
	start, aborted := len(w.out), w.aborted
	w.writeByte('{')
	seen := make([]bool, len(n.key.values))
	var unknown []string
	for w.dec.PeekKind() != jsontext.KindEndObject {
		b, err := w.readName()
		if err != nil {
			return err
		}
		name := string(b)
		if n.key.kind == kindEnum {
			i := slices.Index(n.key.values, any(name))
			if i < 0 {
				if len(unknown) < maxIssues {
					unknown = append(unknown, name)
				}
				if err := w.dec.SkipValue(); err != nil {
					return err
				}
				continue
			}
			seen[i] = true
		} else if len(n.key.checks) > 0 {
			kw := walker{messages: w.messages}
			kw.string(n.key, name, nil)
			if len(kw.issues) > 0 {
				w.add(n, message{}, Issue{Code: InvalidKey, Origin: "record", Path: []any{name}, Issues: kw.issues}, true)
				if err := w.dec.SkipValue(); err != nil {
					return err
				}
				continue
			}
		}
		w.member(start, labelOf(name))
		if err := w.push(step{name, -1}); err != nil {
			return err
		}
		if err := w.value(n.item); err != nil {
			return err
		}
		w.pop()
	}
	if _, err := w.dec.ReadToken(); err != nil {
		return err
	}
	for i, ok := range seen {
		if ok || n.item.isOptional() {
			continue
		}
		name := n.key.values[i].(string)
		w.member(start, labelOf(name))
		w.path = append(w.path, step{name, -1})
		w.mismatch(n.item.target(), "undefined", nil, true)
		w.pop()
	}
	w.writeByte('}')
	if len(unknown) > 0 {
		w.add(n, message{}, Issue{Code: UnrecognizedKeys, Keys: unknown}, false)
	}
	w.refineRaw(n, start, aborted)
	return nil
}

// refine runs the refinements of a scalar.
func (w *walker) refine(n *compiled, v any) {
	for i := range n.checks {
		w.runRefinement(n, &n.checks[i], v)
	}
}

func (w *walker) runRefinement(n *compiled, c *check, v any) {
	for _, iss := range c.refine.run(v) {
		if len(c.path) > 0 {
			iss.Path = append(slices.Clone(c.path), iss.Path...)
		}
		w.add(n, c.msg, iss, false)
	}
}

// refineRaw runs refinements that need the value decoded, unless a part of it
// has the wrong type. Those of the root run later, on the final value.
func (w *walker) refineRaw(n *compiled, start, aborted int) {
	if !n.refined || w.aborted > aborted {
		return
	}
	if len(w.path) == 0 && n == w.root {
		w.rootRaw = w.out[start:]
		return
	}
	w.refineDecoded(n, w.out[start:], nil)
}

// refineDecoded runs the refinements of n. final is the decoded value if its
// type may fit, or nil.
func (w *walker) refineDecoded(n *compiled, raw []byte, final any) {
	for i := range n.checks {
		c := &n.checks[i]
		if c.op != opRefine {
			continue
		}
		v := final
		if !c.refine.accepts(final) {
			var err error
			if v, err = c.refine.decode(raw); err != nil {
				// Text can fail to decode into types such as time.Time. That
				// was reported already, or is an issue now.
				if len(w.issues) == 0 {
					w.add(n, c.msg, Issue{Code: Custom}, false)
				}
				continue
			}
		}
		w.runRefinement(n, c, v)
	}
}
