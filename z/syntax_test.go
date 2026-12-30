package z_test

import (
	"encoding/json/jsontext"
	"errors"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow/z"
)

// syntaxSchemas make the walk go through data in different ways.
func syntaxSchemas(t testing.TB) map[string]*z.Validator[any] {
	fields := func() []z.FieldDef {
		return []z.FieldDef{
			z.Field("a", z.Any()), z.Field("s", z.String().Trim().Optional()), z.Field("n", z.Number().Optional()),
			z.Field("i", z.Int().Optional()), z.Field("b", z.Bool().Nullish()), z.Field("e", z.Enum([]string{"x", "y"}).Optional()),
			z.Field("l", z.Array(z.Any()).Max(2).Optional()), z.Field("r", z.Record(z.String(), z.Any()).Optional()),
			z.Field("k", z.Record(z.Enum([]string{"p", "q"}), z.Any()).Optional()),
			z.Field("o", z.Object(z.Field("a", z.String())).Optional()),
		}
	}
	out := map[string]*z.Validator[any]{}
	for name, s := range map[string]z.Schema{
		"any": z.Any(), "string": z.String(), "number": z.Number(), "int": z.Int(), "bool": z.Bool(), "enum": z.Enum([]int{1}),
		"array": z.Array(z.String().Min(1)), "arrays": z.Array(z.Array(z.Any())), "record": z.Record(z.String().Min(1), z.Number()),
		"strict": z.Object(fields()...), "strip": z.Object(fields()...).Strip(), "loose": z.Object(fields()...).Loose(),
	} {
		out[name] = compile[any](t, s)
	}
	return out
}

// checkSyntax requires that the walk and encoding/json agree on what is JSON,
// whatever the schema says about the data.
func checkSyntax(t *testing.T, schemas map[string]*z.Validator[any], data string) {
	t.Helper()
	valid := jsontext.Value(data).IsValid()
	for name, v := range schemas {
		if _, err := v.Parse([]byte(data)); errors.Is(err, z.ErrInvalidJSON) == valid {
			t.Fatalf("%s: %q is valid JSON: %v, but Parse says %v", name, data, valid, err)
		}
	}
}

var syntaxCases = []string{
	"", " ", "\t\r\n1 ", "\f1", "\ufeff1", "nul", "null", "nullx", "null null", "tru", "true", "True", "falsey", "false",
	"0", "-0", "00", "01", "-", "+1", ".5", "1.", "1.5", "1.e1", "1e", "1e+", "1e+1", "1E-05", "1e1.5", "--1", "0x1", "1_0", "Infinity", "NaN", "1 2",
	`""`, `"`, `"a`, `"\"`, `"\\"`, `"\x"`, `"\u12"`, `"\u1234"`, `"\ud800"`, `"\ud83d\ude00"`, `"\ude00\ud83d"`, `"\ud800a"`, `"\uD83D\uDE00"`, "\"\n\"", "\"\x7f\"", "\"\x00\"", "\"\xff\"", "\"\xed\xa0\x80\"", "\"é😀\"", `'a'`, `"a" "b"`, "\"\ufffd\"",
	"[]", "[", "]", "[,]", "[1,]", "[1 2]", "[1,2,3,4]", "[1,2,3,x]", "[[]]", "[[1,[2]],[]]", "[1}", `["a",,"b"]`, "[ 1 , 2 ]", "[1]]",
	"{}", "{", "}", "{,}", `{"a"}`, `{"a":}`, `{"a":1,}`, `{"a":1 "b":2}`, `{"a" 1}`, `{a:1}`, `{"a":1]`, `{1:1}`, ` { "a" : 1 , "zz" : [ ] } `, `{"a":1}}`, `{"a"::1}`, `{"a":1,,"b":1}`,
	`{"a":1,"a":2}`, `{"a":1,"\u0061":2}`, `{"zz":1,"zz":2}`, `{"zz":1,"\u007az":2}`, `{"a":{"x":1,"x":2}}`, `{"r":{"x":1,"x":2},"a":1}`, `{"k":{"p":1,"p":2},"a":1}`, `{"k":{"w":1,"w":2},"a":1}`, `{"o":{"a":"1","a":"2"}}`, `{"o":{"z":1,"z":2}}`, `{"l":[1,2,3,{"x":1,"x":1}],"a":1}`, `{"s":{"x":1,"x":2}}`, `{"s":[1,}`, `{"zz":{"x":[1,2}}`, `{"":1,"":2}`, `{"":1}`,
	`{"a":"\ud800"}`, `{"\ud800":1}`, "{\"\xff\":1}", "{\"zz\":\"\xff\"}", `{"i":1.0,"n":1e400,"a":0}`, `{"a":1}` + "\x00",
}

func TestSyntaxAgreesWithEncodingJSON(t *testing.T) {
	schemas := syntaxSchemas(t)
	for _, data := range syntaxCases {
		checkSyntax(t, schemas, data)
	}
	var many strings.Builder // more unknown keys than are kept in a list
	for i := range 60 {
		many.WriteString(`"k` + strings.Repeat("x", i) + `":0,`)
	}
	checkSyntax(t, schemas, "{"+many.String()+`"a":1}`)
	checkSyntax(t, schemas, "{"+many.String()+`"kxx":1}`)
	checkSyntax(t, schemas, `{"r":{`+many.String()+`"kxx":1}}`)
	checkSyntax(t, schemas, `{"r":{`+many.String()+`"q":1}}`)
}

func FuzzSyntax(f *testing.F) {
	for _, s := range syntaxCases {
		f.Add(s)
	}
	schemas := syntaxSchemas(f)
	f.Fuzz(func(t *testing.T, data string) {
		if strings.Count(data, "[")+strings.Count(data, "{") > 100 {
			return // nesting is limited on purpose
		}
		checkSyntax(t, schemas, data)
	})
}
