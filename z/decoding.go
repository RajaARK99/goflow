package z

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"reflect"
	"slices"
	"sync"
)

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
