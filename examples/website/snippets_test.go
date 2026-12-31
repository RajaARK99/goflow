package website

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

const (
	content   = "../../website/content"
	minBlocks = 60

	// The HMAC-SHA256 of "x" with the key "secret".
	signature = "117eca332f7e13ccb8e4574e4f33daa212a9231353670c2b8b4797df0bb77afa"
)

// flat removes the indentation, which differs between the website and the code.
func flat(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, "\n")
}

func readAll(t *testing.T, dir string, extensions ...string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil || !slices.Contains(extensions, filepath.Ext(path)) {
			return err
		}
		b, err := os.ReadFile(path)
		files[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// goSamples turns the Go samples of the home page into blocks of Markdown.
func goSamples(ts string) string {
	ts = strings.ReplaceAll(ts, "\r\n", "\n")
	var blocks strings.Builder
	for _, m := range regexp.MustCompile("(?s)lang: 'go',\\s+code: `(.*?)`,\n").FindAllStringSubmatch(ts, -1) {
		blocks.WriteString("```go\n" + m[1] + "\n```\n")
	}
	return blocks.String()
}

// Every Go and SQL block of the website is part of an example, so it compiles.
func TestWebsiteMatchesTheExamples(t *testing.T) {
	var code strings.Builder
	for _, source := range readAll(t, "..", ".go", ".sql") {
		code.WriteString(flat(source) + "\n")
	}
	fence := regexp.MustCompile("(?s)```(?:go|sql)[^\n]*\n(.*?)\n[ \t]*```")
	found := 0
	pages := readAll(t, content, ".mdx")
	home := "../../website/src/components/home/samples.ts"
	b, err := os.ReadFile(home)
	if err != nil {
		t.Fatal(err)
	}
	pages[home] = goSamples(string(b))
	for page, text := range pages {
		for _, block := range fence.FindAllStringSubmatch(strings.ReplaceAll(text, "\r\n", "\n"), -1) {
			found++
			// A block may show parts that are not next to each other.
			for part := range strings.SplitSeq(flat(block[1]), "\n\n") {
				if !strings.Contains(code.String(), part) {
					t.Errorf("%s: not in any example:\n%s", page, part)
				}
			}
		}
	}
	if found < minBlocks {
		t.Errorf("found only %d blocks", found)
	}
}

type memorySessions map[string]User

func (s memorySessions) Create(_ context.Context, u User) (string, error) {
	s["1"] = u
	return "1", nil
}

func (s memorySessions) Find(_ context.Context, id string) (User, error) {
	u, ok := s[id]
	if !ok {
		return User{}, errNoRows
	}
	return u, nil
}

func (s memorySessions) Delete(_ context.Context, id string) error {
	delete(s, id)
	return nil
}

var nothing = goflow.Procedure().Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil })

func serve(t *testing.T, api http.Handler, r *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	return w
}

func TestSnippets(t *testing.T) {
	api := goflow.New()
	api.Use(accessLog(slog.New(slog.DiscardHandler)))
	greet(api)
	versions(api, nothing, nothing)
	hooks(api, []byte("secret"))
	health(api, func(context.Context) error { return errNoRows })
	api.GET("/export", export(func(yield func(Row) bool) { _ = yield(Row{1, "a"}) && yield(Row{2, "b"}) }))
	api.GET("/progress", progress())
	var saved string
	videos(api, func(_ context.Context, name string, r io.Reader) error {
		b, err := io.ReadAll(r)
		saved = name + "=" + string(b)
		return err
	})
	sessions := memorySessions{"1": {ID: "ada"}}
	users := sessionAuth(sessions)
	limits(api, users, nothing)
	api.GET("/me", goflow.Procedure().Auth(users).Output(z.For[User]()).Handler(func(ctx *goflow.Context, _ goflow.None) (User, error) { return users.Principal(ctx), nil }))
	api.GET("/client", goflow.Procedure().Auth(clients).Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }))
	api.POST("/logout", signOut(sessions))
	api.GET("/reserve", func(*goflow.Context) error { return reserve(5, 3) })
	app(api, fstest.MapFS{"index.html": {Data: []byte("page")}})
	if err := api.Finalize(); err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		method, target, body, want string
		headers                    []string
		status                     int
	}{
		{"GET", "/hello/Ada", "", "Hello, Ada", nil, 200},
		{"GET", "/v2/users", "", "", nil, 204},
		{"POST", "/webhooks/payments", "x", "bad_signature", nil, 401},
		{"POST", "/webhooks/payments", "x", "", []string{"X-Signature", signature}, 204},
		{"GET", "/client", "", "unauthenticated", nil, 401},
		{"GET", "/client", "", "invalid_credentials", []string{"X-API-Key", ""}, 401}, // even if no key is set
		{"GET", "/livez", "", "ok", nil, 200},
		{"GET", "/readyz", "", "not_ready", nil, 503},
		{"GET", "/export", "", "{\"id\":1,\"email\":\"a\"}\n{\"id\":2,\"email\":\"b\"}\n", nil, 200},
		{"GET", "/progress", "", `data: {"percent":100}`, nil, 200},
		{"GET", "/reserve", "", `"details":{"available":3}`, nil, 409},
		{"GET", "/me", "", "unauthenticated", nil, 401},
		{"GET", "/me", "", `"id":"ada"`, []string{"Cookie", "sid=1"}, 200},
		{"GET", "/me", "", "invalid_credentials", []string{"Cookie", "sid=2"}, 401},
		{"POST", "/logout", "", "", []string{"Cookie", "sid=1"}, 204},
		{"GET", "/me", "", "invalid_credentials", []string{"Cookie", "sid=1"}, 401},
		{"GET", "/some/page", "", "page", nil, 200},
		{"POST", "/videos", "--b\r\nContent-Disposition: form-data; name=\"v\"\r\n\r\nabc\r\n--b--\r\n", "", []string{"Content-Type", "multipart/form-data; boundary=b"}, 204},
	} {
		r := httptest.NewRequest(tt.method, tt.target, strings.NewReader(tt.body))
		for i := 0; i < len(tt.headers); i += 2 {
			r.Header.Set(tt.headers[i], tt.headers[i+1])
		}
		if w := serve(t, api, r); w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s %s: %d %s, want %d %s", tt.method, tt.target, w.Code, w.Body, tt.status, tt.want)
		}
	}
	if saved != "v=abc" {
		t.Errorf("saved %q", saved)
	}
}

func TestRouterOptions(t *testing.T) {
	api := mapped()
	api.GET("/", func(*goflow.Context) error { return errNoRows })
	if w := serve(t, api, httptest.NewRequest("GET", "/", nil)); w.Code != 404 {
		t.Errorf("%d %s", w.Code, w.Body)
	}

	var counted string
	api = observed(func(route, code string) { counted = route + " " + code })
	api.GET("/x", func(*goflow.Context) error { return errNoRows })
	serve(t, api, httptest.NewRequest("GET", "/x", nil))
	if counted != "/x internal" {
		t.Errorf("counted %q", counted)
	}

	api = translated()
	api.POST("/", goflow.Procedure().Input(BookingSchema).Handler(func(*goflow.Context, Booking) (goflow.None, error) { return goflow.None{}, nil }))
	r := httptest.NewRequest("POST", "/", strings.NewReader(`{"room":"a","guests":0,"from":"2027-01-01T10:00:00Z","to":"2027-01-02T10:00:00Z"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept-Language", "de")
	if w := serve(t, api, r); !strings.Contains(w.Body.String(), "Mindestens 1") {
		t.Errorf("%d %s", w.Code, w.Body)
	}

	behindProxy(jsonLogs())
	path := filepath.Join(t.TempDir(), "openapi.json")
	documented := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{Title: "x", Version: "1"}))
	documented.GET("/", nothing)
	if err := writeOpenAPI(documented, path); err != nil {
		t.Error(err)
	}
	if loggedUser.String() == "" || (LoggedUser{"1"}).LogAttr().Key != "user" {
		t.Error("no name")
	}
}

func problems[T any](t *testing.T, s z.Schema, data string) string {
	t.Helper()
	v, err := z.Compile[T](s)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = v.Parse([]byte(data)); err != nil {
		return err.Error()
	}
	return ""
}

func TestSchemas(t *testing.T) {
	const booking = `{"room":"a","guests":2,"from":"2027-01-01T10:00:00Z","to":`
	const product = `{"sku":"ABC-1234","name":"Pen","slug":"Pen","price":1.5,"stock":{"DE":3},"links":{"shop":"https://example.com"}}`
	for _, tt := range []struct{ got, want string }{
		{problems[Booking](t, BookingSchema, booking+`"2027-01-02T10:00:00Z"}`), ""},
		{problems[Booking](t, BookingSchema, booking+`"2026-01-02T10:00:00Z"}`), "Must be after the arrival"},
		{problems[Booking](t, BookingSchema, booking+`"2027-06-02T10:00:00Z"}`), "At most 30 nights"},
		{problems[Product](t, ProductSchema, product), ""},
		{problems[Product](t, ProductSchema, strings.Replace(product, `"slug":"Pen"`, `"slug":"NEW"`, 1)), "This name is reserved"},
		{problems[Product](t, ProductSchema, strings.Replace(product, `"DE"`, `"DEU"`, 1)), "DEU"},
		{problems[Point](t, PointSchema, `{"name":"a","position":[1,2]}`), ""},
		{problems[Point](t, PointSchema, `{"name":"a","position":[91,2]}`), "90"},
		{problems[ContactName](t, ContactNameSchema, `{"name":"Ada"}`), ""},
	} {
		if (tt.want == "") != (tt.got == "") || !strings.Contains(tt.got, tt.want) {
			t.Errorf("got %q, want %q", tt.got, tt.want)
		}
	}
	contacts, err := z.Compile[Contact](ContactSchema)
	if err != nil {
		t.Fatal(err)
	}
	_, err = contacts.Parse([]byte(`{"name":"A","email":"x","phone":""}`))
	if fields := messagesByField(err); len(fields) != 2 {
		t.Errorf("%v", fields)
	}
}
