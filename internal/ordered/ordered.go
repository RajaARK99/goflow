// Package ordered builds JSON objects whose members keep their order.
package ordered

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"slices"
)

// Object is a JSON object. The zero value is empty and ready to use.
type Object struct{ members []member }

type member struct {
	name  string
	value any
}

// Set adds a member, or replaces its value.
func (o *Object) Set(name string, value any) {
	if i := o.index(name); i >= 0 {
		o.members[i].value = value
		return
	}
	o.members = append(o.members, member{name, value})
}

// Get returns the value of a member, or nil.
func (o *Object) Get(name string) any {
	if i := o.index(name); i >= 0 {
		return o.members[i].value
	}
	return nil
}

func (o *Object) index(name string) int {
	return slices.IndexFunc(o.members, func(m member) bool { return m.name == name })
}

// Append adds all members of other.
func (o *Object) Append(other *Object) {
	for _, m := range other.members {
		o.Set(m.name, m.value)
	}
}

// Len returns the number of members.
func (o *Object) Len() int { return len(o.members) }

// MarshalJSONTo encodes the members in order.
func (o *Object) MarshalJSONTo(enc *jsontext.Encoder) error {
	if err := enc.WriteToken(jsontext.BeginObject); err != nil {
		return err
	}
	for _, m := range o.members {
		if err := enc.WriteToken(jsontext.String(m.name)); err != nil {
			return err
		}
		if err := json.MarshalEncode(enc, m.value, json.Deterministic(true)); err != nil {
			return err
		}
	}
	return enc.WriteToken(jsontext.EndObject)
}
