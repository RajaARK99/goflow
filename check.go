package goflow

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// Check adds a function that runs when the input is valid, and before the
// handler. It is the place for questions such as whether this user may change
// this record. An error ends the request like one of the handler. I must be
// the input type of the handler. Checks run in the order in which they are
// added.
func (b ProcedureBuilder) Check[I any](fn func(ctx *Context, in I) error) ProcedureBuilder {
	if fn == nil {
		return b.problem("a check is nil")
	}
	b.checks = append(slices.Clip(b.checks), fn)
	return b
}

// checksFor returns the checks as functions of the input type.
func checksFor[I any](b ProcedureBuilder) ([]func(*Context, I) error, error) {
	var out []func(*Context, I) error
	var errs []error
	for _, c := range b.checks {
		if fn, ok := c.(func(*Context, I) error); ok {
			out = append(out, fn)
		} else {
			errs = append(errs, fmt.Errorf("a check takes a %v, but the input of the handler is a %v", reflect.TypeOf(c).In(1), reflect.TypeFor[I]()))
		}
	}
	return out, errors.Join(errs...)
}
