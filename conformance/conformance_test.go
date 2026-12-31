package conformance

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/auth"
	"github.com/RajaARK99/goflow/z"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

type role string

type createUser struct {
	Name  string         `json:"name"`
	Email string         `json:"email"`
	Age   *int           `json:"age"`
	Role  role           `json:"role"`
	Extra map[string]any `json:"extra"`
}

type user struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Children []user `json:"children"`
	Boss     *user  `json:"boss"`
}

type getUser struct {
	ID     int64    `json:"id"`
	Fields []string `json:"fields"`
	Trace  string   `json:"trace"`
}

type upload struct {
	ID    int64         `json:"id"`
	Theme *string       `json:"theme"`
	Title string        `json:"title"`
	Photo goflow.File   `json:"photo"`
	More  []goflow.File `json:"more"`
}

// external stands for the schema of another library.
type external struct{}

func (external) Bind(reflect.Type) error               { return nil }
func (external) DecodeJSON(data []byte, dst any) error { return json.Unmarshal(data, dst) }
func (external) CheckJSON([]byte) error                { return nil }
func (external) JSONSchema() (json.RawMessage, []string, error) {
	return json.RawMessage(`{"type":"object","properties":{"id":{"type":"integer"},"next":{"$ref":"#"},"kid":{"$ref":"#/$defs/Kid"}},"required":["id","kid"],"$defs":{"Kid":{"type":"string","pattern":"(?i)a"}}}`), []string{"is lenient"}, nil
}

func shapes(circle, square string) *z.UnionSchema {
	return z.DiscriminatedUnion[any]("kind", []z.VariantDef{
		z.Variant[any](z.Object(z.Field("kind", z.Literal("circle")), z.Field("r", z.Number().Positive())).Meta(z.Meta{ID: circle})),
		z.Variant[any](z.Object(z.Field("kind", z.Enum([]string{"square", "box"})), z.Field("a", z.Int())).Meta(z.Meta{ID: square})),
	})
}

func exampleAPI(t testing.TB, version string) *goflow.Router {
	roles := z.Enum([]role{"admin", "member"}).Meta(z.Meta{ID: "Role", Description: "What the user may do"})
	var userSchema *z.ObjectSchema
	lazy := z.Lazy(func() z.Schema { return userSchema })
	userSchema = z.Object(
		z.Field("id", z.Int()), z.Field("name", z.String()),
		z.Field("children", z.Array(lazy).Max(50)), z.Field("boss", lazy.Nullable()),
	).Meta(z.Meta{ID: "User", Examples: []any{map[string]any{"id": 1}}})
	taken := goflow.NewError(409, "email_taken", "Email is taken")

	api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
		Path: "/openapi.json", SpecVersion: version, Title: "Users", Version: "1.0.0", Servers: []string{"https://api.example.com/v1"},
		SecuritySchemes: map[string]goflow.SecurityScheme{
			"bearer": {Type: "http", Scheme: "bearer"},
			"key":    {Type: "apiKey", In: "header", Name: "X-Key"},
			"oidc":   {Type: "openIdConnect", OpenIDURL: "https://id.example.com/.well-known/openid-configuration"},
			"mtls":   {Type: "mutualTLS"},
		},
		Security: []string{"bearer"},
	}))
	api.POST("/users", goflow.Procedure().Summary("Create").Tags("users").Status(201).Errors(taken).Security("bearer", "key").
		Input(z.Object(
			z.Field("name", z.String().Trim().Min(2).Max(100).Refine(func(string) bool { return true }, "Not that one")),
			z.Field("email", z.Email()), z.Field("age", z.Int().Min(18).Optional()), z.Field("role", roles.Default("member")),
			z.Field("extra", z.Record(z.String().Regex("^x-"), z.Any()).Nullish()),
		).Meta(z.Meta{ID: "CreateUser"})).Output(userSchema).
		Handler(func(*goflow.Context, createUser) (user, error) { return user{}, nil }))
	api.GET("/users/:id", goflow.Procedure().Security().
		Input(z.Object(z.Field("id", z.Int().Min(1)), z.Field("fields", z.Array(z.String()).Optional()), z.Field("trace", z.String().Optional())), goflow.FromHeader("trace", "X-Trace")).
		Output(userSchema).
		Handler(func(*goflow.Context, getUser) (user, error) { return user{}, nil }))
	tokens := auth.Bearer("oauth", func(context.Context, string) (string, error) { return "", nil }).Document(goflow.SecurityScheme{
		Type: "oauth2", Flows: &goflow.OAuthFlows{
			AuthorizationCode:   &goflow.OAuthFlow{AuthorizationURL: "https://id.example.com/a", TokenURL: "https://id.example.com/t", RefreshURL: "https://id.example.com/r", Scopes: map[string]string{"read": "Read"}},
			ClientCredentials:   &goflow.OAuthFlow{TokenURL: "https://id.example.com/t"},
			DeviceAuthorization: &goflow.OAuthFlow{DeviceAuthorizationURL: "https://id.example.com/d", TokenURL: "https://id.example.com/t"},
		}})
	api.POST("/shapes", goflow.Procedure().Auth(tokens.Optional()).Input(z.Object(
		z.Field("named", shapes("Circle", "Square").Nullish()), z.Field("inline", shapes("", "")),
		z.Field("wait", z.Transform(z.String(), time.ParseDuration)), z.Field("point", z.Tuple([]z.Schema{z.Number(), z.Number()})),
	)).Handler(func(*goflow.Context, struct {
		Named  any           `json:"named"`
		Inline any           `json:"inline"`
		Wait   time.Duration `json:"wait"`
		Point  [2]float64    `json:"point"`
	}) (goflow.None, error) {
		return goflow.None{}, nil
	}))
	api.POST("/uploads/:id", goflow.Procedure().Input(z.For(func(in *upload, r *z.Rules) {
		r.Field(&in.Photo, z.File().Max(1000).Types("image/png"))
		r.Field(&in.More, z.Array(z.File().Types("image/*", "text/plain")).Optional())
	}), goflow.Multipart(), goflow.FromCookie("theme", "theme")).
		Handler(func(*goflow.Context, upload) (goflow.None, error) { return goflow.None{}, nil }))
	api.GET("/reports/:id", goflow.Procedure().Input(z.Object(z.Field("id", z.Int()))).
		Check(func(*goflow.Context, map[string]int) error { return nil }).
		Responses(
			goflow.On[user](200, userSchema, goflow.ToHeader("name", "X-Name")),
			goflow.On[map[string]string](202, z.Record(z.String(), z.String())),
			goflow.On[goflow.None](204, nil),
		).
		Handler(func(*goflow.Context, map[string]int) (any, error) { return goflow.None{}, nil }))
	api.GET("/stream", goflow.Procedure().Events(userSchema).
		Stream(func(*goflow.Context, goflow.None, *goflow.Stream[user]) error { return nil }))
	api.GET("/lines", goflow.Procedure().Events(z.Int(), goflow.JSONLines()).
		Stream(func(*goflow.Context, goflow.None, *goflow.Stream[int]) error { return nil }))
	api.POST("/form", goflow.Procedure().Input(z.For[struct {
		Name string `json:"name"`
	}](), goflow.Form()).Handler(func(*goflow.Context, struct {
		Name string `json:"name"`
	}) (goflow.None, error) {
		return goflow.None{}, nil
	}))
	api.Handle("QUERY", "/users", goflow.Procedure().Handler(func(*goflow.Context, map[string]any) ([]user, error) { return nil, nil }))
	api.Handle("PURGE", "/users", goflow.Procedure().Deprecated().Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }))
	api.PUT("/external/:id", goflow.Procedure().InputExternal(external{}).OutputExternal(external{}).
		Handler(func(_ *goflow.Context, in map[string]any) (map[string]any, error) { return in, nil }))
	api.GET("/files/*path", func(c *goflow.Context) error { return c.NoContent() })
	return api
}

// The official schemas cover the structure of the document, including, with
// schema-base, the schema objects in it.
func TestOA1_DocumentIsValid(t *testing.T) {
	for version, files := range map[string][]string{
		"3.2": {"schema-base_2026-11-12", "schema_2026-11-12", "meta_2026-02-26", "dialect_2026-02-26"},
		"3.1": {"schema-base_2026-11-05", "schema_2026-11-05", "meta_2024-11-10", "dialect_2024-11-10"},
	} {
		t.Run(version, func(t *testing.T) {
			at := "https://spec.openapis.org/oas/" + version + "/"
			c := jsonschema.NewCompiler()
			for _, f := range files {
				b, err := os.ReadFile("testdata/" + f + ".json")
				if err != nil {
					t.Fatal(err)
				}
				doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
				if err != nil {
					t.Fatal(err)
				}
				if err := c.AddResource(at+strings.Replace(f, "_", "/", 1), doc); err != nil {
					t.Fatal(err)
				}
			}
			official, err := c.Compile(at + strings.Replace(files[0], "_", "/", 1))
			if err != nil {
				t.Fatal(err)
			}
			b, err := exampleAPI(t, version).OpenAPI()
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(b), `{"openapi":"`+version+".") {
				t.Errorf("%.30s", b)
			}
			doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			if err := official.Validate(doc); err != nil {
				t.Errorf("%v\n%s", err, b)
			}
			doc.(map[string]any)["paths"].(map[string]any)["/users"].(map[string]any)["post"].(map[string]any)["responses"] = "broken"
			if official.Validate(doc) == nil {
				t.Error("the check accepts a broken document")
			}
		})
	}
}

func TestReferencesResolve(t *testing.T) {
	b, err := exampleAPI(t, "").OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct{ Schemas map[string]any }
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	refs := 0
	for _, part := range strings.Split(string(b), `"$ref":"#/components/schemas/`)[1:] {
		refs++
		if name, _, _ := strings.Cut(part, `"`); doc.Components.Schemas[name] == nil {
			t.Errorf("nothing is called %q", name)
		}
	}
	if refs < 10 {
		t.Errorf("only %d references", refs)
	}
}

// The validator of Goflow and an independent validator that reads the
// generated JSON Schema must agree.
func TestOA11_DocumentAndRuntimeAgree(t *testing.T) {
	var tree *z.ObjectSchema
	tree = z.Object(z.Field("v", z.Int()), z.Field("kids", z.Array(z.Lazy(func() z.Schema { return tree })))).Meta(z.Meta{ID: "Tree"})
	role := z.Enum([]string{"a", "b"}).Meta(z.Meta{ID: "Role"})

	for name, tt := range map[string]struct {
		schema z.Schema
		values []string
	}{
		"string":   {z.String().Min(2).Max(3), []string{`"a"`, `"ab"`, `"abcd"`, `"😀"`, `"😀é"`, `1`, `null`}},
		"patterns": {z.String().Regex(`^[a-c.]+$`).StartsWith("a.").EndsWith("c").Includes("b"), []string{`"a.bc"`, `"axbc"`, `"a.b"`, `"a.cc"`, `"a.bdc"`}},
		"email":    {z.Email(), []string{`"a@b.co"`, `"ab.co"`, `""`}},
		"uuid":     {z.UUID(), []string{`"123e4567-e89b-12d3-a456-426614174000"`, `"123e4567"`}},
		"date":     {z.ISODate(), []string{`"2024-02-29"`, `"2023-02-29"`, `"2024-1-1"`}},
		"datetime": {z.ISODateTime(), []string{`"2024-02-29T10:20:30Z"`, `"2024-02-29T10:20:30.5Z"`, `"2024-02-29T10:20:30+01:00"`, `"2024-02-30T10:20:30Z"`, `"2024-02-29"`}},
		"offset":   {z.ISODateTimeOffset(), []string{`"2024-02-29T10:20:30+01:00"`, `"2024-02-29T10:20:30"`}},
		"time":     {z.ISOTime(), []string{`"10:20"`, `"10:20:30.5"`, `"24:00"`, `"10:20Z"`}},
		"ipv4":     {z.IPv4(), []string{`"1.2.3.4"`, `"1.2.3"`, `"01.2.3.4"`}},
		"ipv6":     {z.IPv6(), []string{`"::1"`, `"1.2.3.4"`, `"::g"`}},
		"url":      {z.URL(), []string{`"https://a.b/c"`, `"mailto:a@b.co"`, `"/a"`, `"a b"`}},
		"int":      {z.Int().Gt(2).Max(10).MultipleOf(2), []string{`2`, `4`, `4.0`, `4.5`, `5`, `10`, `12`, `"4"`, `null`, `-4`}},
		"safe":     {z.Int(), []string{`9007199254740991`, `9007199254740992`, `-9007199254740992`, `1e3`}},
		"int32":    {z.Int32(), []string{`2147483647`, `2147483648`}},
		"number":   {z.Number().Min(0.5).Lt(2), []string{`0.5`, `0.4`, `2`, `1.999`, `true`}},
		"bool":     {z.Bool(), []string{`true`, `false`, `0`, `"true"`}},
		"enum":     {z.Enum([]int{1, 2}), []string{`1`, `1.0`, `3`, `"1"`, `null`}},
		"nullable": {z.Enum([]string{"a"}).Nullable(), []string{`"a"`, `null`, `"b"`}},
		"array":    {z.Array(z.Bool()).Min(1).Max(2), []string{`[]`, `[true]`, `[true,1]`, `[true,true,true]`, `{}`}},
		"object": {z.Object(z.Field("a", z.Bool()), z.Field("b", z.Bool().Optional()), z.Field("c", z.Bool().Nullable()), z.Field("d", role.Default("a")), z.Field("e", role.Nullish())),
			[]string{`{"a":true,"c":null}`, `{"a":true}`, `{"a":true,"c":true,"b":null}`, `{"a":true,"c":true,"x":1}`, `{"a":true,"c":true,"d":"b","e":null}`, `{"a":true,"c":true,"d":null}`, `{"a":true,"c":true,"e":"z"}`, `[]`}},
		"loose":      {z.Object(z.Field("a", z.Bool())).Loose(), []string{`{"a":true,"x":1}`, `{"x":1}`}},
		"strip":      {z.Object(z.Field("a", z.Bool())).Strip(), []string{`{"a":true,"x":1}`}},
		"record":     {z.Record(z.String().Min(2), z.Int()), []string{`{}`, `{"ab":1}`, `{"a":1}`, `{"ab":"x"}`}},
		"recordEnum": {z.Record(z.Enum([]string{"p", "q"}), z.Bool()), []string{`{"p":true,"q":false}`, `{"p":true}`, `{"p":true,"q":false,"r":true}`}},
		"recursive":  {tree, []string{`{"v":1,"kids":[{"v":2,"kids":[]}]}`, `{"v":1,"kids":[{"v":"x","kids":[]}]}`, `{"v":1,"kids":[{"v":2}]}`}},
		"tuple":      {z.Tuple([]z.Schema{z.Int(), z.String()}), []string{`[1,"a"]`, `[1]`, `[1,"a",2]`, `["a",1]`, `{}`}},
		"union": {z.Union[any]([]z.VariantDef{z.Variant[any](z.Int().Min(3)), z.Variant[any](z.Array(z.Bool()))}).Nullable(),
			[]string{`3`, `2`, `[true]`, `[1]`, `null`, `"a"`}},
		"discriminated": {z.Array(shapes("Circle", "Square")),
			[]string{`[{"kind":"circle","r":1},{"a":1,"kind":"box"}]`, `[{"kind":"circle","a":1}]`, `[{"kind":"x"}]`, `[{}]`, `[1]`, `[null]`}},
		"any": {z.Object(z.Field("a", z.Any())), []string{`{"a":null}`, `{"a":[1]}`, `{}`}},
	} {
		t.Run(name, func(t *testing.T) {
			own, err := z.Compile[any](tt.schema)
			if err != nil {
				t.Fatal(err)
			}
			b, err := z.ToJSONSchema(tt.schema)
			if err != nil {
				t.Fatal(err)
			}
			doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			c := jsonschema.NewCompiler()
			c.AssertFormat()
			if err := c.AddResource("mem:///s.json", doc); err != nil {
				t.Fatal(err)
			}
			independent, err := c.Compile("mem:///s.json")
			if err != nil {
				t.Fatalf("%v\n%s", err, b)
			}
			accepted := 0
			for _, v := range tt.values {
				value, err := jsonschema.UnmarshalJSON(strings.NewReader(v))
				if err != nil {
					t.Fatal(err)
				}
				_, ownErr := own.Parse([]byte(v))
				otherErr := independent.Validate(value)
				if (ownErr == nil) != (otherErr == nil) {
					t.Errorf("%s: Goflow says %v, the document says %v\n%s", v, ownErr, otherErr, b)
				}
				if ownErr == nil {
					accepted++
				}
			}
			if accepted == 0 {
				t.Error("no value is accepted, so the test proves little")
			}
		})
	}
}
