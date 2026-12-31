package z_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow/z"
)

func TestTAG1_EqualsMethods(t *testing.T) {
	type s struct {
		Name   string   `json:"name" z:"'Name must be text', trim, min=2 'Name is too short', max=10"`
		Email  string   `json:"email" z:"email 'Enter a valid email address', endsWith=.com, describe='It''s, yours'"`
		Code   string   `json:"code" z:"regex='^[a-z,]{1,3}$' 'Don''t', length=3, startsWith=a, includes=b, toUpperCase"`
		Role   Role     `json:"role" z:"enum=admin|member 'Pick one', default=member"`
		Kind   string   `json:"kind" z:"literal=card"`
		Level  uint8    `json:"level" z:"gt=1, lt = 9, multipleOf=2, nonnegative, positive"`
		Size   int      `json:"size" z:"enum=1|2|3"`
		Score  float64  `json:"score" z:"min=0.5, max=1.5 'Too high', default=1"`
		Age    *int     `json:"age" z:"min=18, nullable"`
		Active bool     `json:"active" z:"default=true"`
		Tags   []string `json:"tags" z:"min=1, max=2 'Too many'"`
		Note   string   `json:"note" z:"optional"`
		Free   string   `json:"free"`
	}
	level := z.For(func(v *struct {
		L uint8 `json:"level"`
	}, r *z.Rules) {
		r.Int(&v.L).Gt(1).Lt(9).MultipleOf(2).Nonnegative().Positive()
	})
	want := z.Object(
		z.Field("name", z.String("Name must be text").Trim().Min(2, "Name is too short").Max(10)),
		z.Field("email", z.Email("Enter a valid email address").EndsWith(".com").Describe("It's, yours")),
		z.Field("code", z.String().Regex("^[a-z,]{1,3}$", "Don't").Length(3).StartsWith("a").Includes("b").ToUpperCase()),
		z.Field("role", z.Enum([]Role{"admin", "member"}, "Pick one").Default("member")),
		z.Field("kind", z.Literal("card")),
		z.Field("size", z.Enum([]int{1, 2, 3})),
		z.Field("score", z.Number().Min(0.5).Max(1.5, "Too high").Default(1)),
		z.Field("age", z.Int().Min(18).Nullish()),
		z.Field("active", z.Bool().Default(true)),
		z.Field("tags", z.Array(z.String()).Min(1).Max(2, "Too many")),
		z.Field("note", z.String().Optional()),
		z.Field("free", z.String()),
	)
	same[any](t, "tags", z.For[s]().Omit("level"), want,
		`{"name":" Ada ","email":"a@b.com","code":"a,b","kind":"card","size":2,"age":null,"tags":["x"],"free":""}`,
		`{"name":1,"email":"x","code":"zzzz","role":"x","kind":"x","size":9,"score":9,"age":3,"active":1,"tags":["a","b","c"],"note":null}`,
		`{"name":"A","email":"a@b.org","code":"a1"}`)
	same[any](t, "level", z.For[s]().Pick("level"), level, `{"level":4}`, `{"level":3}`, `{"level":0}`, `{"level":300}`)
	compile[s](t, z.For[s]())
}

func tagError[T any]() error { return compileError[T]() }

func TestTAG2_Mistakes(t *testing.T) {
	for want, err := range map[string]error{
		"mni: there is no such rule": tagError[struct {
			A string `z:"mni=2"`
		}](),
		"trim: there is no such rule": tagError[struct {
			A int `z:"trim"`
		}](),
		"min: there is no such rule": tagError[struct {
			A bool `z:"min=1"`
		}](),
		`"x" is not a number`: tagError[struct {
			A string `z:"min=x"`
		}](),
		`"1.5" is not a number`: tagError[struct {
			A int `z:"min=1.5"`
		}](),
		"min: needs a value": tagError[struct {
			A int `z:"min"`
		}](),
		"trim: takes no value": tagError[struct {
			A string `z:"trim=1"`
		}](),
		"trim: takes no message": tagError[struct {
			A string `z:"trim 'x'"`
		}](),
		"email: must be the first rule": tagError[struct {
			A string `z:"min=1, email"`
		}](),
		"email: takes no value": tagError[struct {
			A string `z:"email=1"`
		}](),
		"enum: must be the first": tagError[struct {
			A string `z:"min=1, enum=a"`
		}](),
		"enum: needs a value": tagError[struct {
			A string `z:"enum"`
		}](),
		`enum: "x" is not a value`: tagError[struct {
			A int `z:"enum=1|x"`
		}](),
		"enum: there is no such rule": tagError[struct {
			A []string `z:"enum=1"`
		}](),
		`default: "x" is not a value`: tagError[struct {
			A int `z:"default=x"`
		}](),
		"default: needs a value": tagError[struct {
			A int `z:"default"`
		}](),
		"default: takes no message": tagError[struct {
			A int `z:"default=1 'x'"`
		}](),
		"describe: needs a value": tagError[struct {
			A int `z:"describe"`
		}](),
		"optional: takes no value": tagError[struct {
			A int `z:"optional=1"`
		}](),
		"a quote is not closed": tagError[struct {
			A int `z:"min=1 'x"`
		}](),
		"must be a comma": tagError[struct {
			A int `z:"min=1 'x' max=2"`
		}](),
		"a rule has no name": tagError[struct {
			A int `z:"min=1,"`
		}](),
		"and must be first": tagError[struct {
			A int `z:"min=1, 'x'"`
		}](),
		"smallest allowed value": tagError[struct {
			A int `z:"min=3, max=1"`
		}](),
		"error parsing regexp": tagError[struct {
			A string `z:"regex=("`
		}](),
	} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
	type both struct {
		A string `json:"a" z:"min=1"`
	}
	_, err := z.Compile[both](z.For(func(v *both, r *z.Rules) { r.String(&v.A).Max(3) }))
	if err == nil || !strings.Contains(err.Error(), `field "a" has rules in its tag and in the function`) {
		t.Errorf("%v", err)
	}
}

// Every tag gives rules or an error, and never panics.
func FuzzTag(f *testing.F) {
	for _, s := range []string{"min=2 'x', max=3", "regex='a''b'", "enum=a|b", "'", ",", "=", "default=x 'y'"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, tag string) {
		for _, n := range z.TagNodes() {
			_, _ = z.ApplyTag(n, tag)
		}
	})
}

// A union accepts exactly what one of its variants accepts, and the value has
// the type of that variant.
func FuzzUnion(f *testing.F) {
	type a struct {
		T string `json:"t"`
		N int    `json:"n"`
	}
	type b struct {
		T string `json:"t"`
		L []int  `json:"l"`
	}
	as := z.Object(z.Field("t", z.Literal("a")), z.Field("n", z.Int().Min(2)))
	bs := z.Object(z.Field("t", z.Enum([]string{"b", "c"})), z.Field("l", z.Array(z.Int()).Default([]int{1})))
	ts := z.Tuple([]z.Schema{z.Int(), z.Int().Min(5)})
	objects := []z.VariantDef{z.Variant[a](as), z.Variant[b](bs)}
	tagged := compile[any](f, z.Array(z.DiscriminatedUnion[any]("t", objects)))
	plain := compile[any](f, z.Array(z.Union[any](append(objects, z.Variant[[2]int](ts), z.Variant[string](z.String().Trim().Min(1))))))
	va, vb, vt := compile[a](f, as), compile[b](f, bs), compile[[2]int](f, ts)
	vs := compile[string](f, z.String().Trim().Min(1))
	for _, s := range []string{`{"t":"a","n":2}`, `{"l":[],"t":"b"}`, `{"t":"c"}`, `[1,5]`, `" x "`, `{"\u0074":"\u0061","n":3}`, `[1]`, `{"t":"a","t":"b"}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		var want any
		isObject := true
		if x, err := va.Parse(data); err == nil {
			want = x
		} else if x, err := vb.Parse(data); err == nil {
			want = x
		} else if x, err := vt.Parse(data); err == nil {
			want, isObject = x, false
		} else if x, err := vs.Parse(data); err == nil {
			want, isObject = x, false
		} else if vals, err := plain.Parse(append(append([]byte("["), data...), ']')); err == nil && len(vals.([]any)) == 1 {
			t.Fatalf("%q: accepted, but by no variant", data)
		} else {
			return
		}
		list := []byte("[" + string(data) + " , " + string(data) + "]")
		check := func(v *z.Validator[any]) {
			got, err := v.Parse(list)
			if vals, ok := got.([]any); err != nil || !ok || len(vals) != 2 || !equal(vals[0], want) || !equal(vals[1], want) {
				t.Fatalf("%q: %#v, %v; want %#v", data, got, err, want)
			}
			if err := v.Validate(got); err != nil {
				t.Fatalf("%q: %v", data, err)
			}
		}
		check(plain)
		if isObject {
			check(tagged)
		}
	})
}

func equal(a, b any) bool { return reflect.DeepEqual(a, b) }
