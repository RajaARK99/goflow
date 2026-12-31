package z

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"iter"
	"math"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// The direct functions must agree with a walk about everything. These tests
// compare a validator with a copy that always walks.

func (v *Validator[T]) walking() *Validator[T] {
	return &Validator[T]{root: v.root, sources: v.sources}
}

type level string

type shared struct {
	Tenant string `json:"tenant"`
}

type part struct {
	SKU   string  `json:"sku"`
	Count int32   `json:"count"`
	Price float64 `json:"price"`
}

type shape interface{ area() float64 }

type circle struct {
	Kind string  `json:"kind"`
	R    float64 `json:"r"`
}

type square struct {
	Kind string   `json:"kind"`
	Side float64  `json:"side"`
	Tags []string `json:"tags"`
}

func (c circle) area() float64 { return c.R }
func (s square) area() float64 { return s.Side }

// loud has a JSON form that only counts where its address is known.
type loud struct{ s string }

func (l *loud) MarshalText() ([]byte, error) { return []byte(strings.ToUpper(l.s)), nil }
func (l *loud) UnmarshalText(b []byte) error { l.s = string(b); return nil }

type everything struct {
	shared2
	shared
	Name     string            `json:"name"`
	Code     string            `json:"code"`
	Mail     string            `json:"mail,omitzero"`
	Link     string            `json:"link,omitempty"`
	Level    level             `json:"level"`
	Age      *int              `json:"age,omitzero"`
	Small    int8              `json:"small"`
	Big      uint64            `json:"big"`
	Ratio    float64           `json:"ratio"`
	Zero     float64           `json:"zero,omitempty"`
	On       bool              `json:"on"`
	At       time.Time         `json:"at"`
	Day      *time.Time        `json:"day"`
	Note     Opt[string]       `json:"note,omitzero"`
	When     Opt[time.Time]    `json:"when,omitzero"`
	Deep     **string          `json:"deep"`
	Parts    []part            `json:"parts"`
	Refs     []*part           `json:"refs"`
	Matrix   [][]float64       `json:"matrix"`
	Pair     [2]int            `json:"pair"`
	Labels   map[string]string `json:"labels"`
	Address  netip.Addr        `json:"address"`
	Loud     *loud             `json:"loud"`
	Louds    []loud            `json:"louds"`
	Any      any               `json:"any"`
	Shape    shape             `json:"shape"`
	Wait     Opt[int]          `json:"wait,omitzero"`
	Children []everything      `json:"children,omitzero"`
	Hidden   string            `json:"-"`
	Even     int               `json:"even"`
	Rank     level             `json:"rank"`
	Tags     []string          `json:"tags"`
	Window   window            `json:"window"`
}

type shared2 struct {
	Region string `json:"region"`
}

type window struct {
	From int `json:"from"`
	To   int `json:"to"`
}

var everythingSchema *ObjectSchema

func init() {
	partSchema := Object(Field("price", Number().Min(0).Lt(1000)), Field("sku", String().Min(2).Max(9)), Field("count", Int32().Gt(0).MultipleOf(2)))
	everythingSchema = Object(
		Field("region", String().Default("eu")), Field("tenant", String().StartsWith("t")),
		Field("name", String().Trim().Min(1).Max(20)), Field("code", String().Regex("^[a-zA-ZéÉ<]*$").ToUpperCase()),
		Field("mail", Email().Optional()), Field("link", URL().Optional()),
		Field("level", Enum([]level{"low", "high", "<&>", "é"}).Default("low")),
		Field("age", Int().Min(18).Optional()), Field("small", Int().Min(-128).Max(127)), Field("big", Int64().Nonnegative()),
		Field("ratio", Number().MultipleOf(0.1)), Field("zero", Number().Default(0)), Field("on", Bool()),
		Field("at", ISODateTimeOffset()), Field("day", ISODateTime().Nullable()),
		Field("note", String().Max(10).Nullish()), Field("when", ISODateTimeOffset().Optional()), Field("deep", String().Nullable()),
		Field("parts", Array(partSchema).Max(3)), Field("refs", Array(partSchema.Strip().Nullable())),
		Field("matrix", Array(Array(Number()).Length(2)).Default([][]float64{{1, 2}})), Field("pair", Tuple([]Schema{Int(), Int().Min(1)})),
		Field("labels", Record(String().Min(1), String())), Field("address", String().Min(2)), Field("loud", String()), Field("louds", Array(String())),
		Field("any", Any()),
		Field("shape", DiscriminatedUnion[shape]("kind", []VariantDef{
			Variant[circle](Object(Field("kind", Literal("circle")), Field("r", Number()))),
			Variant[square](Object(Field("kind", Literal("square")), Field("side", Number()), Field("tags", Array(String())))),
		})),
		Field("wait", Int().Nullish()),
		Field("children", Array(Lazy(func() Schema { return everythingSchema })).Max(2).Optional()),
		Field("even", Int().Refine(func(v int64) bool { return v%2 == 0 })),
		Field("rank", String().Default("x")),
		Field("tags", Array(String().Nonempty()).Refine(func(tags []string) bool { slices.Sort(tags); return len(slices.Compact(tags)) == len(tags) })),
		Field("window", Object(Field("from", Int()), Field("to", Int())).Refine(func(w window) bool { return w.From <= w.To })),
	).Refine(func(e everything) bool { return e.Name != "no" })
}

const everythingJSON = `{"tenant":"t1","name":" Ada ","code":"é<x","mail":"a@b.co","link":"https://x.y/?a=1&b=2","age":20,"small":-5,"big":9007199254740991,
	"ratio":0.3,"on":true,"at":"2027-01-02T03:04:05.123+02:00","day":"2027-01-02T03:04:05Z","note":null,"when":"2027-01-02T03:04:05Z","deep":"d",
	"parts":[{"sku":"ab","count":2,"price":1.5},{"count":4,"price":0,"sku":"\u0061<é"}],"refs":[null,{"sku":"ab","count":2,"price":1e2,"extra":[1]}],
	"matrix":[[1,-0.0],[1e-9,1e21]],"pair":[1,2],"labels":{"b":"1","a":"2"},"address":"10.0.0.1","loud":"x","louds":["y"],"any":{"z":[1,null]},
	"shape":{"kind":"square","side":1,"tags":["a"]},"wait":5,"even":4,"tags":["b","a"],"window":{"from":1,"to":2}}`

func everythingValidator(t testing.TB) *Validator[everything] {
	t.Helper()
	v, err := Compile[everything](everythingSchema)
	if err != nil {
		t.Fatal(err)
	}
	if v.direct == nil {
		t.Fatal("the values are walked")
	}
	return v
}

// equalValues is reflect.DeepEqual, which also tells -0 from 0 and nil from
// empty, but accepts equal pointers at different addresses.
func equalValues(a, b reflect.Value) bool {
	if a.IsValid() != b.IsValid() {
		return false
	}
	if !a.IsValid() {
		return true
	}
	if a.Type() != b.Type() {
		return false
	}
	switch a.Kind() {
	case reflect.Float64:
		return math.Float64bits(a.Float()) == math.Float64bits(b.Float())
	case reflect.Pointer, reflect.Interface:
		return a.IsNil() == b.IsNil() && (a.IsNil() || equalValues(a.Elem(), b.Elem()))
	case reflect.Slice:
		if a.IsNil() != b.IsNil() {
			return false
		}
		fallthrough
	case reflect.Array:
		if a.Len() != b.Len() {
			return false
		}
		for i := range a.Len() {
			if !equalValues(a.Index(i), b.Index(i)) {
				return false
			}
		}
		return true
	case reflect.Map:
		if a.IsNil() != b.IsNil() || a.Len() != b.Len() {
			return false
		}
		for _, k := range a.MapKeys() {
			if !equalValues(a.MapIndex(k), b.MapIndex(k)) {
				return false
			}
		}
		return true
	case reflect.Struct:
		for i := range a.NumField() {
			if !equalValues(a.Field(i), b.Field(i)) {
				return false
			}
		}
		return true
	case reflect.String:
		return a.String() == b.String()
	case reflect.Bool:
		return a.Bool() == b.Bool()
	}
	if a.CanInt() {
		return a.Int() == b.Int()
	}
	return a.CanUint() && a.Uint() == b.Uint()
}

func describe(err error) string {
	if err == nil {
		return "valid"
	}
	if e, ok := err.(*Error); ok {
		return fmt.Sprintf("%+v", e.Issues)
	}
	return err.Error()
}

func compareRead[T any](t testing.TB, v *Validator[T], data []byte, opts ...ParseOption) (direct bool) {
	t.Helper()
	got, gotErr := v.Parse(data, opts...)
	want, wantErr := v.walking().Parse(data, opts...)
	if describe(gotErr) != describe(wantErr) || !equalValues(reflect.ValueOf(got), reflect.ValueOf(want)) {
		t.Fatalf("%q:\n got %+v, %v\nwant %+v, %v", data, got, describe(gotErr), want, describe(wantErr))
	}
	if gotErr == nil {
		compareWrite(t, v, got)
	}
	w := newWalker(v.sources, opts)
	defer w.release()
	_, direct = v.readDirect(w, data)
	if wantErr != nil && direct {
		t.Fatalf("%q: invalid data was read directly", data)
	}
	return direct
}

func compareWrite[T any](t testing.TB, v *Validator[T], value T) (direct bool) {
	t.Helper()
	var got, want bytes.Buffer
	got.WriteString("x")
	want.WriteString("x")
	gotErr, wantErr := v.Encode(&got, value), v.walking().Encode(&want, value)
	if describe(gotErr) != describe(wantErr) || got.String() != want.String() {
		t.Fatalf("%+v:\n got %s, %v\nwant %s, %v", value, got.String(), describe(gotErr), want.String(), describe(wantErr))
	}
	return v.writeDirect(new(bytes.Buffer), value, nil)
}

func TestDirectAgreesWithWalk(t *testing.T) {
	v := everythingValidator(t)
	if !compareRead(t, v, []byte(everythingJSON)) {
		t.Error("the valid example was walked")
	}
	e, err := v.Parse([]byte(everythingJSON))
	if err != nil {
		t.Fatal(err)
	}
	if !compareWrite(t, v, e) {
		t.Errorf("the valid example was walked for output: %v", v.Encode(new(bytes.Buffer), e))
	}

	// Every part of the example is replaced by every other kind of value.
	parts := strings.SplitAfter(everythingJSON, ",")
	for i := range parts {
		compareRead(t, v, []byte(strings.Join(slices.Delete(slices.Clone(parts), i, i+1), "")))
		compareRead(t, v, []byte(strings.Join(slices.Insert(slices.Clone(parts), i, parts[i]), "")))
		name, _, ok := strings.Cut(parts[i], ":")
		if !ok {
			continue
		}
		for _, value := range []string{`null`, `true`, `false`, `0`, `-0`, `1`, `1.0`, `-1`, `2.5`, `1e2`, `1e400`, `9223372036854775807`, `9223372036854775808`, `127`, `128`, `""`, `" "`, `"x"`, `"\u0078"`,
			`"no"`, `"\ud800"`, `"low"`, `"é"`, `"2027-01-02T03:04:05Z"`, `"2027-02-30T03:04:05Z"`, `"2027-01-02T24:04:05Z"`, `"2027-01-02T03:04:05,5Z"`, `"2027-01-02T03:04:05+24:00"`, `"2027-01-02T03:04:60Z"`, `[]`, `[1,2]`, `["x"]`, `{}`, `{"kind":"circle","r":-0}`, `{"a":1,"a":2}`, `[1,]`, `x`, ``} {
			changed := slices.Clone(parts)
			changed[i] = name + ":" + value + ","
			compareRead(t, v, []byte(strings.Join(changed, "")))
			compareRead(t, v, []byte(strings.Join(changed, "")+" x"))
		}
	}
	nested := everythingJSON
	for range 5 {
		nested = nested[:strings.LastIndex(nested, "}")] + `,"children":[` + nested + `]}`
	}
	compareRead(t, v, []byte(nested))
	nested = `{"children":[`
	compareRead(t, v, []byte(strings.Repeat(nested, 200)))
}

func TestDirectWriteAgreesWithWalk(t *testing.T) {
	v := everythingValidator(t)
	valid, err := v.Parse([]byte(everythingJSON))
	if err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(e *everything){
		func(e *everything) { *e = everything{} },
		func(e *everything) {
			e.Parts, e.Refs, e.Matrix, e.Labels, e.Louds, e.Tags = nil, nil, nil, nil, nil, nil
		},
		func(e *everything) { e.At = time.Time{} },
		func(e *everything) { e.At = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC) },
		func(e *everything) { e.At = e.At.In(time.FixedZone("", 3601)) },
		func(e *everything) { e.At = e.At.In(time.FixedZone("", -26*3600)) },
		func(e *everything) { d := e.At; e.Day = &d },
		func(e *everything) { e.Zero = math.Copysign(0, -1) },
		func(e *everything) { e.Zero = math.NaN() },
		func(e *everything) { e.Zero = math.Inf(1) },
		func(e *everything) { e.Zero = math.SmallestNonzeroFloat64 },
		func(e *everything) { e.Zero = 1e-7 },
		func(e *everything) { e.Zero = math.MaxFloat64 },
		func(e *everything) { e.Big = math.MaxUint64 },
		func(e *everything) { e.Name = "\xff" },
		func(e *everything) { e.Name = "\u2028<\x00\x7f" },
		func(e *everything) { e.Name = strings.Repeat("a", 21) },
		func(e *everything) { e.Name = "no" },
		func(e *everything) { e.Level = "none" },
		func(e *everything) { e.Level = "<&>" },
		func(e *everything) { e.Any = make(chan int) },
		func(e *everything) { e.Any = math.NaN() },
		func(e *everything) { e.Shape = nil },
		func(e *everything) { e.Shape = circle{Kind: "square"} },
		func(e *everything) { e.Shape = &circle{Kind: "circle"} },
		func(e *everything) { e.Note, e.Wait = Opt[string]{Set: true}, Opt[int]{Null: true} },
		func(e *everything) { e.When = Opt[time.Time]{Set: true, Null: true} },
		func(e *everything) { s := new(string); s = nil; e.Deep = &s },
		func(e *everything) { e.Children = []everything{*e, *e} },
		func(e *everything) { e.Children = []everything{*e, {}, *e} },
		func(e *everything) { e.Children = []everything{} },
		func(e *everything) { e.Hidden, e.Even = "x", 3 },
		func(e *everything) { e.Tags = []string{"b", "a", "b"} },
		func(e *everything) { e.Window = window{2, 1} },
		func(e *everything) { e.Address = netip.Addr{} },
	} {
		e := valid
		change(&e)
		compareWrite(t, v, e)
	}
}

// A schema for each kind as the root, and types that need the walk.
func TestDirectRoots(t *testing.T) {
	data := []string{`null`, `true`, `1`, `1.5`, `""`, `"ab"`, `"\n"`, `[]`, `[1]`, `["a",null]`, `[[1],[2,3]]`, `{}`, `{"a":1}`, `{"a":"x","b":2}`, `[{"a":1}]`, ` 1 `, `1 1`, ``}
	run := func(name string, compare func(data []byte)) {
		t.Run(name, func(t *testing.T) {
			for _, d := range data {
				compare([]byte(d))
			}
		})
	}
	root[string](t, run, "string", String().Max(1))
	root[*string](t, run, "pointer", String().Nullable())
	root[Opt[string]](t, run, "opt", String().Nullable())
	root[int](t, run, "int", Int())
	root[uint8](t, run, "uint8", Int().Min(0).Max(255))
	root[float64](t, run, "float", Number())
	root[bool](t, run, "bool", Bool().Refine(func(b bool) bool { return b }))
	root[int](t, run, "enum of numbers", Enum([]int{1, 2}))
	root[float64](t, run, "enum of floats", Enum([]float64{1.5, 1}))
	root[any](t, run, "any", Any())
	root[any](t, run, "text into any", String())
	root[[]*int](t, run, "slice", Array(Int().Nullable()).Nonempty())
	root[[]string](t, run, "nullable slice", Array(String()).Nullable())
	root[[1]int](t, run, "array", Array(Int()).Length(1))
	root[map[string]any](t, run, "object into map", Object(Field("a", Any())).Loose())
	root[map[string]int](t, run, "record", Record(String(), Int()))
	root[*struct {
		A int `json:"a"`
	}](t, run, "loose object", Object(Field("a", Int())).Loose())
	root[*[]int](t, run, "rule that changes its argument", Array(Int()).Refine(func(list []int) bool { clear(list); return true }).Nullable())
	root[struct{ A *int }](t, run, "names from fields", Object(Field("A", Int().Optional())).Strip())
}

func root[T any](t *testing.T, run func(string, func([]byte)), name string, s Schema) {
	v, err := Compile[T](s)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	run(name, func(data []byte) { compareRead(t, v, data) })
}

type texts map[int][]string

func (s texts) Text(i int) []string { return s[i] }
func (s texts) ExtraKeys() iter.Seq2[string, []string] {
	return func(yield func(string, []string) bool) { yield("query", s[-1]) }
}

func TestDirectText(t *testing.T) {
	type input struct {
		ID    int64     `json:"id"`
		Tags  []string  `json:"tags"`
		Limit *int      `json:"limit"`
		Level level     `json:"level"`
		Name  string    `json:"name"`
		At    time.Time `json:"at"`
		Text  string    `json:"text"`
	}
	fields := []TextField{{Field: "id", In: "path", Key: "id"}, {Field: "tags", In: "query", Key: "tag", Multiple: true}, {Field: "limit", In: "query", Key: "limit"},
		{Field: "level", In: "query", Key: "level"}, {Field: "at", In: "query", Key: "at"}, {Field: "text", In: "header", Key: "X"}}
	for _, strip := range []bool{false, true} {
		s := Object(Field("id", Int64().Min(1)), Field("tags", Array(String()).Max(2).Default([]string{"x"})), Field("limit", Int().Optional()),
			Field("level", String().Default("low")), Field("name", String()), Field("at", ISODateTimeOffset().Default("2027-01-01T00:00:00Z")), Field("text", String().Default("")))
		if strip {
			s = s.Strip()
		}
		v, err := Compile[input](s, WithTextFields("body", fields...))
		if err != nil {
			t.Fatal(err)
		}
		for _, src := range []texts{{}, {0: {"5"}}, {0: {"0"}}, {0: {"x"}}, {0: {"5", "6"}}, {0: {"5"}, 1: {"a", "b"}, 2: {"3"}, 3: {"high"}, 4: {"2027-01-02T03:04:05Z"}, 5: {"a\"\n"}},
			{0: {"5"}, 1: {"a", "b", "c"}}, {0: {"5"}, 5: {"\xff"}}, {0: {"5"}, -1: {"unknown"}}} {
			for _, data := range []string{`{"name":"n"}`, `{}`, `{"name":"n","id":7}`, `{"name":"n","id":7,"id":8}`, `{"name":"n","zz":7,"zz":8}`, `{"name":"n","zz":7}`, `[]`} {
				compareRead(t, v, []byte(data), WithText(src))
				compareRead(t, v, []byte(data))
			}
		}
		if !compareRead(t, v, []byte(`{"name":"n"}`), WithText(texts{0: {"5"}, 1: {"a"}, 2: {"3"}})) {
			t.Error("valid text was walked")
		}
	}
}

func FuzzDirectRead(f *testing.F) {
	v := everythingValidator(f)
	f.Add([]byte(everythingJSON))
	f.Add([]byte(strings.ReplaceAll(everythingJSON, "\n", "")))
	f.Fuzz(func(t *testing.T, data []byte) { compareRead(t, v, data) })
}

// FuzzDirectField puts any JSON into every field, which finds more than
// changing the whole text.
func FuzzDirectField(f *testing.F) {
	v := everythingValidator(f)
	var fields map[string]any
	if err := json.Unmarshal([]byte(everythingJSON), &fields); err != nil {
		f.Fatal(err)
	}
	names := make([]string, 0, len(v.root.fields))
	for _, field := range v.root.fields {
		names = append(names, field.name)
	}
	for i := range names {
		for _, s := range []string{`1`, `-0`, `1.5`, `"a"`, `"2027-01-02T03:04:05Z"`, `null`, `[1]`, `{"a":1}`} {
			f.Add(uint8(i), s)
		}
	}
	f.Fuzz(func(t *testing.T, i uint8, value string) {
		name := names[int(i)%len(names)]
		var b strings.Builder
		b.WriteByte('{')
		for _, field := range v.root.fields {
			if old, ok := fields[field.name]; ok && field.name != name {
				data, err := json.Marshal(old, json.Deterministic(true))
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&b, "%q:%s,", field.name, data)
			}
		}
		fmt.Fprintf(&b, "%q:%s}", name, value)
		compareRead(t, v, []byte(b.String()))
	})
}

func FuzzDirectWrite(f *testing.F) {
	v := everythingValidator(f)
	valid, err := v.Parse([]byte(everythingJSON))
	if err != nil {
		f.Fatal(err)
	}
	f.Add("a", int64(1), 1.5, int64(0), 0)
	f.Add("\u2028<é", int64(-1), 1e21, int64(1<<60), 3600)
	f.Fuzz(func(t *testing.T, s string, i int64, x float64, nanos int64, zone int) {
		e := valid
		at := time.Unix(0, nanos).In(time.FixedZone("", zone%(100*3600)))
		e.Name, e.Rank, e.Note, e.Tags = s, level(s), Some(s), []string{s}
		e.Even, e.Big, e.Small, e.Wait = int(i), uint64(i), int8(i), Some(int(i))
		e.Zero, e.Matrix = x, [][]float64{{x, -x}}
		e.At, e.When = at, Some(at)
		compareWrite(t, v, e)
		only := valid // a problem in one field must not hide those of others
		only.Rank = level(s)
		compareWrite(t, v, only)
		only.At, only.Zero = at, x
		compareWrite(t, v, only)
	})
}
