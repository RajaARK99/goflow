package z

import (
	"encoding"
	stdjson "encoding/json"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"
	"time"
)

// binder checks that values accepted by a schema can be decoded into a type.
type binder struct {
	c      *compiler
	seen   map[binding]bool
	output bool
	// documentOnly: no value will be decoded.
	documentOnly bool
}

type binding struct {
	n *compiled
	t reflect.Type
}

var (
	rawType  = reflect.TypeFor[jsontext.Value]()
	timeType = reflect.TypeFor[time.Time]()

	// Types with these methods decide themselves what they accept.
	customTypes = []reflect.Type{
		reflect.TypeFor[json.UnmarshalerFrom](), reflect.TypeFor[stdjson.Unmarshaler](), reflect.TypeFor[encoding.TextUnmarshaler](),
	}
)

func (b *binder) fail(path, format string, args ...any) { b.c.fail(path, fmt.Errorf(format, args...)) }

func (b *binder) bind(n *compiled, t reflect.Type, path string) {
	if b.seen[binding{n, t}] {
		return
	}
	b.seen[binding{n, t}] = true

	if n.kind == kindLazy {
		if n.nullable && !canBeNil(t) {
			b.fail(path, "null cannot be stored in %v; use a pointer or z.Opt", t)
		}
		b.bind(n.item, t, path)
		return
	}
	switch n.kind {
	case kindTransform:
		b.bindTransform(n, t, path)
		return
	case kindUnion:
		for i, item := range n.items {
			b.bind(item, n.union.variants[i].typ, path)
		}
	}
	if n.kind == kindFile && !b.documentOnly {
		if b.output {
			b.fail(path, "a File cannot be used for output")
		} else if inner, _ := indirect(t); inner != uploadType {
			b.fail(path, "a File needs the type goflow.File, not %v", t)
		}
		return
	}
	if t.Kind() == reflect.Interface && t.NumMethod() == 0 || t == rawType {
		return
	}
	if n.nullable && !canBeNil(t) {
		b.fail(path, "null cannot be stored in %v; use a pointer or z.Opt", t)
	}
	t, _ = indirect(t)
	if t.Kind() == reflect.Interface && t.NumMethod() == 0 || t == rawType {
		return
	}
	if t == timeType {
		if n.kind != kindString || !slices.ContainsFunc(n.checks, func(c check) bool {
			return c.op == opFormat && strings.HasPrefix(c.str, "datetime")
		}) {
			b.fail(path, "time.Time needs z.ISODateTime or z.ISODateTimeOffset")
		}
		return
	}
	if hasOwnForm(t) {
		return
	}

	mismatch := func(want string) { b.fail(path, "the schema accepts %s, which does not fit %v", want, t) }
	switch n.kind {
	case kindUnion:
		if t != n.union.typ {
			b.fail(path, "the union needs a field of the type %v, not %v", n.union.typ, t)
		}
	case kindTuple:
		if t.Kind() != reflect.Slice && (t.Kind() != reflect.Array || t.Len() != len(n.items)) || t.Elem().Kind() == reflect.Uint8 {
			mismatch(fmt.Sprintf("arrays with %d items", len(n.items)))
			return
		}
		for i, item := range n.items {
			b.bind(item, t.Elem(), fmt.Sprintf("%s[%d]", path, i))
		}
	case kindString:
		if t.Kind() != reflect.String {
			mismatch("text")
		}
	case kindBool:
		if t.Kind() != reflect.Bool {
			mismatch("booleans")
		}
	case kindNumber:
		if t.Kind() != reflect.Float64 {
			mismatch("float64 numbers")
		}
	case kindInt:
		lo, hi := n.bounds()
		if !holdsInt(t, lo, hi) {
			mismatch(fmt.Sprintf("whole numbers from %d to %d", lo, hi))
		}
	case kindEnum:
		for _, v := range n.values {
			if !holdsValue(t, v) {
				mismatch(display(v))
				break
			}
		}
	case kindArray:
		switch {
		case t.Kind() == reflect.Slice && t.Elem().Kind() != reflect.Uint8:
			b.bind(n.item, t.Elem(), path+"[]")
		case t.Kind() == reflect.Array && n.exactItems(t.Len()):
			b.bind(n.item, t.Elem(), path+"[]")
		default:
			mismatch("arrays")
		}
	case kindRecord:
		if t.Kind() != reflect.Map || t.Key().Kind() != reflect.String {
			mismatch("objects with arbitrary keys")
			return
		}
		b.bind(n.item, t.Elem(), path+"[]")
	case kindObject:
		switch {
		case t.Kind() == reflect.Map && t.Key().Kind() == reflect.String:
			for _, f := range n.fields {
				b.bind(f.node, t.Elem(), join(path, f.name))
			}
		case t.Kind() == reflect.Struct:
			b.bindStruct(n, t, path)
		default:
			mismatch("objects")
		}
	}
}

func (b *binder) bindTransform(n *compiled, t reflect.Type, path string) {
	b.bind(n.item, n.transform.in, path)
	if b.output {
		b.fail(path, "a transform works in one direction, so it cannot be used for output")
	}
	if n.nullable && !canBeNil(t) {
		b.fail(path, "null cannot be stored in %v; use a pointer or z.Opt", t)
	}
	if inner, _ := indirect(t); t != n.transform.typ && inner != n.transform.typ && !b.documentOnly {
		b.fail(path, "the transform returns %v, which does not fit %v", n.transform.typ, t)
	}
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func canBeNil(t reflect.Type) bool {
	if _, ok := optionalValue(t); ok {
		return true
	}
	switch t.Kind() {
	case reflect.Pointer, reflect.Interface, reflect.Map, reflect.Slice:
		return true
	}
	return false
}

// bounds returns the range of values that pass the rules of an integer.
func (n *compiled) bounds() (lo, hi int64) {
	lo, hi = n.min, n.max
	for _, c := range n.checks {
		switch {
		case c.op == opMin:
			lo = max(lo, c.i)
		case c.op == opMax:
			hi = min(hi, c.i)
		case c.op == opGt && c.i < math.MaxInt64:
			lo = max(lo, c.i+1)
		case c.op == opLt && c.i > math.MinInt64:
			hi = min(hi, c.i-1)
		}
	}
	return lo, hi
}

func holdsInt(t reflect.Type, lo, hi int64) bool {
	v := reflect.Zero(t)
	switch {
	case v.CanInt():
		return !v.OverflowInt(lo) && !v.OverflowInt(hi)
	case v.CanUint() && t.Kind() != reflect.Uintptr:
		return lo >= 0 && !v.OverflowUint(uint64(hi))
	}
	return false
}

func holdsValue(t reflect.Type, v any) bool {
	switch v := v.(type) {
	case string:
		return t.Kind() == reflect.String
	case bool:
		return t.Kind() == reflect.Bool
	case int64:
		return holdsInt(t, v, v) || t.Kind() == reflect.Float64
	}
	return t.Kind() == reflect.Float64
}

func (n *compiled) exactItems(want int) bool {
	lo := 0
	for _, c := range n.checks {
		if c.op == opMin || c.op == opLength {
			lo = max(lo, int(c.num))
		}
	}
	return lo == want && n.maxItems == want
}

// bindStruct requires the same names on both sides. A schema field without a
// struct field would be lost, and a struct field without a schema field would
// stay empty when parsing and be rejected when validating.
func (b *binder) bindStruct(n *compiled, t reflect.Type, path string) {
	fields, err := jsonFields(t)
	if err != nil {
		b.fail(path, "%v: %w", t, err)
		return
	}
	for _, f := range n.fields {
		sf, ok := fields[f.name]
		if !ok {
			b.fail(join(path, f.name), "%v has no field for %q", t, f.name)
			continue
		}
		delete(fields, f.name)
		if b.output {
			b.absence(f, sf, t, join(path, f.name))
		}
		b.bind(f.node, sf.Type, join(path, f.name))
	}
	for name, sf := range fields {
		b.fail(join(path, name), "field %s of %v is not in the schema; add %q or tag the field json:\"-\"", sf.Name, t, name)
	}
}

// absence checks that a struct field is left out only if the schema allows it,
// and that a missing optional value is left out instead of encoded as null.
func (b *binder) absence(f compiledField, sf reflect.StructField, t reflect.Type, path string) {
	omit := ""
	for _, opt := range strings.Split(sf.Tag.Get("json"), ",")[1:] {
		if opt == "omitempty" || opt == "omitzero" {
			omit = opt
		}
	}
	required := !f.node.isOptional() && f.node.fallback == nil
	if omit != "" && required {
		b.fail(path, "field %s of %v can be left out because of %s, but the schema requires it", sf.Name, t, omit)
	}
	_, canBeAbsent := indirect(sf.Type)
	if omit == "" && canBeAbsent && f.node.isOptional() && !f.node.acceptsNull() {
		b.fail(path, "field %s of %v is null in JSON when it has no value, but the schema does not accept null; add omitzero to the json tag or Nullable to the schema", sf.Name, t)
	}
}

// jsonFields lists the members that encoding/json sees in a struct. The Index
// of a field starts at t, also if the field is in an embedded struct.
func jsonFields(t reflect.Type) (map[string]reflect.StructField, error) {
	out := map[string]reflect.StructField{}
	type embedded struct {
		t     reflect.Type
		index []int
	}
	level := []embedded{{t, nil}}
	visited := map[reflect.Type]bool{t: true}
	for len(level) > 0 {
		var next []embedded
		found := map[string]reflect.StructField{}
		for _, e := range level {
			for sf := range e.t.Fields() {
				sf.Index = append(slices.Clip(e.index), sf.Index...)
				tag := sf.Tag.Get("json")
				if tag == "-" {
					continue
				}
				name, opts, _ := strings.Cut(tag, ",")
				if sf.Anonymous && name == "" {
					ft := sf.Type
					if ft.Kind() == reflect.Pointer {
						ft = ft.Elem()
					}
					if ft.Kind() == reflect.Struct {
						if !visited[ft] {
							visited[ft] = true
							next = append(next, embedded{ft, sf.Index})
						}
						continue
					}
				}
				if !sf.IsExported() {
					continue
				}
				if slices.Contains(strings.Split(opts, ","), "string") {
					return nil, fmt.Errorf("the json option \"string\" of field %s is not supported", sf.Name)
				}
				if name == "" {
					name = sf.Name
				}
				if _, dup := found[name]; dup {
					return nil, fmt.Errorf("two fields are called %q in JSON", name)
				}
				found[name] = sf
			}
		}
		for name, sf := range found {
			if _, hidden := out[name]; !hidden {
				out[name] = sf
			}
		}
		level = next
	}
	return out, nil
}

// refinements binds the argument types of object, array, and record rules.
func (b *binder) refinements() {
	for _, n := range b.c.memo {
		for _, c := range n.checks {
			if c.op == opRefine && c.refine.typ != nil && !c.refine.nilF {
				before := len(b.c.errs)
				b.bind(n, c.refine.typ, "")
				if len(b.c.errs) > before {
					b.c.errs = append(b.c.errs, errors.New("the errors above are about the argument of a refinement"))
				}
			}
		}
	}
}

// accepts reports whether v can be passed to run as it is.
func (r *refinement) accepts(v any) bool { return v != nil && reflect.TypeOf(v) == r.typ }
