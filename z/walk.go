package z

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
)

// ErrInvalidJSON is wrapped by errors about data that is not valid JSON, or
// that is nested too deeply.
var ErrInvalidJSON = errors.New("invalid JSON")

const (
	maxIssues = 100
	maxFound  = 1000 // after so many, unions no longer explain every variant
	maxDepth  = 128
)

// walker checks JSON text against a compiled schema in one pass. It also
// writes the canonical form of the text, in which defaults are filled in,
// values are cleaned up, and only accepted keys remain. Decoding that form
// instead of the original means that a value which was not checked cannot
// reach the result.
type walker struct {
	src      scanner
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
	form     bool   // the current text comes from an HTML form
	in       string // Issue.In at the current place
	name     []byte
	seen     []bool   // stack of field flags, one segment per open object
	choices  []choice // of unions and transforms, in the order of out
	reread   int      // bytes that were read more than once
	found    int      // issues, also those that are not reported; 0 means that the data is valid
}

// step is a path element. Boxing it only for issues avoids allocations.
type step struct {
	name  string
	index int // -1 for a name
}

func (w *walker) run(root *compiled, data []byte) error {
	w.src = scanner{data: data, trusted: w.output}
	if w.output {
		w.quiet = !root.readsRaw
	} else {
		w.out = slices.Grow(w.out, len(data))
	}
	w.root = root
	err := w.value(root)
	if err == nil {
		err = w.src.end()
	}
	switch err {
	case nil:
		return nil
	case errSyntax:
		err = syntaxError(data)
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
	if w.found++; len(w.issues) >= maxIssues {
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
	case kindTuple:
		return "tuple"
	case kindFile:
		return "file"
	case kindUnion:
		return "object"
	}
	return "nonoptional"
}

func (w *walker) mismatch(n *compiled, received string, input any, missing bool) {
	if n.kind == kindTransform {
		n = n.value()
	}
	if n.kind == kindUnion && n.union.discriminator == "" {
		w.missingUnion(n, received, input, missing)
		return
	}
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
		if n.nullable && w.src.kind() == 'n' {
			break
		}
		n = n.item
	}
	k := w.src.kind()
	switch {
	case k == 0:
		return errSyntax
	case n.kind == kindAny:
		return w.any(n)
	case k == 'n' && n.nullable && n.kind >= kindTuple:
		if _, err := w.src.scalar(k); err != nil {
			return err
		}
		w.write(null)
		return nil
	case n.kind == kindUnion:
		return w.union(n, k)
	case n.kind == kindTransform:
		return w.convert(n, func() error { return w.value(n.item) })
	case n.kind == kindTuple && k == '[':
		return w.tuple(n)
	case k == 'n':
		if _, err := w.src.scalar(k); err != nil {
			return err
		}
		if n.nullable {
			w.write(null)
		} else {
			w.mismatch(n, "null", nil, false)
		}
		return nil
	case k == '{':
		switch n.kind {
		case kindObject:
			return w.object(n)
		case kindRecord:
			return w.record(n)
		}
		w.mismatch(n, "object", nil, false)
		_, err := w.src.skip()
		return err
	case k == '[':
		if n.kind == kindArray {
			return w.array(n)
		}
		w.mismatch(n, "array", nil, false)
		_, err := w.src.skip()
		return err
	}

	raw, err := w.src.scalar(k)
	if err != nil {
		return err
	}
	switch k {
	case '"':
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
	case '0':
		w.number(n, raw)
	default: // true or false
		b := k == 't'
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

func (w *walker) any(n *compiled) error {
	raw, err := w.src.skip()
	if err != nil {
		return err
	}
	start := len(w.out)
	w.write(raw)
	w.refineRaw(n, start, w.aborted)
	return nil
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
