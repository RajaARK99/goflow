package z

import (
	"bytes"
	stdjson "encoding/json"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"strconv"
	"sync"

	"github.com/RajaARK99/goflow/internal/jsonx"
)

// Validator checks data for one Go type. It is safe for concurrent use.
type Validator[T any] struct{ root *compiled }

// Compile checks the definition of s and that its values fit T. It reports
// all problems in one error. Do this once, at startup.
//
// Struct fields and schema fields must match by JSON name in both directions.
func Compile[T any](s Schema) (*Validator[T], error) {
	root, err := compileFor(s, reflect.TypeFor[T]())
	if err != nil {
		return nil, err
	}
	return &Validator[T]{root}, nil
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

func newWalker(opts []ParseOption) *walker {
	w := walkers.Get().(*walker)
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
	w.src = bytes.Buffer{}
	w.dec.Reset(&w.src)
	clear(w.path[:cap(w.path)])
	w.out, w.path, w.name, w.seen = w.out[:0], w.path[:0], w.name[:0], w.seen[:0]
	w.issues, w.aborted, w.output, w.root, w.rootRaw, w.messages = nil, 0, false, nil, nil, nil
	walkers.Put(w)
}

// Parse checks JSON data and decodes it. The error is an [*Error] if the data
// does not satisfy the schema, and wraps [ErrInvalidJSON] if it is not JSON.
// The result is the zero value unless the error is nil.
func (v *Validator[T]) Parse(data []byte, opts ...ParseOption) (T, error) {
	w := newWalker(opts)
	out, err := parse[T](w, v.root, data)
	w.release()
	return out, err
}

func parse[T any](w *walker, root *compiled, data []byte) (T, error) {
	var zero, out T
	if err := w.run(root, data); err != nil {
		return zero, err
	}
	decoded := len(w.issues) == 0
	if decoded {
		if err := json.Unmarshal(w.out, &out, decodeOptions); err != nil {
			w.decodeFailed(root, err)
			return zero, &Error{w.issues}
		}
	}
	if w.rootRaw != nil {
		var final any
		if decoded {
			final = out
		}
		w.refineDecoded(root, w.rootRaw, final)
	}
	if len(w.issues) > 0 {
		return zero, &Error{w.issues}
	}
	return out, nil
}

// decodeOptions report the place of an error.
var decodeOptions = json.JoinOptions(jsonx.Profile, stdjson.ReportErrorsWithLegacySemantics(false))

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
	data, err := json.Marshal(value, jsonx.Profile)
	if err != nil {
		return fmt.Errorf("z: encode value: %w", err)
	}
	w := newWalker(opts)
	w.output = true
	err = w.run(v.root, data)
	if err == nil && w.rootRaw != nil {
		w.refineDecoded(v.root, w.rootRaw, value)
	}
	if err == nil && len(w.issues) > 0 {
		err = &Error{w.issues}
	}
	w.release()
	return err
}
