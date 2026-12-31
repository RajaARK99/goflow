package z

import (
	"encoding/json/v2"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/RajaARK99/goflow/internal/jsonx"
)

// direct reads JSON into values of one Go type, or writes them, and checks
// them against a schema at the same time. It only knows what valid data looks
// like. For everything else it reports false, and the caller starts again
// with a walk, which finds out what is wrong. That way there is one place that
// makes issues, and a direct function may give up whenever a case is rare.
//
// Refinements are therefore called again for data that turns out to be
// invalid.
type direct struct {
	read  func(w *walker, v reflect.Value) bool // v is settable
	write func(w *walker, v reflect.Value) bool // appends to w.out
}

// planner creates the direct functions of a schema.
type planner struct {
	memo map[binding]*direct
}

// planDirect returns nil if the values as a whole have to be walked.
func planDirect(root *compiled, t reflect.Type) *direct {
	p := planner{map[binding]*direct{}}
	if p.mustWalk(root, t, true) {
		return nil
	}
	d := new(direct)
	p.fill(d, root, t, true)
	return d
}

func (p *planner) plan(n *compiled, t reflect.Type) *direct {
	if d := p.memo[binding{n, t}]; d != nil {
		return d
	}
	d := new(direct)
	p.memo[binding{n, t}] = d // before its parts, because types can contain themselves
	p.fill(d, n, t, false)
	return d
}

func (p *planner) fill(d *direct, n *compiled, t reflect.Type, root bool) {
	if p.mustWalk(n, t, root) {
		d.read, d.write = walkRead(n), walkWrite(n)
		return
	}
	null := false // whether the schema accepts it
	for ; n.kind == kindLazy; n = n.item {
		null = null || n.nullable
	}
	null = null || n.nullable
	*d = p.place(n, t, null)
	if inner := d.read; null {
		d.read = func(w *walker, v reflect.Value) bool {
			if w.src.kind() != 'n' {
				return inner(w, v)
			}
			if _, err := w.src.scalar('n'); err != nil {
				return false
			}
			if isOpt(t) {
				v.Field(optSet).SetBool(true)
				v.Field(optNull).SetBool(true)
			} else {
				v.SetZero()
			}
			return true
		}
	}
}

// mustWalk reports whether values of n are left to a walk.
func (p *planner) mustWalk(n *compiled, t reflect.Type, root bool) bool {
	n = n.target()
	t, wrapped := indirect(t)
	for _, c := range n.checks {
		// A rule that needs the value in another type, or could change what it
		// shares with the result, gets a copy of its own.
		if c.op == opRefine && c.refine.typ != nil && (c.refine.typ != t || (!root || wrapped) && !isFlat(t)) {
			return true
		}
	}
	if t == timeType {
		return n.kind != kindString
	}
	if hasOwnForm(t) || implementsAny(t, ownOutput) {
		return true
	}
	switch n.kind {
	case kindString:
		return t.Kind() != reflect.String
	case kindInt:
		v := reflect.Zero(t)
		return !v.CanInt() && !v.CanUint()
	case kindNumber:
		return t.Kind() != reflect.Float64
	case kindBool:
		return t.Kind() != reflect.Bool
	case kindEnum:
		return t.Kind() != reflect.String
	case kindArray:
		if t.Kind() != reflect.Slice || t.Elem().Kind() == reflect.Uint8 {
			return true
		}
		// One walk of the list costs less than one for each item. Lists of
		// lists are not followed, because a type can contain itself.
		return n.item.target().kind != kindArray && p.mustWalk(n.item, t.Elem(), false)
	case kindObject:
		return t.Kind() != reflect.Struct || planFields(n, t) == nil
	}
	return true
}

// ownOutput are the types that write their JSON form themselves.
var ownOutput = []reflect.Type{
	reflect.TypeFor[json.MarshalerTo](), reflect.TypeFor[interface{ MarshalJSON() ([]byte, error) }](),
	reflect.TypeFor[interface{ MarshalText() ([]byte, error) }](), reflect.TypeFor[interface{ AppendText([]byte) ([]byte, error) }](),
}

func implementsAny(t reflect.Type, interfaces []reflect.Type) bool {
	return slices.ContainsFunc(interfaces, reflect.PointerTo(t).Implements)
}

// The fields of Opt.
const (
	optValue = iota
	optSet
	optNull
)

func isOpt(t reflect.Type) bool {
	_, ok := optionalValue(t)
	return ok
}

// isFlat reports whether copies of a value share nothing that can change.
func isFlat(t reflect.Type) bool {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer:
		return false
	case reflect.Array:
		return isFlat(t.Elem())
	case reflect.Struct:
		if t == timeType {
			return true
		}
		for f := range t.Fields() {
			if !isFlat(f.Type) {
				return false
			}
		}
	}
	return true
}

// place goes through pointers and Opt to the type that holds the value.
func (p *planner) place(n *compiled, t reflect.Type, null bool) direct {
	writeNull := func(w *walker) bool {
		w.out = append(w.out, "null"...)
		return null
	}
	if value, ok := optionalValue(t); ok {
		inner := p.place(n, value, null)
		return direct{
			read: func(w *walker, v reflect.Value) bool {
				v.Field(optSet).SetBool(true)
				return inner.read(w, v.Field(optValue))
			},
			write: func(w *walker, v reflect.Value) bool {
				if !v.Field(optSet).Bool() || v.Field(optNull).Bool() {
					return writeNull(w)
				}
				return inner.write(w, v.Field(optValue))
			},
		}
	}
	if t.Kind() == reflect.Pointer {
		inner, elem := p.place(n, t.Elem(), null), t.Elem()
		return direct{
			read: func(w *walker, v reflect.Value) bool {
				to := reflect.New(elem)
				if !inner.read(w, to.Elem()) {
					return false
				}
				v.Set(to)
				return true
			},
			write: func(w *walker, v reflect.Value) bool {
				if v.IsNil() {
					return writeNull(w)
				}
				return inner.write(w, v.Elem())
			},
		}
	}
	switch n.kind {
	case kindString:
		if t == timeType {
			return direct{readTime(n), writeTime(n)}
		}
		return direct{readString(n), writeString(n)}
	case kindInt:
		return direct{readInt(n, t), writeInt(n, t)}
	case kindNumber:
		return direct{readFloat(n), writeFloat(n)}
	case kindBool:
		return direct{readBool(n), writeBool(n)}
	case kindEnum:
		return direct{readEnum(n), writeEnum(n)}
	case kindArray:
		item := p.plan(n.item, t.Elem())
		return direct{readSlice(n, item), writeSlice(n, item)}
	default:
		fields := planFields(n, t)
		for i := range fields {
			f := &fields[i]
			f.direct = p.plan(n.fields[f.at].node, f.typ)
		}
		return direct{readStruct(n, fields), writeStruct(n, fields)}
	}
}

// directField connects a field of an Object with one of a struct.
type directField struct {
	*direct
	at      int // in compiled.fields
	index   []int
	typ     reflect.Type
	label   []byte
	initial reflect.Value // the default, if copies of it share nothing
	isOpt   bool
	// When the field is left out of the output.
	omitZero, omitEmpty bool
}

// maxDirectFields is the number of flags in a word.
const maxDirectFields = 64

// planFields returns the fields in the order of the struct, which is that of
// the output, or nil if the struct uses something that is not supported here.
func planFields(n *compiled, t reflect.Type) []directField {
	found, err := jsonFields(t)
	if err != nil || len(n.fields) > maxDirectFields {
		return nil
	}
	out := make([]directField, 0, len(n.fields))
	for i, field := range n.fields {
		sf, ok := found[field.name]
		if !ok || !isPlainName(field.name) || !reachable(t, sf.Index) || len(field.node.fallbackChoices) > 0 {
			return nil
		}
		f := directField{at: i, index: sf.Index, typ: sf.Type, label: field.label, isOpt: isOpt(sf.Type)}
		for opt := range strings.SplitSeq(sf.Tag.Get("json"), ",") {
			switch opt {
			case "omitzero":
				f.omitZero = true
				if hasIsZero := implementsAny(sf.Type, isZeroTypes); hasIsZero && sf.Type != timeType && !f.isOpt {
					return nil
				}
			case "omitempty":
				f.omitEmpty = true
			case "", field.name:
			default:
				return nil
			}
		}
		if field.node.fallback != nil && isFlat(sf.Type) {
			value := reflect.New(sf.Type)
			if json.Unmarshal(field.node.fallback, value.Interface(), decodeOptions) != nil {
				return nil
			}
			f.initial = value.Elem()
		}
		out = append(out, f)
	}
	slices.SortFunc(out, func(a, b directField) int { return slices.Compare(a.index, b.index) })
	return out
}

var isZeroTypes = []reflect.Type{reflect.TypeFor[interface{ IsZero() bool }]()}

// isPlainName excludes names that a tag has to quote or JSON to escape.
func isPlainName(name string) bool {
	for i := range len(name) {
		if c := name[i]; !isAlnum(c) && c != '_' && c != '-' {
			return false
		}
	}
	return name != ""
}

// reachable reports whether a field can be reached without a pointer.
func reachable(t reflect.Type, index []int) bool {
	for _, i := range index[:len(index)-1] {
		if t = t.Field(i).Type; t.Kind() != reflect.Struct {
			return false
		}
	}
	return true
}

// enter counts the nesting. It gives up before the limit of a walk, which
// makes the error.
func (w *walker) enter() bool {
	w.depth++
	return w.depth < maxDepth
}

// passes runs the refinements of a value and reports whether all passed.
func (n *compiled) passes(v any) bool {
	for i := range n.checks {
		if c := &n.checks[i]; c.op == opRefine && len(c.refine.run(v)) > 0 {
			return false
		}
	}
	return true
}

// cleaned applies the rules of a text. It returns the text after changes such
// as Trim.
func (n *compiled) cleaned(s string) (string, bool) {
	for i := range n.checks {
		c, ok := &n.checks[i], true
		switch c.op {
		case opTrim:
			s = trim(s)
		case opLower:
			s = strings.ToLower(s)
		case opUpper:
			s = strings.ToUpper(s)
		case opMin, opMax, opLength:
			ok = c.allows(runeCount(s))
		case opRefine:
			ok = len(c.refine.run(s)) == 0
		default:
			s, ok = c.format(s)
		}
		if !ok {
			return "", false
		}
	}
	return s, true
}

// allows reports whether a length is within the limit.
func (c *check) allows(got int) bool {
	limit := int(c.num)
	return (got >= limit || c.op == opMax) && (got <= limit || c.op == opMin)
}

func (n *compiled) allowsInt(v int64) bool {
	if v < n.min || v > n.max {
		return false
	}
	for i := range n.checks {
		c, ok := &n.checks[i], true
		switch c.op {
		case opMin:
			ok = v >= c.i
		case opMax:
			ok = v <= c.i
		case opGt:
			ok = v > c.i
		case opLt:
			ok = v < c.i
		case opMultipleOf:
			ok = v%c.i == 0
		case opRefine:
			ok = len(c.refine.run(v)) == 0
		}
		if !ok {
			return false
		}
	}
	return true
}

func (n *compiled) allowsFloat(v float64) bool {
	for i := range n.checks {
		c, ok := &n.checks[i], true
		switch c.op {
		case opMin:
			ok = v >= c.num
		case opMax:
			ok = v <= c.num
		case opGt:
			ok = v > c.num
		case opLt:
			ok = v < c.num
		case opMultipleOf:
			ok = isMultiple(v, c.num)
		case opRefine:
			ok = len(c.refine.run(v)) == 0
		}
		if !ok {
			return false
		}
	}
	return true
}

// onlyDateTime reports whether the one rule is that of ISODateTime or
// ISODateTimeOffset, and whether that allows an offset.
func (n *compiled) onlyDateTime() (only, offset bool) {
	if len(n.checks) != 1 || n.checks[0].op != opFormat {
		return false, false
	}
	offset = n.checks[0].str == "datetimeoffset"
	return offset || n.checks[0].str == "datetime", offset
}

// The shape 2006-01-02T15:04:05, in which 0 stands for a digit.
const dateTimeShape = "0000-00-00T00:00:00"

// isDateTime checks the form. Whether the date exists is found by parsing it.
func isDateTime(b []byte, offset bool) bool {
	const zone, lastOffset = "+00:00", "23:59"
	if len(b) <= len(dateTimeShape) || !hasShape(b[:len(dateTimeShape)], dateTimeShape) {
		return false
	}
	b = b[len(dateTimeShape):]
	if b[0] == '.' {
		digits := 1
		for digits < len(b) && isDigit(b[digits]) {
			digits++
		}
		if digits == 1 {
			return false
		}
		b = b[digits:]
	}
	if len(b) == 1 {
		return b[0] == 'Z'
	}
	// The package time also accepts the offset 24:00.
	return offset && len(b) == len(zone) && (b[0] == '+' || b[0] == '-') && hasShape(b[1:], zone[1:]) &&
		string(b[1:]) <= lastOffset && b[len("+00:")] < '6'
}

func hasShape(b []byte, shape string) bool {
	for i, c := range b {
		if shape[i] == '0' && !isDigit(c) || shape[i] != '0' && shape[i] != c {
			return false
		}
	}
	return true
}

// walkRead is a direct read that leaves the value to a walk.
func walkRead(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		start, choices := len(w.out), len(w.choices)
		w.blankPath()
		if w.value(n) != nil || !w.decodeInto(start, v) {
			return false
		}
		w.out, w.choices = w.out[:start], w.choices[:choices]
		return true
	}
}

// blankPath gives a walk that starts in the middle a path of the right
// length. Its contents do not matter, because issues are found again.
func (w *walker) blankPath() {
	w.path = slices.Grow(w.path[:0], maxDepth)[:w.depth]
}

// decodeInto stores the canonical form that begins at start.
func (w *walker) decodeInto(start int, v reflect.Value) bool {
	if w.found > 0 {
		return false
	}
	var err error
	w.decode(start, func(opts json.Options) { err = json.Unmarshal(w.out[start:], v.Addr().Interface(), opts) })
	return err == nil
}

// walkWrite is a direct write that leaves the value to encoding/json and a
// walk.
func walkWrite(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		if v.CanAddr() {
			v = v.Addr() // methods with a pointer receiver count then
		}
		data, err := json.Marshal(v.Interface(), jsonx.Profile)
		if err != nil {
			return false
		}
		start, choices := len(w.out), len(w.choices)
		w.src = scanner{data: data, trusted: true}
		w.blankPath()
		if w.value(n) != nil || w.src.end() != nil || w.found > 0 {
			return false
		}
		w.out, w.choices = append(w.out[:start], data...), w.choices[:choices]
		return true
	}
}

func isZeroTime(v reflect.Value) bool {
	t, ok := v.Interface().(time.Time)
	return ok && t.IsZero()
}
