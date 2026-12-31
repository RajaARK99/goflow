package z_test

import (
	"encoding/json/jsontext"
	"fmt"
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow/z"
)

type address struct {
	City string `json:"city"`
	Zip  string `json:"zip"`
}

// same requires that two schemas for T give the same JSON Schema, and the same
// value or error for every input.
func same[T any](t *testing.T, name string, got, want z.Schema, inputs ...string) {
	t.Helper()
	a, err := z.ToJSONSchema(got)
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return
	}
	if b, err := z.ToJSONSchema(want); err != nil || string(a) != string(b) {
		t.Errorf("%s: %v\n got %s\nwant %s", name, err, a, b)
	}
	v, w := compile[T](t, got), compile[T](t, want)
	for _, in := range inputs {
		x, errX := v.Parse([]byte(in))
		y, errY := w.Parse([]byte(in))
		if !reflect.DeepEqual(x, y) || !reflect.DeepEqual(errX, errY) {
			t.Errorf("%s: %s\n got %+v, %v\nwant %+v, %v", name, in, x, errX, y, errY)
		}
	}
}

type field[T any] struct {
	A T `json:"a"`
}

func inferred[T any](t *testing.T, want z.Schema, values ...string) {
	t.Helper()
	inputs := []string{`{}`, `{"a":null}`, `{"a":"x"}`, `{"a":1.5}`, `{"b":1}`}
	for _, v := range values {
		inputs = append(inputs, `{"a":`+v+`}`)
	}
	same[field[T]](t, reflect.TypeFor[T]().String(), z.For[field[T]](), z.Object(z.Field("a", want)), inputs...)
}

func TestSC11_TypesOfFields(t *testing.T) {
	limits := func(lo, hi int64) []string {
		return []string{fmt.Sprint(lo), fmt.Sprint(lo - 1), fmt.Sprint(hi), fmt.Sprint(hi + 1)}
	}
	const safe = 1<<53 - 1
	inferred[string](t, z.String(), `""`, `"é"`)
	inferred[Role](t, z.String(), `"admin"`)
	inferred[bool](t, z.Bool(), `true`)
	inferred[float64](t, z.Number(), `1e300`, `1e400`)
	inferred[int](t, z.Int(), limits(-safe, safe)...)
	inferred[int64](t, z.Int(), limits(-safe, safe)...)
	inferred[int32](t, z.Int32(), limits(math.MinInt32, math.MaxInt32)...)
	inferred[time.Time](t, z.ISODateTimeOffset(), `"2026-01-02T03:04:05+05:30"`, `"2026-01-02"`)
	inferred[[]string](t, z.Array(z.String()), `[]`, `["a",1]`)
	inferred[[][]int](t, z.Array(z.Array(z.Int())), `[[1],["x"]]`)
	inferred[map[string]bool](t, z.Record(z.String(), z.Bool()), `{"x":true}`, `{"x":1}`)
	inferred[any](t, z.Any(), `[1]`)
	inferred[jsontext.Value](t, z.Any(), `[1]`)
	inferred[*string](t, z.String().Optional(), `""`)
	inferred[z.Opt[int]](t, z.Int().Optional(), `1`)

	// These have no constructor of their own.
	for _, tt := range []struct {
		schema   z.Schema
		validate func([]byte) error
		lo, hi   int64
	}{
		{z.For[field[int8]](), parser[field[int8]](t), math.MinInt8, math.MaxInt8},
		{z.For[field[int16]](), parser[field[int16]](t), math.MinInt16, math.MaxInt16},
		{z.For[field[uint8]](), parser[field[uint8]](t), 0, math.MaxUint8},
		{z.For[field[uint16]](), parser[field[uint16]](t), 0, math.MaxUint16},
		{z.For[field[uint32]](), parser[field[uint32]](t), 0, math.MaxUint32},
		{z.For[field[uint]](), parser[field[uint]](t), 0, safe},
		{z.For[field[uint64]](), parser[field[uint64]](t), 0, safe},
	} {
		doc, err := z.ToJSONSchema(tt.schema)
		if want := fmt.Sprintf(`"minimum":%d,"maximum":%d`, tt.lo, tt.hi); err != nil || !strings.Contains(string(doc), want) {
			t.Errorf("%s, %v: want %s", doc, err, want)
		}
		for i, in := range limits(tt.lo, tt.hi) {
			if err := tt.validate([]byte(`{"a":` + in + `}`)); (err == nil) != (i%2 == 0) {
				t.Errorf("%d to %d: %s: %v", tt.lo, tt.hi, in, err)
			}
		}
	}
}

func parser[T any](t *testing.T) func([]byte) error {
	v := compile[T](t, z.For[T]())
	return func(b []byte) error { _, err := v.Parse(b); return err }
}

type Base struct {
	Org string `json:"org"`
}

type tenant struct {
	Tenant string `json:"tenant"`
	Name   string `json:"name"` // hidden by the field of account
}

func tenantRules(v *tenant, r *z.Rules) { r.String(&v.Tenant).Min(3, "Tenant is too short") }

type account struct {
	*Base
	tenant
	Name    string        `json:"name"`
	Email   string        `json:"email"`
	Age     *int          `json:"age"`
	Note    z.Opt[string] `json:"note,omitzero"`
	Role    *Role         `json:"role"`
	Level   uint8         `json:"level"`
	Score   float64       `json:"score"`
	Active  *bool         `json:"active"`
	Tags    []string      `json:"tags"`
	Address address       `json:"address"`
	Others  []address     `json:"others"`
	Secret  string        `json:"-"`
	_       string
	Untaged int
}

func TestSC12_ForEqualsObject(t *testing.T) {
	differ := func(a account) bool { return a.Name != a.Email }
	got := z.For(func(a *account, r *z.Rules) {
		tenantRules(&a.tenant, r)
		r.String(&a.Org).Min(1)
		r.String(&a.Name, "Name must be text").Trim().Min(2, "Name is too short").Describe("Full name")
		r.Field(&a.Email, z.Email("Enter a valid email address"))
		r.Int(&a.Age, "Age must be a number").Min(18).Error(func(iss z.Issue) string { return fmt.Sprintf("You must be %v", iss.Minimum) })
		r.String(&a.Note).Max(5).Nullable()
		r.Field(&a.Role, z.Enum([]Role{"admin", "member"}).Default("member"))
		r.Int(&a.Level).Min(1).Max(9)
		r.Number(&a.Score, "Score must be a number").Max(1.5, "Too high")
		r.Bool(&a.Active).Default(true)
		r.Field(&a.Address, z.For(func(a *address, r *z.Rules) { r.String(&a.Zip).Length(5) }))
		r.Field(&a.Others, z.Array(z.For[address]()).Max(1))
	}).Refine(differ, "Name and email are equal").Path("email").Meta(z.Meta{ID: "Account"})

	want := z.Object(
		z.Field("org", z.String().Min(1)),
		z.Field("tenant", z.String().Min(3, "Tenant is too short")),
		z.Field("name", z.String("Name must be text").Trim().Min(2, "Name is too short").Describe("Full name")),
		z.Field("email", z.Email("Enter a valid email address")),
		z.Field("age", z.Int("Age must be a number").Min(18).Error(func(iss z.Issue) string { return fmt.Sprintf("You must be %v", iss.Minimum) }).Optional()),
		z.Field("note", z.String().Max(5).Nullish()),
		z.Field("role", z.Enum([]Role{"admin", "member"}).Default("member")),
		z.Field("level", z.Int().Min(1).Max(9)),
		z.Field("score", z.Number("Score must be a number").Max(1.5, "Too high")),
		z.Field("active", z.Bool().Default(true)),
		z.Field("tags", z.Array(z.String())),
		z.Field("address", z.Object(z.Field("city", z.String()), z.Field("zip", z.String().Length(5)))),
		z.Field("others", z.Array(z.Object(z.Field("city", z.String()), z.Field("zip", z.String()))).Max(1)),
		z.Field("Untaged", z.Int()),
	).Refine(differ, "Name and email are equal").Path("email").Meta(z.Meta{ID: "Account"})

	valid := `{"org":"o","tenant":"abc","name":" Ada ","email":"a@b.co","age":20,"note":null,"level":3,"score":1,
		"tags":["x"],"address":{"city":"c","zip":"12345"},"others":[],"Untaged":1}`
	same[account](t, "account", got, want, valid, `{}`, `[]`,
		`{"org":"","tenant":"a","name":1,"email":"x","age":3,"note":"123456","role":"x","level":10,"score":"1","active":null,"tags":[1],"address":{"zip":"1"},"others":[{},{}],"Untaged":1.5,"zz":1}`,
		`{"age":null,"score":2,"level":0,"note":"x"}`,
		strings.Replace(valid, " Ada ", "a@b.co", 1))
	if v, err := compile[account](t, got).Parse([]byte(valid)); err != nil || v.Name != "Ada" || *v.Role != "member" || !*v.Active || v.Org != "o" {
		t.Errorf("%+v, %v", v, err)
	}

	// The methods of an object work as usual.
	same[address](t, "derived",
		z.For[address]().Omit("zip").Extend(z.Field("zip", z.String().Max(9))).Partial().Strip(),
		z.Object(z.Field("city", z.String()), z.Field("zip", z.String().Max(9))).Partial().Strip(),
		`{}`, `{"zip":"1234567890","x":1}`)
}

type (
	branch struct {
		Name     string   `json:"name"`
		Children []branch `json:"children"`
	}
	list   []list
	hidden struct{ X int }
)

var branchSchema *z.ObjectSchema

func init() {
	branchSchema = z.For(func(n *branch, r *z.Rules) {
		r.String(&n.Name).Min(1)
		r.Field(&n.Children, z.Array(z.Lazy(func() z.Schema { return branchSchema })))
	})
}

func TestForRecursion(t *testing.T) {
	_, err := compile[branch](t, branchSchema).Parse([]byte(`{"name":"a","children":[{"name":"","children":[]}]}`))
	if got := issues(t, err); len(got) != 1 || fmt.Sprint(got[0].Path) != "[children 0 name]" {
		t.Errorf("%v", got)
	}
}

func TestSC13_ForMistakes(t *testing.T) {
	type s struct {
		Name    string  `json:"name"`
		Address address `json:"address"`
	}
	var other string
	fine := func(v *s, r *z.Rules) { r.Field(&v.Address, z.For[address]()) }
	mistake := func(fn func(*s, *z.Rules)) error {
		_, err := z.Compile[s](z.For(fine, fn))
		return err
	}
	for name, tt := range map[string]struct {
		err  error
		want string
	}{
		"another variable": {mistake(func(_ *s, r *z.Rules) { r.String(&other) }), "*string does not point to a JSON field"},
		"nested field":     {mistake(func(v *s, r *z.Rules) { r.String(&v.Address.City) }), "a nested struct needs its own schema"},
		"nil pointer":      {mistake(func(_ *s, r *z.Rules) { r.String((*string)(nil)) }), "does not point"},
		"twice":            {mistake(func(v *s, r *z.Rules) { r.String(&v.Name); r.String(&v.Name) }), `field "name" has rules twice`},
		"split chain":      {mistake(func(v *s, r *z.Rules) { n := r.String(&v.Name); n.Min(2); n.Max(3) }), `field "name": write the rules as one chain`},
		"wrong schema":     {mistake(func(v *s, r *z.Rules) { r.Field(&v.Name, z.Int()) }), "name: the schema accepts whole numbers"},
		"nil schema":       {mistake(func(v *s, r *z.Rules) { r.Field(&v.Name, nil) }), "name: schema is nil"},
		"nil function":     {mistake(nil), "the function is nil"},
		"struct":           {compileError[s](), `field "address": z_test.address is a struct; give the field a schema with r.Field, for example z.For[address]()`},
		"list of structs":  {compileError[field[[]address]](), "is a struct"},
		"list of pointers": {compileError[field[[]*string]](), "may contain null"},
		"own form":         {compileError[field[big.Int]](), "JSON form of its own"},
		"float32":          {compileError[field[float32]](), "no schema follows from float32"},
		"bytes":            {compileError[field[[]byte]](), "no schema follows from []uint8"},
		"map key":          {compileError[field[map[int]string]](), "no schema follows from map[int]string"},
		"contains itself":  {compileError[field[list]](), "contains itself"},
		"no struct":        {compileError[string](), "not a struct"},
		"time":             {compileError[time.Time](), "JSON form of its own"},
		"string option": {compileError[struct {
			A int `json:"a,string"`
		}](), "not supported"},
		"embedded pointer": {compileError[struct{ *hidden }](), "unexported"},
	} {
		if tt.err == nil || !strings.Contains(tt.err.Error(), tt.want) {
			t.Errorf("%s: error %v, want mention of %q", name, tt.err, tt.want)
		}
	}

	// A chain may continue in another statement.
	v := compile[s](t, z.For(fine, func(v *s, r *z.Rules) {
		name := r.String(&v.Name).Min(2)
		name.Max(3)
	}))
	for _, bad := range []string{"a", "abcd"} {
		if v.Validate(s{Name: bad}) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func compileError[T any]() error {
	_, err := z.Compile[T](z.For[T]())
	return err
}

func TestOutputNull(t *testing.T) {
	type omit[T any] struct {
		A T `json:"a,omitzero"`
	}
	const want = "add omitzero"
	output := func(name string, err error, fails bool) {
		t.Helper()
		if fails != (err != nil) || fails && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	str := z.Object(z.Field("a", z.String().Optional()))
	_, err := z.Compile[field[*string]](str, z.ForOutput())
	output("pointer", err, true)
	_, err = z.Compile[field[z.Opt[string]]](str, z.ForOutput())
	output("Opt", err, true)
	_, err = z.Compile[field[*time.Time]](z.For[field[*time.Time]](), z.ForOutput())
	output("time", err, true)
	_, err = z.Compile[field[*string]](str)
	output("input", err, false)
	_, err = z.Compile[omit[*string]](str, z.ForOutput())
	output("omitzero", err, false)
	_, err = z.Compile[field[string]](str, z.ForOutput())
	output("no pointer", err, false)
	_, err = z.Compile[field[*string]](z.For(func(v *field[*string], r *z.Rules) { r.String(&v.A).Nullable() }), z.ForOutput())
	output("nullable", err, false)
	_, err = z.Compile[field[*string]](z.Object(z.Field("a", z.String())), z.ForOutput())
	output("required", err, false)
	_, err = z.Compile[field[*string]](z.Object(z.Field("a", z.Lazy(func() z.Schema { return z.String().Nullable() }).Optional())), z.ForOutput())
	output("nullable behind Lazy", err, false)
}

func ExampleFor() {
	type Signup struct {
		Name string `json:"name"`
		City string `json:"city"`
		Age  *int   `json:"age"`
	}
	signups, err := z.Compile[Signup](z.For(func(s *Signup, r *z.Rules) {
		r.String(&s.Name).Min(2, "Name is too short")
		r.Int(&s.Age).Min(18, "You must be 18 or older")
	}))
	if err != nil {
		panic(err)
	}
	_, err = signups.Parse([]byte(`{"name":"A","age":12}`))
	fmt.Println(err)
	// Output:
	// at name: Name is too short; at city: Invalid input: expected string, received undefined; at age: You must be 18 or older
}
