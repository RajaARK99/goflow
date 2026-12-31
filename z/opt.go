package z

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"reflect"
)

// Opt is a struct field that distinguishes an absent value from null, which a
// pointer cannot. A PATCH request needs that: absent means unchanged, null
// means cleared.
//
//	type UpdateUser struct {
//		Note z.Opt[string] `json:"note,omitzero"`
//	}
//
// Use it with a schema that is Optional or Nullish. The omitzero option is
// needed to leave absent values out when encoding.
type Opt[T any] struct {
	Value T
	Set   bool // the member was present
	Null  bool // it was null
}

// Some returns an Opt that holds v.
func Some[T any](v T) Opt[T] { return Opt[T]{Value: v, Set: true} }

// IsZero reports whether the value is absent.
func (o Opt[T]) IsZero() bool { return !o.Set }

// MarshalJSONTo encodes the value, or null.
func (o Opt[T]) MarshalJSONTo(enc *jsontext.Encoder) error {
	if !o.Set || o.Null {
		return enc.WriteToken(jsontext.Null)
	}
	return json.MarshalEncode(enc, o.Value)
}

// UnmarshalJSONFrom decodes a member that is present.
func (o *Opt[T]) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	*o = Opt[T]{Set: true}
	if dec.PeekKind() == jsontext.KindNull {
		o.Null = true
		_, err := dec.ReadToken()
		return err
	}
	return json.UnmarshalDecode(dec, &o.Value)
}

// optional is implemented by pointers to Opt.
type optional interface{ valueType() reflect.Type }

func (o *Opt[T]) valueType() reflect.Type { return reflect.TypeFor[T]() }

// optionalValue returns T if t is Opt[T].
func optionalValue(t reflect.Type) (reflect.Type, bool) {
	if o, ok := reflect.New(t).Interface().(optional); ok {
		return o.valueType(), true
	}
	return nil, false
}
