package z_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow/z"
)

type (
	payment interface{ isPayment() }
	card    struct {
		Type   string `json:"type"`
		Number string `json:"number"`
	}
	bank struct {
		Type  string    `json:"type"`
		Parts []payment `json:"parts"`
	}
	order struct {
		ID    int                `json:"id"`
		Pay   payment            `json:"pay"`
		More  []payment          `json:"more"`
		By    map[string]payment `json:"by"`
		Maybe z.Opt[payment]     `json:"maybe,omitzero"`
		Any   any                `json:"any"`
	}
)

func (card) isPayment()  {}
func (*bank) isPayment() {}

var paymentSchema *z.UnionSchema

func init() {
	paymentSchema = z.DiscriminatedUnion[payment]("type", []z.VariantDef{
		z.Variant[card](z.For(func(c *card, r *z.Rules) {
			r.Field(&c.Type, z.Literal("card"))
			r.String(&c.Number).Trim().Min(2, "Number is too short")
		}).Meta(z.Meta{ID: "Card"})),
		z.Variant[*bank](z.For(func(b *bank, r *z.Rules) {
			r.Field(&b.Type, z.Enum([]string{"bank", "iban"}))
			r.Field(&b.Parts, z.Array(z.Lazy(func() z.Schema { return paymentSchema })).Default([]payment{card{"card", "77"}}))
		}).Meta(z.Meta{ID: "Bank"})),
	})
}

func orderSchema() *z.ObjectSchema {
	return z.For(func(o *order, r *z.Rules) {
		r.Field(&o.Pay, paymentSchema)
		r.Field(&o.More, z.Array(paymentSchema))
		r.Field(&o.By, z.Record(z.String(), paymentSchema))
		r.Field(&o.Maybe, paymentSchema.Nullable())
		r.Field(&o.Any, paymentSchema)
	})
}

func TestUNI1_GoTypes(t *testing.T) {
	seen := 0
	check := func(o order) bool {
		seen++
		_, ok := o.More[0].(*bank)
		return ok
	}
	v := compile[order](t, orderSchema().Refine(check))
	in := `{ "maybe" : {"type":"card","number":"55"}, "any":{"type":"card","number":"66"},
		"by":{"x":{"number":" 44 ","type":"card"}},
		"more":[ {"parts":[{"type":"card","number":"22"},{"type":"iban"}],"type":"bank"} , {"type":"card","number":"33"}],
		"pay":{"type":"card","number":"11"},"id":1}`
	for range 3 { // the pools are used again
		got, err := v.Parse([]byte(in))
		want := order{
			ID: 1, Pay: card{"card", "11"},
			More: []payment{&bank{"bank", []payment{card{"card", "22"}, &bank{"iban", []payment{card{"card", "77"}}}}}, card{"card", "33"}},
			By:   map[string]payment{"x": card{"card", "44"}}, Maybe: z.Some[payment](card{"card", "55"}),
			Any: map[string]any{"type": "card", "number": "66"},
		}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%v\n got %+v\nwant %+v", err, got, want)
		}
	}
	if seen != 3 {
		t.Errorf("the refinement ran %d times", seen)
	}
	got, err := v.Parse([]byte(strings.Replace(in, `"maybe" : {"type":"card","number":"55"}`, `"maybe":null`, 1)))
	if err != nil || !got.Maybe.Null {
		t.Errorf("%+v, %v", got.Maybe, err)
	}

	_, err = v.Parse([]byte(strings.Replace(in, `"44"`, `"4"`, 1)))
	_, err2 := v.Parse([]byte(strings.Replace(in, `" 44 "`, `"4"`, 1)))
	if err != nil || len(issues(t, err2)) != 1 || err2.Error() != "at by.x.number: Number is too short" {
		t.Errorf("%v, %v", err, err2)
	}
}

func TestUNI2_Output(t *testing.T) {
	v, err := z.Compile[order](orderSchema(), z.ForOutput())
	if err != nil {
		t.Fatal(err)
	}
	good := order{Pay: card{"card", "11"}, Any: card{"card", "11"}}
	if err := v.Validate(good); err != nil {
		t.Error(err)
	}
	good.Pay = card{"", "11"}
	if err := v.Validate(good); err == nil || err.Error() != "at pay.type: Invalid discriminator value. Expected 'card' | 'bank' | 'iban'" {
		t.Errorf("a forgotten type: %v", err)
	}
	good.Pay = nil
	if err := v.Validate(good); err == nil {
		t.Error("a missing value was accepted")
	}
}

type (
	id     any
	number int
	word   string
	pairs  [2]float64
)

func TestUNI3_PlainUnion(t *testing.T) {
	inner := z.Union[id]([]z.VariantDef{z.Variant[number](z.Int().Min(5)), z.Variant[word](z.String())})
	s := z.Union[id]([]z.VariantDef{
		z.Variant[[]id](z.Array(inner)), z.Variant[pairs](z.Tuple([]z.Schema{z.Number(), z.Number()})),
		z.Variant[number](z.Int()), z.Variant[word](z.String()),
	})
	v := compile[map[string]id](t, z.Record(z.String(), s))
	got, err := v.Parse([]byte(`{"a":[5,"x",6],"b":[1,2.5],"c":7,"d":"y"}`))
	want := map[string]id{"a": []id{number(5), word("x"), number(6)}, "b": pairs{1, 2.5}, "c": number(7), "d": word("y")}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v\n got %#v\nwant %#v", err, got, want)
	}
}

// Work and answers must stay small for data that is made to be expensive.
func TestUNI4_HostileInput(t *testing.T) {
	var tree *z.UnionSchema
	lazy := z.Lazy(func() z.Schema { return tree })
	tree = z.Union[any]([]z.VariantDef{
		z.Variant[any](z.Array(lazy)), z.Variant[any](z.Array(lazy).Min(2)), z.Variant[any](z.Object(z.Field("a", lazy))),
		z.Variant[any](z.Object(z.Field("b", lazy))), z.Variant[any](z.Int()),
	})
	v := compile[any](t, tree)
	for _, in := range []string{
		strings.Repeat("[", 100) + `"x"` + strings.Repeat("]", 100),
		strings.Repeat(`{"a":`, 100) + `"x"` + strings.Repeat("}", 100),
		"[" + strings.Repeat(`"x",`, 50000) + `"x"]`,
	} {
		start := time.Now()
		_, err := v.Parse([]byte(in))
		took := time.Since(start)
		t.Logf("%d bytes: %v", len(in), took)
		if err == nil || took > 3*time.Second {
			t.Errorf("%.10s: %v after %v", in, err, took)
		}
		if ze, ok := errors.AsType[*z.Error](err); ok {
			if b, _ := json.Marshal(ze.Issues); len(b) > 1<<20 {
				t.Errorf("%.10s: the answer has %d bytes", in, len(b))
			}
		}
	}

	var chain *z.UnionSchema
	next := z.Lazy(func() z.Schema { return chain })
	chain = z.DiscriminatedUnion[any]("t", []z.VariantDef{z.Variant[any](z.Object(z.Field("n", next.Optional()), z.Field("t", z.Literal("a")), z.Field("x", z.String())))})
	in := `{"x":"` + strings.Repeat("x", 1<<18) + `","t":"a"}`
	for range 100 {
		in = `{"n":` + in + `,"x":"","t":"a"}`
	}
	start := time.Now()
	if _, err := compile[any](t, chain).Parse([]byte(in)); !errors.Is(err, z.ErrInvalidJSON) || time.Since(start) > 3*time.Second {
		t.Errorf("%v after %v", err, time.Since(start))
	}
}

func TestUNI5_Mistakes(t *testing.T) {
	object := func(f ...z.FieldDef) z.VariantDef { return z.Variant[any](z.Object(f...)) }
	a := object(z.Field("t", z.Literal("a")))
	for want, s := range map[string]z.Schema{
		"must be an interface":               z.Union[string]([]z.VariantDef{z.Variant[string](z.String())}),
		"needs 1 to 64 variants":             z.Union[any](nil),
		"not made by z.Variant":              z.Union[any]([]z.VariantDef{{}}),
		"string does not implement":          z.Union[payment]([]z.VariantDef{z.Variant[string](z.String())}),
		"set that on the union":              z.Union[any]([]z.VariantDef{z.Variant[any](z.String().Nullable())}),
		"discriminator is empty":             z.DiscriminatedUnion[any]("", []z.VariantDef{a}),
		`must be an Object with the field`:   z.DiscriminatedUnion[any]("t", []z.VariantDef{z.Variant[any](z.String())}),
		`Object with the field "t"`:          z.DiscriminatedUnion[any]("t", []z.VariantDef{object()}),
		"must be a required Literal or Enum": z.DiscriminatedUnion[any]("t", []z.VariantDef{object(z.Field("t", z.String()))}),
		"required Literal":                   z.DiscriminatedUnion[any]("t", []z.VariantDef{object(z.Field("t", z.Literal("a").Optional()))}),
		`values of "t" must be texts`:        z.DiscriminatedUnion[any]("t", []z.VariantDef{object(z.Field("t", z.Literal(1)))}),
		`also has the t "a"`:                 z.DiscriminatedUnion[any]("t", []z.VariantDef{a, a}),
		"schema is nil":                      z.Union[any]([]z.VariantDef{z.Variant[any](nil)}),
		"a tuple needs items":                z.Tuple(nil),
		"item 0 of a tuple":                  z.Tuple([]z.Schema{z.String().Optional()}),
		"transform function is nil":          z.Transform[string, string](z.String(), nil),
		"set Optional on the transform":      z.Transform(z.String().Optional(), func(string) (string, error) { return "", nil }),
	} {
		if _, err := z.Compile[any](s); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
	_, err := z.Compile[field[string]](z.Object(z.Field("a", paymentSchema)))
	if err == nil || !strings.Contains(err.Error(), "needs a field of the type z_test.payment") {
		t.Errorf("%v", err)
	}
	_, err = z.Compile[field[[3]int]](z.Object(z.Field("a", z.Tuple([]z.Schema{z.Int()}))))
	if err == nil || !strings.Contains(err.Error(), "arrays with 1 items") {
		t.Errorf("%v", err)
	}
	_, err = z.Compile[field[[]int]](z.Object(z.Field("a", z.Tuple([]z.Schema{z.Int(), z.String()}))))
	if err == nil || !strings.Contains(err.Error(), "a[1]") {
		t.Errorf("%v", err)
	}
}

func TestUNI6_JSONSchema(t *testing.T) {
	c := z.NewJSONSchemas("#/components/schemas/")
	got := string(c.Convert(paymentSchema.Nullable()))
	if want := `{"oneOf":[{"$ref":"#/components/schemas/Card"},{"$ref":"#/components/schemas/Bank"},{"type":"null"}],"discriminator":{"propertyName":"type","mapping":{"card":"#/components/schemas/Card","bank":"#/components/schemas/Bank","iban":"#/components/schemas/Bank"}}}`; got != want || c.Err() != nil {
		t.Errorf("%s, %v", got, c.Err())
	}
	doc, err := z.ToJSONSchema(z.Union[any]([]z.VariantDef{z.Variant[any](z.Bool()), z.Variant[any](z.Tuple([]z.Schema{z.Bool()}))}))
	if want := `{"$schema":"https://json-schema.org/draft/2020-12/schema","anyOf":[{"type":"boolean"},{"type":"array","prefixItems":[{"type":"boolean"}],"items":false,"minItems":1,"maxItems":1}]}`; string(doc) != want || err != nil {
		t.Errorf("%s, %v", doc, err)
	}
	doc, err = z.ToJSONSchema(z.Transform(z.String().Min(2), time.ParseDuration).Describe("A duration").Nullable())
	if want := `{"$schema":"https://json-schema.org/draft/2020-12/schema","description":"A duration","anyOf":[{"type":"string","minLength":2},{"type":"null"}]}`; string(doc) != want || err != nil {
		t.Errorf("%s, %v", doc, err)
	}
}

type timed struct {
	Wait  time.Duration        `json:"wait"`
	Plain time.Duration        `json:"plain"`
	List  []time.Duration      `json:"list"`
	Maybe *time.Duration       `json:"maybe"`
	Sizes map[string]chan bool `json:"sizes"` // a type that JSON cannot hold
}

func TestTRA1_Transform(t *testing.T) {
	calls := 0
	duration := z.Transform(z.String("Text please").Trim().Min(2), func(s string) (time.Duration, error) { calls++; return time.ParseDuration(s) }, "Enter a duration")
	channel := z.Transform(z.Transform(z.Int(), func(n int) (string, error) { return strings.Repeat("x", n), nil }), func(s string) (chan bool, error) { return make(chan bool, len(s)), nil })
	s := z.Object(
		z.Field("wait", duration), z.Field("plain", z.Int()), z.Field("list", z.Array(duration)),
		z.Field("maybe", duration.Nullish()), z.Field("sizes", z.Record(z.String(), channel)),
	).Refine(func(v timed) bool { return v.Wait < time.Hour }, "Too long")
	v := compile[timed](t, s)
	got, err := v.Parse([]byte(`{"plain":5,"wait":" 1m ","list":["1s","2s"],"maybe":"3s","sizes":{"a":3}}`))
	if err != nil || got.Wait != time.Minute || got.Plain != 5 || fmt.Sprint(got.List) != "[1s 2s]" || *got.Maybe != 3*time.Second || cap(got.Sizes["a"]) != 3 || calls != 4 {
		t.Errorf("%+v, %v, %d calls", got, err, calls)
	}
	for in, want := range map[string]string{
		`{"plain":5,"wait":"xx","list":["1s",2,"s"],"sizes":{}}`:      "at wait: Enter a duration; at list[1]: Text please; at list[2]: Text please",
		`{"plain":5,"wait":"2h","list":[],"sizes":{}}`:                "Too long",
		`{"plain":5,"wait":null,"list":[],"maybe":null,"sizes":null}`: "at wait: Text please; at sizes: Invalid input: expected record, received null",
		`{"plain":5,"list":[],"sizes":{"a":"x"}}`:                     "at wait: Text please; at sizes.a: Invalid input: expected number, received string",
	} {
		if _, err := v.Parse([]byte(in)); err == nil || err.Error() != want {
			t.Errorf("%s\n got %v\nwant %s", in, err, want)
		}
	}
	if err := v.Validate(timed{}); err == nil || !strings.Contains(err.Error(), "one direction") {
		t.Errorf("Validate: %v", err)
	}
	_, err = z.Compile[timed](s, z.ForOutput())
	if err == nil || !strings.Contains(err.Error(), "one direction") {
		t.Errorf("ForOutput: %v", err)
	}
	_, err = z.Compile[field[string]](z.Object(z.Field("a", duration)))
	if err == nil || !strings.Contains(err.Error(), "returns time.Duration") {
		t.Errorf("other type: %v", err)
	}
}

type query map[string][]string

func (q query) Text(i int) []string                  { return q[[]string{"wait", "list"}[i]] }
func (query) ExtraKeys() iter.Seq2[string, []string] { return func(func(string, []string) bool) {} }

func TestTRA2_TransformOfText(t *testing.T) {
	type in struct {
		Wait time.Duration   `json:"wait"`
		List []time.Duration `json:"list"`
	}
	duration := z.Transform(z.String(), time.ParseDuration, "Enter a duration")
	v, err := z.Compile[in](z.Object(z.Field("wait", duration), z.Field("list", z.Array(duration))), z.WithTextFields("body",
		z.TextField{Field: "wait", In: "query", Key: "wait"}, z.TextField{Field: "list", In: "query", Key: "list", Multiple: true}))
	if err != nil {
		t.Fatal(err)
	}
	got, err := v.Parse([]byte(`{}`), z.WithText(query{"wait": {"5s"}, "list": {"1s", "2s"}}))
	if err != nil || got.Wait != 5*time.Second || fmt.Sprint(got.List) != "[1s 2s]" {
		t.Errorf("%+v, %v", got, err)
	}
	if _, err = v.Parse([]byte(`{}`), z.WithText(query{"wait": {"x"}, "list": {"1s", "y"}})); err == nil || err.Error() != "at wait: Enter a duration; at list[1]: Enter a duration" {
		t.Errorf("%v", err)
	}
}
