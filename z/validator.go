package z

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"sync"

	"github.com/RajaARK99/goflow/internal/jsonx"
)

// Validator checks data for one Go type. It is safe for concurrent use.
type Validator[T any] struct {
	root    *compiled
	sources *sources
}

// Compile checks the definition of s and that its values fit T. It reports
// all problems in one error. Do this once, at startup.
//
// Struct fields and schema fields must match by JSON name in both directions.
func Compile[T any](s Schema, opts ...CompileOption) (*Validator[T], error) {
	var cfg compileConfig
	for _, opt := range opts {
		opt(&cfg)
	}
	root, err := compileFor(s, reflect.TypeFor[T](), cfg)
	if err != nil {
		return nil, err
	}
	return &Validator[T]{root, cfg.sources}, nil
}

// ParseOption changes one call of [Validator.Parse] or [Validator.Validate].
type ParseOption func(*walker)

// WithMessages supplies messages for issues whose rule and schema have none,
// for example to translate them. Returning "" selects the English text.
func WithMessages(fn func(Issue) string) ParseOption {
	return func(w *walker) { w.messages = fn }
}

// walkers keeps the buffers of finished walks. Results never refer to them.
var walkers = sync.Pool{New: func() any { return new(walker) }}

const maxPooledBuffer = 64 << 10

func newWalker(s *sources, opts []ParseOption) *walker {
	w := walkers.Get().(*walker)
	if w.sources = s; s != nil {
		w.in = s.dataIn
	}
	for _, opt := range opts {
		opt(w)
	}
	return w
}

// release returns w to the pool without any reference to the caller's data.
// After a panic in a refinement it is not called, and w is dropped.
func (w *walker) release() {
	if cap(w.out) > maxPooledBuffer {
		return
	}
	w.src = scanner{}
	clear(w.path[:cap(w.path)])
	w.out, w.path, w.name, w.seen = w.out[:0], w.path[:0], w.name[:0], w.seen[:0]
	w.issues, w.aborted, w.output, w.quiet, w.root, w.rootRaw, w.messages = nil, 0, false, false, nil, nil, nil
	w.sources, w.text, w.in, w.form = nil, nil, "", false
	clear(w.choices[:cap(w.choices)])
	w.choices, w.reread, w.found = w.choices[:0], 0, 0
	walkers.Put(w)
}

// Parse checks JSON data and decodes it. The error is an [*Error] if the data
// does not satisfy the schema, and wraps [ErrInvalidJSON] if it is not JSON.
// The result is the zero value unless the error is nil.
func (v *Validator[T]) Parse(data []byte, opts ...ParseOption) (T, error) {
	w := newWalker(v.sources, opts)
	out, err := parse[T](w, v.root, data)
	w.release()
	return out, err
}

func parse[T any](w *walker, root *compiled, data []byte) (T, error) {
	var zero, out T
	if err := w.run(root, data); err != nil {
		return zero, err
	}
	decoded := w.found == 0
	if decoded {
		var err error
		if w.decode(0, func(opts json.Options) { err = json.Unmarshal(w.out, &out, opts) }); err != nil {
			w.decodeFailed(root, err)
			return zero, &Error{w.issues}
		}
	}
	if w.rootRaw != nil {
		var final any
		if decoded {
			final = out
		}
		w.refineDecoded(root, w.rootRaw, 0, final)
	}
	if w.found > 0 {
		return zero, &Error{w.issues}
	}
	return out, nil
}

// decodeOptions report the place of an error. The canonical form cannot have
// duplicate names, because the walk refused them.
var decodeOptions = json.JoinOptions(jsonx.Profile, stdjson.ReportErrorsWithLegacySemantics(false), jsontext.AllowDuplicateNames(true))

// decodeFailed reports text that satisfies the schema but is refused by a Go
// type with its own text form.
func (w *walker) decodeFailed(n *compiled, err error) {
	iss := Issue{Code: Custom}
	if se, ok := errors.AsType[*json.SemanticError](err); ok {
		at := n
		for tok := range se.JSONPointer.Tokens() {
			at = at.target()
			switch at.kind {
			case kindArray:
				index, _ := strconv.Atoi(tok)
				iss.Path = append(iss.Path, index)
				at = at.item
				continue
			case kindTuple:
				index, _ := strconv.Atoi(tok)
				iss.Path = append(iss.Path, index)
				at = at.items[index]
				continue
			case kindRecord:
				at = at.item
			case kindObject:
				if i, ok := at.index[tok]; ok {
					at = at.fields[i].node
				}
			}
			iss.Path = append(iss.Path, tok)
		}
		n = at.target()
	}
	w.add(n, message{}, iss, true)
}

// Validate checks a Go value in the form in which it is encoded as JSON.
// Defaults are not applied, and the value is not changed.
func (v *Validator[T]) Validate(value T, opts ...ParseOption) error {
	return v.Encode(new(bytes.Buffer), value, opts...)
}

// Encode checks a Go value like Validate and appends its JSON form to buf. If
// it returns an error, buf is unchanged.
func (v *Validator[T]) Encode(buf *bytes.Buffer, value T, opts ...ParseOption) error {
	if v.root.oneWay {
		return errors.New("z: a schema with a transform cannot check Go values, because it works in one direction")
	}
	start := buf.Len()
	err := json.MarshalWrite(buf, value, jsonx.Profile)
	if err != nil {
		err = fmt.Errorf("z: encode value: %w", err)
	} else {
		err = v.check(buf.Bytes()[start:], value, opts)
	}
	if err != nil {
		buf.Truncate(start)
	}
	return err
}

func (v *Validator[T]) check(data []byte, value T, opts []ParseOption) error {
	w := newWalker(v.sources, opts)
	w.output = true
	err := w.run(v.root, data)
	if err == nil && w.rootRaw != nil {
		w.refineDecoded(v.root, w.rootRaw, 0, value)
	}
	if err == nil && w.found > 0 {
		err = &Error{w.issues}
	}
	w.release()
	return err
}
