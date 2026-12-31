package z

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// indirect removes pointers and Opt.
func indirect(t reflect.Type) (value reflect.Type, optional bool) {
	for {
		if inner, ok := optionalValue(t); ok {
			t = inner
		} else if t.Kind() == reflect.Pointer {
			t = t.Elem()
		} else {
			return t, optional
		}
		optional = true
	}
}

func hasOwnForm(t reflect.Type) bool {
	return slices.ContainsFunc(customTypes, reflect.PointerTo(t).Implements)
}

// maxTypeDepth stops at types that contain themselves, such as type T []T.
const maxTypeDepth = 20

// nodeFor returns the schema that follows from the type of a field.
func nodeFor(t reflect.Type, depth int) (*node, error) {
	t, optional := indirect(t)
	switch {
	case optional && depth > 0:
		return nil, errors.New("whether a list or map may contain null does not follow from its type; give the field a schema with r.Field")
	case depth > maxTypeDepth:
		return nil, errors.New("the type contains itself; give the field a schema with r.Field")
	case t == timeType:
		return ISODateTimeOffset().n, nil
	case t == uploadType:
		return File().n, nil
	case t == rawType || t.Kind() == reflect.Interface && t.NumMethod() == 0:
		return Any().n, nil
	case hasOwnForm(t):
		return nil, fmt.Errorf("%v has a JSON form of its own; give the field a schema with r.Field", t)
	}
	switch t.Kind() {
	case reflect.String:
		return String().n, nil
	case reflect.Bool:
		return Bool().n, nil
	case reflect.Float64:
		return Number().n, nil
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			break
		}
		item, err := nodeFor(t.Elem(), depth+1)
		return &node{kind: kindArray, item: item}, err
	case reflect.Map:
		if t.Key().Kind() != reflect.String {
			break
		}
		item, err := nodeFor(t.Elem(), depth+1)
		return &node{kind: kindRecord, key: String().n, item: item}, err
	case reflect.Struct:
		return nil, fmt.Errorf("%v is a struct; give the field a schema with r.Field, for example z.For[%s]()", t, t.Name())
	default:
		if n := intNode(t); n != nil {
			return n, nil
		}
	}
	return nil, fmt.Errorf("no schema follows from %v; give the field one with r.Field, or change its type", t)
}

// intNode returns the schema of the integers that t holds, within the range
// that JavaScript represents exactly, or nil if t is not an integer type.
func intNode(t reflect.Type) *node {
	switch t.Kind() {
	case reflect.Int, reflect.Int64:
		return Int().n
	case reflect.Uint, reflect.Uint64:
		return integer(0, maxSafeInt, "int", nil).n
	case reflect.Int8, reflect.Int16, reflect.Int32:
		limit := int64(1) << (t.Bits() - 1)
		return integer(-limit, limit-1, "number", nil).n
	case reflect.Uint8, reflect.Uint16, reflect.Uint32:
		return integer(0, int64(1)<<t.Bits()-1, "number", nil).n
	}
	return nil
}
