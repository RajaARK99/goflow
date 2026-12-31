package readme

import (
	"context"
	"io/fs"
	"iter"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

// flat removes the indentation, which differs between the README and the code.
func flat(s string) string {
	lines := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	for i := range lines {
		lines[i] = strings.TrimSpace(lines[i])
	}
	return strings.Join(lines, "\n")
}

// Every Go block of the README is part of an example, so it compiles.
func TestREADMEMatchesTheExamples(t *testing.T) {
	var code strings.Builder
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || filepath.Ext(path) != ".go" {
			return err
		}
		b, err := os.ReadFile(path)
		code.WriteString(flat(string(b)) + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```go\n(.*?)\n```").FindAllStringSubmatch(strings.ReplaceAll(string(readme), "\r\n", "\n"), -1)
	if len(blocks) < 15 {
		t.Errorf("found only %d blocks", len(blocks))
	}
	for _, b := range blocks {
		if !strings.Contains(code.String(), flat(b[1])) {
			t.Errorf("not in any example:\n%s", b[1])
		}
	}
}

type store struct{}

func (store) Find(_ context.Context, id int64) (Account, error) {
	if id != 1 {
		return Account{}, errNoRows
	}
	return Account{ID: id}, nil
}

func TestSnippets(t *testing.T) {
	if err := production().Finalize(); err != nil {
		t.Error(err)
	}
	api := documented()
	observed(api)
	routes(api)
	groups(api, logRequests(slog.New(slog.DiscardHandler)))
	search(api)
	protect(api)
	api.GET("/staff", goflow.Procedure().Auth(staff).Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }))
	api.GET("/ping", ping)
	api.GET("/accounts/:id", getAccount(store{}))
	live(api)
	api.GET("/prices", watchPrices(func(context.Context, string) iter.Seq[Price] { return slices.Values([]Price{{1}, {2}}) }))
	api.GET("/reports2/:id", getReport(func(_ User, id int64) bool { return id != 3 }, func(id int64) (Report, int) { return Report{Text: "x", ETag: `"1"`}, int(id) * 100 }))
	create := func(*goflow.Context, CreateOrder) (goflow.None, error) { return goflow.None{}, nil }
	api.POST("/orders", goflow.Procedure().Input(CreateOrderSchema).Handler(create))
	update := func(ctx *goflow.Context, in UpdateUser) (goflow.None, error) {
		return goflow.None{}, ctx.Text(http.StatusOK, apply(in))
	}
	api.PATCH("/me", goflow.Procedure().Input(UpdateUserSchema).Handler(update))
	h := interop(api, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(r.PathValue("id"))) }))
	if err := api.Finalize(); err != nil {
		t.Fatal(err)
	}

	const order = `{"email":"a@b.co","address":{"city":"X","zip":"12345"},"items":[{"sku":"a","count":1}],"labels":{},"gift":false,"shipAt":"2027-01-01T10:00:00Z"`
	for _, tt := range []struct {
		method, target, token, body string
		status                      int
		want                        string
	}{
		{"GET", "/files/a/b", "", "", 200, ""},
		{"GET", "/admin/me", "", "", 401, "unauthorized"},
		{"GET", "/admin/me", "secret", "", 200, "admin"},
		{"GET", "/private/profile", "secret", "", 200, "admin"},
		{"GET", "/private/profile", "x", "", 401, "invalid_credentials"},
		{"GET", "/teams/7/users?tags=go&tags=api&page=2", "", "", 200, `["go","api"]`},
		{"GET", "/teams/7/users", "", "", 200, `[]`},
		{"GET", "/ping", "", "", 204, ""},
		{"GET", "/accounts/1", "", "", 200, `{"id":1}`},
		{"GET", "/accounts/2", "", "", 404, "account_not_found"},
		{"GET", "/prices?symbol=x", "", "", 200, "data: {\"cents\":1}\n\ndata: {\"cents\":2}\n\n"},
		{"GET", "/reports2/1", "secret", "", 200, `{"owner":"","text":"x"}`},
		{"GET", "/reports2/0", "secret", "", 202, `{"progress":0}`},
		{"GET", "/reports2/3", "secret", "", 403, "not_yours"},
		{"POST", "/orders", "", order + `}`, 204, ""},
		{"POST", "/orders", "", order + `,"discount":null}`, 204, ""},
		{"POST", "/orders", "", strings.Replace(order, "12345", "1", 1) + `}`, 422, "Enter a 5-digit zip code"},
		{"PATCH", "/me", "", `{}`, 200, "unchanged"},
		{"PATCH", "/me", "", `{"note":null}`, 200, "delete"},
		{"PATCH", "/me", "", `{"note":"x"}`, 200, "set the note to x"},
		{"POST", "/signup", "", `{"name":"Ada","password":"12345678","confirm":"x"}`, 422, "Passwords do not match"},
		{"GET", "/reports/5", "", "", 200, "5"},
		{"GET", "/openapi.json", "", "", 200, "Create an account"},
	} {
		r := httptest.NewRequest(tt.method, "/v1"+tt.target, strings.NewReader(tt.body))
		if tt.body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		r.Header.Set("Authorization", "Bearer "+tt.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.want) {
			t.Errorf("%s %s: %d %s, want %d %s", tt.method, tt.target, w.Code, w.Body, tt.status, tt.want)
		}
	}
	if _, err := standalone([]byte(`{"name":"A","password":"12345678","confirm":"12345678"}`)); err == nil {
		t.Error("the short name was accepted")
	}
	uploads := goflow.New()
	files(uploads)
	uploads.GET("/sign-in", func(ctx *goflow.Context) error { return signIn(ctx, "1") })
	avatars = t.TempDir()
	form := "--b\r\nContent-Disposition: form-data; name=\"title\"\r\n\r\nMe\r\n--b\r\nContent-Disposition: form-data; name=\"avatar\"; filename=\"a\"\r\n\r\n\x89PNG\r\n\x1a\n\r\n--b--\r\n"
	r := httptest.NewRequest("POST", "/users/7/avatar", strings.NewReader(form))
	r.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	w := httptest.NewRecorder()
	uploads.ServeHTTP(w, r)
	if _, err := os.Stat(filepath.Join(avatars, "7")); w.Code != 204 || err != nil {
		t.Errorf("%d %s, %v", w.Code, w.Body, err)
	}
	w = httptest.NewRecorder()
	if uploads.ServeHTTP(w, httptest.NewRequest("GET", "/sign-in", nil)); !strings.Contains(w.Header().Get("Set-Cookie"), "HttpOnly") {
		t.Errorf("%v", w.Header())
	}
	purchases, err := z.Compile[Purchase](PurchaseSchema)
	if err != nil {
		t.Fatal(err)
	}
	buy, err := purchases.Parse([]byte(`{"pay":{"type":"bank","iban":"DE1"},"wait":"90s"}`))
	if err != nil || describe(buy.Pay) != "bank account DE1" || buy.Wait != 90*time.Second {
		t.Errorf("%+v, %v", buy, err)
	}
	accounts, err := z.Compile[NewAccount](NewAccountSchema)
	if err != nil {
		t.Fatal(err)
	}
	if a, err := accounts.Parse([]byte(`{"name":" Ada ","email":"a@b.co"}`)); err != nil || a.Name != "Ada" || a.Role != "member" {
		t.Errorf("%+v, %v", a, err)
	}
	a, errA := z.ToJSONSchema(AddressSchema)
	b, errB := z.ToJSONSchema(AddressByHand)
	if errA != nil || errB != nil || string(a) != string(b) {
		t.Errorf("%s, %v\n%s, %v", a, errA, b, errB)
	}
}
