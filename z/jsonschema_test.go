package z_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow/z"
)

func schemaOf(t *testing.T, s z.Schema) string {
	t.Helper()
	c := z.NewJSONSchemas("#/defs/")
	got := string(c.Convert(s))
	if err := c.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

func TestToJSONSchemaKeywords(t *testing.T) {
	for _, tt := range []struct {
		schema z.Schema
		want   string
	}{
		{z.String(), `{"type":"string"}`},
		{z.String().Min(1).Min(2).Max(9).Max(5), `{"type":"string","minLength":2,"maxLength":5}`},
		{z.String().Length(3), `{"type":"string","minLength":3,"maxLength":3}`},
		{z.String().Regex("^a+$"), `{"type":"string","pattern":"^a+$"}`},
		{z.String().StartsWith("a.b").EndsWith("c"), `{"type":"string","allOf":[{"pattern":"^a\\.b"},{"pattern":"c$"}]}`},
		{z.String().Includes("x"), `{"type":"string","pattern":"x"}`},
		{z.Email(), `{"type":"string","format":"email"}`},
		{z.URL(), `{"type":"string","format":"uri"}`},
		{z.ISODate(), `{"type":"string","format":"date"}`},
		{z.ISODateTimeOffset(), `{"type":"string","format":"date-time"}`},
		{z.ISODateTime(), `{"type":"string","format":"date-time","pattern":"Z$"}`},
		{z.Base64(), `{"type":"string","contentEncoding":"base64"}`},
		{z.Int(), `{"type":"integer","format":"int64","minimum":-9007199254740991,"maximum":9007199254740991}`},
		{z.Int().Min(18).Lt(150).MultipleOf(2), `{"type":"integer","format":"int64","minimum":18,"exclusiveMaximum":150,"multipleOf":2}`},
		{z.Int32(), `{"type":"integer","format":"int32","minimum":-2147483648,"maximum":2147483647}`},
		{z.Int64(), `{"type":"integer","format":"int64"}`},
		{z.Number().Gt(0.5).Max(2), `{"type":"number","format":"double","maximum":2,"exclusiveMinimum":0.5}`},
		{z.Bool(), `{"type":"boolean"}`},
		{z.Enum([]string{"a", "b"}), `{"type":"string","enum":["a","b"]}`},
		{z.Enum([]string{"a", "b"}).Nullable(), `{"type":["string","null"],"enum":["a","b",null]}`},
		{z.Enum([]int{1, 2}), `{"type":"integer","enum":[1,2]}`},
		{z.Literal(true), `{"type":"boolean","const":true}`},
		{z.Literal("x").Nullable(), `{"type":["string","null"],"enum":["x",null]}`},
		{z.Any(), `{}`},
		{z.String().Nullable(), `{"type":["string","null"]}`},
		{z.Array(z.Bool()).Min(1).Max(3), `{"type":"array","items":{"type":"boolean"},"minItems":1,"maxItems":3}`},
		{z.Record(z.String().Min(2), z.Bool()), `{"type":"object","propertyNames":{"type":"string","minLength":2},"additionalProperties":{"type":"boolean"}}`},
		{z.Record(z.String(), z.Bool()), `{"type":"object","additionalProperties":{"type":"boolean"}}`},
		{z.Record(z.Enum([]string{"p", "q"}), z.Bool()), `{"type":"object","propertyNames":{"type":"string","enum":["p","q"]},"additionalProperties":{"type":"boolean"},"required":["p","q"]}`},
		{z.Object(z.Field("b", z.Bool()), z.Field("a", z.Bool().Optional()), z.Field("c", z.Bool().Default(true))),
			`{"type":"object","properties":{"b":{"type":"boolean"},"a":{"type":"boolean"},"c":{"type":"boolean","default":true}},"required":["b"],"additionalProperties":false}`},
		{z.Object().Loose(), `{"type":"object","properties":{}}`},
		{z.Object().Strip(), `{"type":"object","properties":{}}`},
		{z.String().Meta(z.Meta{Title: "T", Description: "D", Examples: []any{"e"}, Deprecated: true}), `{"title":"T","description":"D","type":"string","examples":["e"],"deprecated":true}`},
	} {
		if got := schemaOf(t, tt.schema); got != tt.want {
			t.Errorf("got  %s\nwant %s", got, tt.want)
		}
	}
}

func TestOA8_OptionalAndNullable(t *testing.T) {
	got := schemaOf(t, z.Object(
		z.Field("plain", z.String()), z.Field("optional", z.String().Optional()),
		z.Field("nullable", z.String().Nullable()), z.Field("nullish", z.String().Nullish()),
	))
	want := `{"type":"object","properties":{"plain":{"type":"string"},"optional":{"type":"string"},"nullable":{"type":["string","null"]},"nullish":{"type":["string","null"]}},"required":["plain","nullable"],"additionalProperties":false}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestJSONSchemaComponents(t *testing.T) {
	role := z.Enum([]string{"a", "b"}).Meta(z.Meta{ID: "Role", Description: "R"})
	c := z.NewJSONSchemas("#/defs/")
	got := string(c.Convert(z.Object(
		z.Field("one", role), z.Field("two", role.Default("a")), z.Field("three", role.Nullable()), z.Field("four", role.Describe("other")),
	)))
	want := `{"type":"object","properties":{"one":{"$ref":"#/defs/Role"},"two":{"$ref":"#/defs/Role","default":"a"},"three":{"anyOf":[{"$ref":"#/defs/Role"},{"type":"null"}]},"four":{"$ref":"#/defs/Role","description":"other"}},"required":["one","three","four"],"additionalProperties":false}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	defs := c.Definitions()
	if len(defs) != 1 || defs[0].ID != "Role" || string(defs[0].Schema) != `{"description":"R","type":"string","enum":["a","b"]}` {
		t.Errorf("definitions %+v", defs)
	}
	c.Convert(z.Enum([]string{"a", "b"}).Meta(z.Meta{ID: "Role"})) // the same rules
	if err := c.Err(); err != nil {
		t.Error(err)
	}
	c.Convert(z.Enum([]string{"a"}).Meta(z.Meta{ID: "Role"}))
	if err := c.Err(); err == nil || !strings.Contains(err.Error(), `"Role"`) {
		t.Errorf("collision: %v", err)
	}
	c = z.NewJSONSchemas("")
	c.Convert(z.String().Meta(z.Meta{ID: "a b"}))
	if c.Err() == nil {
		t.Error("invalid ID accepted")
	}
}

func TestJSONSchemaRecursion(t *testing.T) {
	var tree *z.ObjectSchema
	lazy := z.Lazy(func() z.Schema { return tree })
	tree = z.Object(z.Field("kids", z.Array(lazy)), z.Field("up", lazy.Nullish())).Meta(z.Meta{ID: "Tree"})
	b, err := z.ToJSONSchema(tree)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"$schema":"https://json-schema.org/draft/2020-12/schema","$ref":"#/$defs/Tree","$defs":{"Tree":{"type":"object","properties":{"kids":{"type":"array","items":{"$ref":"#/$defs/Tree"}},"up":{"anyOf":[{"$ref":"#/$defs/Tree"},{"type":"null"}]}},"required":["kids"],"additionalProperties":false}}}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
	if _, err := z.ToJSONSchema(nodeSchema); err == nil || !strings.Contains(err.Error(), "ID") {
		t.Errorf("recursion without an ID: %v", err)
	}
	if _, err := z.ToJSONSchema(z.String().Min(-1)); err == nil {
		t.Error("invalid schema accepted")
	}
}

func TestOA7_Limitations(t *testing.T) {
	c := z.NewJSONSchemas("")
	got := string(c.Convert(z.Object(
		z.Field("a", z.String().Trim().ToLowerCase().Refine(func(string) bool { return true }, "Must be nice")),
		z.Field("b", z.String().Regex("(?i)^x")),
		z.Field("c", z.Int32().Refine(func(int64) bool { return true })),
	).Refine(func(any) bool { return true }, "Both")))
	want := `{"type":"object","properties":{"a":{"type":"string","x-goflow-transforms":["trim","toLowerCase"],"x-goflow-refinements":["Must be nice"]},"b":{"type":"string","x-goflow-pattern":"(?i)^x"},"c":{"type":"integer","format":"int32","minimum":-2147483648,"maximum":2147483647,"x-goflow-refinements":true}},"required":["a","b","c"],"additionalProperties":false,"x-goflow-refinements":["Both"]}`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	var codes []string
	for _, l := range c.Limitations() {
		codes = append(codes, l.Path+":"+l.Code)
	}
	if got, want := strings.Join(codes, " "), "a:transform a:unrepresentable_refinement b:unrepresentable_pattern c:unrepresentable_refinement :unrepresentable_refinement"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestLimitationsOfADefinitionAreReportedOnce(t *testing.T) {
	s := z.String().Trim().Meta(z.Meta{ID: "S"})
	c := z.NewJSONSchemas("")
	c.Convert(s)
	if n := len(c.Limitations()); n != 1 {
		t.Errorf("%d limitations at first", n)
	}
	c.Convert(z.Array(s))
	if l := c.Limitations(); len(l) != 0 {
		t.Errorf("reported again: %v", l)
	}
}

func TestPatternSyntax(t *testing.T) {
	for expr, portable := range map[string]bool{
		`^[a-z0-9_-]+$`: true, `\d{3}\.\w+\s`: true, `(?:a|b)`: true, `(?<year>\d+)`: true, `\p{L}`: true, `\x41`: true, `[\]\-]`: true, `\\A`: true,
		`(?i)a`: false, `(?P<n>a)`: false, `\Aa`: false, `a\z`: false, `\Qa.b\E`: false, `[[:alpha:]]`: false, `\pL`: false, `\x{41}`: false, `(?s:.)`: false, `\C`: false, `\a`: false,
	} {
		if strings.Contains(schemaOf(t, z.String().Regex(expr)), `"pattern"`) != portable {
			t.Errorf("%s: want portable = %v", expr, portable)
		}
	}
}

func TestJSONSchemaFields(t *testing.T) {
	o := z.Object(z.Field("id", z.Int32().Meta(z.Meta{Description: "The ID", Deprecated: true})), z.Field("n", z.String().Optional())).
		Refine(func(any) bool { return true }).Meta(z.Meta{ID: "X"})
	c := z.NewJSONSchemas("#/")
	fs := c.Fields(o)
	if len(fs) != 2 || fs[0].Name != "id" || !fs[0].Required || fs[0].Description != "The ID" || !fs[0].Deprecated || fs[1].Required || string(fs[1].Schema) != `{"type":"string"}` {
		t.Errorf("%+v", fs)
	}
	got := string(c.ConvertFields(o, []string{"n"}, "XBody"))
	if got != `{"$ref":"#/XBody"}` {
		t.Error(got)
	}
	if d := c.Definitions(); len(d) != 1 || string(d[0].Schema) != `{"type":"object","properties":{"n":{"type":"string"}},"additionalProperties":false,"x-goflow-refinements":true}` {
		t.Errorf("%s", d)
	}
	if !json.Valid(fs[0].Schema) {
		t.Error("invalid JSON")
	}
}

// Schemas that refer to each other must not be compared forever, and being
// reached by another way must not make them look different.
func TestRecursiveDefinitionsUsedTwice(t *testing.T) {
	var a, b *z.ObjectSchema
	lazyA := z.Lazy(func() z.Schema { return a.Describe("another A") })
	lazyB := z.Lazy(func() z.Schema { return b })
	a = z.Object(z.Field("b", lazyB.Nullish()), z.Field("b2", lazyB.Nullish())).Meta(z.Meta{ID: "A"})
	b = z.Object(z.Field("a", lazyA.Nullish()), z.Field("a2", lazyA.Nullish())).Meta(z.Meta{ID: "B"})
	c := z.NewJSONSchemas("")
	for range 2 {
		for _, s := range []z.Schema{a, b, a.Nullable(), z.Array(b), a.Describe("x")} {
			c.Convert(s)
		}
	}
	if err := c.Err(); err != nil || len(c.Definitions()) != 2 {
		t.Errorf("%v, %v", err, c.Definitions())
	}
}

func TestCollisionInsideItself(t *testing.T) {
	inner := z.Object(z.Field("x", z.Bool())).Meta(z.Meta{ID: "User"})
	c := z.NewJSONSchemas("")
	c.Convert(z.Object(z.Field("boss", inner)).Meta(z.Meta{ID: "User"}))
	if err := c.Err(); err == nil || !strings.Contains(err.Error(), `"User"`) {
		t.Errorf("error %v", err)
	}
}

// The conversion may start with a field of a recursive definition.
func TestFieldsOfARecursiveDefinition(t *testing.T) {
	var tree *z.ObjectSchema
	tree = z.Object(z.Field("kids", z.Array(z.Lazy(func() z.Schema { return tree })))).Meta(z.Meta{ID: "Tree"})
	c := z.NewJSONSchemas("#/")
	if f := c.Fields(tree); string(f[0].Schema) != `{"type":"array","items":{"$ref":"#/Tree"}}` || c.Err() != nil {
		t.Errorf("%s, %v", f[0].Schema, c.Err())
	}
}
