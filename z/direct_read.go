package z

import (
	"bytes"
	"encoding/json/v2"
	"math"
	"reflect"
	"strconv"
	"time"
)

// rawText reads a string with its quotes. plain means that it has no escapes.
func (w *walker) rawText() (raw []byte, plain, ok bool) {
	if w.src.kind() != '"' {
		return nil, false, false
	}
	raw, err := w.src.text()
	if err != nil {
		return nil, false, false
	}
	return raw, bytes.IndexByte(raw, '\\') < 0, true
}

func readString(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		raw, plain, ok := w.rawText()
		if !ok {
			return false
		}
		if plain && n.bytesOnly {
			if raw = raw[1 : len(raw)-1]; !n.accepts(raw) {
				return false
			}
			v.SetString(string(raw))
			return true
		}
		s, err := unquote(raw)
		if err != nil {
			return false
		}
		if s, ok = n.cleaned(s); ok {
			v.SetString(s)
		}
		return ok
	}
}

func readTime(n *compiled) func(*walker, reflect.Value) bool {
	only, offset := n.onlyDateTime()
	return func(w *walker, v reflect.Value) bool {
		raw, plain, ok := w.rawText()
		if !ok || !plain {
			return false
		}
		if raw = raw[1 : len(raw)-1]; only {
			ok = isDateTime(raw, offset)
		} else {
			var s string
			s, ok = n.cleaned(string(raw))
			ok = ok && s == string(raw)
		}
		t, isTime := v.Addr().Interface().(*time.Time)
		return ok && isTime && t.UnmarshalText(raw) == nil
	}
}

// maxPlainDigits is how many digits an int64 can hold, whatever they are.
const maxPlainDigits = 18

// parseInt reads a whole number without fraction and exponent.
func parseInt(raw []byte) (v int64, ok bool) {
	digits := raw
	if raw[0] == '-' {
		digits = raw[1:]
	}
	if len(digits) > maxPlainDigits {
		v, err := strconv.ParseInt(string(raw), decimal, bits64)
		return v, err == nil
	}
	for _, c := range digits {
		if !isDigit(c) {
			return 0, false
		}
		v = v*decimal + int64(c-'0')
	}
	if len(digits) < len(raw) {
		v = -v
	}
	return v, true
}

func readInt(n *compiled, t reflect.Type) func(*walker, reflect.Value) bool {
	signed := reflect.Zero(t).CanInt()
	return func(w *walker, v reflect.Value) bool {
		if w.src.kind() != '0' {
			return false
		}
		raw, err := w.src.number()
		if err != nil {
			return false
		}
		i, ok := parseInt(raw)
		if !ok || !n.allowsInt(i) {
			return false
		}
		if signed {
			v.SetInt(i)
		} else {
			v.SetUint(uint64(i))
		}
		return true
	}
}

func readFloat(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		if w.src.kind() != '0' {
			return false
		}
		raw, err := w.src.number()
		if err != nil {
			return false
		}
		f, _ := strconv.ParseFloat(string(raw), bits64)
		if math.IsInf(f, 0) || !n.allowsFloat(f) {
			return false
		}
		v.SetFloat(f)
		return true
	}
}

func readBool(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		k := w.src.kind()
		if k != 't' && k != 'f' {
			return false
		}
		if _, err := w.src.scalar(k); err != nil || n.refined && !n.passes(k == 't') {
			return false
		}
		v.SetBool(k == 't')
		return true
	}
}

func readEnum(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		raw, plain, ok := w.rawText()
		if !ok || !plain {
			return false
		}
		for _, value := range n.values {
			if s, ok := value.(string); ok && s == string(raw[1:len(raw)-1]) {
				v.SetString(s)
				return true
			}
		}
		return false
	}
}

func readSlice(n *compiled, item *direct) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		if w.src.kind() != '[' || !w.enter() {
			return false
		}
		w.src.open()
		count := 0
		for ; ; count++ {
			more, err := w.src.more(']', count == 0)
			if err != nil {
				return false
			}
			if !more {
				break
			}
			if count >= n.maxItems {
				return false
			}
			if count == v.Cap() {
				v.Grow(1)
			}
			v.SetLen(count + 1)
			if !item.read(w, v.Index(count)) {
				return false
			}
		}
		w.depth--
		if count == 0 {
			v.Set(reflect.MakeSlice(v.Type(), 0, 0))
		}
		return n.allowsCount(count) && (!n.refined || n.passes(v.Interface()))
	}
}

func (n *compiled) allowsCount(count int) bool {
	for i := range n.checks {
		if c := &n.checks[i]; c.op != opRefine && !c.allows(count) {
			return false
		}
	}
	return true
}

func (f *directField) of(v reflect.Value) reflect.Value {
	if len(f.index) == 1 {
		return v.Field(f.index[0])
	}
	return v.FieldByIndex(f.index)
}

func readStruct(n *compiled, ordered []directField) func(*walker, reflect.Value) bool {
	fields := make([]*directField, len(ordered)) // in the order of the schema
	for i := range ordered {
		fields[ordered[i].at] = &ordered[i]
	}
	return func(w *walker, v reflect.Value) bool {
		if w.src.kind() != '{' || !w.enter() {
			return false
		}
		w.src.open()
		fromText := w.depth == 1 && w.sources != nil && len(w.sources.fields) > 0
		var seen uint64
		var others nameSet
		next := 0
		for first := true; ; first = false {
			more, err := w.src.more('}', first)
			if err != nil {
				return false
			}
			if !more {
				break
			}
			i, ok := next, next < len(fields) && w.src.take(fields[next].label)
			var name []byte
			if !ok {
				raw, err := w.src.name()
				if err != nil {
					return false
				}
				if name, err = w.unquoteName(raw); err != nil {
					return false
				}
				i, ok = n.index[string(name)]
			}
			if ok {
				next = i + 1
			}
			if !ok || fromText && w.sources.index[i] >= 0 {
				if n.extra == rejectExtra {
					return false
				}
				if ok {
					name = []byte(n.fields[i].name)
				}
				if !others.add(string(name)) {
					return false
				}
				if _, err := w.src.skip(); err != nil {
					return false
				}
				continue
			}
			if seen&(1<<i) != 0 {
				return false
			}
			seen |= 1 << i
			if !fields[i].read(w, fields[i].of(v)) {
				return false
			}
		}
		for i, f := range fields {
			if seen&(1<<i) != 0 {
				continue
			}
			if fromText && w.text != nil && w.sources.index[i] >= 0 {
				found, ok := w.readField(n.fields[i].node, w.sources.index[i], f.of(v))
				if !ok {
					return false
				}
				if found {
					continue
				}
			}
			switch node := n.fields[i].node; {
			case f.initial.IsValid():
				f.of(v).Set(f.initial)
			case node.fallback != nil:
				if json.Unmarshal(node.fallback, f.of(v).Addr().Interface(), decodeOptions) != nil {
					return false
				}
			case !node.isOptional():
				return false
			}
		}
		if w.text != nil && w.depth == 1 && n.extra == rejectExtra {
			for _, keys := range w.text.ExtraKeys() {
				if len(keys) > 0 {
					return false
				}
			}
		}
		w.depth--
		return !n.refined || n.passes(v.Interface())
	}
}

// readField stores what the source of texts has for text field k.
func (w *walker) readField(n *compiled, k int, v reflect.Value) (found, ok bool) {
	files, values := w.fieldText(n, k)
	if files == nil && values == nil {
		return false, true
	}
	start, choices := len(w.out), len(w.choices)
	w.blankPath()
	var err error
	if files != nil {
		err = w.fileValue(n, files)
	} else {
		err = w.textValue(n, values)
	}
	if err != nil || w.found > 0 {
		return true, false
	}
	if !w.storeText(n, w.out[start:], v) && !w.decodeInto(start, v) {
		return true, false
	}
	w.out, w.choices = w.out[:start], w.choices[:choices]
	return true, true
}

// storeText stores simple values without the cost of a decoder. It reports
// false if it does not know the type.
func (w *walker) storeText(n *compiled, raw []byte, v reflect.Value) bool {
	switch {
	case v.Type().PkgPath() != "" || v.Kind() == reflect.Pointer:
		return false
	case v.Kind() == reflect.String && n.kind == kindString && bytes.IndexByte(raw, '\\') < 0:
		v.SetString(string(raw[1 : len(raw)-1]))
		return true
	case v.CanInt() && n.kind == kindInt:
		i, ok := parseInt(raw)
		if ok {
			v.SetInt(i)
		}
		return ok
	}
	return false
}
