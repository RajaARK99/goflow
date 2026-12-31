package z

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"reflect"
	"slices"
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
