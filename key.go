package goflow

import "log/slog"

type contextValue struct {
	key, value any
	next       *contextValue
}

// Key is a typed key for values that live as long as the request. Keys are
// compared by identity, so two keys never collide, even with the same name.
//
// If a value has a method LogAttr() slog.Attr, the attribute is added to what
// Goflow logs about the request.
type Key[T any] struct{ name string }

// NewKey creates a key. The name is only used for debugging.
func NewKey[T any](name string) *Key[T] { return &Key[T]{name: name} }

// String returns the name of the key.
func (k *Key[T]) String() string { return k.name }

// Set stores v in the request.
func (k *Key[T]) Set(c *Context, v T) {
	for e := c.values; e != nil; e = e.next {
		if e.key == any(k) {
			e.value = v
			return
		}
	}
	c.values = &contextValue{k, v, c.values}
}

// Get returns the stored value and whether there is one.
func (k *Key[T]) Get(c *Context) (v T, ok bool) {
	for e := c.values; e != nil; e = e.next {
		if e.key == any(k) {
			v, _ = e.value.(T) // a nil interface value stays the zero T
			return v, true
		}
	}
	return v, false
}

// logAttrs returns the attributes of the values of the request.
func (c *Context) logAttrs() (attrs []slog.Attr) {
	for e := c.values; e != nil; e = e.next {
		if v, ok := e.value.(interface{ LogAttr() slog.Attr }); ok {
			c.guard("LogAttr", func() { attrs = append(attrs, v.LogAttr()) })
		}
	}
	return attrs
}
