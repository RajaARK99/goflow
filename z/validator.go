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
	direct  *direct // nil if all values have to be walked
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
	v := &Validator[T]{root: root, sources: cfg.sources}
	if !cfg.documentOnly {
		v.direct = planDirect(root, reflect.TypeFor[T]())
	}
	return v, nil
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
	w.restart()
	clear(w.path[:cap(w.path)])
	clear(w.choices[:cap(w.choices)])
	w.output, w.quiet, w.root, w.messages = false, false, nil, nil
	w.sources, w.text, w.in, w.form = nil, nil, "", false
	walkers.Put(w)
}

// restart forgets what was read, but not the options.
func (w *walker) restart() {
	w.src = scanner{}
	w.out, w.path, w.name, w.seen, w.choices = w.out[:0], w.path[:0], w.name[:0], w.seen[:0], w.choices[:0]
	w.issues, w.aborted, w.found, w.rootRaw, w.reread, w.depth = nil, 0, 0, nil, 0, 0
}

// Parse checks JSON data and decodes it. The error is an [*Error] if the data
// does not satisfy the schema, and wraps [ErrInvalidJSON] if it is not JSON.
// The result is the zero value unless the error is nil.
func (v *Validator[T]) Parse(data []byte, opts ...ParseOption) (T, error) {
	w := newWalker(v.sources, opts)
	out, ok := v.readDirect(w, data)
	var err error
	if !ok {
		out, err = parse[T](w, v.root, data)
	}
	w.release()
	return out, err
}

// readDirect reads valid data. If it reports false, the data has to be walked.
func (v *Validator[T]) readDirect(w *walker, data []byte) (T, bool) {
	var zero, out T
	if v.direct == nil {
		return zero, false
	}
	w.root, w.src = v.root, scanner{data: data}
	if v.direct.read(w, reflect.ValueOf(&out).Elem()) && w.src.end() == nil {
		return out, true
	}
	w.restart()
	return zero, false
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
	if v.writeDirect(buf, value, opts) {
		return nil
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

// writeDirect writes a valid value. If it reports false, nothing was written.
func (v *Validator[T]) writeDirect(buf *bytes.Buffer, value T, opts []ParseOption) bool {
	if v.direct == nil || v.sources != nil && len(v.sources.fields) > 0 {
		return false // values do not have the fields that come from texts
	}
	w := newWalker(v.sources, opts)
	w.root, w.output = v.root, true
	ok := v.direct.write(w, reflect.ValueOf(value)) // not addressable, as for encoding/json
	if ok {
		buf.Write(w.out)
	}
	w.release()
	return ok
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
