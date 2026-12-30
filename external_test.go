package goflow_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

// fakeSchema stands for a schema of another library. It accepts everything
// except a member "bad".
type fakeSchema struct {
	schema      string
	limitations []string
	bindErr     error
	decodeErr   error
	seen        *string // the data of the last call
}

func (f fakeSchema) Bind(reflect.Type) error { return f.bindErr }

func (f fakeSchema) DecodeJSON(data []byte, dst any) error {
	if f.seen != nil {
		*f.seen = string(data)
	}
	if f.decodeErr != nil {
		return f.decodeErr
	}
	if err := f.CheckJSON(data); err != nil {
		return err
	}
	return json.Unmarshal(data, dst)
}

func (f fakeSchema) CheckJSON(data []byte) error {
	var m map[string]any
	if json.Unmarshal(data, &m) == nil {
		for _, name := range []string{"bad", "id"} {
			if v, ok := m[name]; ok && (name == "bad" || v == "wrong") {
				return &z.Error{Issues: []z.Issue{{Code: "fake.bad", Path: []any{name, 0}, Message: "is bad"}}}
			}
		}
	}
	return nil
}

func (f fakeSchema) JSONSchema() (json.RawMessage, []string, error) {
	return json.RawMessage(f.schema), f.limitations, nil
}

var echo = func(_ *goflow.Context, in map[string]any) (map[string]any, error) { return in, nil }

func TestEXT1_Input(t *testing.T) {
	var seen string
	fake := fakeSchema{seen: &seen}
	r := newRouter()
	r.PUT("/u/:id", goflow.Procedure().InputExternal(fake, goflow.FromQuery("dry"), goflow.FromHeader("trace", "X-Trace")).Handler(echo))
	r.GET("/u/:id", goflow.Procedure().InputExternal(fake).Handler(echo))
	r.POST("/raw", goflow.Procedure().InputExternal(fake).Handler(func(_ *goflow.Context, in any) (any, error) { return in, nil }))

	for _, tt := range []struct{ method, target, body, want string }{
		{"PUT", "/u/a%2Fb?dry=1&other=x", `{"name":"n","tags":[1, 2]}`, `{"id":"a/b","dry":"1","trace":"t","name":"n","tags":[1,2]}`},
		{"PUT", "/u/7", ``, `{"id":"7","trace":"t"}`},
		{"PUT", "/u/7?dry=1&dry=2", `{}`, `{"id":"7","dry":["1","2"],"trace":"t"}`},
		{"GET", "/u/7?b=2&a=%22", ``, `{"id":"7","a":"\"","b":"2"}`},
		{"POST", "/raw", `[1, "x"]`, `[1, "x"]`},
	} {
		if w := send(r, tt.method, tt.target, tt.body, "X-Trace", "t"); w.Code != 200 {
			t.Errorf("%s %s: %d %s", tt.method, tt.target, w.Code, w.Body)
		} else if tt.want != seen && strings.ReplaceAll(seen, " ", "") != tt.want {
			t.Errorf("%s %s: the schema saw %s, want %s", tt.method, tt.target, seen, tt.want)
		}
	}
	for _, tt := range []struct{ method, target, body, want string }{
		{"PUT", "/u/7", `{"id":"9","trace":"x","dry":true}`, "body [] unrecognized_keys"},
		{"GET", "/u/7?id=9", ``, "query [] unrecognized_keys"},
		{"PUT", "/u/7", `[1]`, "body [] invalid_type"},
		{"PUT", "/u/7", `{"bad":1}`, "body [bad 0] fake.bad"},
		{"PUT", "/u/wrong", `{"x":1}`, "path [id 0] fake.bad"},
		{"GET", "/u/7?bad=1", ``, "query [bad 0] fake.bad"},
		{"GET", "/u/7?a=%ff", ``, "query [a] invalid_format"},
	} {
		if got := issueList(t, send(r, tt.method, tt.target, tt.body)); got != tt.want {
			t.Errorf("%s %s %s: %s, want %s", tt.method, tt.target, tt.body, got, tt.want)
		}
	}
	wantProblem(t, send(r, "PUT", "/u/7", `{"a":1,"a":2}`), 400, "malformed_json")
	wantProblem(t, send(r, "POST", "/raw", `{"a":`), 400, "malformed_json")
	wantProblem(t, send(r, "POST", "/raw", ``), 400, "body_required")
	wantProblem(t, send(r, "GET", "/u/7?a=%zz", ``), 400, "malformed_query")

	broken := newRouter()
	broken.POST("/", goflow.Procedure().InputExternal(fakeSchema{decodeErr: errors.New("secret")}).Handler(echo))
	if w := send(broken, "POST", "/", `{}`); strings.Contains(w.Body.String(), "secret") {
		t.Error("an internal error reached the client")
	} else {
		wantProblem(t, w, 500, "internal")
	}
}

func TestEXT1_Output(t *testing.T) {
	r := newRouter()
	h := func(c *goflow.Context, _ goflow.None) (map[string]any, error) {
		return map[string]any{c.Query("k"): 1}, nil
	}
	r.GET("/", goflow.Procedure().OutputExternal(fakeSchema{}).Handler(h))
	r.GET("/doc", goflow.Procedure().OutputExternal(fakeSchema{}, goflow.DocumentOnly()).Handler(h))
	wantBody(t, do(r, "GET", "/?k=ok"), 200, `{"ok":1}`)
	wantProblem(t, do(r, "GET", "/?k=bad"), 500, "internal")
	wantBody(t, do(r, "GET", "/doc?k=bad"), 200, `{"bad":1}`)
}

func TestEXT1_DefinitionErrors(t *testing.T) {
	p := goflow.Procedure
	ok := fakeSchema{}
	for name, tt := range map[string]struct {
		ep   *goflow.Endpoint
		want string
	}{
		"bind input":   {p().InputExternal(fakeSchema{bindErr: errors.New("no fit")}).Handler(echo), "no fit"},
		"bind output":  {p().OutputExternal(fakeSchema{bindErr: errors.New("no fit")}).Handler(echo), "no fit"},
		"two inputs":   {p().Input(z.Any()).InputExternal(ok).Handler(echo), "two"},
		"two inputs 2": {p().InputExternal(ok).Input(z.Any()).Handler(echo), "two"},
		"two outputs":  {p().OutputExternal(ok).Output(z.Any()).Handler(echo), "two"},
		"nil":          {p().InputExternal(nil).Handler(echo), "nil"},
		"nil output":   {p().OutputExternal(nil).Handler(echo), "nil"},
		"path":         {p().InputExternal(ok, goflow.FromPath("x")).Handler(echo), `"x"`},
		"not the path": {p().InputExternal(ok, goflow.FromQuery("id")).Handler(echo), `"id"`},
		"header":       {p().InputExternal(ok, goflow.FromHeader("a", "Accept")).Handler(echo), "Accept"},
		"None input":   {p().InputExternal(ok).Handler(func(*goflow.Context, goflow.None) (int, error) { return 0, nil }), "None"},
		"None output":  {p().OutputExternal(ok).Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }), "None"},
	} {
		r := newRouter()
		r.POST("/:id", tt.ep)
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error %v, want mention of %q", name, err, tt.want)
		}
	}
}

func TestEXT1_OpenAPI(t *testing.T) {
	fake := fakeSchema{
		schema:      `{"$schema":"x","type":"object","properties":{"id":{"type":"integer"},"name":{"type":"string","pattern":"(?i)a"},"next":{"$ref":"#"},"kid":{"$ref":"#/$defs/Kid"},"trace":{"type":"string"}},"required":["id","name"],"$defs":{"Kid":{"type":"array","items":{"$ref":"#/$defs/Kid"}}}}`,
		limitations: []string{"zog is lenient"},
	}
	r := newRouter(apiConfig())
	r.PUT("/u/:id", goflow.Procedure().OperationID("put").InputExternal(fake, goflow.FromHeader("trace", "X-Trace")).OutputExternal(fake).Handler(echo))
	r.GET("/u/:id", goflow.Procedure().OperationID("get").InputExternal(fake).Handler(echo))
	doc := document(t, r)

	put := at(t, doc, "paths|/u/{id}|put")
	if got := text2(at(t, put, "parameters")); got != `[{"in":"path","name":"id","required":true,"schema":{"type":"integer"}},{"in":"header","name":"X-Trace","schema":{"type":"string"}}]` {
		t.Error(got)
	}
	if got := text2(at(t, put, "requestBody|content|application/json|schema")); got != `{"properties":{"kid":{"$ref":"#/components/schemas/putInput.Kid"},"name":{"type":"string","x-goflow-pattern":"(?i)a"},"next":{"$ref":"#/components/schemas/putInput"}},"required":["name"],"type":"object","x-goflow-limitations":["zog is lenient"]}` {
		t.Error(got)
	}
	if got := text2(at(t, put, "responses|200|content|application/json|schema")); got != `{"$ref":"#/components/schemas/putOutput"}` {
		t.Error(got)
	}
	if got := text2(at(t, doc, "components|schemas|putOutput.Kid")); got != `{"items":{"$ref":"#/components/schemas/putOutput.Kid"},"type":"array"}` {
		t.Error(got)
	}
	var names []string
	for _, p := range at(t, doc, "paths|/u/{id}|get|parameters").([]any) {
		names = append(names, p.(object)["in"].(string)+":"+p.(object)["name"].(string))
	}
	if got := strings.Join(names, " "); got != "path:id query:kid query:name query:next query:trace" {
		t.Error(got)
	}
	found := map[string]bool{}
	for _, d := range r.Diagnostics() {
		found[d.Code] = true
	}
	if !found["external_limitation"] || !found["unrepresentable_pattern"] {
		t.Errorf("diagnostics %v", found)
	}
	bad := newRouter(apiConfig())
	bad.POST("/", goflow.Procedure().InputExternal(fakeSchema{schema: `{"$ref":"other.json"}`}).Handler(echo))
	if err := bad.Finalize(); err == nil || !strings.Contains(err.Error(), "other.json") {
		t.Errorf("foreign reference: %v", err)
	}
}
