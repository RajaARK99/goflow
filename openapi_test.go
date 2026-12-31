package goflow_test

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

func apiConfig(change ...func(*goflow.OpenAPIConfig)) goflow.Option {
	cfg := goflow.OpenAPIConfig{Path: "/openapi.json", Title: "Users API", Version: "1.0.0"}
	for _, f := range change {
		f(&cfg)
	}
	return goflow.WithOpenAPI(cfg)
}

type object = map[string]any

// at walks a decoded document. Keys are separated by "|", since they may
// contain slashes.
func at(t testing.TB, doc any, path string) any {
	t.Helper()
	for _, k := range strings.Split(path, "|") {
		m, ok := doc.(object)
		if !ok || m[k] == nil {
			t.Fatalf("there is no %q in %s", k, path)
		}
		doc = m[k]
	}
	return doc
}

func text2(v any) string { b, _ := json.Marshal(v); return string(b) }

func document(t testing.TB, r *goflow.Router) object {
	t.Helper()
	b, err := r.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc object
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

var (
	errTaken  = goflow.NewError(409, "email_taken", "Email is taken")
	errLocked = goflow.NewError(409, "locked", "Account is locked")

	roleSchema   = z.Enum([]string{"admin", "member"}).Meta(z.Meta{ID: "Role"})
	apiUser      = z.Object(z.Field("id", z.Int()), z.Field("name", z.String().Min(1))).Meta(z.Meta{ID: "User"})
	apiNewUser   = z.Object(z.Field("name", z.String().Min(2)), z.Field("email", z.Email()), z.Field("role", roleSchema.Default("member"))).Meta(z.Meta{ID: "CreateUser"})
	apiListInput = z.Object(z.Field("id", z.Int().Describe("The team")), z.Field("tags", z.Array(z.String()).Optional()), z.Field("trace", z.String().Optional()))
)

type listIn struct {
	ID    int64    `json:"id"`
	Tags  []string `json:"tags"`
	Trace string   `json:"trace"`
}

// exampleAPI uses most features of the generator.
func exampleAPI(opts ...goflow.Option) *goflow.Router {
	r := newRouter(append([]goflow.Option{apiConfig(func(c *goflow.OpenAPIConfig) {
		c.Description = "Manages users."
		c.Servers = []string{"https://api.example.com"}
		c.SecuritySchemes = map[string]goflow.SecurityScheme{
			"bearerAuth": {Type: "http", Scheme: "bearer", BearerFormat: "JWT"},
			"apiKey":     {Type: "apiKey", In: "header", Name: "X-API-Key"},
		}
		c.Security = []string{"bearerAuth"}
	})}, opts...)...)
	users := r.Group("/users")
	users.POST("/", goflow.Procedure().Summary("Create a user").Description("Long text.").Tags("users", "admin").
		OperationID("createUser").Input(apiNewUser).Output(apiUser).Status(201).Errors(errTaken, errLocked).Security("bearerAuth", "apiKey").
		Handler(func(*goflow.Context, createUser) (userOut, error) { return userOut{1, "a"}, nil }))
	users.PUT("/:id", goflow.Procedure().Deprecated().Tags("users").
		Input(apiNewUser.Extend(z.Field("id", z.Int())).Meta(z.Meta{ID: "UpdateUser"})).
		Handler(func(*goflow.Context, struct {
			createUser
			ID int64 `json:"id"`
		}) (goflow.None, error) {
			return goflow.None{}, nil
		}))
	r.GET("/teams/:id/users", goflow.Procedure().Security().Input(apiListInput, goflow.FromHeader("trace", "X-Trace-Id")).
		Output(z.Array(apiUser)).Handler(func(*goflow.Context, listIn) ([]userOut, error) { return nil, nil }))
	r.GET("/raw/:file/*rest", text("x"))
	r.GET("/health", text("ok"), goflow.Hidden())
	r.Handle("QUERY", "/search", goflow.Procedure().Handler(func(*goflow.Context, map[string]any) (int, error) { return 1, nil }))
	r.Handle("PURGE", "/search", goflow.Procedure().Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }))
	return r
}

func TestOA2_PathsAndMethods(t *testing.T) {
	doc := document(t, exampleAPI())
	if doc["openapi"] != "3.2.1" || at(t, doc, "info|title") != "Users API" || at(t, doc, "info|description") != "Manages users." {
		t.Errorf("header: %v", doc)
	}
	var got []string
	for p, item := range at(t, doc, "paths").(object) {
		for m := range item.(object) {
			got = append(got, m+" "+p)
		}
	}
	slices.Sort(got)
	want := []string{"additionalOperations /search", "get /raw/{file}/{rest}", "get /teams/{id}/users", "post /users", "put /users/{id}", "query /search"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
	at(t, doc, "paths|/search|additionalOperations|PURGE|responses|204")
}

func TestOA3_ParametersAndBodies(t *testing.T) {
	doc := document(t, exampleAPI())
	if got, want := text2(at(t, doc, "paths|/teams/{id}/users|get|parameters")),
		`[{"description":"The team","in":"path","name":"id","required":true,"schema":{"description":"The team","format":"int64","maximum":9007199254740991,"minimum":-9007199254740991,"type":"integer"}},{"in":"query","name":"tags","schema":{"items":{"type":"string"},"type":"array"}},{"in":"header","name":"X-Trace-Id","schema":{"type":"string"}}]`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	post := at(t, doc, "paths|/users|post")
	if got := text2(at(t, post, "requestBody")); got != `{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/CreateUser"}}},"required":true}` {
		t.Error(got)
	}
	if post.(object)["parameters"] != nil {
		t.Error("POST has parameters")
	}
	if got := text2(at(t, doc, "paths|/users/{id}|put|requestBody|content|application/json|schema")); got != `{"$ref":"#/components/schemas/UpdateUserBody"}` {
		t.Error(got)
	}
	if got := text2(at(t, doc, "components|schemas|UpdateUserBody|required")); got != `["name","email"]` {
		t.Error(got)
	}
	if got := text2(at(t, doc, "paths|/raw/{file}/{rest}|get|parameters")); got != `[{"in":"path","name":"file","required":true,"schema":{"type":"string"}},{"in":"path","name":"rest","required":true,"schema":{"type":"string"},"x-goflow-wildcard":true}]` {
		t.Error(got)
	}
}

func TestOA4_OperationsAndResponses(t *testing.T) {
	doc := document(t, exampleAPI())
	post := at(t, doc, "paths|/users|post").(object)
	if post["operationId"] != "createUser" || post["summary"] != "Create a user" || post["description"] != "Long text." || text2(post["tags"]) != `["users","admin"]` {
		t.Errorf("%v", post)
	}
	if got := text2(at(t, post, "responses|201|content|application/json|schema")); got != `{"$ref":"#/components/schemas/User"}` {
		t.Error(got)
	}
	var codes []string
	for code := range at(t, post, "responses").(object) {
		codes = append(codes, code)
	}
	slices.Sort(codes)
	if got := strings.Join(codes, " "); got != "201 400 408 409 413 415 422 default" {
		t.Errorf("responses %s", got)
	}
	if got := text2(at(t, post, "responses|409")); got != `{"content":{"application/problem+json":{"schema":{"$ref":"#/components/schemas/Problem","properties":{"code":{"enum":["email_taken","locked"]}}}}},"description":"Email is taken; Account is locked"}` {
		t.Error(got)
	}
	if got := text2(post["security"]); got != `[{"bearerAuth":[]},{"apiKey":[]}]` {
		t.Error(got)
	}
	put := at(t, doc, "paths|/users/{id}|put").(object)
	if put["deprecated"] != true || put["operationId"] != "putUsersById" || put["security"] != nil {
		t.Errorf("%v", put)
	}
	get := at(t, doc, "paths|/teams/{id}/users|get").(object)
	if text2(get["security"]) != "[]" || at(t, get, "responses").(object)["413"] != nil {
		t.Errorf("%v", get)
	}
	if got := text2(doc["tags"]); got != `[{"name":"users"},{"name":"admin"}]` {
		t.Error(got)
	}
	if got := text2(at(t, doc, "components|securitySchemes")); got != `{"apiKey":{"in":"header","name":"X-API-Key","type":"apiKey"},"bearerAuth":{"bearerFormat":"JWT","scheme":"bearer","type":"http"}}` {
		t.Error(got)
	}
	if text2(doc["security"]) != `[{"bearerAuth":[]}]` || text2(doc["servers"]) != `[{"url":"https://api.example.com"}]` {
		t.Errorf("%v %v", doc["security"], doc["servers"])
	}
	at(t, doc, "components|schemas|Problem|properties|code")
	at(t, doc, "components|schemas|Issue|properties|path")
}

func TestOpenAPIErrors(t *testing.T) {
	none := func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }
	p := goflow.Procedure
	other := z.Object(z.Field("x", z.Any())).Meta(z.Meta{ID: "User"})
	for name, tt := range map[string]struct {
		cfg  func(*goflow.OpenAPIConfig)
		add  func(r *goflow.Router)
		want string
	}{
		"title":         {cfg: func(c *goflow.OpenAPIConfig) { c.Title = "" }, want: "Title"},
		"version":       {cfg: func(c *goflow.OpenAPIConfig) { c.Version = "" }, want: "Version"},
		"endpoint path": {cfg: func(c *goflow.OpenAPIConfig) { c.Path = "openapi" }, want: "openapi"},
		"oauth2": {cfg: func(c *goflow.OpenAPIConfig) {
			c.SecuritySchemes = map[string]goflow.SecurityScheme{"o": {Type: "oauth2"}}
		}, want: "Flows"},
		"scheme type": {cfg: func(c *goflow.OpenAPIConfig) { c.SecuritySchemes = map[string]goflow.SecurityScheme{"o": {Type: "zz"}} }, want: "zz"},
		"apiKey": {cfg: func(c *goflow.OpenAPIConfig) {
			c.SecuritySchemes = map[string]goflow.SecurityScheme{"o": {Type: "apiKey"}}
		}, want: "Name"},
		"global scheme":  {cfg: func(c *goflow.OpenAPIConfig) { c.Security = []string{"nope"} }, want: "nope"},
		"route conflict": {add: func(r *goflow.Router) { r.GET("/openapi.json", text("")) }, want: "/openapi.json"},
		"unknown scheme": {add: func(r *goflow.Router) { r.GET("/a", p().Security("nope").Handler(none)) }, want: "nope"},
		"operation ID": {add: func(r *goflow.Router) {
			r.GET("/a", p().OperationID("x").Handler(none))
			r.GET("/b", p().OperationID("x").Handler(none))
		}, want: `"x"`},
		"component": {add: func(r *goflow.Router) {
			r.GET("/a", p().Output(apiUser).Handler(func(*goflow.Context, goflow.None) (userOut, error) { return userOut{}, nil }))
			r.GET("/b", p().Output(other).Handler(func(*goflow.Context, goflow.None) (map[string]any, error) { return nil, nil }))
		}, want: `"User"`},
		"reserved": {add: func(r *goflow.Router) {
			r.GET("/a", p().Output(z.String().Meta(z.Meta{ID: "Problem"})).Handler(func(*goflow.Context, goflow.None) (string, error) { return "", nil }))
		}, want: "Problem"},
		"same template": {add: func(r *goflow.Router) { r.GET("/f/:id", text("")); r.GET("/f/*rest", text("")) }, want: "/f/{rest}"},
		"error status":  {add: func(r *goflow.Router) { r.GET("/a", p().Errors(goflow.NewError(200, "x", "")).Handler(none)) }, want: "200"},
		"nil error":     {add: func(r *goflow.Router) { r.GET("/a", p().Errors(nil).Handler(none)) }, want: "nil"},
	} {
		cfg := tt.cfg
		if cfg == nil {
			cfg = func(*goflow.OpenAPIConfig) {}
		}
		r := newRouter(apiConfig(cfg))
		if tt.add != nil {
			tt.add(r)
		}
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%s: error %v, want mention of %q", name, err, tt.want)
		}
	}
	// Without a document these are not mistakes.
	r := newRouter()
	r.GET("/f/:id", text(""))
	r.GET("/f/*rest", text(""))
	finalize(t, r)
	if _, err := r.OpenAPI(); err == nil {
		t.Error("OpenAPI without configuration")
	}
}

func TestOA7_DiagnosticsAndStrict(t *testing.T) {
	codes := func(r *goflow.Router) string {
		var out []string
		for _, d := range r.Diagnostics() {
			out = append(out, d.Code)
			if d.Route == "" || d.Message == "" {
				t.Errorf("incomplete: %+v", d)
			}
		}
		slices.Sort(out)
		return strings.Join(slices.Compact(out), " ")
	}
	r := exampleAPI()
	finalize(t, r)
	if got := codes(r); got != "missing_input_schema missing_metadata missing_output_schema wildcard_path" {
		t.Errorf("diagnostics %s", got)
	}
	refined := func(strict bool) *goflow.Router {
		r := newRouter(apiConfig(func(c *goflow.OpenAPIConfig) { c.Strict = strict }))
		r.GET("/:a", goflow.Procedure().Input(z.Object(z.Field("a", z.String().Trim())).Refine(func(any) bool { return true })).
			Handler(func(*goflow.Context, struct {
				A string `json:"a"`
			}) (goflow.None, error) {
				return goflow.None{}, nil
			}))
		return r
	}
	if got := codes(refined(false)); got != "transform unrepresentable_refinement" {
		t.Errorf("diagnostics %s", got)
	}
	if err := refined(true).Finalize(); err == nil || !strings.Contains(err.Error(), "custom rule") || !strings.Contains(err.Error(), "GET /:a") {
		t.Errorf("strict: %v", err)
	}
}

func TestOA9_Deterministic(t *testing.T) {
	first, err := exampleAPI().OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	for range 20 {
		if b, _ := exampleAPI().OpenAPI(); string(b) != string(first) {
			t.Fatal("documents differ")
		}
	}
}

func TestOA10_Endpoint(t *testing.T) {
	var log []string
	r := exampleAPI()
	r.Use(recorder(&log, "global"))
	want, err := r.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	w := do(r, "GET", "/openapi.json")
	wantBody(t, w, 200, string(want))
	etag := w.Header().Get("ETag")
	if w.Header().Get("Content-Type") != "application/json" || !strings.HasPrefix(etag, `"`) || len(log) != 2 {
		t.Errorf("headers %v, middleware %v", w.Header(), log)
	}
	for match, status := range map[string]int{etag: 304, `"x", W/` + etag: 304, "*": 304, `"x"`: 200} {
		req := httptest.NewRequest("GET", "/openapi.json", nil)
		req.Header.Set("If-None-Match", match)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != status || status == 304 && (w.Body.Len() != 0 || w.Header().Get("ETag") != etag) {
			t.Errorf("If-None-Match %s: %d", match, w.Code)
		}
	}
	want[0] = 'X' // the caller's copy
	if do(r, "GET", "/openapi.json").Body.Bytes()[0] != '{' {
		t.Error("OpenAPI returned the internal buffer")
	}

	private := newRouter(apiConfig(func(c *goflow.OpenAPIConfig) { c.Path = "" }))
	private.GET("/a", text(""))
	document(t, private)
	wantProblem(t, do(private, "GET", "/openapi.json"), 404, "not_found")
}

func TestOUT6_DocumentOnly(t *testing.T) {
	r := newRouter(apiConfig())
	h := func(*goflow.Context, goflow.None) (userOut, error) { return userOut{1, ""}, nil }
	r.GET("/a", goflow.Procedure().Output(apiUser, goflow.DocumentOnly()).Handler(h))
	wantBody(t, do(r, "GET", "/a"), 200, `{"id":1,"name":""}`)
	at(t, document(t, r), "components|schemas|User")
	r = newRouter()
	r.GET("/a", goflow.Procedure().Output(apiNewUser, goflow.DocumentOnly()).Handler(h))
	if r.Finalize() == nil {
		t.Error("a documented schema must still fit the type")
	}
}

func TestCustomErrorHandlerIsReported(t *testing.T) {
	r := newRouter(apiConfig(), goflow.WithErrorHandler(func(*goflow.Context, *goflow.Error) {}))
	if d := r.Diagnostics(); len(d) != 1 || d[0].Code != "custom_error_handler" {
		t.Errorf("%+v", d)
	}
}

func TestEachLimitationIsReportedOnce(t *testing.T) {
	type in struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	fields := []z.FieldDef{z.Field("name", z.String().Trim())}
	h := func(*goflow.Context, map[string]any) (goflow.None, error) { return goflow.None{}, nil }
	r := newRouter(apiConfig())
	r.POST("/a", goflow.Procedure().Input(z.Object(fields...).Meta(z.Meta{ID: "A"})).Handler(h))
	r.POST("/b/:id", goflow.Procedure().Input(z.Object(append(fields, z.Field("id", z.String().Trim()))...).Meta(z.Meta{ID: "B"})).
		Handler(func(*goflow.Context, in) (goflow.None, error) { return goflow.None{}, nil }))
	var got []string
	for _, d := range r.Diagnostics() {
		where, _, _ := strings.Cut(d.Message, ":")
		got = append(got, d.Route+" "+where)
	}
	if want := []string{"POST /a A.name", "POST /b/:id BBody.name", "POST /b/:id id"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}
