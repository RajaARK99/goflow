package zogadapter_test

import (
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	zog "github.com/Oudwins/zog"

	"github.com/RajaARK99/goflow"
	zogadapter "github.com/RajaARK99/goflow/adapters/zog"
)

var quiet = goflow.WithLogger(slog.New(slog.DiscardHandler))

type address struct {
	City string `json:"city"`
	Zip  *int   `json:"zip,omitempty"`
}

type signup struct {
	ID    int64     `json:"id"`
	Email string    `json:"email"`
	Age   int       `json:"age"`
	Tags  []string  `json:"tags"`
	Homes []address `json:"homes"`
	Ratio float64   `json:"ratio"`
	Dry   bool      `json:"dry"`
}

func schema() *zog.StructSchema {
	return zog.Struct(zog.Shape{
		"ID":    zog.Int64().GTE(1).Required(),
		"Email": zog.String().Email().Required(),
		"Age":   zog.Int().GTE(18).Required(zog.Message("Age is required")),
		"Tags":  zog.Slice(zog.String().Min(2)).Max(3),
		"Homes": zog.Slice(zog.Struct(zog.Shape{"City": zog.String().Min(2).Required(), "Zip": zog.Ptr(zog.Int())})),
		"Ratio": zog.Float64().Default(0.5),
		"Dry":   zog.Bool(),
	}).Strict()
}

func router(t testing.TB) *goflow.Router {
	t.Helper()
	r := goflow.New(quiet, goflow.WithOpenAPI(goflow.OpenAPIConfig{Path: "/openapi.json", Title: "T", Version: "1"}))
	s := zogadapter.Struct[signup](schema())
	r.PUT("/signups/:id", goflow.Procedure().OperationID("put").InputExternal(s, goflow.FromQuery("dry")).OutputExternal(s).
		Handler(func(c *goflow.Context, in signup) (signup, error) {
			if c.Header("X-Break") != "" {
				in.Age = 1
			}
			return in, nil
		}))
	if err := r.Finalize(); err != nil {
		t.Fatal(err)
	}
	return r
}

func put(r *goflow.Router, target, body string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("PUT", target, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if len(header) > 0 {
		req.Header.Set(header[0], header[1])
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestInputAndOutput(t *testing.T) {
	r := router(t)
	w := put(r, "/signups/9007199254740993?dry=true", `{"email":"a@b.co","age":20,"tags":["ab"],"homes":[{"city":"Rome","zip":0}]}`)
	if want := `{"id":9007199254740993,"email":"a@b.co","age":20,"tags":["ab"],"homes":[{"city":"Rome","zip":0}],"ratio":0.5,"dry":true}`; w.Code != 200 || w.Body.String() != want {
		t.Errorf("%d %s\nwant %s", w.Code, w.Body, want)
	}
	// Zero values in the output are not missing.
	if w := put(r, "/signups/1", `{"email":"a@b.co","age":18,"ratio":0}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"ratio":0,"dry":false`) {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	if w := put(r, "/signups/1", `{"email":"a@b.co","age":18}`, "X-Break", "1"); w.Code != 500 || strings.Contains(w.Body.String(), "age") {
		t.Errorf("invalid output: %d %s", w.Code, w.Body)
	}
}

func TestIssues(t *testing.T) {
	r := router(t)
	w := put(r, "/signups/x", `{"email":"nope","tags":["ab","c"],"homes":[{"city":"R"}],"zz":1}`)
	var p struct {
		Errors []struct {
			In, Code, Message string
			Path              []any
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != 422 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	var got []string
	for _, e := range p.Errors {
		b, _ := json.Marshal(e.Path)
		got = append(got, e.In+" "+string(b)+" "+e.Code)
	}
	want := []string{`body [] zog.unrecognized_keys`, `body ["age"] zog.required`, `body ["email"] zog.email`, `body ["homes",0,"city"] zog.min`, `path ["id"] zog.coerce`, `body ["tags",1] zog.min`}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if !strings.Contains(w.Body.String(), "Age is required") {
		t.Errorf("custom message is lost: %s", w.Body)
	}
	for _, body := range []string{`{"email":"a@b.co","age":20,"age":1}`, `[1]`, `{"id":5,"email":"a@b.co","age":20}`} {
		if w := put(r, "/signups/1", body); w.Code != 400 && w.Code != 422 {
			t.Errorf("%s: %d", body, w.Code)
		}
	}
}

func TestNestedNames(t *testing.T) {
	type inner struct {
		PostCode int `json:"post_code"`
	}
	type in struct {
		Home   inner     `json:"home_address"`
		Second *inner    `json:"second"`
		Lists  [][]inner `json:"lists"`
	}
	i := func() *zog.StructSchema { return zog.Struct(zog.Shape{"PostCode": zog.Int().Required()}).Strict() }
	s := zogadapter.Struct[in](zog.Struct(zog.Shape{"Home": i(), "Second": zog.Ptr(i()), "Lists": zog.Slice(zog.Slice(i()))}).Strict())
	var got in
	if err := s.DecodeJSON([]byte(`{"home_address":{"post_code":1},"second":{"post_code":2},"lists":[[{"post_code":3}],[]]}`), &got); err != nil {
		t.Fatal(err)
	}
	if got.Home.PostCode != 1 || got.Second.PostCode != 2 || got.Lists[0][0].PostCode != 3 {
		t.Errorf("%+v", got)
	}
	err := s.DecodeJSON([]byte(`{"home_address":{"PostCode":1}}`), &got)
	if err == nil || !strings.Contains(err.Error(), "home_address.post_code") {
		t.Errorf("%v", err)
	}
}

func TestBind(t *testing.T) {
	type other struct {
		Name string `json:"name"`
	}
	for name, ep := range map[string]*goflow.Endpoint{
		"another type":  goflow.Procedure().InputExternal(zogadapter.Struct[signup](schema())).Handler(func(*goflow.Context, other) (int, error) { return 0, nil }),
		"missing field": goflow.Procedure().InputExternal(zogadapter.Struct[other](schema())).Handler(func(*goflow.Context, other) (int, error) { return 0, nil }),
		"nil schema":    goflow.Procedure().InputExternal(zogadapter.Struct[other](nil)).Handler(func(*goflow.Context, other) (int, error) { return 0, nil }),
		"not a struct":  goflow.Procedure().InputExternal(zogadapter.Struct[int](schema())).Handler(func(*goflow.Context, int) (int, error) { return 0, nil }),
	} {
		r := goflow.New()
		r.POST("/", ep)
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), "zog") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestDocument(t *testing.T) {
	r := router(t)
	b, err := r.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"name":"id","in":"path","required":true,"schema":{"minimum":1,"type":"integer"}`, `"age":{"minimum":18,"type":"integer"}`, `"additionalProperties":false`, `"format":"email"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("no %s in\n%s", want, b)
		}
	}

	type in struct {
		A string `json:"a"`
	}
	loose := goflow.New(quiet, goflow.WithOpenAPI(goflow.OpenAPIConfig{Title: "T", Version: "1"}))
	loose.POST("/", goflow.Procedure().InputExternal(zogadapter.Struct[in](zog.Struct(zog.Shape{
		"A": zog.String().Trim().Match(regexp.MustCompile(`(?i)^a`)).HasPrefix("a").TestFunc(func(*string, zog.Ctx) bool { return true }),
	}))).Handler(func(*goflow.Context, in) (int, error) { return 0, nil }))
	var all []string
	for _, d := range loose.Diagnostics() {
		all = append(all, d.Message)
	}
	for _, want := range []string{"not Strict", "transform", "a custom test", `"prefix"`, "converted", "(?i)^a"} {
		if !strings.Contains(strings.Join(all, "\n"), want) {
			t.Errorf("no diagnostic about %s in\n%s", want, strings.Join(all, "\n"))
		}
	}
}

func TestConcurrentUse(t *testing.T) {
	r := router(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 200 {
				if w := put(r, "/signups/1", `{"email":"a@b.co","age":20,"homes":[{"city":"Rome"}]}`); w.Code != 200 {
					t.Errorf("%d %s", w.Code, w.Body)
				}
				if w := put(r, "/signups/1", `{"email":"x"}`); w.Code != 422 {
					t.Errorf("%d %s", w.Code, w.Body)
				}
			}
		})
	}
	wg.Wait()
}
