package z

import (
	"encoding/json/v2"
	"fmt"
	"reflect"
	"slices"

	"github.com/RajaARK99/goflow/internal/jsonx"
)

// Schema is implemented by the schema types of this package only.
type Schema interface {
	schema() *node
}

type kind uint8

const (
	kindString kind = iota
	kindInt
	kindNumber
	kindBool
	kindEnum
	kindAny
	kindFile
	kindArray
	kindObject
	kindRecord
	kindTuple
	kindUnion
	kindTransform
	kindLazy
)

// node is the immutable description of a schema.
type node struct {
	kind     kind
	msg      message
	checks   []check
	problems []error // mistakes in the definition

	optional bool
	nullable bool
	fallback []byte // default value as JSON, nil if there is none
	meta     Meta

	// kindInt: the range of the integer type and how Zod names it.
	min, max int64
	origin   string

	values    []any // kindEnum: string, int64, float64, or bool
	fields    []FieldDef
	extra     extraKeys
	key       *node   // kindRecord
	item      *node   // kindArray, kindTransform, and the values of kindRecord
	items     []*node // kindTuple
	union     *union
	transform *transform
	lazy      func() Schema
}

type extraKeys uint8

const (
	rejectExtra extraKeys = iota
	dropExtra
	keepExtra
)

// Meta documents a schema.
type Meta struct {
	ID          string // names the schema as a reusable component
	Title       string
	Description string
	Examples    []any
	Deprecated  bool
}

// message is custom text or a function; the zero value is neither.
type message struct {
	text string
	fn   func(Issue) string
}

func (m message) resolve(iss Issue) string {
	if m.fn != nil {
		return m.fn(iss)
	}
	return m.text
}

func text(msg []string) message {
	if len(msg) == 0 {
		return message{}
	}
	return message{text: msg[0]}
}

// common has the methods that all schemas share. S is the concrete type, so
// that calls can be chained.
type common[S any] struct {
	n    *node
	wrap func(*node) *S
}

func (c common[S]) schema() *node { return c.n }

// with returns a schema with a changed copy of the node.
func (c common[S]) with(change func(n *node)) *S {
	n := *c.n
	n.checks = slices.Clip(n.checks)
	n.problems = slices.Clip(n.problems)
	change(&n)
	return c.wrap(&n)
}

func (c common[S]) check(ch check, msg []string) *S {
	return c.with(func(n *node) {
		ch.msg = text(msg)
		n.checks = append(n.checks, ch)
	})
}

func (c common[S]) setDefault(v any) *S {
	return c.with(func(n *node) {
		b, err := json.Marshal(v, jsonx.Profile)
		if err != nil {
			n.problem("default cannot be encoded: %w", err)
			return
		}
		n.fallback = b
	})
}

func (n *node) problem(format string, args ...any) {
	n.problems = append(n.problems, fmt.Errorf(format, args...))
}

// Optional lets an object field be absent.
func (c common[S]) Optional() *S { return c.with(func(n *node) { n.optional = true }) }

// Nullable accepts null.
func (c common[S]) Nullable() *S { return c.with(func(n *node) { n.nullable = true }) }

// Nullish accepts null and lets an object field be absent.
func (c common[S]) Nullish() *S {
	return c.with(func(n *node) { n.optional, n.nullable = true, true })
}

// Error sets the message of the most recent rule, or of the schema if no rule
// precedes it. A function receives the issue; if it returns "", the next
// message in order of precedence is used.
func (c common[S]) Error[E string | func(Issue) string](msg E) *S {
	var m message
	switch v := any(msg).(type) {
	case string:
		m.text = v
	case func(Issue) string:
		m.fn = v
	}
	return c.with(func(n *node) {
		if len(n.checks) == 0 {
			n.msg = m
			return
		}
		n.checks = slices.Clone(n.checks)
		n.checks[len(n.checks)-1].msg = m
	})
}

// Describe sets the description used in generated documentation.
func (c common[S]) Describe(description string) *S {
	return c.with(func(n *node) { n.meta.Description = description })
}

// Meta replaces the documentation of the schema.
func (c common[S]) Meta(m Meta) *S { return c.with(func(n *node) { n.meta = m }) }

// AnySchema accepts any JSON value.
type AnySchema struct{ common[AnySchema] }

func wrapAny(n *node) *AnySchema { return &AnySchema{common[AnySchema]{n, wrapAny}} }

// Any accepts any JSON value, including null. As an object field it must
// still be present unless it is optional.
func Any(msg ...string) *AnySchema { return wrapAny(&node{kind: kindAny, msg: text(msg)}) }

// Refine adds a custom rule. T is the Go type that the value is decoded into
// for fn.
func (s *AnySchema) Refine[T any](fn func(T) bool, msg ...string) *AnySchema {
	return s.check(refineDecoded(fn), msg)
}

// BoolSchema accepts true and false.
type BoolSchema struct{ common[BoolSchema] }

func wrapBool(n *node) *BoolSchema { return &BoolSchema{common[BoolSchema]{n, wrapBool}} }

// Bool accepts true and false.
func Bool(msg ...string) *BoolSchema { return wrapBool(&node{kind: kindBool, msg: text(msg)}) }

// Default is used when an object field is absent.
func (s *BoolSchema) Default(v bool) *BoolSchema { return s.setDefault(v) }

// Refine adds a custom rule.
func (s *BoolSchema) Refine(fn func(bool) bool, msg ...string) *BoolSchema {
	return s.check(refineScalar(fn), msg)
}

// EnumValue is a type whose values an enum or literal can list.
type EnumValue interface {
	~string | ~int | ~int32 | ~int64 | ~float64 | ~bool
}

// EnumSchema accepts a fixed set of values.
type EnumSchema[T EnumValue] struct{ common[EnumSchema[T]] }

func wrapEnum[T EnumValue](n *node) *EnumSchema[T] {
	return &EnumSchema[T]{common[EnumSchema[T]]{n, wrapEnum[T]}}
}

// Enum accepts the listed values.
func Enum[T EnumValue](values []T, msg ...string) *EnumSchema[T] {
	n := &node{kind: kindEnum, msg: text(msg)}
	if len(values) == 0 {
		n.problem("enum has no values")
	}
	for _, v := range values {
		b := basic(v)
		if slices.Contains(n.values, b) {
			n.problem("enum lists %v twice", v)
		}
		if i, ok := b.(int64); ok && (i > maxSafeInt || i < -maxSafeInt) {
			n.problem("enum value %d is not a safe integer", i)
		}
		n.values = append(n.values, b)
	}
	return wrapEnum[T](n)
}

// Literal accepts exactly one value.
func Literal[T EnumValue](value T, msg ...string) *EnumSchema[T] {
	return Enum([]T{value}, msg...)
}

// Default is used when an object field is absent.
func (s *EnumSchema[T]) Default(v T) *EnumSchema[T] { return s.setDefault(v) }

// basic converts v to string, int64, float64, or bool.
func basic[T EnumValue](v T) any {
	switch r := reflect.ValueOf(v); r.Kind() {
	case reflect.String:
		return r.String()
	case reflect.Bool:
		return r.Bool()
	case reflect.Float64:
		return r.Float()
	default:
		return r.Int()
	}
}

// LazySchema refers to a schema that is defined later.
type LazySchema struct{ common[LazySchema] }

func wrapLazy(n *node) *LazySchema { return &LazySchema{common[LazySchema]{n, wrapLazy}} }

// Lazy defers to the schema that fn returns, which makes recursive schemas
// possible. fn must return the same schema every time.
func Lazy(fn func() Schema) *LazySchema { return wrapLazy(&node{kind: kindLazy, lazy: fn}) }
