package z_test

import (
	"bytes"
	"encoding/json"
	"iter"
	"slices"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow/z"
)

type textMap struct {
	fields []z.TextField
	values map[string][]string
	extra  []string
}

func (m textMap) Text(i int) []string { return m.values[m.fields[i].Key] }
func (m textMap) ExtraKeys() iter.Seq2[string, []string] {
	return func(yield func(string, []string) bool) { yield("query", m.extra) }
}

type search struct {
	ID     int64    `json:"id"`
	Limit  int      `json:"limit"`
	Ratio  *float64 `json:"ratio"`
	Strict bool     `json:"strict"`
	Tags   []string `json:"tags"`
	Sort   string   `json:"sort"`
	Trace  string   `json:"trace"`
	Name   string   `json:"name"`
}

var searchSchema = z.Object(
	z.Field("id", z.Int().Min(1)),
	z.Field("limit", z.Int().Max(100).Default(10)),
	z.Field("ratio", z.Number().Optional()),
	z.Field("strict", z.Bool().Default(false)),
	z.Field("tags", z.Array(z.String().Trim().Min(2)).Max(3).Optional()),
	z.Field("sort", z.Enum([]string{"up", "down"}).Default("up")),
	z.Field("trace", z.String().Optional()),
	z.Field("name", z.String().Min(1)),
)

var searchFields = []z.TextField{
	{Field: "id", In: "path", Key: "id", Required: true},
	{Field: "limit", In: "query", Key: "limit"},
	{Field: "ratio", In: "query", Key: "ratio"},
	{Field: "strict", In: "query", Key: "strict"},
	{Field: "tags", In: "query", Key: "tag", Multiple: true},
	{Field: "sort", In: "query", Key: "sort"},
	{Field: "trace", In: "header", Key: "X-Trace"},
}

func parseText(t *testing.T, s z.Schema, body string, values map[string][]string, extra ...string) (search, error) {
	t.Helper()
	v, err := z.Compile[search](s, z.WithTextFields("body", searchFields...))
	if err != nil {
		t.Fatal(err)
	}
	return v.Parse([]byte(body), z.WithText(textMap{searchFields, values, extra}))
}

func TestTextFields(t *testing.T) {
	got, err := parseText(t, searchSchema, `{"name":"n"}`, map[string][]string{
		"id": {"7"}, "limit": {"5"}, "ratio": {"1.5e1"}, "strict": {"true"}, "tag": {" ab ", "c\"d"}, "sort": {"down"}, "X-Trace": {"t"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 7 || got.Limit != 5 || *got.Ratio != 15 || !got.Strict || !slices.Equal(got.Tags, []string{"ab", `c"d`}) || got.Sort != "down" || got.Trace != "t" || got.Name != "n" {
		t.Errorf("got %+v", got)
	}
	got, err = parseText(t, searchSchema, `{"name":"n"}`, map[string][]string{"id": {"7"}})
	if err != nil || got.Limit != 10 || got.Sort != "up" || got.Tags != nil {
		t.Errorf("defaults: %+v, %v", got, err)
	}
}

func TestTextFieldIssues(t *testing.T) {
	_, err := parseText(t, searchSchema, `{"name":"","id":9,"zz":1}`, map[string][]string{
		"id": {"x"}, "limit": {"1", "2"}, "ratio": {""}, "strict": {"TRUE"}, "tag": {"ab", "c"}, "sort": {"left"},
	}, "utm")
	var got []string
	for _, i := range issues(t, err) {
		p, _ := json.Marshal(i.Path)
		got = append(got, i.In+" "+string(p)+" "+string(i.Code)+": "+i.Message)
	}
	want := []string{
		`path ["id"] invalid_type: Invalid input: expected number, received string`,
		`query ["limit"] invalid_type: Invalid input: expected number, received array`,
		`query ["ratio"] invalid_type: Invalid input: expected number, received string`,
		`query ["strict"] invalid_type: Invalid input: expected boolean, received string`,
		`query ["tag",1] too_small: Too small: expected string to have >=2 characters`,
		`query ["sort"] invalid_value: Invalid option: expected one of "up"|"down"`,
		`body ["name"] too_small: Too small: expected string to have >=1 characters`,
		`body [] unrecognized_keys: Unrecognized keys: "id", "zz"`,
		`query [] unrecognized_keys: Unrecognized key: "utm"`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	b, _ := json.Marshal(issues(t, err)[0])
	if !strings.Contains(string(b), `"in":"path"`) {
		t.Errorf("JSON has no source: %s", b)
	}
}

func TestTextCannotBeOverriddenByBody(t *testing.T) {
	for _, s := range []*z.ObjectSchema{searchSchema.Loose(), searchSchema.Strip()} {
		got, err := parseText(t, s, `{"id":999,"name":"n","trace":"forged"}`, map[string][]string{"id": {"7"}}, "utm")
		if err != nil || got.ID != 7 || got.Trace != "" {
			t.Errorf("got %+v, %v", got, err)
		}
	}
}

func TestTextNumberSyntax(t *testing.T) {
	for in, ok := range map[string]bool{"0": true, "-5": true, "1.0": true, "01": false, "+1": false, " 1": false, "1 ": false, "0x1": false, "1_0": false, "NaN": false, "": false, "null": false, `"1"`: false, "[1]": false} {
		_, err := parseText(t, searchSchema, `{"name":"n"}`, map[string][]string{"id": {"7"}, "limit": {in}})
		if (err == nil) != ok {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestTextRefinementPath(t *testing.T) {
	s := searchSchema.Refine(func(search) bool { return false }, "R").Path("tags", 0).
		Refine(func(search) bool { return false }, "S").Path("name")
	_, err := parseText(t, s, `{"name":"n"}`, map[string][]string{"id": {"7"}})
	is := issues(t, err)
	if len(is) != 2 || is[0].In != "query" || is[0].Path[0] != "tag" || is[1].In != "body" || is[1].Path[0] != "name" {
		t.Errorf("%+v", is)
	}
}

func TestTextFieldDefinitionErrors(t *testing.T) {
	type in struct {
		A any `json:"a"`
	}
	bad := func(name string, f z.TextField, a z.Schema, want string) {
		_, err := z.Compile[in](z.Object(z.Field("a", a)), z.WithTextFields("body", f))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad("unknown field", z.TextField{Field: "b"}, z.Any(), `"b"`)
	bad("object", z.TextField{Field: "a"}, z.Object(), "text")
	bad("array", z.TextField{Field: "a"}, z.Array(z.String()), "one value")
	bad("array of arrays", z.TextField{Field: "a", Multiple: true}, z.Array(z.Array(z.String())), "text")
	bad("optional", z.TextField{Field: "a", Required: true}, z.String().Optional(), "optional")
	bad("default", z.TextField{Field: "a", Required: true}, z.String().Default(""), "optional")
	if _, err := z.Compile[any](z.Array(z.Any()), z.WithTextFields("body", z.TextField{Field: "a"})); err == nil {
		t.Error("text fields without an object")
	}
}

func TestEncode(t *testing.T) {
	v := compile[pair](t, z.Object(z.Field("a", z.String().Min(2)), z.Field("b", z.String())))
	buf := bytes.NewBufferString("prefix ")
	if err := v.Encode(buf, pair{"xx", "<"}); err != nil || buf.String() != `prefix {"a":"xx","b":"\u003c"}` {
		t.Errorf("%q, %v", buf, err)
	}
	buf.Reset()
	buf.WriteString("keep")
	err := v.Encode(buf, pair{"x", ""})
	if len(issues(t, err)) != 1 || buf.String() != "keep" {
		t.Errorf("%q, %v", buf, err)
	}
}

func TestForOutput(t *testing.T) {
	type out struct {
		A string  `json:"a,omitempty"`
		B *string `json:"b,omitzero"`
	}
	s := z.Object(z.Field("a", z.String()), z.Field("b", z.String().Optional()))
	if _, err := z.Compile[out](s); err != nil {
		t.Errorf("input: %v", err)
	}
	if _, err := z.Compile[out](s, z.ForOutput()); err == nil || !strings.Contains(err.Error(), "omitempty") || strings.Contains(err.Error(), "omitzero") {
		t.Errorf("output: %v", err)
	}
}

func TestObjectFields(t *testing.T) {
	if got := userSchema.Pick("role", "name").Fields(); !slices.Equal(got, []string{"name", "role"}) {
		t.Errorf("%q", got)
	}
}

// Text that is accepted must decode, and must be accepted again as JSON.
func FuzzText(f *testing.F) {
	v, err := z.Compile[search](searchSchema, z.WithTextFields("body", searchFields...))
	if err != nil {
		f.Fatal(err)
	}
	plain, err := z.Compile[search](searchSchema.Partial().Extend(z.Field("ratio", z.Number().Nullable()), z.Field("trace", z.String())))
	if err != nil {
		f.Fatal(err)
	}
	f.Add("7", "5", "1.5", "true", "ab", "up", "t")
	f.Add("-0", "1e2", "1e999", "false", "\xff", "down", "\"\\u0000")
	f.Fuzz(func(t *testing.T, id, limit, ratio, strict, tag, sort, trace string) {
		got, err := v.Parse([]byte(`{"name":"n"}`), z.WithText(textMap{fields: searchFields, values: map[string][]string{
			"id": {id}, "limit": {limit}, "ratio": {ratio}, "strict": {strict}, "tag": {tag, tag}, "sort": {sort}, "X-Trace": {trace},
		}}))
		if err != nil {
			for _, i := range err.(*z.Error).Issues {
				if i.Code == z.Custom {
					t.Fatalf("accepted text did not decode: %v", err)
				}
			}
			return
		}
		if got.Trace != trace || plain.Validate(got) != nil {
			t.Fatalf("%+v: %v", got, plain.Validate(got))
		}
	})
}
