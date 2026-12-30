package z_test

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/RajaARK99/goflow/z"
)

func compile[T any](t testing.TB, s z.Schema) *z.Validator[T] {
	t.Helper()
	v, err := z.Compile[T](s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func issues(t testing.TB, err error) []z.Issue {
	t.Helper()
	ze, ok := errors.AsType[*z.Error](err)
	if !ok {
		t.Fatalf("error %v is not a *z.Error", err)
	}
	return ze.Issues
}

type Role string

type user struct {
	Name  string  `json:"name"`
	Email string  `json:"email"`
	Age   *int    `json:"age"`
	Role  Role    `json:"role"`
	Note  *string `json:"note"`
}

func TestParseIntoStruct(t *testing.T) {
	v := compile[user](t, userSchema)
	u, err := v.Parse([]byte(`{"name":"Al","email":"a@b.co","age":20,"note":null}`))
	if err != nil || u.Name != "Al" || *u.Age != 20 || u.Role != "member" || u.Note != nil {
		t.Errorf("got %+v, %v", u, err)
	}
	if u, err := v.Parse([]byte(`{"name":"A"}`)); err == nil || u != (user{}) {
		t.Errorf("failed parse returned %+v, %v", u, err)
	}
}

func TestInvalidJSON(t *testing.T) {
	v := compile[any](t, z.Object(z.Field("a", z.Int())).Loose())
	for _, in := range []string{"", " ", `{"a":`, `{"a":1} x`, `{} {}`, `{"a":1,"a":2}`, "{\"a\":1,\"b\":\"\xff\"}", `{"a":1,"b":{"c":1,"c":2}}`, `{"x":1,"x":2,"a":"bad"}`, strings.Repeat(`{"b":`, 20000)} {
		if _, err := v.Parse([]byte(in)); !errors.Is(err, z.ErrInvalidJSON) {
			t.Errorf("%.30q: error = %v", in, err)
		}
	}
	// Nesting is limited where the walk recurses.
	deep := compile[any](t, nodeSchema)
	if _, err := deep.Parse([]byte(strings.Repeat(`{"name":"x","children":[`, 5000))); !errors.Is(err, z.ErrInvalidJSON) {
		t.Errorf("deep nesting: %v", err)
	}
}

// A loose object accepts "AGE", but it must not reach the field of "age".
func TestNoCaseFoldingBypass(t *testing.T) {
	type in struct {
		Age int `json:"age"`
	}
	s := z.Object(z.Field("age", z.Int().Min(18)))
	for _, s := range []z.Schema{s.Loose(), s.Strip()} {
		got, err := compile[in](t, s).Parse([]byte(`{"age":20,"AGE":5}`))
		if err != nil || got.Age != 20 {
			t.Errorf("got %+v, %v", got, err)
		}
	}
}

func TestMessagePrecedence(t *testing.T) {
	all := z.WithMessages(func(iss z.Issue) string {
		if iss.Code == z.TooBig {
			return ""
		}
		return "parse"
	})
	msg := func(s z.Schema, in string, opts ...z.ParseOption) string {
		_, err := compile[string](t, s).Parse([]byte(in), opts...)
		return issues(t, err)[0].Message
	}
	for _, tt := range []struct{ name, got, want string }{
		{"rule", msg(z.String("schema").Min(5, "rule"), `"a"`, all), "rule"},
		{"schema", msg(z.String("schema").Min(5), `"a"`, all), "schema"},
		{"parse", msg(z.String().Min(5), `"a"`, all), "parse"},
		{"default", msg(z.String().Max(0), `"a"`, all), "Too big: expected string to have <=0 characters"},
		{"Error on the schema", msg(z.String().Error("schema").Min(5), `"a"`), "schema"},
		{"Error on a rule", msg(z.String("schema").Min(5).Error("rule"), `"a"`), "rule"},
	} {
		if tt.got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

func TestSuperRefine(t *testing.T) {
	s := z.Object(z.Field("tags", z.Array(z.String()))).SuperRefine(func(v map[string][]string, c *z.RefineCtx) {
		for i, tag := range v["tags"] {
			if tag == "bad" {
				c.AddIssue(z.Issue{Path: []any{"tags", i}, Message: "Bad tag", Params: map[string]any{"n": i}})
			}
		}
		if len(v["tags"]) > 2 {
			c.AddIssue(z.Issue{})
		}
	})
	_, err := compile[any](t, z.Object(z.Field("x", s))).Parse([]byte(`{"x":{"tags":["ok","bad","bad"]}}`))
	b, _ := json.Marshal(issues(t, err))
	want := `[{"code":"custom","path":["x","tags",1],"message":"Bad tag","params":{"n":1}},{"code":"custom","path":["x","tags",2],"message":"Bad tag","params":{"n":2}},{"code":"custom","path":["x"],"message":"Invalid input"}]`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

func TestErrorFormatting(t *testing.T) {
	s := z.Object(z.Field("a", z.String()), z.Field("b", z.Array(z.Number())), z.Field("c d", z.Int()))
	_, err := compile[any](t, s).Parse([]byte(`{"a":1,"b":["x"],"c d":"","e":1}`))
	want := "✖ Unrecognized key: \"e\"\n✖ Invalid input: expected string, received number\n  → at a\n✖ Invalid input: expected number, received string\n  → at [\"c d\"]\n✖ Invalid input: expected number, received string\n  → at b[0]"
	ze := err.(*z.Error)
	if got := ze.Pretty(); got != want {
		t.Errorf("Pretty:\n%s\nwant\n%s", got, want)
	}
	f := ze.Flatten()
	if len(f.FormErrors) != 1 || len(f.FieldErrors) != 3 || f.FieldErrors["b"][0] != "Invalid input: expected number, received string" {
		t.Errorf("Flatten: %+v", f)
	}
	if !strings.Contains(err.Error(), "at a: Invalid input") || strings.Contains(err.Error(), "\n") {
		t.Errorf("Error() = %q", err)
	}
}

func TestIssuesNeverContainInput(t *testing.T) {
	_, err := compile[any](t, z.Object(z.Field("pw", z.String().Min(50)))).Parse([]byte(`{"pw":"hunter2"}`))
	b, _ := json.Marshal(issues(t, err))
	if strings.Contains(string(b)+err.Error(), "hunter2") {
		t.Errorf("input leaked: %s", b)
	}
}

func TestIssueLimit(t *testing.T) {
	_, err := compile[any](t, z.Array(z.String())).Parse([]byte("[" + strings.Repeat("1,", 999) + "1]"))
	if n := len(issues(t, err)); n != 100 {
		t.Errorf("%d issues", n)
	}
	if _, err := compile[any](t, z.Array(z.String())).Parse([]byte("[" + strings.Repeat("1,", 999) + "}")); !errors.Is(err, z.ErrInvalidJSON) {
		t.Errorf("syntax error after the limit: %v", err)
	}
}

func TestOpt(t *testing.T) {
	type patch struct {
		Name z.Opt[string] `json:"name,omitzero"`
		Age  z.Opt[*int]   `json:"age,omitzero"`
	}
	v := compile[patch](t, z.Object(
		z.Field("name", z.String().Min(2).Nullish()),
		z.Field("age", z.Int().Optional()),
	))
	for in, want := range map[string]z.Opt[string]{
		`{}`:            {},
		`{"name":null}`: {Set: true, Null: true},
		`{"name":"Al"}`: {Set: true, Value: "Al"},
	} {
		p, err := v.Parse([]byte(in))
		if err != nil || p.Name != want {
			t.Errorf("%s: %+v, %v", in, p, err)
		}
		if b, err := json.Marshal(p); err != nil || string(b) != in {
			t.Errorf("round trip of %s gives %s, %v", in, b, err)
		}
	}
	if got := z.Some(3); !got.Set || got.Null || got.Value != 3 {
		t.Errorf("Some = %+v", got)
	}
}

func TestInt64KeepsPrecision(t *testing.T) {
	v := compile[int64](t, z.Int64())
	for in, want := range map[string]int64{"9223372036854775807": math.MaxInt64, "-9223372036854775808": math.MinInt64, "9007199254740993": 9007199254740993, "2.0": 2} {
		if got, err := v.Parse([]byte(in)); err != nil || got != want {
			t.Errorf("%s: %d, %v", in, got, err)
		}
	}
	for _, in := range []string{"9223372036854775808", "-9223372036854775809", "1.5", "9007199254740993.0"} {
		if got, err := v.Parse([]byte(in)); err == nil {
			t.Errorf("%s accepted as %d", in, got)
		}
	}
	if _, err := v.Parse([]byte("9223372036854775808")); issues(t, err)[0].Code != z.TooBig {
		t.Errorf("%v", err)
	}
}

func TestGoTypes(t *testing.T) {
	type embedded struct {
		ID uuid.UUID `json:"id"`
	}
	type all struct {
		embedded
		When  time.Time          `json:"when"`
		Small int8               `json:"small"`
		U     uint64             `json:"u"`
		Raw   json.RawMessage    `json:"raw"`
		M     map[string]float64 `json:"m"`
		Fixed [2]bool            `json:"fixed"`
		Kind  Role               `json:"kind"`
		Skip  func()             `json:"-"`
	}
	v := compile[all](t, z.Object(
		z.Field("id", z.UUID()),
		z.Field("when", z.ISODateTimeOffset()),
		z.Field("small", z.Int().Min(-5).Max(5)),
		z.Field("u", z.Int().Min(0)),
		z.Field("raw", z.Any()),
		z.Field("m", z.Record(z.String(), z.Number())),
		z.Field("fixed", z.Array(z.Bool()).Length(2)),
		z.Field("kind", z.Enum([]Role{"x", "y"})),
	))
	in := []byte(`{"id":"123e4567-e89b-12d3-a456-426614174000","when":"2024-01-02T03:04:05+01:00","small":-5,"u":7,"raw":{"a":[1]},"m":{"k":1.5},"fixed":[true,false],"kind":"y"}`)
	got, err := v.Parse(in)
	if err != nil {
		t.Fatal(err)
	}
	clear(in) // the result must not alias the input or an internal buffer
	v.Parse([]byte(`{"raw":"zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz"}`))
	if string(got.Raw) != `{"a":[1]}` || got.When.Hour() != 3 || got.M["k"] != 1.5 || got.Kind != "y" || !got.Fixed[0] || got.U != 7 {
		t.Errorf("%+v", got)
	}
}

func TestBindingErrors(t *testing.T) {
	type s struct {
		A string `json:"a"`
	}
	type two struct {
		A string `json:"a"`
		B string `json:"b"`
	}
	str := z.Object(z.Field("a", z.String()))
	check := func(name string, err error, want string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want mention of %q", name, err, want)
		}
	}
	bind := func(name string, err error, want string) { t.Helper(); check(name, err, want) }
	_, err := z.Compile[struct{}](str)
	bind("missing field", err, `"a"`)
	_, err = z.Compile[two](str)
	bind("extra field", err, `"b"`)
	_, err = z.Compile[s](z.Object(z.Field("a", z.Int())))
	bind("kind", err, "string")
	_, err = z.Compile[s](z.Object(z.Field("a", z.String().Nullable())))
	bind("nullable", err, "null")
	_, err = z.Compile[int8](z.Int())
	bind("narrow", err, "int8")
	_, err = z.Compile[int8](z.Int().Min(0).Max(200))
	bind("narrow max", err, "int8")
	_, err = z.Compile[uint](z.Int())
	bind("unsigned", err, "uint")
	_, err = z.Compile[float32](z.Number())
	bind("float32", err, "float32")
	_, err = z.Compile[int](z.Number())
	bind("number to int", err, "int")
	_, err = z.Compile[[]byte](z.Array(z.Int32()))
	bind("bytes", err, "[]uint8")
	_, err = z.Compile[[2]int](z.Array(z.Int()))
	bind("array length", err, "[2]int")
	_, err = z.Compile[time.Time](z.String())
	bind("time", err, "time.Time")
	_, err = z.Compile[map[string]string](z.Record(z.String(), z.Int()))
	bind("record value", err, "string")
	_, err = z.Compile[string](str)
	bind("object to string", err, "string")
	_, err = z.Compile[int8](z.Enum([]int{1, 1000}))
	bind("enum value", err, "1000")
	_, err = z.Compile[any](z.Object(z.Field("a", z.String())).Refine(func(two) bool { return true }))
	bind("refinement type", err, `"b"`)
}

func TestDefinitionErrors(t *testing.T) {
	var self z.Schema
	self = z.Lazy(func() z.Schema { return self })
	for name, s := range map[string]z.Schema{
		"min above max":     z.String().Min(3).Max(2),
		"int min above max": z.Int().Min(3).Max(2),
		"array sizes":       z.Array(z.Any()).Min(3).Max(2),
		"negative length":   z.String().Min(-1),
		"bad pattern":       z.String().Regex("("),
		"empty enum":        z.Enum([]string{}),
		"duplicate enum":    z.Enum([]string{"a", "a"}),
		"duplicate field":   z.Object(z.Field("a", z.Any()), z.Field("a", z.Any())),
		"bad name":          z.Object(z.Field("\xff", z.Any())),
		"nil field":         z.Object(z.Field("a", nil)),
		"nil item":          z.Array(nil),
		"unknown pick":      z.Object().Pick("a"),
		"unknown omit":      z.Object().Omit("a"),
		"pick refined":      z.Object(z.Field("a", z.Any())).Refine(func(any) bool { return true }).Pick("a"),
		"path without rule": z.Object().Path("a"),
		"bad default":       z.Object(z.Field("a", z.String().Min(3).Default("x"))),
		"default optional":  z.Object(z.Field("a", z.String().Default("x").Optional())),
		"root optional":     z.String().Optional(),
		"zero step":         z.Number().MultipleOf(0),
		"nan":               z.Number().Min(math.NaN()),
		"endless lazy":      self,
		"nil lazy":          z.Lazy(func() z.Schema { return nil }),
		"fresh lazy":        freshLazy(),
		"int record key":    z.Record(z.Int(), z.Any()),
		"trimmed key":       z.Record(z.String().Trim(), z.Any()),
		"nil schema":        nil,
		"unset schema":      (*z.ObjectSchema)(nil),
		"nil refinement":    z.String().Refine(nil),
	} {
		if _, err := z.Compile[any](s); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	_, err := z.Compile[any](z.Object(z.Field("x", z.Array(z.Object(z.Field("y", z.String().Min(-1)))))))
	if err == nil || !strings.Contains(err.Error(), "x[].y") {
		t.Errorf("error does not locate the schema: %v", err)
	}
}

func freshLazy() z.Schema {
	return z.Object(z.Field("next", z.Lazy(freshLazy)))
}

func TestSchemasAreImmutable(t *testing.T) {
	base := z.String().Min(2)
	a, b := base.Max(3), base.Max(5)
	base.Error("changed")
	if _, err := compile[string](t, a).Parse([]byte(`"abcd"`)); err == nil {
		t.Error("a took b's rule")
	}
	if _, err := compile[string](t, b).Parse([]byte(`"abcd"`)); err != nil {
		t.Error("b took a's rule")
	}
	_, err := compile[string](t, base).Parse([]byte(`"a"`))
	if issues(t, err)[0].Message == "changed" {
		t.Error("Error changed the original")
	}
	o := z.Object(z.Field("a", z.String()))
	o.Extend(z.Field("b", z.String()))
	o.Loose()
	compile[any](t, o)
	if _, err := compile[any](t, o).Parse([]byte(`{"a":"x","b":"y"}`)); err == nil {
		t.Error("Extend or Loose changed the original")
	}
}

func TestExtendReplacesFields(t *testing.T) {
	s := z.Object(z.Field("a", z.String()), z.Field("b", z.String())).Extend(z.Field("a", z.Int()))
	if _, err := compile[any](t, s).Parse([]byte(`{"a":1,"b":"x"}`)); err != nil {
		t.Error(err)
	}
}

func TestValidate(t *testing.T) {
	v := compile[user](t, userSchema)
	if err := v.Validate(user{Name: "Al", Email: "a@b.co", Age: new(20), Role: "admin"}); err != nil {
		t.Error(err)
	}
	err := v.Validate(user{Name: "A", Email: "x", Age: new(20), Role: "root"})
	if is := issues(t, err); len(is) != 3 || is[2].Path[0] != "role" {
		t.Errorf("%v", err)
	}
	list := compile[[]string](t, z.Array(z.String()))
	if err := list.Validate(nil); err != nil {
		t.Errorf("nil slice: %v", err)
	}
	var got *pair
	ref := compile[pair](t, z.Object(z.Field("a", z.String()), z.Field("b", z.String())).Refine(func(p pair) bool { got = &p; return p.A == p.B }, "no"))
	if err := ref.Validate(pair{"x", "y"}); err == nil || got == nil {
		t.Error("refinement skipped")
	}
	if err := compile[float64](t, z.Number()).Validate(math.NaN()); err == nil || errors.Is(err, z.ErrInvalidJSON) {
		t.Errorf("NaN: %v", err)
	}
}

func TestDecodeFailureIsAnIssue(t *testing.T) {
	type in struct {
		IDs []uuid.UUID `json:"ids"`
	}
	v := compile[in](t, z.Object(z.Field("ids", z.Array(z.String()))))
	_, err := v.Parse([]byte(`{"ids":["123e4567-e89b-12d3-a456-426614174000","nope"]}`))
	is := issues(t, err)
	if len(is) != 1 || is[0].Code != z.Custom || len(is[0].Path) != 2 || is[0].Path[1] != 1 {
		t.Errorf("%+v", is)
	}
}

func TestConcurrentUse(t *testing.T) {
	v := compile[user](t, userSchema)
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			for range 300 {
				if u, err := v.Parse([]byte(`{"name":"Al","email":"a@b.co","note":"n"}`)); err != nil || *u.Note != "n" {
					t.Errorf("%+v %v", u, err)
				}
				if _, err := v.Parse([]byte(`{"name":1}`)); len(err.(*z.Error).Issues) != 3 {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
}

// Whatever Parse accepts must be accepted again after encoding.
func FuzzParse(f *testing.F) {
	v, err := z.Compile[user](userSchema)
	if err != nil {
		f.Fatal(err)
	}
	loose, _ := z.Compile[any](z.Object(z.Field("a", z.Number().MultipleOf(0.01)), z.Field("b", z.Array(z.Int()).Optional())).Loose())
	for _, s := range []string{`{"name":"Al","email":"a@b.co","age":20,"note":null}`, `{"a":1e3,"b":[1.0]}`, `[`, `{"a":1e-400}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		if u, err := v.Parse(data); err == nil {
			if u.Age != nil { // a nil pointer encodes as null, which age does not accept
				if err := v.Validate(u); err != nil {
					t.Fatalf("%q: %v", data, err)
				}
			}
		}
		if x, err := loose.Parse(data); err == nil {
			if err := loose.Validate(x); err != nil {
				t.Fatalf("%q: %v", data, err)
			}
		}
	})
}
