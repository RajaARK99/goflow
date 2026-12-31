package goflow_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

type createUser struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

type userOut struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

var (
	createUserSchema = z.Object(
		z.Field("name", z.String().Min(2, "Name is too short")),
		z.Field("email", z.Email()),
		z.Field("role", z.Enum([]string{"admin", "member"}).Default("member")),
	)
	userOutSchema = z.Object(z.Field("id", z.Int()), z.Field("name", z.String().Min(1)))
)

// send makes a request with a JSON body, or without a body if it is "".
func send(h http.Handler, method, target, body string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		if header[i] == "Content-Type" {
			r.Header.Del("Content-Type")
		}
		r.Header.Add(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// issueList describes the validation issues of a response.
func issueList(t testing.TB, w *httptest.ResponseRecorder) string {
	t.Helper()
	wantProblem(t, w, 422, "validation_failed")
	var p struct {
		Errors []struct {
			In, Code, Message string
			Path              []any
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range p.Errors {
		out = append(out, fmt.Sprintf("%s %v %s", e.In, e.Path, e.Code))
	}
	return strings.Join(out, "; ")
}

func TestPR1_BuilderIsImmutable(t *testing.T) {
	var log []string
	base := goflow.Procedure().Use(recorder(&log, "base"))
	h := func(c *goflow.Context, _ goflow.None) (goflow.None, error) { return goflow.None{}, nil }
	a, b := base.Use(recorder(&log, "a")), base.Use(recorder(&log, "b"))
	r := newRouter()
	r.GET("/a", a.Handler(h))
	r.GET("/b", b.Handler(h))
	r.GET("/base", base.Handler(h))
	for path, want := range map[string]string{"/a": "base> a> <a <base", "/b": "base> b> <b <base", "/base": "base> <base"} {
		log = nil
		do(r, "GET", path)
		if got := strings.Join(log, " "); got != want {
			t.Errorf("%s: %s, want %s", path, got, want)
		}
	}
}

func TestPR3_MistakesDoNotCompile(t *testing.T) {
	for dir, want := range map[string]string{"output": "string", "target": "string", "input": "Nmae", "rules": "string", "rulename": "Nmae"} {
		b, err := exec.Command("go", "vet", "./testdata/compilefail/"+dir).CombinedOutput()
		if err == nil || !strings.Contains(string(b), want) || !strings.Contains(string(b), "main.go") {
			t.Errorf("%s: %v\n%s", dir, err, b)
		}
	}
}

func TestPR4_DefinitionErrors(t *testing.T) {
	ok := func(*goflow.Context, createUser) (userOut, error) { return userOut{}, nil }
	none := func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }
	type idIn struct {
		ID int64 `json:"id"`
	}
	byID := func(*goflow.Context, idIn) (goflow.None, error) { return goflow.None{}, nil }
	idSchema := z.Object(z.Field("id", z.Int()))
	p := goflow.Procedure
	for name, tt := range map[string]struct {
		method, path string
		ep           *goflow.Endpoint
		want         string
	}{
		"two inputs":          {"POST", "/", p().Input(createUserSchema).Input(createUserSchema).Handler(ok), "Input"},
		"two outputs":         {"POST", "/", p().Output(userOutSchema).Output(userOutSchema).Handler(ok), "Output"},
		"nil input":           {"POST", "/", p().Input(nil).Handler(ok), "nil"},
		"nil handler":         {"POST", "/", p().Handler((func(*goflow.Context, goflow.None) (goflow.None, error))(nil)), "nil"},
		"nil endpoint":        {"POST", "/", nil, "nil"},
		"nil middleware":      {"POST", "/", p().Use(nil).Handler(none), "nil"},
		"input for None":      {"POST", "/", p().Input(idSchema).Handler(none), "None"},
		"output for None":     {"POST", "/", p().Output(idSchema).Handler(none), "None"},
		"input mismatch":      {"POST", "/", p().Input(idSchema).Handler(ok), "createUser"},
		"output mismatch":     {"POST", "/", p().Output(createUserSchema).Handler(ok), "userOut"},
		"status":              {"POST", "/", p().Status(404).Handler(none), "404"},
		"204 with output":     {"POST", "/", p().Status(204).Handler(ok), "204"},
		"unclaimed parameter": {"POST", "/:id", p().Input(createUserSchema).Handler(ok), ":id"},
		"path without param":  {"POST", "/", p().Input(idSchema, goflow.FromPath("id")).Handler(byID), "id"},
		"unknown source":      {"POST", "/", p().Input(idSchema, goflow.FromQuery("zz")).Handler(byID), "zz"},
		"two sources":         {"POST", "/", p().Input(idSchema, goflow.FromQuery("id"), goflow.FromBody("id")).Handler(byID), "id"},
		"reserved header":     {"POST", "/", p().Input(idSchema, goflow.FromHeader("id", "authorization")).Handler(byID), "uthorization"},
		"array on GET":        {"GET", "/", p().Input(z.Array(z.String())).Handler(func(*goflow.Context, []string) (goflow.None, error) { return goflow.None{}, nil }), "Object"},
		"optional parameter":  {"GET", "/:id", p().Input(z.Object(z.Field("id", z.Int().Optional()))).Handler(byID), "optional"},
	} {
		r := newRouter()
		r.Handle(tt.method, tt.path, tt.ep)
		err := r.Finalize()
		if err == nil || !strings.Contains(err.Error(), tt.want) || !strings.Contains(err.Error(), tt.method+" "+tt.path) {
			t.Errorf("%s: error %v, want mention of %q", name, err, tt.want)
		}
	}
}

type failingReader struct{ t *testing.T }

func (f failingReader) Read([]byte) (int, error) { f.t.Error("the body was read"); return 0, io.EOF }

func TestPR5_NoInputLeavesTheBodyAlone(t *testing.T) {
	r := newRouter()
	r.POST("/", goflow.Procedure().Handler(func(*goflow.Context, goflow.None) (string, error) { return "ok", nil }))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("POST", "/", failingReader{t}))
	wantBody(t, w, 200, `"ok"`)
}

func TestPR6_InputWithoutSchema(t *testing.T) {
	r := newRouter()
	r.POST("/", goflow.Procedure().Handler(func(_ *goflow.Context, in createUser) (createUser, error) { return in, nil }))
	wantBody(t, send(r, "POST", "/", `{"name":"","zz":1}`), 200, `{"name":"","email":"","role":""}`)
	wantProblem(t, send(r, "POST", "/", `{"name":`), 400, "malformed_json")
	wantProblem(t, send(r, "POST", "/", ""), 400, "body_required")
	wantProblem(t, send(r, "POST", "/", `{}`, "Content-Type", "text/plain"), 415, "unsupported_media_type")
}

func TestPR7_Status(t *testing.T) {
	out := func(*goflow.Context, goflow.None) (userOut, error) { return userOut{1, "a"}, nil }
	none := func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }
	r := newRouter()
	r.GET("/200", goflow.Procedure().Handler(out))
	r.GET("/201", goflow.Procedure().Status(201).Handler(out))
	r.GET("/204", goflow.Procedure().Handler(none))
	r.GET("/202", goflow.Procedure().Status(202).Handler(none))
	wantBody(t, do(r, "GET", "/200"), 200, `{"id":1,"name":"a"}`)
	wantBody(t, do(r, "GET", "/201"), 201, `{"id":1,"name":"a"}`)
	wantBody(t, do(r, "GET", "/204"), 204, "")
	wantBody(t, do(r, "GET", "/202"), 202, "")
	if w := do(r, "HEAD", "/200"); w.Body.Len() != 0 || w.Header().Get("Content-Length") != "19" {
		t.Errorf("HEAD: %q %v", w.Body, w.Header())
	}
}

func TestPR8_OneEndpointOnSeveralRoutes(t *testing.T) {
	type in struct {
		ID int64 `json:"id"`
	}
	ep := goflow.Procedure().Input(z.Object(z.Field("id", z.Int())), goflow.FromPath("id")).
		Handler(func(_ *goflow.Context, v in) (int64, error) { return v.ID, nil })
	r := newRouter()
	r.GET("/a/:id", ep)
	r.POST("/b/:x/:id", ep)
	if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), ":x") {
		t.Errorf("unclaimed :x: %v", err)
	}
	r = newRouter()
	r.GET("/a/:id", ep)
	r.POST("/b/:id/c", ep)
	wantBody(t, do(r, "GET", "/a/1"), 200, "1")
	wantBody(t, do(r, "POST", "/b/2/c"), 200, "2")
}

func inputRouter(calls *int, opts ...goflow.Option) *goflow.Router {
	r := newRouter(opts...)
	r.POST("/users", goflow.Procedure().Input(createUserSchema).Handler(func(_ *goflow.Context, in createUser) (createUser, error) {
		*calls++
		return in, nil
	}))
	return r
}

func TestIN_InvalidBodies(t *testing.T) {
	var calls int
	r := inputRouter(&calls)
	for body, code := range map[string]string{`{"name":`: "malformed_json", `{} {}`: "malformed_json", `{"name":"a","name":"b"}`: "malformed_json", "{\"name\":\"\xff\"}": "malformed_json", " ": "malformed_json", "": "body_required"} {
		wantProblem(t, send(r, "POST", "/users", body), 400, code)
	}
	for body, want := range map[string]string{
		`{"email":"x","name":"A"}`:                   "body [name] too_small; body [email] invalid_format",
		`{"name":"Al","zz":1}`:                       "body [email] invalid_type; body [] unrecognized_keys",
		`{"name":"Al","email":"a@b.co","NAME":"x"}`:  "body [] unrecognized_keys",
		`{"name":"Al","email":"a@b.co","role":null}`: "body [role] invalid_value",
		`null`: "body [] invalid_type",
		`[]`:   "body [] invalid_type",
	} {
		if got := issueList(t, send(r, "POST", "/users", body)); got != want {
			t.Errorf("%s: %s, want %s", body, got, want)
		}
	}
	if calls != 0 {
		t.Errorf("the handler ran %d times", calls)
	}
	w := send(r, "POST", "/users", `{"name":"A","email":"secret-value"}`)
	if !strings.Contains(w.Body.String(), "Name is too short") || strings.Contains(w.Body.String(), "secret-value") {
		t.Errorf("body %s", w.Body)
	}
	wantBody(t, send(r, "POST", "/users", `{"name":"Al","email":"a@b.co"}`), 200, `{"name":"Al","email":"a@b.co","role":"member"}`)
}

func TestIN7_Sources(t *testing.T) {
	type in struct {
		ID    int64    `json:"id"`
		Dry   bool     `json:"dry"`
		Tags  []string `json:"tags"`
		Trace string   `json:"trace"`
		Name  string   `json:"name"`
	}
	schema := z.Object(
		z.Field("id", z.Int().Min(1)), z.Field("dry", z.Bool().Default(false)), z.Field("tags", z.Array(z.String()).Optional()),
		z.Field("trace", z.String().Default("none")), z.Field("name", z.String()),
	)
	r := newRouter()
	r.PUT("/u/:id", goflow.Procedure().
		Input(schema, goflow.FromQuery("dry", "tags"), goflow.FromHeader("trace", "x-trace-id")).
		Handler(func(_ *goflow.Context, v in) (in, error) { return v, nil }))
	wantBody(t, send(r, "PUT", "/u/7?dry=true&tags=a%26&tags=b", `{"name":"n"}`, "X-Trace-Id", "t1"), 200,
		`{"id":7,"dry":true,"tags":["a\u0026","b"],"trace":"t1","name":"n"}`)
	wantBody(t, send(r, "PUT", "/u/7", `{"name":"n"}`), 200, `{"id":7,"dry":false,"tags":[],"trace":"none","name":"n"}`)
	if got, want := issueList(t, send(r, "PUT", "/u/x?dry=1&dry=0&utm=1&a=2", `{"name":1,"id":9}`, "X-Trace-Id", "a", "X-Trace-Id", "b")),
		"path [id] invalid_type; query [dry] invalid_type; header [x-trace-id] invalid_type; body [name] invalid_type; body [] unrecognized_keys; query [] unrecognized_keys"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	wantProblem(t, send(r, "PUT", "/u/7?dry=%zz", `{"name":"n"}`), 400, "malformed_query")
}

func TestIN7_GetUsesPathAndQuery(t *testing.T) {
	type in struct {
		ID    string `json:"id"`
		Limit int    `json:"limit"`
	}
	schema := z.Object(z.Field("id", z.String()), z.Field("limit", z.Int().Max(50).Default(10)))
	h := func(_ *goflow.Context, v in) (in, error) { return v, nil }
	r := newRouter()
	r.GET("/strict/:id", goflow.Procedure().Input(schema).Handler(h))
	r.GET("/loose/:id", goflow.Procedure().Input(schema.Strip()).Handler(h))
	r.POST("/post/:id", goflow.Procedure().Input(schema, goflow.FromBody("limit")).Handler(h))
	wantBody(t, do(r, "GET", "/strict/a%2Fb?limit=5"), 200, `{"id":"a/b","limit":5}`)
	wantBody(t, send(r, "GET", "/strict/a", `not json`), 200, `{"id":"a","limit":10}`)
	if got := issueList(t, do(r, "GET", "/strict/a?limit=51&utm_source=x")); got != "query [limit] too_big; query [] unrecognized_keys" {
		t.Error(got)
	}
	wantBody(t, do(r, "GET", "/loose/a?utm_source=x"), 200, `{"id":"a","limit":10}`)
	// Nothing comes from the query, so it is ignored.
	wantBody(t, send(r, "POST", "/post/a?utm=1", ""), 200, `{"id":"a","limit":10}`)
}

func TestIN9_IN10_LimitAndContentType(t *testing.T) {
	var calls int
	body := `{"name":"Al","email":"a@b.co"}`
	r := inputRouter(&calls, goflow.WithMaxBodyBytes(int64(len(body))))
	for ct, ok := range map[string]bool{
		"application/json": true, "application/json; charset=utf-8": true, "application/json; charset=UTF-8": true, "application/merge-patch+json": true, "Application/JSON": true,
		"text/plain": false, "application/json; charset=latin1": false, "application/x-www-form-urlencoded": false, "application/jsonp": false, "": false, "a/b/c": false,
	} {
		req := httptest.NewRequest("POST", "/users", strings.NewReader(body))
		req.Header["Content-Type"] = []string{ct}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if ok && w.Code != 200 {
			t.Errorf("%q: %d %s", ct, w.Code, w.Body)
		} else if !ok {
			wantProblem(t, w, 415, "unsupported_media_type")
		}
	}
	wantProblem(t, send(r, "POST", "/users", body+" "), 413, "body_too_large")
	req := httptest.NewRequest("POST", "/users", io.MultiReader(strings.NewReader(body), strings.NewReader(" "))) // no Content-Length
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	wantProblem(t, w, 413, "body_too_large")
}

func TestIN11_EmptyBody(t *testing.T) {
	type in struct {
		Note string `json:"note"`
	}
	h := func(_ *goflow.Context, v in) (in, error) { return v, nil }
	r := newRouter()
	r.POST("/optional", goflow.Procedure().Input(z.Object(z.Field("note", z.String().Default("d")))).Handler(h))
	r.POST("/list", goflow.Procedure().Input(z.Array(z.Int())).Handler(func(_ *goflow.Context, v []int) (int, error) { return len(v), nil }))
	wantBody(t, send(r, "POST", "/optional", ""), 200, `{"note":"d"}`)
	wantProblem(t, send(r, "POST", "/list", ""), 400, "body_required")
	wantBody(t, send(r, "POST", "/list", "[1,2]"), 200, "2")
}

func TestCTX4_AuthenticationBeforeValidation(t *testing.T) {
	var calls int
	auth := func(goflow.HandlerFunc) goflow.HandlerFunc {
		return func(*goflow.Context) error { return goflow.NewError(401, "unauthorized", "Sign in") }
	}
	r := newRouter()
	r.POST("/", goflow.Procedure().Use(auth).Input(createUserSchema).Handler(func(*goflow.Context, createUser) (goflow.None, error) {
		calls++
		return goflow.None{}, nil
	}))
	wantProblem(t, send(r, "POST", "/", `{"bad":`), 401, "unauthorized")
	if calls != 0 {
		t.Error("handler ran")
	}
}

func TestMessagesPerRequest(t *testing.T) {
	var calls int
	r := inputRouter(&calls, goflow.WithMessages(func(c *goflow.Context, iss z.Issue) string {
		if c.Header("Accept-Language") == "de" && iss.Missing {
			return "Pflichtfeld"
		}
		return ""
	}))
	if w := send(r, "POST", "/users", `{"name":"Al"}`, "Accept-Language", "de"); !strings.Contains(w.Body.String(), "Pflichtfeld") {
		t.Errorf("%s", w.Body)
	}
	if w := send(r, "POST", "/users", `{"name":"Al"}`); !strings.Contains(w.Body.String(), "received undefined") {
		t.Errorf("%s", w.Body)
	}
}

func TestOUT_Validation(t *testing.T) {
	var evs []goflow.ErrorEvent
	var checks int
	counted := userOutSchema.Refine(func(userOut) bool { checks++; return true })
	r := newRouter(goflow.WithErrorHook(func(_ *goflow.Context, ev goflow.ErrorEvent) { evs = append(evs, ev) }))
	h := func(c *goflow.Context, _ goflow.None) (userOut, error) {
		if c.Query("missing") != "" {
			return userOut{1, ""}, goflow.NewError(404, "user_not_found", "User not found")
		}
		return userOut{1, c.Query("name")}, nil
	}
	r.GET("/checked", goflow.Procedure().Output(counted).Handler(h))
	r.GET("/unchecked", goflow.Procedure().Handler(h))

	wantBody(t, do(r, "GET", "/checked?name=a"), 200, `{"id":1,"name":"a"}`)
	if checks != 1 {
		t.Errorf("%d checks", checks)
	}
	wantBody(t, do(r, "GET", "/unchecked"), 200, `{"id":1,"name":""}`)        // OUT-1
	wantProblem(t, do(r, "GET", "/checked?missing=1"), 404, "user_not_found") // OUT-4
	if checks != 1 {
		t.Errorf("%d checks after a handler error", checks)
	}

	evs = nil
	w := do(r, "GET", "/checked") // OUT-2, OUT-3
	if p := wantProblem(t, w, 500, "internal"); p.Detail != "An internal error occurred." || strings.Contains(w.Body.String(), "name") || strings.Contains(w.Body.String(), "too_small") {
		t.Errorf("body %s", w.Body)
	}
	if len(evs) != 1 {
		t.Fatalf("%d events", len(evs))
	}
	ze, ok := errors.AsType[*z.Error](evs[0].Err)
	if !ok || len(ze.Issues) != 1 || ze.Issues[0].Path[0] != "name" || !strings.Contains(evs[0].Err.Error(), "output") {
		t.Errorf("event %v", evs[0].Err)
	}
}

func TestOUT7_NilSlice(t *testing.T) {
	r := newRouter()
	r.GET("/", goflow.Procedure().Output(z.Array(userOutSchema)).Handler(func(*goflow.Context, goflow.None) ([]userOut, error) { return nil, nil }))
	wantBody(t, do(r, "GET", "/"), 200, "[]")
}

func TestOutputCannotBeEncoded(t *testing.T) {
	r := newRouter()
	r.GET("/", goflow.Procedure().Handler(func(*goflow.Context, goflow.None) (any, error) { return func() {}, nil }))
	wantProblem(t, do(r, "GET", "/"), 500, "internal")
}

func TestHandlerWritesItsOwnResponse(t *testing.T) {
	var evs int
	r := newRouter(goflow.WithErrorHook(func(*goflow.Context, goflow.ErrorEvent) { evs++ }))
	r.GET("/none", goflow.Procedure().Handler(func(c *goflow.Context, _ goflow.None) (goflow.None, error) {
		return goflow.None{}, c.Text(200, "own")
	}))
	r.GET("/both", goflow.Procedure().Handler(func(c *goflow.Context, _ goflow.None) (string, error) {
		return "value", c.Text(200, "own")
	}))
	wantBody(t, do(r, "GET", "/none"), 200, "own")
	if evs != 0 {
		t.Error("writing a response and returning None is not a failure")
	}
	wantBody(t, do(r, "GET", "/both"), 200, "own")
	if evs != 1 {
		t.Errorf("%d events for a lost value", evs)
	}
}

// Validation errors that a handler gets from its own use of z are not about
// the request, so they must not be sent.
func TestForeignValidationErrorIsInternal(t *testing.T) {
	r := newRouter()
	r.GET("/", goflow.Procedure().Handler(func(*goflow.Context, goflow.None) (goflow.None, error) {
		v, _ := z.Compile[string](z.String())
		_, err := v.Parse([]byte("1"))
		return goflow.None{}, err
	}))
	wantProblem(t, do(r, "GET", "/"), 500, "internal")
}

func TestMalformedQueryAfterMiddlewareReadIt(t *testing.T) {
	peek := func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error { c.Query("a"); return next(c) }
	}
	type in struct {
		A string `json:"a"`
	}
	r := newRouter()
	r.GET("/", goflow.Procedure().Use(peek).Input(z.Object(z.Field("a", z.String()))).
		Handler(func(_ *goflow.Context, v in) (string, error) { return v.A, nil }))
	wantProblem(t, do(r, "GET", "/?a=1&b=%zz"), 400, "malformed_query")
	wantBody(t, do(r, "GET", "/?a=1"), 200, `"1"`)
}

// A schema made from a struct behaves like one written by hand.
func TestSC12_ForInProcedures(t *testing.T) {
	type in struct {
		ID    int64    `json:"id"`
		Tags  []string `json:"tags"`
		Trace *string  `json:"trace"`
		Name  string   `json:"name"`
		Age   *int     `json:"age"`
	}
	type out struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
		Age  *int   `json:"age,omitzero"`
	}
	router := func(input, output z.Schema) *goflow.Router {
		r := newRouter(apiConfig())
		r.PUT("/users/:id", goflow.Procedure().
			Input(input, goflow.FromQuery("tags"), goflow.FromHeader("trace", "X-Trace")).
			Output(output).
			Handler(func(_ *goflow.Context, v in) (out, error) { return out{v.ID, v.Name, v.Age}, nil }))
		if err := r.Finalize(); err != nil {
			t.Fatal(err)
		}
		return r
	}
	fromStruct := router(
		z.For(func(v *in, r *z.Rules) {
			r.Int(&v.ID).Min(1)
			r.String(&v.Trace).Min(3, "Trace is too short")
			r.String(&v.Name).Min(2, "Name is too short")
		}).Meta(z.Meta{ID: "In"}),
		z.For(func(v *out, r *z.Rules) { r.String(&v.Name).Max(3) }).Meta(z.Meta{ID: "Out"}))
	byHand := router(
		z.Object(
			z.Field("id", z.Int().Min(1)),
			z.Field("tags", z.Array(z.String())),
			z.Field("trace", z.String().Min(3, "Trace is too short").Optional()),
			z.Field("name", z.String().Min(2, "Name is too short")),
			z.Field("age", z.Int().Optional()),
		).Meta(z.Meta{ID: "In"}),
		z.Object(z.Field("id", z.Int()), z.Field("name", z.String().Max(3)), z.Field("age", z.Int().Optional())).Meta(z.Meta{ID: "Out"}))

	a, errA := fromStruct.OpenAPI()
	b, errB := byHand.OpenAPI()
	if errA != nil || errB != nil || string(a) != string(b) {
		t.Errorf("documents differ: %v, %v\n%s\n%s", errA, errB, a, b)
	}
	for _, tt := range []struct {
		target, body, trace string
		status              int
	}{
		{"/users/1?tags=a&tags=b", `{"name":"Ada","age":3}`, "abc", 200},
		{"/users/1?tags=a", `{"name":"Ada"}`, "abc", 200},
		{"/users/0", `{"name":"A","age":null,"id":2}`, "x", 422},
		{"/users/x?tags=a&zz=1", `{}`, "abc", 422},
		{"/users/1?tags=a", `{"name":"Grace"}`, "abc", 500}, // the output is refused
	} {
		x := send(fromStruct, "PUT", tt.target, tt.body, "X-Trace", tt.trace)
		y := send(byHand, "PUT", tt.target, tt.body, "X-Trace", tt.trace)
		if x.Code != tt.status || x.Code != y.Code || x.Body.String() != y.Body.String() {
			t.Errorf("%s %s: %d %s, by hand %d %s", tt.target, tt.body, x.Code, x.Body, y.Code, y.Body)
		}
	}
}

func ExampleProcedure() {
	type GetUser struct {
		ID     int64 `json:"id"`
		Expand bool  `json:"expand"`
	}
	type User struct {
		ID   int64  `json:"id"`
		Name string `json:"name"`
	}
	getUser := goflow.Procedure().
		Input(z.Object(
			z.Field("id", z.Int().Min(1, "Unknown user")),
			z.Field("expand", z.Bool().Default(false)),
		)).
		Output(z.Object(z.Field("id", z.Int()), z.Field("name", z.String()))).
		Handler(func(ctx *goflow.Context, in GetUser) (User, error) {
			return User{ID: in.ID, Name: "Ada"}, nil
		})

	api := goflow.New(quiet())
	api.GET("/users/:id", getUser) // id from the path, expand from the query
	for _, target := range []string{"/users/7?expand=true", "/users/0"} {
		w := httptest.NewRecorder()
		api.ServeHTTP(w, httptest.NewRequest("GET", target, nil))
		fmt.Println(w.Code, w.Body)
	}
	// Output:
	// 200 {"id":7,"name":"Ada"}
	// 422 {"title":"Unprocessable Entity","status":422,"detail":"The request is not valid.","code":"validation_failed","errors":[{"code":"too_small","path":["id"],"message":"Unknown user","in":"path","origin":"number","minimum":1,"inclusive":true}]}
}
