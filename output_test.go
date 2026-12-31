package goflow_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

type ident struct {
	ID int64 `json:"id"`
}

func TestCHECK1(t *testing.T) {
	var log []string
	forbidden := goflow.NewError(403, "forbidden", "Not yours")
	r := newRouter()
	r.GET("/:id", goflow.Procedure().Use(recorder(&log, "mw")).Input(z.For[ident]()).
		Check(func(c *goflow.Context, in ident) error { log = append(log, "first"); return nil }).
		Check(func(c *goflow.Context, in ident) error {
			log = append(log, "second")
			if in.ID != 7 {
				return forbidden
			}
			return nil
		}).
		Handler(func(c *goflow.Context, in ident) (goflow.None, error) {
			log = append(log, "handler")
			return goflow.None{}, nil
		}))
	if w := do(r, "GET", "/7"); w.Code != 204 || strings.Join(log, " ") != "mw> first second handler <mw" {
		t.Errorf("%d %v", w.Code, log)
	}
	log = nil
	wantProblem(t, do(r, "GET", "/8"), 403, "forbidden")
	if strings.Join(log, " ") != "mw> first second <mw" {
		t.Errorf("%v", log)
	}
	log = nil
	if do(r, "GET", "/x"); strings.Join(log, " ") != "mw> <mw" {
		t.Errorf("a check ran for invalid input: %v", log)
	}
}

type textDoc struct {
	Body    string  `json:"body"`
	ETag    string  `json:"etag"`
	Version int     `json:"version"`
	Old     bool    `json:"old"`
	Next    *string `json:"next,omitzero"`
	Prev    *string `json:"prev"`
}

func TestOUTH1_Headers(t *testing.T) {
	schema := z.For(func(d *textDoc, r *z.Rules) { r.String(&d.Prev).Nullable() })
	headers := []goflow.OutputOption{goflow.ToHeader("etag", "ETag"), goflow.ToHeader("version", "x-version"), goflow.ToHeader("old", "X-Old"), goflow.ToHeader("next", "X-Next"), goflow.ToHeader("prev", "X-Prev")}
	out := textDoc{Body: `a"é`, ETag: `"é1"`, Version: 3}
	for name, opts := range map[string][]goflow.OutputOption{"checked": headers, "document only": append(slices.Clone(headers), goflow.DocumentOnly())} {
		r := newRouter()
		r.GET("/", goflow.Procedure().Output(schema, opts...).Handler(func(*goflow.Context, goflow.None) (textDoc, error) { return out, nil }))
		w := do(r, "GET", "/")
		wantBody(t, w, 200, `{"body":"a\"é"}`)
		h := w.Header()
		if h.Get("ETag") != `"é1"` || h.Get("X-Version") != "3" || h.Get("X-Old") != "false" || h.Values("X-Next") != nil || h.Values("X-Prev") != nil {
			t.Errorf("%s: %v", name, h)
		}
		out.ETag = "a\r\nSet-Cookie: x=1"
		w = do(r, "GET", "/")
		wantProblem(t, w, 500, "internal")
		if w.Header().Get("Set-Cookie") != "" {
			t.Error("a header was injected")
		}
		out.ETag = `"é1"`
	}
}

type report struct {
	Text string `json:"text"`
}
type job struct {
	Wait int `json:"wait"`
}

func TestRESP1_SeveralResponses(t *testing.T) {
	outputs := map[string]any{
		"report": report{"done"}, "job": job{5}, "none": goflow.None{}, "bad": report{""}, "other": 1, "nil": nil,
	}
	r := newRouter()
	r.GET("/:what", goflow.Procedure().Input(z.Object(z.Field("what", z.String()))).
		Responses(
			goflow.On[report](200, z.For(func(v *report, r *z.Rules) { r.String(&v.Text).Min(1) })),
			goflow.On[job](202, z.For[job](), goflow.ToHeader("wait", "Retry-After")),
			goflow.On[goflow.None](204, nil),
		).
		Handler(func(_ *goflow.Context, in map[string]string) (any, error) { return outputs[in["what"]], nil }))
	wantBody(t, do(r, "GET", "/report"), 200, `{"text":"done"}`)
	w := do(r, "GET", "/job")
	if wantBody(t, w, 202, `{}`); w.Header().Get("Retry-After") != "5" {
		t.Errorf("%v", w.Header())
	}
	wantBody(t, do(r, "GET", "/none"), 204, "")
	for _, target := range []string{"/bad", "/other", "/nil"} {
		wantProblem(t, do(r, "GET", target), 500, "internal")
	}
}

func TestStage5Mistakes(t *testing.T) {
	p := goflow.Procedure
	h := func(*goflow.Context, goflow.None) (textDoc, error) { return textDoc{}, nil }
	any1 := func(*goflow.Context, goflow.None) (any, error) { return nil, nil }
	doc := z.For(func(d *textDoc, r *z.Rules) { r.String(&d.Prev).Nullable() })
	list := z.Object(z.Field("a", z.Array(z.String())))
	for want, ep := range map[string]*goflow.Endpoint{
		"a check takes a goflow_test.ident, but the input of the handler is a goflow.None": p().Check(func(*goflow.Context, ident) error { return nil }).Handler(h),
		"a check is nil":          p().Check((func(*goflow.Context, goflow.None) error)(nil)).Handler(h),
		`no field "zz"`:           p().Output(doc, goflow.ToHeader("zz", "X")).Handler(h),
		"invalid header name":     p().Output(doc, goflow.ToHeader("etag", "a b")).Handler(h),
		"Content-Type cannot":     p().Output(doc, goflow.ToHeader("etag", "content-type")).Handler(h),
		"have the header X":       p().Output(doc, goflow.ToHeader("etag", "X"), goflow.ToHeader("body", "x")).Handler(h),
		"cannot be an Array":      p().Output(list, goflow.ToHeader("a", "X")).Handler(func(*goflow.Context, goflow.None) (map[string][]string, error) { return nil, nil }),
		"that is an Object":       p().Output(z.String(), goflow.ToHeader("a", "X")).Handler(func(*goflow.Context, goflow.None) (string, error) { return "", nil }),
		"replaces Output":         p().Status(201).Responses(goflow.On[report](200, z.For[report]())).Handler(any1),
		"must be an interface":    p().Responses(goflow.On[report](200, z.For[report]())).Handler(h),
		"called twice":            p().Responses(goflow.On[report](200, z.For[report]())).Responses(goflow.On[job](200, z.For[job]())).Handler(any1),
		"needs a response":        p().Responses().Handler(any1),
		"not made by On":          p().Responses(goflow.Response{}).Handler(any1),
		"needs a schema":          p().Responses(goflow.On[report](200, nil)).Handler(any1),
		"does not implement":      p().Responses(goflow.On[report](200, z.For[report]())).Handler(func(*goflow.Context, goflow.None) (error, error) { return nil, nil }),
		"name the type":           p().Responses(goflow.On[any](200, z.Any())).Handler(any1),
		"has the same status":     p().Responses(goflow.On[report](200, z.For[report]()), goflow.On[job](200, z.For[job]())).Handler(any1),
		"also has the type":       p().Responses(goflow.On[report](200, z.For[report]()), goflow.On[report](201, z.For[report]())).Handler(any1),
		"404 is not a success":    p().Responses(goflow.On[report](404, z.For[report]())).Handler(any1),
		"response 200: output: z": p().Responses(goflow.On[report](200, z.For[job]())).Handler(any1),
		"status 204 has no body":  p().Responses(goflow.On[report](204, z.For[report]())).Handler(any1),
	} {
		r := newRouter()
		r.GET("/", ep)
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}

func TestDocumentOfSeveralResponses(t *testing.T) {
	r := newRouter(apiConfig())
	r.GET("/", goflow.Procedure().
		Responses(goflow.On[job](202, z.For[job]().Meta(z.Meta{ID: "Job"}), goflow.ToHeader("wait", "Retry-After")), goflow.On[report](200, z.For[report]()), goflow.On[goflow.None](204, nil)).
		Handler(func(*goflow.Context, goflow.None) (any, error) { return nil, nil }))
	b, err := r.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	const want = `"responses":{"200":{"description":"OK","content":{"application/json":{"schema":{"type":"object","properties":{"text":{"type":"string"}},"required":["text"],"additionalProperties":false}}}},` +
		`"202":{"description":"Accepted","headers":{"Retry-After":{"required":true,"schema":{"type":"integer","format":"int64","minimum":-9007199254740991,"maximum":9007199254740991}}},"content":{"application/json":{"schema":{"$ref":"#/components/schemas/JobBody"}}}},` +
		`"204":{"description":"No Content"},`
	if !strings.Contains(string(b), want) {
		t.Errorf("%s", b)
	}
}

func TestOA12_SpecVersion(t *testing.T) {
	build := func(version string, strict bool) *goflow.Router {
		r := newRouter(apiConfig(func(c *goflow.OpenAPIConfig) {
			c.SpecVersion, c.Strict = version, strict
			c.SecuritySchemes = map[string]goflow.SecurityScheme{"o": {Type: "oauth2", Flows: &goflow.OAuthFlows{DeviceAuthorization: &goflow.OAuthFlow{DeviceAuthorizationURL: "https://a", TokenURL: "https://a"}}}}
		}))
		none := goflow.Procedure().Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil })
		r.GET("/a", none)
		r.Handle("QUERY", "/a", none)
		r.Handle("PURGE", "/a", none)
		return r
	}
	for version, full := range map[string]string{"": "3.2.1", "3.2": "3.2.1", "3.1": "3.1.1"} {
		r := build(version, false)
		b, err := r.OpenAPI()
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			OpenAPI string
			Paths   map[string]map[string]any
		}
		json.Unmarshal(b, &doc)
		left := 0
		for _, d := range r.Diagnostics() {
			if d.Code == "needs_openapi_3_2" {
				left++
			}
		}
		old := version == "3.1"
		if doc.OpenAPI != full || (len(doc.Paths["/a"]) == 1) != old || (left == 3) != old || strings.Contains(string(b), "deviceAuthorization") == old {
			t.Errorf("%q: %d left out, %s", version, left, b)
		}
	}
	if err := build("3.1", true).Finalize(); err == nil {
		t.Error("strict")
	}
	if err := build("3.0", false).Finalize(); err == nil || !strings.Contains(err.Error(), "SpecVersion") {
		t.Errorf("%v", err)
	}
}
