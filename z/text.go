package z

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"iter"
	"slices"
)

// TextField says that a top-level field of an object is not in the JSON data
// but is supplied as text, for example by a query string. The text is
// converted according to the schema of the field.
type TextField struct {
	Field string // the name of the field in the schema
	In    string // reported as Issue.In, such as "query"
	Key   string // what the sender calls it, reported in Issue.Path

	Multiple bool // the key may be repeated, which fills an array
	Required bool // always supplied, so the field must not be optional
	// Form means that the values come from an HTML form. The source may be a
	// [FileSource], "on" is true, because that is what a checked box sends, and
	// an empty text is an absent value for all types other than text, because
	// that is what an empty input sends.
	Form bool
}

// TextSource supplies the values of text fields for one call of Parse.
type TextSource interface {
	// Text returns the values of the text field with index i, or nil if it is
	// absent.
	Text(i int) []string
	// ExtraKeys returns keys that belong to no field, by their Issue.In. They
	// are rejected unless the object is Loose or Strip.
	ExtraKeys() iter.Seq2[string, []string]
}

// FileSource is a [TextSource] that also supplies files.
type FileSource interface {
	TextSource
	// Files returns the files of the text field with index i, or nil if there
	// are none.
	Files(i int) []Upload
}

// fieldText returns what the source has for text field k, whose schema is n.
func (w *walker) fieldText(n *compiled, k int) (files []Upload, values []string) {
	w.form = w.sources.fields[k].Form
	if s, ok := w.text.(FileSource); ok && w.form {
		files = s.Files(k)
	}
	if files != nil {
		return files, nil
	}
	values = w.text.Text(k)
	if w.form && len(values) == 1 && values[0] == "" {
		if n = n.value(); n.kind == kindArray {
			n = n.item.value()
		}
		if n.kind != kindString && n.kind != kindAny {
			return nil, nil
		}
	}
	return nil, values
}

// CompileOption changes how [Compile] connects a schema to a type.
type CompileOption func(*compileConfig)

type compileConfig struct {
	output bool
	// documentOnly allows a transform for the type any.
	documentOnly bool
	sources      *sources
}

// ForOutput adds checks that only matter for a validator that is used to
// check Go values: a required field must not have the omitempty or omitzero
// option, because it could be left out, and an optional pointer or [Opt] needs
// one of them or a nullable schema, because it is encoded as null otherwise.
func ForOutput() CompileOption { return func(c *compileConfig) { c.output = true } }

// WithTextFields declares the fields that a [TextSource] supplies. If the
// JSON data contains one of them, it is treated as an unknown key, so the
// text cannot be overridden. All other issues get dataIn as their Issue.In.
func WithTextFields(dataIn string, fields ...TextField) CompileOption {
	return func(c *compileConfig) { c.sources = &sources{dataIn: dataIn, fields: slices.Clone(fields)} }
}

// WithText supplies the values of the fields declared by [WithTextFields].
func WithText(src TextSource) ParseOption { return func(w *walker) { w.text = src } }

// sources is the compiled form of WithTextFields.
type sources struct {
	dataIn string
	fields []TextField
	index  []int // object field => text field, or -1
}

func (c *compiler) sources(root *compiled, s *sources) {
	if s == nil {
		return
	}
	if len(s.fields) > 0 && root.kind != kindObject {
		c.fail("", errors.New("text fields need an Object schema"))
		return
	}
	s.index = slices.Repeat([]int{-1}, len(root.fields))
	for i, f := range s.fields {
		at, ok := root.index[f.Field]
		if !ok {
			c.fail(f.Field, fmt.Errorf("there is no field %q", f.Field))
			continue
		}
		if s.index[at] >= 0 {
			c.fail(f.Field, errors.New("the field has two sources"))
		}
		s.index[at] = i
		n := root.fields[at].node
		if f.Required && (n.isOptional() || n.fallback != nil) {
			c.fail(f.Field, fmt.Errorf("a %s value is always present, so the field must not be optional or have a default", f.In))
		}
		n = n.value()
		if n.kind == kindArray {
			if !f.Multiple {
				c.fail(f.Field, fmt.Errorf("a %s field has one value and cannot be an Array", f.In))
			}
			n = n.item.value()
		}
		if n.kind >= kindArray {
			c.fail(f.Field, errors.New("the schema cannot be converted from text"))
		}
	}
}

// textIndex returns the text field that supplies field i of the object n, or
// -1 if the JSON data does.
func (w *walker) textIndex(n *compiled, i int) int {
	if w.sources == nil || n != w.root || len(w.path) > 0 || len(w.sources.index) == 0 {
		return -1
	}
	return w.sources.index[i]
}

// locate renames the first element of a path that starts at the root to what
// the sender knows, and sets the origin of the issue.
func (w *walker) locate(iss *Issue) {
	iss.In = w.in
	if w.sources == nil || len(w.path) > 0 || len(iss.Path) == 0 || w.root.kind != kindObject {
		return
	}
	name, _ := iss.Path[0].(string)
	if i, ok := w.root.index[name]; ok && w.sources.index[i] >= 0 {
		f := w.sources.fields[w.sources.index[i]]
		iss.In = f.In
		iss.Path = slices.Clone(iss.Path)
		iss.Path[0] = f.Key
	}
}

// textValue converts the values of a text field and checks them.
func (w *walker) textValue(n *compiled, values []string) error {
	n = n.target()
	if n.kind == kindTransform {
		return w.convert(n, func() error { return w.textValue(n.item, values) })
	}
	if n.kind != kindArray {
		if len(values) != 1 {
			w.mismatch(n, "array", nil, false)
			return nil
		}
		w.textScalar(n, values[0])
		return nil
	}
	start, aborted, issues := len(w.out), w.aborted, len(w.issues)
	w.out = append(w.out, '[')
	for i, v := range values[:min(len(values), n.maxItems)] {
		if i > 0 {
			w.out = append(w.out, ',')
		}
		if err := w.push(step{index: i}); err != nil {
			return err
		}
		if err := w.textValue(n.item, []string{v}); err != nil {
			return err
		}
		w.pop()
	}
	w.closeArray(n, len(values), start, aborted, issues)
	return nil
}

func (w *walker) textScalar(n *compiled, s string) {
	switch n.kind {
	case kindString:
		raw, err := jsontext.AppendQuote(nil, s)
		if err != nil { // not valid UTF-8
			w.add(n, message{}, Issue{Code: InvalidFormat, Format: "utf8"}, true)
			w.out = append(w.out, "null"...)
			return
		}
		w.string(n, s, raw)
	case kindInt, kindNumber:
		if !isNumber(s) {
			w.mismatch(n, "string", s, false)
			return
		}
		w.number(n, []byte(s))
	case kindBool:
		if w.form && s == "on" {
			s = "true"
		}
		if s != "true" && s != "false" {
			w.mismatch(n, "string", s, false)
			return
		}
		w.out = append(w.out, s...)
		w.refine(n, s == "true")
	case kindEnum:
		w.textEnum(n, s)
	case kindFile:
		w.mismatch(n, "string", nil, false)
	default: // kindAny
		start := len(w.out)
		out, err := jsontext.AppendQuote(w.out, s)
		if err != nil {
			w.add(n, message{}, Issue{Code: InvalidFormat, Format: "utf8"}, true)
			w.out = append(w.out[:start], "null"...)
			return
		}
		w.out = out
		w.refineRaw(n, start, w.aborted)
	}
}

func (w *walker) textEnum(n *compiled, s string) {
	for _, v := range n.values {
		switch v.(type) {
		case string:
			if v == s {
				w.out, _ = jsontext.AppendQuote(w.out, s) // equal to a known value
				return
			}
		case bool:
			if s == "true" || s == "false" {
				w.enum(n, s == "true", []byte(s))
				return
			}
		default:
			if isNumber(s) {
				w.number(n, []byte(s))
				return
			}
		}
	}
	w.mismatch(n, "string", s, false)
}

// isNumber reports whether s is a JSON number.
func isNumber(s string) bool {
	return s != "" && (s[0] == '-' || isDigit(s[0])) && isDigit(s[len(s)-1]) && jsontext.Value(s).IsValid()
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }
