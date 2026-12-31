// Package zogadapter lets procedures of Goflow use schemas of zog
// (https://github.com/Oudwins/zog).
//
//	var signup = z.Struct(z.Shape{
//		"Email": z.String().Email().Required(),
//		"Age":   z.Int().GTE(18).Required(),
//	}).Strict()
//
//	goflow.Procedure().InputExternal(zogadapter.Struct[Signup](signup))
//
// Validation is done by zog itself, so its rules apply, and they differ from
// those of Goflow's own schemas:
//
//   - Fields are optional unless they are Required.
//   - Unknown fields are ignored unless the schema is Strict.
//   - Values are converted: "20" is accepted for an Int, and so is 20.7, which
//     becomes 20.
//
// The OpenAPI document is made from a description that zog calls
// experimental. What it leaves out is reported as a limitation.
package zogadapter

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strconv"
	"strings"

	zog "github.com/Oudwins/zog"
	"github.com/Oudwins/zog/pkgs/internals"
	zsscore "github.com/Oudwins/zog/pkgs/zss/core"
	zjsonschema "github.com/Oudwins/zog/pkgs/zss/jsonschema"
	"github.com/Oudwins/zog/zconst"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

// Struct adapts a struct schema. T is the Go type that the procedure uses; its
// json tags name the fields.
func Struct[T any](s *zog.StructSchema) goflow.ExternalSchema { return adapter[T]{s} }

type adapter[T any] struct{ s *zog.StructSchema }

var jsonTag = "json"

// Bind implements [goflow.ExternalSchema]. zog finds a mismatch only when it
// parses, so parse an example.
func (a adapter[T]) Bind(t reflect.Type) error {
	want := reflect.TypeFor[T]()
	if a.s == nil {
		return errors.New("zog: the schema is nil")
	}
	if want != t {
		return fmt.Errorf("zog: the schema was adapted for %v, but the procedure uses %v", want, t)
	}
	if want.Kind() != reflect.Struct {
		return fmt.Errorf("zog: %v is not a struct", want)
	}
	_, err := a.parse(map[string]any{})
	if e, ok := errors.AsType[*z.Error](err); ok {
		for _, i := range e.Issues {
			if code := string(i.Code); code == "zog."+zconst.IssueCodeMissingField || code == "zog."+zconst.IssueCodeInvalidType {
				return fmt.Errorf("zog: %v does not fit the schema: %s", want, i.Message)
			}
		}
		return nil
	}
	return err
}

// DecodeJSON implements [goflow.ExternalSchema].
func (a adapter[T]) DecodeJSON(data []byte, dst any) error {
	m, err := decode(data)
	if err != nil {
		return err
	}
	v, err := a.parse(m)
	if err != nil {
		return err
	}
	p, ok := dst.(*T)
	if !ok {
		return fmt.Errorf("zog: cannot store %T in %T", v, dst)
	}
	*p = v
	return nil
}

// CheckJSON implements [goflow.ExternalSchema]. It parses the encoded result,
// because zog's Validate cannot tell zero values from missing ones and may
// change the value.
func (a adapter[T]) CheckJSON(data []byte) error {
	m, err := decode(data)
	if err != nil {
		return err
	}
	_, err = a.parse(m)
	return err
}

// parse runs zog. It panics if a schema and its type do not fit together.
func (a adapter[T]) parse(m map[string]any) (v T, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("zog: panic: %v", p)
		}
	}()
	found := a.s.Parse(named(m, reflect.TypeFor[T]()), &v)
	if len(found) == 0 {
		return v, nil
	}
	issues := make([]z.Issue, len(found))
	for i, f := range found {
		issues[i] = z.Issue{Code: z.Code("zog." + f.Code), Path: path(f.Path), Message: f.Message}
	}
	// zog walks through a map, so its order is random.
	slices.SortStableFunc(issues, func(a, b z.Issue) int { return strings.Compare(fmt.Sprint(a.Path), fmt.Sprint(b.Path)) })
	var zero T
	return zero, &z.Error{Issues: issues}
}

// named makes zog use json tags at every level. By itself, zog v0.24 forgets
// them below the first level and looks for the names of the Go fields.
func named(v any, t reflect.Type) any {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch v := v.(type) {
	case []any:
		if t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
			for i := range v {
				v[i] = named(v[i], t.Elem())
			}
		}
	case map[string]any:
		switch t.Kind() {
		case reflect.Struct:
			for f := range t.Fields() {
				if name := jsonName(f); v[name] != nil {
					v[name] = named(v[name], f.Type)
				}
			}
			return internals.NewMapDataProvider(v, &jsonTag)
		case reflect.Map:
			for k := range v {
				v[k] = named(v[k], t.Elem())
			}
		}
	}
	return v
}

func jsonName(f reflect.StructField) string {
	if name, _, _ := strings.Cut(f.Tag.Get("json"), ","); name != "" {
		return name
	}
	return f.Name
}

// path converts zog's path, in which indexes are written as "[0]".
func path(p []string) []any {
	out := []any{}
	for _, s := range p {
		if inner, ok := strings.CutPrefix(s, "["); ok {
			if i, err := strconv.Atoi(strings.TrimSuffix(inner, "]")); err == nil {
				out = append(out, i)
				continue
			}
		}
		out = append(out, s)
	}
	return out
}

// decode reads an object. Whole numbers become int, because float64 cannot
// hold all of them.
func decode(data []byte) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil && err != io.EOF {
		return nil, fmt.Errorf("zog: %w", err)
	}
	m, ok := numbers(v).(map[string]any)
	if !ok {
		return nil, &z.Error{Issues: []z.Issue{{Code: z.InvalidType, Expected: "object", Path: []any{}, Message: "Invalid input: expected object"}}}
	}
	return m, nil
}

func numbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if i, err := strconv.Atoi(v.String()); err == nil {
			return i
		}
		f, _ := v.Float64() // out of range gives an infinity, which zog refuses
		return f
	case []any:
		for i := range v {
			v[i] = numbers(v[i])
		}
	case map[string]any:
		for k := range v {
			v[k] = numbers(v[k])
		}
	}
	return v
}

// JSONSchema implements [goflow.ExternalSchema].
func (a adapter[T]) JSONSchema() (schema json.RawMessage, limitations []string, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("zog: cannot describe the schema: %v", p)
		}
	}()
	doc := zog.EXPERIMENTAL_TO_ZSS[T](a.s)
	out, err := zjsonschema.FromZSS(doc, zjsonschema.Options{})
	if err != nil {
		return nil, nil, fmt.Errorf("zog: %w", err)
	}
	l := limits{found: map[string]bool{}}
	l.add("values are converted, so more is accepted than the document says")
	l.schema(doc.Root, "")
	for name, def := range doc.Defs {
		l.schema(def, name)
	}
	integers(out, reflect.TypeFor[T](), map[reflect.Type]bool{})
	schema, err = json.Marshal(out)
	return schema, l.sorted(), err
}

// limits collects what the conversion to JSON Schema leaves out.
type limits struct{ found map[string]bool }

func (l *limits) add(format string, args ...any) { l.found[fmt.Sprintf(format, args...)] = true }

func (l *limits) sorted() []string {
	out := make([]string, 0, len(l.found))
	for s := range l.found {
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// expressed are the tests that zog's converter knows.
var expressed = []string{
	zconst.IssueCodeMin, zconst.IssueCodeMax, zconst.IssueCodeLen, zconst.IssueCodeEQ, zconst.IssueCodeOneOf,
	zconst.IssueCodeGT, zconst.IssueCodeGTE, zconst.IssueCodeLT, zconst.IssueCodeLTE, zconst.IssueCodeEmail,
	zconst.IssueCodeUUID, zconst.IssueCodeURL, zconst.IssueCodeIP, zconst.IssueCodeMatch, zconst.IssueCodeTrue, zconst.IssueCodeFalse,
}

func (l *limits) schema(s *zsscore.ZSSSchema, at string) {
	if s == nil {
		return
	}
	where := at
	if where == "" {
		where = "the whole value"
	}
	if s.Kind == zconst.TypeStruct && s.Strict == nil {
		l.add("%s: unknown fields are ignored, because the schema is not Strict", where)
	}
	for _, p := range s.Processors {
		if p.Transformer != nil {
			l.add("%s: the value is changed by a transform", where)
		}
		if p.Test != nil && !slices.Contains(expressed, p.Test.ID) {
			name := "a custom test"
			if p.Test.ID != "" && p.Test.ID != zconst.IssueCodeCustom {
				name = fmt.Sprintf("the test %q", p.Test.ID)
			}
			l.add("%s: %s is not in the document", where, name)
		}
	}
	if s.Kind == zconst.TypePreprocess {
		l.add("%s: the value is changed before it is checked", where)
	}
	for name, f := range s.Fields {
		l.schema(f, strings.TrimPrefix(at+"."+name, "."))
	}
	l.schema(s.Element, at)
	l.schema(s.Value, at)
	for _, c := range s.Children {
		l.schema(c, at)
	}
}

// integers corrects the type of whole numbers, which zog calls "number".
func integers(schema map[string]any, t reflect.Type, seen map[reflect.Type]bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64, reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		switch typ := schema["type"].(type) {
		case string:
			if typ == "number" {
				schema["type"] = "integer"
			}
		case []string:
			if i := slices.Index(typ, "number"); i >= 0 {
				typ[i] = "integer"
			}
		}
	case reflect.Slice, reflect.Array:
		if items := object(schema["items"]); items != nil {
			integers(items, t.Elem(), seen)
		}
	case reflect.Struct:
		if seen[t] {
			return
		}
		seen[t] = true
		props := object(schema["properties"])
		for f := range t.Fields() {
			if p := object(props[jsonName(f)]); p != nil {
				integers(p, f.Type, seen)
			}
		}
		delete(seen, t)
	}
}

func object(v any) map[string]any {
	if s, ok := v.(zjsonschema.Schema); ok {
		return s
	}
	m, _ := v.(map[string]any)
	return m
}
