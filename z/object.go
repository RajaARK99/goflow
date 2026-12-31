package z

import (
	"reflect"
	"slices"
)

// FieldDef is a member of an object, made by [Field].
type FieldDef struct {
	name string
	node *node
}

// Field declares an object member. It is required unless the schema is
// optional or has a default.
func Field(name string, s Schema) FieldDef { return FieldDef{name, nodeOf(s)} }

func nodeOf(s Schema) *node {
	if s == nil || reflect.ValueOf(s).IsNil() { // all schemas are pointers
		n := new(node)
		n.problem("schema is nil; if it is a package variable, it may not be initialized yet")
		return n
	}
	return s.schema()
}

// ObjectSchema accepts JSON objects.
type ObjectSchema struct{ common[ObjectSchema] }

func wrapObject(n *node) *ObjectSchema { return &ObjectSchema{common[ObjectSchema]{n, wrapObject}} }

// Object accepts an object with exactly these fields. Problems are reported
// in the order of the fields.
func Object(fields ...FieldDef) *ObjectSchema {
	return wrapObject(&node{kind: kindObject, fields: slices.Clone(fields)})
}

// Strip accepts unknown keys and removes them.
func (s *ObjectSchema) Strip() *ObjectSchema { return s.with(func(n *node) { n.extra = dropExtra }) }

// Loose accepts unknown keys. They are visible when parsing into a map;
// structs do not receive them.
func (s *ObjectSchema) Loose() *ObjectSchema { return s.with(func(n *node) { n.extra = keepExtra }) }

// Strict rejects unknown keys, which is the default.
func (s *ObjectSchema) Strict() *ObjectSchema {
	return s.with(func(n *node) { n.extra = rejectExtra })
}

// Extend adds fields. A field with an existing name replaces the old one.
func (s *ObjectSchema) Extend(fields ...FieldDef) *ObjectSchema {
	return s.derive("Extend", func(n *node) {
		for _, f := range fields {
			if i := n.field(f.name); i >= 0 {
				n.fields[i] = f
			} else {
				n.fields = append(n.fields, f)
			}
		}
	})
}

// Pick keeps only the named fields.
func (s *ObjectSchema) Pick(names ...string) *ObjectSchema {
	return s.derive("Pick", func(n *node) {
		n.known(names)
		n.fields = slices.DeleteFunc(n.fields, func(f FieldDef) bool { return !slices.Contains(names, f.name) })
	})
}

// Omit removes the named fields.
func (s *ObjectSchema) Omit(names ...string) *ObjectSchema {
	return s.derive("Omit", func(n *node) {
		n.known(names)
		n.fields = slices.DeleteFunc(n.fields, func(f FieldDef) bool { return slices.Contains(names, f.name) })
	})
}

// Partial makes all fields optional. Defaults still apply.
func (s *ObjectSchema) Partial() *ObjectSchema {
	return s.derive("Partial", func(n *node) {
		for i, f := range n.fields {
			if f.node.fallback == nil {
				c := *f.node
				c.optional = true
				n.fields[i].node = &c
			}
		}
	})
}

// derive changes the fields. The result is a different object, so it loses
// its ID, and custom rules could not trust the new fields.
func (s *ObjectSchema) derive(method string, change func(n *node)) *ObjectSchema {
	return s.with(func(n *node) {
		if len(n.checks) > 0 {
			n.problem("%s on an object with refinements; add them afterwards", method)
		}
		n.meta.ID = ""
		n.fields = slices.Clone(n.fields)
		change(n)
	})
}

func (n *node) field(name string) int {
	return slices.IndexFunc(n.fields, func(f FieldDef) bool { return f.name == name })
}

func (n *node) known(names []string) {
	for _, name := range names {
		if n.field(name) < 0 {
			n.problem("there is no field %q", name)
		}
	}
}

// Fields returns the names of the fields in order.
func (s *ObjectSchema) Fields() []string {
	names := make([]string, len(s.n.fields))
	for i, f := range s.n.fields {
		names[i] = f.name
	}
	return names
}

// ID returns the ID set with Meta, or "".
func (s *ObjectSchema) ID() string { return s.n.meta.ID }

// Refine adds a rule about the object as a whole. T is the Go type that the
// object is decoded into for fn. It runs unless a field is missing or has the
// wrong type.
func (s *ObjectSchema) Refine[T any](fn func(T) bool, msg ...string) *ObjectSchema {
	return s.check(refineDecoded(fn), msg)
}

// SuperRefine adds a rule that can report several issues.
func (s *ObjectSchema) SuperRefine[T any](fn func(v T, ctx *RefineCtx)) *ObjectSchema {
	return s.check(superRefine(fn), nil)
}

// Path places the issue of the preceding Refine on a member, given as field
// names and array indexes.
func (s *ObjectSchema) Path(path ...any) *ObjectSchema {
	return s.with(func(n *node) {
		if len(n.checks) == 0 {
			n.problem("Path must follow Refine")
			return
		}
		n.checks = slices.Clone(n.checks)
		n.checks[len(n.checks)-1].path = path
	})
}
