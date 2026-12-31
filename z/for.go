package z

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// For returns an object schema for the struct T. Every field has a schema
// that follows from its Go type; rules adds to it:
//
//	var CreateUserSchema = z.For(func(u *CreateUser, r *z.Rules) {
//		r.String(&u.Name).Min(2, "Name is too short")
//		r.Int(&u.Age).Min(18)
//		r.Field(&u.Email, z.Email())
//	})
//
// Simple rules can also be in a struct tag with the key z:
//
//	Name string `json:"name" z:"trim, min=2 'Name is too short', max=100"`
//
// They have the names of the methods and functions of this package, begin with
// a lower-case letter, and can be followed by a message in single quotes. A
// message without a rule comes first and is about the type. Formats, "enum=a|b",
// and "literal=a" must be the first rule. Values with a comma or a quote need
// single quotes too; a quote in them is written twice. A field has its rules
// either in the tag or in the function.
//
// Without rules, write For[T](). The fields and their names are those that
// encoding/json sees. A pointer or [Opt] may be absent, but not null unless it
// is also Nullable.
//
// A field needs a schema from [Rules.Field] if its type is a struct, contains
// structs or pointers, or has a JSON form of its own. The exception is
// time.Time, which is an [ISODateTimeOffset].
//
// For calls the functions once, with an empty T that serves only to identify
// fields. Mistakes are reported by [Compile].
func For[T any](rules ...func(v *T, r *Rules)) *ObjectSchema {
	n := &node{kind: kindObject}
	v := new(T)
	r, err := rulesFor(reflect.ValueOf(v).Elem())
	if err != nil {
		n.problem("z.For: %v: %w", reflect.TypeFor[T](), err)
		return wrapObject(n)
	}
	for _, fn := range rules {
		if fn == nil {
			n.problem("z.For: the function is nil")
			continue
		}
		fn(v, r)
	}
	for _, f := range r.fields {
		s := f.node
		if s == nil {
			if s, err = nodeFor(f.typ, 0); err != nil {
				n.problem("field %q: %w", f.name, err)
				continue
			}
			if f.tag != "" {
				if s, err = applyTag(s, f.tag); err != nil {
					n.problem("field %q: the tag %q: %w", f.name, f.tag, err)
					continue
				}
			}
		} else if f.tag != "" {
			n.problem("field %q has rules in its tag and in the function; use one of them", f.name)
		}
		if _, optional := indirect(f.typ); optional && !s.optional && s.fallback == nil {
			c := *s
			c.optional = true
			s = &c
		}
		n.fields = append(n.fields, FieldDef{f.name, s})
	}
	n.problems = append(n.problems, r.problems...)
	return wrapObject(n)
}

// Rules connects rules to the fields of a struct, which are given as pointers.
// It is only used in a function passed to [For].
type Rules struct {
	fields   []*ruleField
	problems []error
}

type ruleField struct {
	name string
	ptr  any // identifies the field: a pointer with its type
	typ  reflect.Type
	tag  string // of the key z
	node *node  // nil until the field has rules
}

// Fields whose type is a pointer to a named type, such as *Role, are not
// covered, because a constraint cannot describe them. They use Rules.Field.
type (
	stringField interface {
		~string | *string | Opt[string]
	}
	boolField interface {
		~bool | *bool | Opt[bool]
	}
	numberField interface {
		~float64 | *float64 | Opt[float64]
	}
	intField interface {
		~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64 |
			*int | *int8 | *int16 | *int32 | *int64 | *uint | *uint8 | *uint16 | *uint32 | *uint64 |
			Opt[int] | Opt[int8] | Opt[int16] | Opt[int32] | Opt[int64] |
			Opt[uint] | Opt[uint8] | Opt[uint16] | Opt[uint32] | Opt[uint64]
	}
)

// String starts the rules of a text field, like the function [String]. The
// field is a string, a type based on it, a *string, or an Opt[string].
func (r *Rules) String[T stringField](field *T, msg ...string) *StringSchema {
	return record(r, field, String(msg...).n, func(c common[StringSchema]) *StringSchema { return &StringSchema{c} })
}

// Int starts the rules of a whole number, like the function [Int]. A type
// that holds fewer numbers limits the range. The field is an integer, a type
// based on one, or an optional integer.
func (r *Rules) Int[T intField](field *T, msg ...string) *IntSchema {
	t, _ := indirect(reflect.TypeFor[T]())
	n := intNode(t)
	n.msg = text(msg)
	return record(r, field, n, func(c common[IntSchema]) *IntSchema { return &IntSchema{c} })
}

// Number starts the rules of a number, like the function [Number]. The field
// is a float64, a type based on it, a *float64, or an Opt[float64].
func (r *Rules) Number[T numberField](field *T, msg ...string) *NumberSchema {
	return record(r, field, Number(msg...).n, func(c common[NumberSchema]) *NumberSchema { return &NumberSchema{c} })
}

// Bool starts the rules of a boolean, like the function [Bool]. The field is a
// bool, a type based on it, a *bool, or an Opt[bool].
func (r *Rules) Bool[T boolField](field *T, msg ...string) *BoolSchema {
	return record(r, field, Bool(msg...).n, func(c common[BoolSchema]) *BoolSchema { return &BoolSchema{c} })
}

// Field gives a field any schema, for example an [Email], an [Enum], an
// [Array], or the schema of another struct.
func (r *Rules) Field[T any](field *T, s Schema) {
	r.find(field).node = nodeOf(s)
}

func (r *Rules) find(ptr any) *ruleField {
	for _, f := range r.fields {
		if f.ptr != ptr {
			continue
		}
		if f.node != nil {
			r.problem("field %q has rules twice; write them as one chain", f.name)
		}
		return f
	}
	r.problem("a %T does not point to a JSON field of this struct; a nested struct needs its own schema", ptr)
	return new(ruleField)
}

func (r *Rules) problem(format string, args ...any) {
	r.problems = append(r.problems, fmt.Errorf(format, args...))
}

// record returns a schema that stores itself, and every schema derived from
// it, as the schema of the field. A schema derived from any but the latest
// one would lose the rules between them, which is a mistake.
func record[S any](r *Rules, field any, n *node, schema func(common[S]) *S) *S {
	f := r.find(field)
	var after func(previous *node) func(*node) *S
	after = func(previous *node) func(*node) *S {
		return func(n *node) *S {
			if f.node != previous {
				r.problem("field %q: write the rules as one chain, because earlier ones would be lost", f.name)
			}
			f.node = n
			return schema(common[S]{n, after(n)})
		}
	}
	return after(f.node)(n)
}

// rulesFor lists the fields of the struct v in order. It allocates embedded
// pointers, so that the fields behind them have an address.
func rulesFor(v reflect.Value) (*Rules, error) {
	t := v.Type()
	if t.Kind() != reflect.Struct {
		return nil, errors.New("the type is not a struct")
	}
	if t == timeType || hasOwnForm(t) {
		return nil, errors.New("the type has a JSON form of its own, so its fields do not describe it")
	}
	found, err := jsonFields(t)
	if err != nil {
		return nil, err
	}
	r := new(Rules)
	for name, sf := range found {
		at := v
		for _, i := range sf.Index {
			if at.Kind() == reflect.Pointer {
				if at.IsNil() {
					if !at.CanSet() {
						return nil, fmt.Errorf("field %q is behind an embedded pointer to an unexported type", name)
					}
					at.Set(reflect.New(at.Type().Elem()))
				}
				at = at.Elem()
			}
			at = at.Field(i)
		}
		r.fields = append(r.fields, &ruleField{name: name, ptr: at.Addr().Interface(), typ: sf.Type, tag: sf.Tag.Get("z")})
	}
	slices.SortFunc(r.fields, func(a, b *ruleField) int {
		return slices.Compare(found[a.name].Index, found[b.name].Index)
	})
	return r, nil
}
