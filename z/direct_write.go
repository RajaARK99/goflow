package z

import (
	"encoding/json/v2"
	"math"
	"reflect"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/RajaARK99/goflow/internal/jsonx"
)

func runeCount(s string) int { return utf8.RuneCountInString(s) }

// verbatim marks the characters that are written as they are. encoding/json
// escapes <, >, and &, so that the output is safe inside HTML.
var verbatim = func() (t [math.MaxUint8 + 1]bool) {
	for c := range t {
		t[c] = plain[c] && c != '<' && c != '>' && c != '&'
	}
	return t
}()

// The first two bytes of U+2028 and U+2029, which are escaped too.
const separator0, separator1 = 0xe2, 0x80

// quote appends s as JSON. plain means that nothing was escaped.
func (w *walker) quote(s string) (plain, ok bool) {
	ascii := true
	for i := range len(s) {
		c := s[i]
		if verbatim[c] {
			continue
		}
		if c < utf8.RuneSelf || c == separator0 && i+1 < len(s) && s[i+1] == separator1 {
			b, err := json.Marshal(s, jsonx.Profile)
			w.out = append(w.out, b...)
			return false, err == nil
		}
		ascii = false
	}
	w.out = append(w.out, '"')
	w.out = append(w.out, s...)
	w.out = append(w.out, '"')
	return true, ascii || utf8.ValidString(s)
}

func writeString(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		s, start := v.String(), len(w.out)
		plain, ok := w.quote(s)
		if ok && plain && n.bytesOnly {
			return n.accepts(w.out[start+1 : len(w.out)-1])
		}
		if ok {
			_, ok = n.cleaned(s)
		}
		return ok
	}
}

func writeTime(n *compiled) func(*walker, reflect.Value) bool {
	only, offset := n.onlyDateTime()
	return func(w *walker, v reflect.Value) bool {
		t, isTime := v.Interface().(time.Time)
		if !isTime {
			return false
		}
		w.out = append(w.out, '"')
		start := len(w.out)
		var err error
		if w.out, err = t.AppendText(w.out); err != nil {
			return false
		}
		text := w.out[start:]
		ok := only && isDateTime(text, offset)
		if !only {
			_, ok = n.cleaned(string(text))
		}
		w.out = append(w.out, '"')
		return ok
	}
}

func writeInt(n *compiled, t reflect.Type) func(*walker, reflect.Value) bool {
	signed := reflect.Zero(t).CanInt()
	return func(w *walker, v reflect.Value) bool {
		var i int64
		if signed {
			i = v.Int()
		} else if u := v.Uint(); u <= math.MaxInt64 {
			i = int64(u)
		} else {
			return false
		}
		w.out = strconv.AppendInt(w.out, i, decimal)
		return n.allowsInt(i)
	}
}

// Numbers outside this range are written with an exponent.
const minFixed, maxFixed = 1e-6, 1e21

func writeFloat(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		f := v.Float()
		size := math.Abs(f)
		if size != 0 && size < minFixed || !(size < maxFixed) { // also NaN
			b, err := json.Marshal(f, jsonx.Profile)
			if err != nil {
				return false
			}
			w.out = append(w.out, b...)
		} else {
			w.out = strconv.AppendFloat(w.out, f, 'f', -1, bits64)
		}
		return n.allowsFloat(f)
	}
}

func writeBool(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		w.out = strconv.AppendBool(w.out, v.Bool())
		return !n.refined || n.passes(v.Bool())
	}
}

func writeEnum(n *compiled) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		s := v.String()
		for _, value := range n.values {
			if known, ok := value.(string); ok && known == s {
				_, ok := w.quote(s)
				return ok
			}
		}
		return false
	}
}

func writeSlice(n *compiled, item *direct) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		count := v.Len()
		if count > n.maxItems || !n.allowsCount(count) || !w.enter() {
			return false
		}
		w.out = append(w.out, '[')
		for i := range count {
			if i > 0 {
				w.out = append(w.out, ',')
			}
			if !item.write(w, v.Index(i)) {
				return false
			}
		}
		w.out = append(w.out, ']')
		w.depth--
		return !n.refined || n.passes(v.Interface())
	}
}

// omitted reports whether v is left out of the output.
func (f *directField) omitted(v reflect.Value) bool {
	if f.omitZero {
		switch {
		case f.typ == timeType:
			if isZeroTime(v) {
				return true
			}
		case f.isOpt:
			if !v.Field(optSet).Bool() {
				return true
			}
		case v.IsZero():
			return true
		}
	}
	if !f.omitEmpty {
		return false
	}
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Struct:
		return false
	}
	return v.IsZero()
}

func writeStruct(n *compiled, fields []directField) func(*walker, reflect.Value) bool {
	return func(w *walker, v reflect.Value) bool {
		if !w.enter() {
			return false
		}
		w.out = append(w.out, '{')
		first := true
		for i := range fields {
			f := &fields[i]
			value := f.of(v)
			if (f.omitZero || f.omitEmpty) && f.omitted(value) {
				if node := n.fields[f.at].node; !node.isOptional() && node.fallback == nil {
					return false
				}
				continue
			}
			if !first {
				w.out = append(w.out, ',')
			}
			first = false
			w.out = append(w.out, f.label...)
			if !f.write(w, value) {
				return false
			}
		}
		w.out = append(w.out, '}')
		w.depth--
		return !n.refined || n.passes(v.Interface())
	}
}
