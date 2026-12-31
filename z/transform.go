package z

import (
	"encoding/json/v2"
	"reflect"
)

// transform is the description of a kindTransform.
type transform struct {
	in  reflect.Type
	msg message
	// run decodes the checked input and converts it. refused is the error of
	// the function.
	run func(data []byte, opts json.Options) (v any, refused, err error)
	unmarshaler
}

// TransformSchema converts a value to another type.
type TransformSchema struct{ common[TransformSchema] }

func wrapTransform(n *node) *TransformSchema {
	return &TransformSchema{common[TransformSchema]{n, wrapTransform}}
}

// Transform checks a value with s, and stores what fn makes of it. The Go
// field has the type Out:
//
//	z.Transform(z.String(), time.ParseDuration, "Enter a duration such as 1h30m")
//
// If fn returns an error, msg is reported. The text of the error is not,
// because it could contain internals.
//
// The conversion works in one direction, so the schema can be used for input,
// but not to check output. Set Optional and Nullable on the result.
func Transform[In, Out any](s Schema, fn func(In) (Out, error), msg ...string) *TransformSchema {
	n := &node{kind: kindTransform, item: nodeOf(s)}
	n.transform = &transform{
		in: reflect.TypeFor[In](), msg: text(msg), unmarshaler: unmarshalerFor[Out](),
		run: func(data []byte, opts json.Options) (any, error, error) {
			var in In
			if err := json.Unmarshal(data, &in, opts); err != nil {
				return nil, nil, err
			}
			out, err := fn(in)
			return out, err, nil
		},
	}
	if fn == nil {
		n.problem("the transform function is nil")
	}
	if n.item.optional || n.item.fallback != nil {
		n.problem("the input of a transform is optional or has a default; set Optional on the transform")
	}
	return wrapTransform(n)
}

// convert runs a transform on the value that read checks.
func (w *walker) convert(n *compiled, read func() error) error {
	start, choices, found := len(w.out), len(w.choices), w.found
	if err := read(); err != nil {
		return err
	}
	if w.found > found {
		return nil
	}
	var v any
	var refused, err error
	w.decode(start, func(opts json.Options) { v, refused, err = n.transform.run(w.out[start:], opts) })
	if refused != nil || err != nil {
		w.add(n, n.transform.msg, Issue{Code: Custom}, true)
		return nil
	}
	w.choices = append(w.choices[:choices], choice{at: start, typ: n.transform.typ, value: v})
	return nil
}
