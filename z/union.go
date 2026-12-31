package z

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
)

// VariantDef is one of the types of a union, made by [Variant].
type VariantDef struct {
	node   *node
	typ    reflect.Type
	decode func(*jsontext.Decoder) (any, error)
}

// Variant connects a schema to the Go type V that holds its values.
func Variant[V any](s Schema) VariantDef {
	return VariantDef{nodeOf(s), reflect.TypeFor[V](), func(d *jsontext.Decoder) (any, error) {
		var v V
		err := json.UnmarshalDecode(d, &v)
		return v, err
	}}
}

// union is the description of a kindUnion.
type union struct {
	variants      []VariantDef
	discriminator string // "" for a plain union
	unmarshaler
}

// unmarshaler creates the functions that store values which encoding/json
// cannot decode by itself.
type unmarshaler struct {
	typ  reflect.Type
	make func(*decoding) *json.Unmarshalers
}

func unmarshalerFor[T any]() unmarshaler {
	typ := reflect.TypeFor[T]()
	return unmarshaler{typ, func(d *decoding) *json.Unmarshalers {
		return json.UnmarshalFromFunc(func(dec *jsontext.Decoder, dst *T) error {
			c := d.find(int(dec.InputOffset()), typ)
			if c == nil {
				return errors.ErrUnsupported // not described by a union or transform
			}
			v := c.value
			var err error
			if c.variant != nil {
				v, err = c.variant.decode(dec)
			} else {
				err = dec.SkipValue()
			}
			if err == nil {
				*dst, _ = v.(T)
			}
			return err
		})
	}}
}

// UnionSchema accepts values of several types.
type UnionSchema struct{ common[UnionSchema] }

func wrapUnion(n *node) *UnionSchema { return &UnionSchema{common[UnionSchema]{n, wrapUnion}} }

// Union accepts a value that satisfies one of the variants, which are tried in
// order. U is an interface that the types of all variants implement, and the
// type of the Go field:
//
//	z.Union[ID]([]z.VariantDef{
//		z.Variant[NumberID](z.Int()),
//		z.Variant[TextID](z.String()),
//	})
//
// If the variants are objects, [DiscriminatedUnion] is faster and explains
// mistakes better.
func Union[U any](variants []VariantDef, msg ...string) *UnionSchema {
	return newUnion[U]("", variants, msg)
}

// DiscriminatedUnion accepts objects of several types, which a field tells
// apart. In every variant, that field is a [Literal] or [Enum] of texts:
//
//	type Payment interface{ isPayment() }
//
//	z.DiscriminatedUnion[Payment]("type", []z.VariantDef{
//		z.Variant[Card](CardSchema), // "type" is z.Literal("card")
//		z.Variant[Bank](BankSchema), // "type" is z.Literal("bank")
//	})
//
// U is an interface that the types of all variants implement, and the type of
// the Go field.
func DiscriminatedUnion[U any](field string, variants []VariantDef, msg ...string) *UnionSchema {
	s := newUnion[U](field, variants, msg)
	if field == "" {
		s.n.problem("the name of the discriminator is empty")
	}
	return s
}

const maxVariants = 64

func newUnion[U any](field string, variants []VariantDef, msg []string) *UnionSchema {
	u := &union{slices.Clone(variants), field, unmarshalerFor[U]()}
	n := &node{kind: kindUnion, msg: text(msg), union: u}
	if u.typ.Kind() != reflect.Interface {
		n.problem("the type of a union must be an interface, not %v", u.typ)
		return wrapUnion(n)
	}
	if len(variants) == 0 || len(variants) > maxVariants {
		n.problem("a union needs 1 to %d variants, not %d", maxVariants, len(variants))
	}
	for i, v := range variants {
		switch {
		case v.node == nil:
			n.problem("variant %d was not made by z.Variant", i+1)
		case !v.typ.Implements(u.typ):
			n.problem("%v does not implement %v", v.typ, u.typ)
		case v.node.optional || v.node.nullable || v.node.fallback != nil:
			n.problem("variant %v is optional, nullable, or has a default; set that on the union", v.typ)
		}
	}
	return wrapUnion(n)
}

// Refine adds a custom rule. T is the Go type that the value is decoded into
// for fn, usually the interface.
func (s *UnionSchema) Refine[T any](fn func(T) bool, msg ...string) *UnionSchema {
	return s.check(refineDecoded(fn), msg)
}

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

// TupleSchema accepts arrays with a schema for each position.
type TupleSchema struct{ common[TupleSchema] }

func wrapTuple(n *node) *TupleSchema { return &TupleSchema{common[TupleSchema]{n, wrapTuple}} }

// Tuple accepts an array with exactly these items. The Go type is an array or
// a slice whose elements can hold all of them, such as [2]float64 or []any.
func Tuple(items []Schema, msg ...string) *TupleSchema {
	n := &node{kind: kindTuple, msg: text(msg)}
	for i, s := range items {
		item := nodeOf(s)
		if item.optional || item.fallback != nil {
			n.problem("item %d of a tuple is optional or has a default", i)
		}
		n.items = append(n.items, item)
	}
	if len(items) == 0 {
		n.problem("a tuple needs items")
	}
	return wrapTuple(n)
}

// Refine adds a rule about the tuple as a whole. T is the Go type that it is
// decoded into for fn.
func (s *TupleSchema) Refine[T any](fn func(T) bool, msg ...string) *TupleSchema {
	return s.check(refineDecoded(fn), msg)
}

// choice says what belongs to the value that starts at an offset of the
// canonical form: the variant of a union, or the result of a transform.
type choice struct {
	at      int
	typ     reflect.Type
	variant *VariantDef // or
	value   any
}

// decoding gives the functions of an [unmarshaler] access to the choices of a
// walk. Values are decoded in the order in which they were checked, so it only
// ever moves forward.
type decoding struct {
	choices []choice
	out     []byte // the canonical form
	base    int    // where the decoded text starts in it
	opts    json.Options
}

func (d *decoding) find(offset int, typ reflect.Type) *choice {
	// The offset is the end of the last token, so a colon or comma can come
	// before the value.
	at := d.base + offset
	if at < len(d.out) && (d.out[at] == ':' || d.out[at] == ',') {
		at++
	}
	for i := range d.choices {
		c := &d.choices[i]
		if c.at > at {
			return nil
		}
		if c.at == at && c.typ == typ {
			d.choices = d.choices[i+1:]
			return c
		}
	}
	return nil
}

// newDecodings returns a pool of decodings for the unions and transforms of a
// schema, or nil if there are none.
func newDecodings(nodes map[*node]*compiled) *sync.Pool {
	var all []unmarshaler
	for n := range nodes {
		var u unmarshaler
		switch n.kind {
		case kindUnion:
			u = n.union.unmarshaler
		case kindTransform:
			u = n.transform.unmarshaler
		case kindFile:
			u = unmarshalerFor[Upload]()
		default:
			continue
		}
		if !slices.ContainsFunc(all, func(o unmarshaler) bool { return o.typ == u.typ }) {
			all = append(all, u)
		}
	}
	if len(all) == 0 {
		return nil
	}
	return &sync.Pool{New: func() any {
		d := new(decoding)
		made := make([]*json.Unmarshalers, len(all))
		for i, u := range all {
			made[i] = u.make(d)
		}
		d.opts = json.JoinOptions(decodeOptions, json.WithUnmarshalers(json.JoinUnmarshalers(made...)))
		return d
	}}
}

// decode calls f with the options for decoding a part of the canonical form
// that starts at base.
func (w *walker) decode(base int, f func(json.Options)) {
	pool := w.root.decodings
	if pool == nil {
		f(decodeOptions)
		return
	}
	d := pool.Get().(*decoding)
	d.out, d.base, d.choices = w.out, base, w.choices
	for len(d.choices) > 0 && d.choices[0].at < base {
		d.choices = d.choices[1:]
	}
	f(d.opts)
	d.out, d.choices = nil, nil
	pool.Put(d) // not after a panic
}

func (w *walker) choose(c choice) {
	if !w.quiet {
		c.at = len(w.out)
		w.choices = append(w.choices, c)
	}
}

var errTooComplex = errors.New("too much work for the unions of the schema")

// spend limits the work for data that is read more than once, because nested
// unions could multiply it.
func (w *walker) spend(n int) error {
	const attempt = 64 // what starting again costs, in bytes
	if w.reread += n + attempt; w.reread > 16*len(w.src.data)+1<<18 {
		return errTooComplex
	}
	return nil
}

func (w *walker) union(n *compiled, kind byte) error {
	start, aborted := len(w.out), w.aborted
	var err error
	if n.union.discriminator != "" {
		err = w.discriminated(n, kind)
	} else {
		err = w.anyVariant(n, kind)
	}
	if err == nil {
		w.refineRaw(n, start, aborted)
	}
	return err
}

func (w *walker) discriminated(n *compiled, kind byte) error {
	if kind != '{' {
		received := map[byte]string{'"': "string", '0': "number", 't': "boolean", 'f': "boolean", '[': "array", 'n': "null"}[kind]
		w.mismatch(n, received, nil, false)
		_, err := w.src.skip()
		return err
	}
	tag, err := w.peek(n)
	if err != nil {
		return err
	}
	i, ok := n.tags[string(tag)]
	if !ok {
		w.add(n, message{}, Issue{Code: InvalidUnion, Path: []any{n.union.discriminator}, Discriminator: n.union.discriminator, Options: n.options}, true)
		w.write(null)
		_, err := w.src.skip()
		return err
	}
	w.choose(choice{typ: n.union.typ, variant: &n.union.variants[i]})
	return w.value(n.items[i])
}

// peek returns the text of the discriminator without consuming anything. It
// is empty if there is none.
func (w *walker) peek(n *compiled) ([]byte, error) {
	src := w.src // a copy
	src.open()
	for first := true; ; first = false {
		more, err := src.more('}', first)
		if err != nil || !more {
			return nil, err
		}
		found := src.take(n.label)
		if !found {
			raw, err := src.name()
			if err != nil {
				return nil, err
			}
			name, err := w.unquoteName(raw)
			if err != nil {
				return nil, err
			}
			found = string(name) == n.union.discriminator
		}
		if !found {
			from := src.pos
			if _, err := src.skip(); err != nil {
				return nil, err
			}
			if err := w.spend(src.pos - from); err != nil {
				return nil, err
			}
			continue
		}
		if src.kind() != '"' {
			return nil, nil
		}
		raw, err := src.scalar('"')
		if err != nil {
			return nil, err
		}
		if bytes.IndexByte(raw, '\\') < 0 {
			return raw[1 : len(raw)-1], nil
		}
		return w.unquoteName(raw)
	}
}

// state is what a walk has to restore to read a value again.
type state struct {
	src                scanner
	out, choices, seen int
	aborted            int
	issues             []Issue
}

func (w *walker) state() state {
	return state{w.src, len(w.out), len(w.choices), len(w.seen), w.aborted, w.issues}
}

func (w *walker) restore(s state) {
	w.src, w.out, w.choices, w.seen, w.aborted, w.issues = s.src, w.out[:s.out], w.choices[:s.choices], w.seen[:s.seen], s.aborted, s.issues
}

func (w *walker) anyVariant(n *compiled, kind byte) error {
	before, foundBefore := w.state(), w.found
	all := make([][]Issue, len(n.items))
	var almost *attempt // the variant that only breaks a rule
	count := 0
	// try reads the value as variant i. Every variant is tried at most once,
	// because the work would double with each level of nested unions.
	try := func(i int) (ok bool, err error) {
		w.restore(before)
		w.issues = nil
		found := w.found
		w.choose(choice{typ: n.union.typ, variant: &n.union.variants[i]})
		if err := w.value(n.items[i]); err != nil {
			return false, err
		}
		if w.found == found {
			w.issues, w.found = before.issues, foundBefore // the failures do not matter
			return true, nil
		}
		if err := w.spend(w.src.pos - before.src.pos); err != nil {
			return false, err
		}
		if w.aborted == before.aborted {
			if count++; count == 1 {
				almost = &attempt{slices.Clone(w.out[before.out:]), slices.Clone(w.choices[before.choices:]), w.issues}
			}
		}
		all[i] = w.relative(w.issues)
		return false, nil
	}

	// Most variants can be left out without looking at the whole value.
	for _, likely := range []bool{true, false} {
		for i, item := range n.items {
			if item.mayAccept(kind) != likely {
				continue
			}
			if ok, err := try(i); ok || err != nil {
				return err
			}
		}
	}

	end := w.src
	w.restore(before)
	w.src = end
	if count == 1 { // the sender probably meant this one
		w.out = append(w.out, almost.out...)
		w.choices = append(w.choices, almost.choices...)
		w.issues = append(w.issues, almost.issues[:min(len(almost.issues), maxIssues-len(w.issues))]...)
		return nil
	}
	if w.found > maxFound {
		all = nil
	}
	w.add(n, message{}, Issue{Code: InvalidUnion, Errors: all}, true)
	w.write(null)
	return nil
}

// attempt is what reading a value as one variant gave.
type attempt struct {
	out     []byte
	choices []choice
	issues  []Issue
}

// relative returns issues with paths that start at the current value.
func (w *walker) relative(issues []Issue) []Issue {
	out := slices.Clone(issues)
	for i := range out {
		out[i].Path = out[i].Path[min(len(w.path), len(out[i].Path)):]
	}
	return out
}

// mayAccept reports whether values that start with kind can satisfy n.
func (n *compiled) mayAccept(kind byte) bool {
	n = n.target()
	switch n.kind {
	case kindString:
		return kind == '"'
	case kindInt, kindNumber:
		return kind == '0'
	case kindBool:
		return kind == 't' || kind == 'f'
	case kindArray, kindTuple:
		return kind == '['
	case kindObject, kindRecord:
		return kind == '{'
	case kindEnum:
		return kind != '{' && kind != '['
	}
	return true
}

// missingUnion reports an absent value for every variant.
func (w *walker) missingUnion(n *compiled, received string, input any, missing bool) {
	before := w.state()
	all := make([][]Issue, len(n.items))
	for i, item := range n.items {
		w.issues = nil
		w.mismatch(item.target(), received, input, missing)
		all[i] = w.relative(w.issues)
	}
	w.restore(before)
	w.add(n, message{}, Issue{Code: InvalidUnion, Errors: all, Missing: missing}, true)
	w.write(null)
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

func (w *walker) tuple(n *compiled) error {
	w.src.open()
	start, aborted, issues := len(w.out), w.aborted, len(w.issues)
	w.writeByte('[')
	count := 0
	for ; ; count++ {
		if more, err := w.src.more(']', count == 0); err != nil {
			return err
		} else if !more {
			break
		}
		if count >= len(n.items) {
			if _, err := w.src.skip(); err != nil {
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
		if err := w.value(n.items[count]); err != nil {
			return err
		}
		w.pop()
	}
	w.writeByte(']')
	if want := len(n.items); count != want {
		iss := Issue{Code: TooBig, Maximum: want, Inclusive: true, Origin: "array"}
		if count < want { // as in Zod, the items are not reported then
			iss = Issue{Code: TooSmall, Minimum: want, Inclusive: true, Origin: "array"}
			w.issues = w.issues[:min(issues, len(w.issues))]
		}
		found := slices.Clone(w.issues[min(issues, len(w.issues)):])
		w.issues = w.issues[:min(issues, len(w.issues))]
		w.add(n, message{}, iss, true)
		w.issues = append(w.issues, found[:min(len(found), maxIssues-len(w.issues))]...)
	}
	w.refineRaw(n, start, aborted)
	return nil
}

// compileUnion prepares a discriminated union.
func (c *compiler) compileUnion(out *compiled, path string) {
	field := out.union.discriminator
	if field == "" {
		return
	}
	out.label, out.tags = labelOf(field), map[string]int{}
	for i, item := range out.items {
		fail := func(format string, args ...any) {
			c.fail(path, fmt.Errorf("variant %v: %s", out.union.variants[i].typ, fmt.Sprintf(format, args...)))
		}
		obj := item.target()
		at, ok := obj.index[field]
		if obj.kind != kindObject || !ok {
			fail("the schema must be an Object with the field %q", field)
			continue
		}
		f := obj.fields[at].node.target()
		if f.kind != kindEnum || f.isOptional() || f.nullable || f.fallback != nil {
			fail("the field %q must be a required Literal or Enum", field)
			continue
		}
		for _, v := range f.values {
			tag, ok := v.(string)
			if !ok {
				fail("the values of %q must be texts", field)
				continue
			}
			if _, twice := out.tags[tag]; twice {
				fail("another variant also has the %s %q", field, tag)
			}
			out.tags[tag] = i
			out.options = append(out.options, tag)
		}
	}
}
