package goflow_test

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

const png = "\x89PNG\r\n\x1a\n"

type upload struct {
	ID     int64         `json:"id"`
	Title  string        `json:"title"`
	Count  int           `json:"count"`
	Public bool          `json:"public"`
	Tags   []string      `json:"tags"`
	Avatar goflow.File   `json:"avatar"`
	Extra  *goflow.File  `json:"extra"`
	Docs   []goflow.File `json:"docs"`
}

var uploadSchema = z.For(func(u *upload, r *z.Rules) {
	r.String(&u.Title).Min(2)
	r.Int(&u.Count).Default(7)
	r.Bool(&u.Public).Default(false)
	r.Field(&u.Tags, z.Array(z.String()).Default([]string{}))
	r.Field(&u.Avatar, z.File().Min(5).Max(100<<10, "Avatar is too large").Types("image/png", "image/jpeg"))
	r.Field(&u.Docs, z.Array(z.File().Types("text/*")).Max(2).Optional())
})

// part is a field (name, value) or a file (name, value, filename).
func form(t testing.TB, parts ...[]string) (contentType string, body []byte) {
	t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	for _, p := range parts {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"`, p[0]))
		if len(p) > 2 {
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, p[0], p[2]))
			h.Set("Content-Type", "image/png") // must not be believed
		}
		pw, err := w.CreatePart(h)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(pw, p[1])
	}
	w.Close()
	return w.FormDataContentType(), b.Bytes()
}

func sendBody(h http.Handler, target, contentType string, body []byte, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", target, bytes.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	for i := 0; i < len(header); i += 2 {
		r.Header.Add(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func leftovers(t testing.TB) int {
	m, err := filepath.Glob(filepath.Join(os.TempDir(), "goflow-upload-*"))
	if err != nil {
		t.Fatal(err)
	}
	return len(m)
}

func tempDir(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, dir)
	}
}

func TestFORM1_Multipart(t *testing.T) {
	tempDir(t)
	var got upload
	var contents []string
	read := func(f goflow.File) string {
		r, err := f.Open()
		if err != nil {
			t.Error(err)
			return ""
		}
		defer r.Close()
		b, _ := io.ReadAll(r)
		return string(b)
	}
	onDisk := -1
	r := newRouter(goflow.WithUploadMemory(1000))
	r.POST("/u/:id", goflow.Procedure().Input(uploadSchema, goflow.Multipart()).Handler(func(c *goflow.Context, in upload) (goflow.None, error) {
		got, contents, onDisk = in, []string{read(in.Avatar)}, leftovers(t)
		for _, d := range in.Docs {
			contents = append(contents, read(d))
		}
		return goflow.None{}, nil
	}))
	large := png + strings.Repeat("x", 50000)
	ct, body := form(t, []string{"title", "Me"}, []string{"public", "on"}, []string{"count", ""}, []string{"tags", "a"}, []string{"tags", "b"},
		[]string{"avatar", large, `..\..\C:/x/me.png`}, []string{"extra", "", ""}, []string{"docs", "one", "1.txt"}, []string{"docs", "two", ".."})
	if w := sendBody(r, "/u/5", ct, body); w.Code != 204 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got.ID != 5 || got.Title != "Me" || !got.Public || got.Count != 7 || len(got.Tags) != 2 || got.Extra != nil || len(got.Docs) != 2 {
		t.Errorf("%+v", got)
	}
	if a := got.Avatar; a.Name != "me.png" || a.ContentType != "image/png" || a.Size != int64(len(large)) || got.Docs[1].Name != "" || got.Docs[0].ContentType != "text/plain" {
		t.Errorf("%+v %+v", a, got.Docs)
	}
	if strings.Join(contents, "|") != large+"|one|two" {
		t.Errorf("contents of %d bytes", len(strings.Join(contents, "|")))
	}
	if onDisk != 1 || leftovers(t) != 0 {
		t.Errorf("%d files on disk during the request, %d after it", onDisk, leftovers(t))
	}
}

func TestFORM2_Refused(t *testing.T) {
	tempDir(t)
	r := newRouter(goflow.WithUploadMemory(0))
	r.POST("/u/:id", goflow.Procedure().Input(uploadSchema, goflow.Multipart()).Handler(func(*goflow.Context, upload) (goflow.None, error) { return goflow.None{}, nil }))
	r.POST("/small/:id", goflow.Procedure().Input(uploadSchema, goflow.Multipart()).Handler(func(*goflow.Context, upload) (goflow.None, error) { return goflow.None{}, nil }), goflow.MaxBodyBytes(1000))
	good := [][]string{{"title", "Me"}, {"avatar", png, "a.png"}}
	with := func(p ...[]string) [][]string { return append(append([][]string{}, good...), p...) }
	for name, tt := range map[string]struct {
		target string
		parts  [][]string
		want   string
	}{
		"script as png":    {"/u/1", [][]string{{"title", "Me"}, {"avatar", "<script>alert(1)</script>", "a.png"}}, "form [avatar] invalid_value"},
		"too large":        {"/u/1", [][]string{{"title", "Me"}, {"avatar", png + strings.Repeat("x", 200000), "a.png"}}, "form [avatar] too_big"},
		"too small":        {"/u/1", [][]string{{"title", "Me"}, {"avatar", "\xff\xd8\xff", "a.png"}}, "form [avatar] too_small"},
		"no file":          {"/u/1", [][]string{{"title", "Me"}}, "form [avatar] invalid_type"},
		"empty file input": {"/u/1", [][]string{{"title", "Me"}, {"avatar", "", ""}}, "form [avatar] invalid_type"},
		"text for a file":  {"/u/1", [][]string{{"title", "Me"}, {"avatar", "x"}}, "form [avatar] invalid_type"},
		"file for a text":  {"/u/1", [][]string{{"title", "Me", "a.txt"}, {"avatar", png, "a.png"}}, "form [title] invalid_type"},
		"two files":        {"/u/1", with([]string{"avatar", png, "b.png"}), "form [avatar] invalid_type"},
		"too many files":   {"/u/1", with([]string{"docs", "a", "a"}, []string{"docs", "a", "a"}, []string{"docs", "a", "a"}), "form [docs] too_big"},
		"type in a list":   {"/u/1", with([]string{"docs", "a", "a"}, []string{"docs", png, "a"}), "form [docs 1] invalid_value"},
		"unknown":          {"/u/1", with([]string{"zz", "a", "a"}, []string{"yy", "a"}), "form [] unrecognized_keys"},
		"path in the form": {"/u/1", with([]string{"id", "2"}), "form [] unrecognized_keys"},
		"number":           {"/u/1", with([]string{"count", "x"}), "form [count] invalid_type"},
	} {
		ct, body := form(t, tt.parts...)
		if got := issueList(t, sendBody(r, tt.target, ct, body)); got != tt.want {
			t.Errorf("%s: %s, want %s", name, got, tt.want)
		}
	}
	ct, body := form(t, good...)
	if w := sendBody(r, "/small/1", ct, body); w.Code != 204 {
		t.Errorf("%d %s", w.Code, w.Body)
	}
	wantProblem(t, sendBody(r, "/u/1", ct, body[:len(body)-20]), 400, "malformed_form")
	wantProblem(t, sendBody(r, "/u/1", "multipart/form-data", body), 400, "malformed_form")
	wantProblem(t, sendBody(r, "/u/1", "application/json", []byte("{}")), 415, "unsupported_media_type")
	wantProblem(t, sendBody(r, "/u/1", ct, body, "Sec-Fetch-Site", "cross-site"), 403, "cross_origin")
	ct, body = form(t, with([]string{"extra", strings.Repeat("x", 2000), "x"})...)
	wantProblem(t, sendBody(r, "/small/1", ct, body), 413, "body_too_large")
	ct, body = form(t, with([]string{"tags", strings.Repeat("x", 2<<20)})...)
	wantProblem(t, sendBody(r, "/u/1", ct, body), 413, "form_too_large")
	many := good
	for range 100 {
		many = append(many, []string{"tags", "x"})
	}
	ct, body = form(t, many...)
	wantProblem(t, sendBody(r, "/u/1", ct, body), 413, "form_too_large")
	if n := leftovers(t); n != 0 {
		t.Errorf("%d files were left on disk", n)
	}
}

func TestFORM3_URLEncoded(t *testing.T) {
	type in struct {
		Name string `json:"name"`
		Age  *int   `json:"age"`
	}
	r := newRouter()
	r.POST("/f", goflow.Procedure().Input(z.For[in](), goflow.Form()).Handler(func(c *goflow.Context, v in) (goflow.None, error) {
		return goflow.None{}, c.Text(200, fmt.Sprint(v.Name, v.Age == nil))
	}))
	const ct = "application/x-www-form-urlencoded"
	wantBody(t, sendBody(r, "/f", ct, []byte("name=A+b&age=")), 200, "A btrue")
	wantBody(t, sendBody(r, "/f", ct+"; charset=UTF-8", []byte("name=&age=3")), 200, "false")
	if got := issueList(t, sendBody(r, "/f", ct, []byte("name=a&name=b&x=1"))); got != "form [name] invalid_type; form [] unrecognized_keys" {
		t.Error(got)
	}
	wantProblem(t, sendBody(r, "/f", ct, []byte("name=%zz")), 400, "malformed_form")
	wantProblem(t, sendBody(r, "/f", ct, []byte("name=a"), "Sec-Fetch-Site", "cross-site"), 403, "cross_origin")
}

func TestFORM4_Mistakes(t *testing.T) {
	type in struct {
		F goflow.File `json:"f"`
	}
	h := func(*goflow.Context, in) (goflow.None, error) { return goflow.None{}, nil }
	p := goflow.Procedure
	for want, tt := range map[string]struct {
		method string
		ep     *goflow.Endpoint
	}{
		"use the option Multipart":  {"POST", p().Input(z.For[in]()).Handler(h)},
		"no form in their body":     {"GET", p().Input(z.For[in](), goflow.Multipart()).Handler(h)},
		"cannot come from a JSON":   {"POST", p().Input(z.For[in](), goflow.Multipart(), goflow.FromBody("f")).Handler(h)},
		"must be an Object":         {"POST", p().Input(z.String(), goflow.Form()).Handler(func(*goflow.Context, string) (goflow.None, error) { return goflow.None{}, nil })},
		"invalid cookie name":       {"POST", p().Input(z.Object(z.Field("a", z.String())), goflow.FromCookie("a", "a b")).Handler(func(*goflow.Context, map[string]string) (goflow.None, error) { return goflow.None{}, nil })},
		"cannot be used for output": {"GET", p().Output(z.For[in]()).Handler(func(*goflow.Context, goflow.None) (in, error) { return in{}, nil })},
		"needs the type":            {"POST", p().Input(z.Object(z.Field("a", z.File())), goflow.Multipart()).Handler(func(*goflow.Context, map[string]string) (goflow.None, error) { return goflow.None{}, nil })},
	} {
		r := newRouter()
		r.Handle(tt.method, "/", tt.ep)
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}

func TestFORM5_Document(t *testing.T) {
	r := newRouter(apiConfig())
	r.POST("/u/:id", goflow.Procedure().Input(uploadSchema.Meta(z.Meta{ID: "Upload"}), goflow.Multipart(), goflow.FromCookie("title", "t")).
		Handler(func(*goflow.Context, upload) (goflow.None, error) { return goflow.None{}, nil }))
	b, err := r.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"multipart/form-data":{"schema":{"$ref":"#/components/schemas/UploadBody"},"encoding":{"avatar":{"contentType":"image/png, image/jpeg"},"docs":{"contentType":"text/*"}}}`,
		`"avatar":{"type":"string","format":"binary","x-goflow-minSize":5,"x-goflow-maxSize":102400}`,
		`"name":"t","in":"cookie"`, `"form_too_large"`, `"cross_origin"`, `"malformed_form"`,
	} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s is missing in\n%s", want, b)
		}
	}
}

func TestFORM6_Parts(t *testing.T) {
	r := newRouter()
	r.POST("/p", func(c *goflow.Context) error {
		total := 0
		for p, err := range c.Parts() {
			if err != nil {
				return err
			}
			n, _ := io.Copy(io.Discard, p)
			total += int(n)
		}
		return c.Text(200, fmt.Sprint(total))
	}, goflow.MaxBodyBytes(5000))
	ct, body := form(t, []string{"a", "12"}, []string{"b", "345", "x"})
	wantBody(t, sendBody(r, "/p", ct, body), 200, "5")
	wantProblem(t, sendBody(r, "/p", ct, body, "Origin", "https://evil.org"), 403, "cross_origin")
	wantProblem(t, sendBody(r, "/p", "text/plain", body), 415, "unsupported_media_type")
	ct, body = form(t, []string{"a", strings.Repeat("x", 9000)}, []string{"b", "1"})
	wantProblem(t, sendBody(r, "/p", ct, body), 413, "body_too_large")
}

func TestFileSaveTo(t *testing.T) {
	f := z.UploadOf("a", "text/plain", []byte("hello"))
	path := filepath.Join(t.TempDir(), "x")
	if err := f.SaveTo(path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "hello" {
		t.Errorf("%q", b)
	}
	if f.SaveTo(path) == nil || (goflow.File{}).SaveTo(path+"2") == nil {
		t.Error("an existing or missing file was accepted")
	}
}

// repeat gives n times the byte x without holding them in memory.
type repeat struct{ n int64 }

func (r *repeat) Read(b []byte) (int, error) {
	if r.n == 0 {
		return 0, io.EOF
	}
	n := int(min(int64(len(b)), r.n))
	for i := range b[:n] {
		b[i] = 'x'
	}
	r.n -= int64(n)
	return n, nil
}

func TestFORM7_LargeFilesNeedLittleMemory(t *testing.T) {
	if raceEnabled {
		t.Skip("the race detector allocates more")
	}
	tempDir(t)
	const size = 100 << 20
	type in struct {
		F goflow.File `json:"f"`
	}
	r := newRouter()
	r.POST("/", goflow.Procedure().Input(z.For[in](), goflow.Multipart()).Handler(func(_ *goflow.Context, v in) (goflow.None, error) {
		if v.F.Size != size {
			t.Errorf("%d bytes", v.F.Size)
		}
		return goflow.None{}, nil
	}), goflow.MaxBodyBytes(2*size))
	finalize(t, r)
	req := httptest.NewRequest("POST", "/", io.MultiReader(
		strings.NewReader("--b\r\nContent-Disposition: form-data; name=\"f\"; filename=\"f\"\r\n\r\n"), &repeat{size}, strings.NewReader("\r\n--b--\r\n")))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	runtime.ReadMemStats(&after)
	if used := after.TotalAlloc - before.TotalAlloc; w.Code != 204 || used > 8<<20 {
		t.Errorf("%d, %d KB were allocated", w.Code, used>>10)
	}
}

// No form may cause a panic, a 500, or a file that stays on disk.
func FuzzForm(f *testing.F) {
	dir := f.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		f.Setenv(name, dir)
	}
	_, good := form(f, []string{"title", "Me"}, []string{"avatar", png, "a.png"}, []string{"docs", "a", "../b"})
	boundary := string(good[2:bytes.IndexByte(good, '\r')])
	f.Add(bytes.ReplaceAll(good, []byte(boundary), []byte("b")))
	f.Add([]byte("--b\r\nContent-Disposition: form-data; name=\"avatar\"; filename*=UTF-8''%2e%2e%2fx\r\n\r\n\r\n--b--"))
	r := newRouter(goflow.WithUploadMemory(10), goflow.WithErrorHook(func(_ *goflow.Context, ev goflow.ErrorEvent) {
		if ev.Public.Status >= 500 {
			panic(ev.Err)
		}
	}))
	bad := ""
	r.POST("/u/:id", goflow.Procedure().Input(uploadSchema, goflow.Multipart()).Handler(func(_ *goflow.Context, in upload) (goflow.None, error) {
		for _, u := range append(in.Docs, in.Avatar) {
			if strings.ContainsAny(u.Name, "/\\\x00\n") || u.Name == ".." || len(u.Name) > 255 {
				bad = u.Name
			}
		}
		return goflow.None{}, nil
	}))
	f.Fuzz(func(t *testing.T, body []byte) {
		w := sendBody(r, "/u/1", "multipart/form-data; boundary=b", body)
		if w.Code >= 500 || bad != "" || leftovers(t) != 0 {
			t.Fatalf("%d, name %q, %d files", w.Code, bad, leftovers(t))
		}
	})
}
