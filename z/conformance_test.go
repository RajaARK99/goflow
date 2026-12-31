package z_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/RajaARK99/goflow/z"
)

type pair struct {
	A string `json:"a"`
	B string `json:"b"`
}

var userSchema = z.Object(
	z.Field("name", z.String("Name must be text").Min(2, "Name is too short").Max(5)),
	z.Field("email", z.Email()),
	z.Field("age", z.Int().Min(18).Optional()),
	z.Field("role", z.Enum([]string{"admin", "member"}).Default("member")),
	z.Field("note", z.String().Nullable()),
)

var nodeSchema *z.ObjectSchema

func init() {
	nodeSchema = z.Object(
		z.Field("name", z.String()),
		z.Field("children", z.Array(z.Lazy(func() z.Schema { return nodeSchema }))),
	)
}

func requiredOnly(iss z.Issue) string {
	if iss.Missing {
		return "Required"
	}
	return ""
}

// conformance has the Go version of every schema in testdata/zod.mjs.
var conformance = map[string]z.Schema{
	"string":         z.String(),
	"stringMsg":      z.String("Not text"),
	"min":            z.String().Min(2),
	"max":            z.String().Max(1),
	"length":         z.String().Length(2),
	"manyChecks":     z.String("S").Min(5).Regex("^z", "M").EndsWith("q"),
	"regex":          z.String().Regex("^a+$"),
	"starts":         z.String().StartsWith("ab"),
	"ends":           z.String().EndsWith("ab"),
	"includes":       z.String().Includes("ab"),
	"trim":           z.String().Trim().Min(1),
	"lower":          z.String().ToLowerCase(),
	"upper":          z.String().ToUpperCase().Max(2),
	"email":          z.Email(),
	"uuid":           z.UUID(),
	"url":            z.URL(),
	"date":           z.ISODate(),
	"time":           z.ISOTime(),
	"datetime":       z.ISODateTime(),
	"datetimeOffset": z.ISODateTimeOffset(),
	"ipv4":           z.IPv4(),
	"ipv6":           z.IPv6(),
	"base64":         z.Base64(),
	"number":         z.Number(),
	"numberRange":    z.Number().Min(1.5).Lt(10),
	"numberGtMax":    z.Number().Gt(0).Max(5),
	"signs":          z.Number().Positive(),
	"negative":       z.Number().Negative(),
	"nonnegative":    z.Number().Nonnegative(),
	"nonpositive":    z.Number().Nonpositive(),
	"multipleOf":     z.Number().MultipleOf(0.1),
	"int":            z.Int(),
	"intRange":       z.Int().Min(3, "Low").Max(5).MultipleOf(2),
	"int32":          z.Int32(),
	"bool":           z.Bool(),
	"enum":           z.Enum([]string{"a", "b"}),
	"enumMsg":        z.Enum([]string{"a", "b"}, "Pick one"),
	"literal":        z.Literal("a"),
	"literalInt":     z.Literal(5),
	"literalBool":    z.Literal(true),
	"nullable":       z.String().Min(2).Nullable(),
	"array":          z.Array(z.String()),
	"arraySize":      z.Array(z.Int()).Min(1).Max(2, "Too many"),
	"arrayLength":    z.Array(z.Int()).Length(2),
	"nonempty":       z.Array(z.Int()).Nonempty("Need one"),
	"object":         userSchema,
	"objectMsg":      z.Object(z.Field("a", z.String())).Error("Bad object"),
	"strip":          z.Object(z.Field("a", z.String())).Strip(),
	"loose":          z.Object(z.Field("a", z.String())).Loose(),
	"partial":        userSchema.Partial(),
	"pickOmitExtend": userSchema.Pick("name", "email").Omit("email").Extend(z.Field("id", z.Int())),
	"nested":         z.Object(z.Field("users", z.Array(z.Object(z.Field("a/b", z.String()))))),
	"record":         z.Record(z.String().Min(2), z.Int()),
	"recordEnum":     z.Record(z.Enum([]string{"a", "b"}), z.Int()),
	"recursive":      z.Lazy(func() z.Schema { return nodeSchema }),
	"tuple":          z.Tuple([]z.Schema{z.String(), z.Int().Min(2)}),
	"union":          z.Union[any]([]z.VariantDef{z.Variant[any](z.String().Min(3)), z.Variant[any](z.Int())}),
	"unionMsg":       z.Union[any]([]z.VariantDef{z.Variant[any](z.String()), z.Variant[any](z.Int())}, "Text or number"),
	"unionObjects": z.Object(z.Field("u", z.Union[any]([]z.VariantDef{
		z.Variant[any](z.Object(z.Field("a", z.String()))), z.Variant[any](z.Object(z.Field("b", z.Int().Min(3))))})), z.Field("v", z.Int().Min(5))),
	"unionNested": z.Union[any]([]z.VariantDef{
		z.Variant[any](z.Array(z.Union[any]([]z.VariantDef{z.Variant[any](z.Int().Min(2)), z.Variant[any](z.Bool())}))), z.Variant[any](z.String())}),
	"unionNullable": z.Union[any]([]z.VariantDef{z.Variant[any](z.String()), z.Variant[any](z.Int())}).Nullable(),
	"discriminated": z.DiscriminatedUnion[any]("type", []z.VariantDef{
		z.Variant[any](z.Object(z.Field("type", z.Literal("a")), z.Field("x", z.String().Min(2)))),
		z.Variant[any](z.Object(z.Field("type", z.Enum([]string{"b", "c"})), z.Field("y", z.Int())))}),
	"discriminatedMsg": z.DiscriminatedUnion[any]("t", []z.VariantDef{z.Variant[any](z.Object(z.Field("t", z.Literal("a"))))}, "Pick one"),
	"discriminatedInside": z.Object(z.Field("p", z.Array(z.DiscriminatedUnion[any]("t", []z.VariantDef{
		z.Variant[any](z.Object(z.Field("t", z.Literal("a")), z.Field("n", z.Int()))), z.Variant[any](z.Object(z.Field("t", z.Literal("b"))))})))),
	"any":                  z.Object(z.Field("a", z.Any()), z.Field("b", z.Any().Optional())),
	"refine":               z.String().Min(5).Refine(func(v string) bool { return v != "no" }, "Not allowed"),
	"refineDefaultMessage": z.Int().Refine(func(v int64) bool { return v%2 == 1 }),
	"refineObject": z.Object(z.Field("a", z.String().Min(2)), z.Field("b", z.String())).
		Refine(func(p pair) bool { return p.A == p.B }, "Must match").Path("b"),
	"refineArray": z.Array(z.Int()).Max(2).Refine(func(v []int) bool { return len(v) != 3 }, "Not three"),
	"errorFunc": z.String().Min(5).Error(func(iss z.Issue) string {
		return fmt.Sprintf("Need %v, got %d", iss.Minimum, len(iss.Input.(string)))
	}),
	"errorFuncFallback": z.String().Error(requiredOnly),
	"errorRequired":     z.Object(z.Field("a", z.String().Error(requiredOnly))),
}

// normalize removes the members that Goflow documents as different.
func normalize(issues []any) {
	for _, i := range issues {
		m := i.(map[string]any)
		delete(m, "note")
		switch m["code"] {
		case "invalid_type":
			delete(m, "format")
			delete(m, "received")
		case "invalid_format":
			delete(m, "origin")
			if m["format"] != "regex" {
				delete(m, "pattern")
			}
		case "invalid_key":
			normalize(m["issues"].([]any))
		case "invalid_union":
			for _, variant := range m["errors"].([]any) {
				normalize(variant.([]any))
			}
		}
	}
}

func TestConformsToZod(t *testing.T) {
	b, err := os.ReadFile("testdata/zod.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases map[string][]struct {
		Input  string
		Value  json.RawMessage
		Issues []any
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) != len(conformance) {
		t.Errorf("zod.json has %d schemas, the test has %d", len(cases), len(conformance))
	}
	for name, schema := range conformance {
		t.Run(name, func(t *testing.T) {
			v, err := z.Compile[any](schema)
			if err != nil {
				t.Fatal(err)
			}
			if len(cases[name]) == 0 {
				t.Fatal("no cases")
			}
			for _, c := range cases[name] {
				got, err := v.Parse([]byte(c.Input))
				if c.Issues == nil {
					var want any
					json.Unmarshal(c.Value, &want)
					if err != nil || !reflect.DeepEqual(got, want) {
						t.Errorf("%s\n got %#v, %v\nwant %#v", c.Input, got, err, want)
					}
					continue
				}
				ze, ok := errors.AsType[*z.Error](err)
				if !ok {
					t.Errorf("%s: error = %v, want issues %v", c.Input, err, c.Issues)
					continue
				}
				b, err := json.Marshal(ze.Issues)
				if err != nil {
					t.Fatal(err)
				}
				var issues []any
				json.Unmarshal(b, &issues)
				normalize(issues)
				normalize(c.Issues)
				if !reflect.DeepEqual(issues, c.Issues) {
					w, _ := json.Marshal(c.Issues)
					g, _ := json.Marshal(issues)
					t.Errorf("%s\n got %s\nwant %s", c.Input, g, w)
				}
			}
		})
	}
}
