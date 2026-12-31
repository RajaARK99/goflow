package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/auth"
)

type user struct{ Name string }

func verify(_ context.Context, token string) (user, error) {
	switch token {
	case "ada":
		return user{"Ada"}, nil
	case "broken":
		return user{}, errors.New("no database")
	}
	return user{}, auth.ErrInvalid.WithCause(errors.New("unknown token"))
}

func router(opts ...goflow.Option) *goflow.Router {
	return goflow.New(append([]goflow.Option{goflow.WithLogger(slog.New(slog.DiscardHandler))}, opts...)...)
}

func send(h http.Handler, method, target string, header ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	for i := 0; i < len(header); i += 2 {
		r.Header.Add(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func check(t *testing.T, h http.Handler, method, target string, status int, body string, header ...string) *httptest.ResponseRecorder {
	t.Helper()
	w := send(h, method, target, header...)
	if w.Code != status || !strings.Contains(w.Body.String(), body) {
		t.Errorf("%s %s %q: %d %s, want %d %s", method, target, header, w.Code, w.Body, status, body)
	}
	return w
}

// whoami answers with the name of the sender.
func whoami(s *auth.Scheme[user]) *goflow.Endpoint {
	return goflow.Procedure().Auth(s).Handler(func(c *goflow.Context, _ goflow.None) (goflow.None, error) {
		u, ok := s.Lookup(c)
		if !ok {
			u.Name = "nobody"
		}
		return goflow.None{}, c.Text(200, u.Name)
	})
}

func TestAUTH1_Bearer(t *testing.T) {
	users := auth.Bearer("bearerAuth", verify)
	r := router()
	r.GET("/me", whoami(users))
	r.GET("/maybe", whoami(users.Optional()))
	for _, path := range []string{"/me", "/maybe"} {
		check(t, r, "GET", path, 200, "Ada", "Authorization", "Bearer ada")
		check(t, r, "GET", path, 200, "Ada", "Authorization", "bearer  ada")
		check(t, r, "GET", path, 500, "internal", "Authorization", "Bearer broken")
		for _, bad := range []string{"Bearer x", "Bearer", "Bearer "} {
			w := check(t, r, "GET", path, 401, "invalid_credentials", "Authorization", bad)
			if w.Header().Get("WWW-Authenticate") != "Bearer" {
				t.Errorf("%v", w.Header())
			}
		}
		check(t, r, "GET", path, 401, "invalid_credentials", "Authorization", "Bearer ada", "Authorization", "Bearer ada")
	}
	check(t, r, "GET", "/me", 401, "unauthenticated")
	check(t, r, "GET", "/me", 401, "unauthenticated", "Authorization", "Basic YTpi")
	check(t, r, "GET", "/maybe", 200, "nobody")
	if w := send(r, "GET", "/me", "Authorization", "Bearer x"); strings.Contains(w.Body.String(), "unknown token") {
		t.Error("the cause was sent")
	}
}

func TestAUTH2_Basic(t *testing.T) {
	r := router()
	r.POST("/me", whoami(auth.Basic("basicAuth", func(ctx context.Context, name, password string) (user, error) {
		if password != "pw:1" {
			return user{}, auth.ErrInvalid
		}
		return verify(ctx, name)
	})))
	check(t, r, "POST", "/me", 200, "Ada", "Authorization", "Basic YWRhOnB3OjE=") // ada:pw:1
	check(t, r, "POST", "/me", 401, "invalid", "Authorization", "Basic YWRhOng=")
	check(t, r, "POST", "/me", 401, "invalid", "Authorization", "Basic ???")
	check(t, r, "POST", "/me", 403, "cross_origin", "Authorization", "Basic YWRhOnB3OjE=", "Sec-Fetch-Site", "cross-site")
	if w := check(t, r, "POST", "/me", 401, "unauthenticated"); !strings.HasPrefix(w.Header().Get("WWW-Authenticate"), "Basic realm=") {
		t.Errorf("%v", w.Header())
	}
}

func TestAUTH3_HeaderKey(t *testing.T) {
	r := router()
	r.GET("/me", whoami(auth.HeaderKey("key", "X-API-Key", auth.Keys(map[string]user{"secret": {"Ada"}, "": {"empty"}}))))
	check(t, r, "GET", "/me", 200, "Ada", "x-api-key", "secret")
	check(t, r, "GET", "/me", 401, "invalid", "X-API-Key", "secre")
	check(t, r, "GET", "/me", 401, "invalid", "X-API-Key", "")
	check(t, r, "GET", "/me", 401, "invalid", "X-API-Key", "secret", "X-API-Key", "secret")
	check(t, r, "GET", "/me", 401, "unauthenticated")
}

func TestAUTH4_CookiesAndOtherWebsites(t *testing.T) {
	sessions := auth.Cookie("session", "sid", verify)
	r := router(goflow.WithCORS(goflow.CORSConfig{Origins: []string{"https://app.example.com"}, Credentials: true}))
	r.GET("/me", whoami(sessions))
	r.POST("/me", whoami(sessions))
	const cookie = "Cookie"
	check(t, r, "POST", "/me", 200, "Ada", cookie, "sid=ada")
	check(t, r, "POST", "/me", 401, "unauthenticated")
	check(t, r, "POST", "/me", 200, "Ada", cookie, "sid=ada", "Sec-Fetch-Site", "same-origin")
	check(t, r, "POST", "/me", 200, "Ada", cookie, "sid=ada", "Sec-Fetch-Site", "same-site", "Origin", "https://app.example.com")
	check(t, r, "GET", "/me", 200, "Ada", cookie, "sid=ada", "Sec-Fetch-Site", "cross-site", "Origin", "https://evil.org")
	check(t, r, "POST", "/me", 403, "cross_origin", cookie, "sid=ada", "Sec-Fetch-Site", "cross-site", "Origin", "https://evil.org")
	check(t, r, "POST", "/me", 403, "cross_origin", cookie, "sid=ada", "Origin", "https://evil.org") // an old browser

	// Without Credentials, CORS does not open the door.
	r = router(goflow.WithCORS(goflow.CORSConfig{Origins: []string{"*"}}))
	r.POST("/me", whoami(sessions))
	check(t, r, "POST", "/me", 403, "cross_origin", cookie, "sid=ada", "Sec-Fetch-Site", "cross-site", "Origin", "https://app.example.com")
}

func TestAUTH5_AnyOf(t *testing.T) {
	r := router()
	r.GET("/me", whoami(auth.AnyOf(auth.Bearer("bearer", verify), auth.HeaderKey("key", "X-Key", verify))))
	check(t, r, "GET", "/me", 200, "Ada", "Authorization", "Bearer ada")
	check(t, r, "GET", "/me", 200, "Ada", "X-Key", "ada")
	check(t, r, "GET", "/me", 401, "invalid", "Authorization", "Bearer x", "X-Key", "ada") // no second chance
	check(t, r, "GET", "/me", 401, "unauthenticated")
}

func TestAUTH6_Groups(t *testing.T) {
	users := auth.Bearer("bearer", verify)
	r := router()
	g := r.Group("/admin")
	g.GET("/early", func(c *goflow.Context) error { return c.Text(200, users.Principal(c).Name) })
	g.Auth(users)
	r.GET("/open", func(c *goflow.Context) error { return c.Text(200, users.Principal(c).Name) })
	check(t, r, "GET", "/admin/early", 401, "unauthenticated")
	check(t, r, "GET", "/admin/early", 200, "Ada", "Authorization", "Bearer ada")
	check(t, r, "GET", "/open", 500, "internal", "Authorization", "Bearer ada") // Auth was forgotten
}

func TestAUTH7_Mistakes(t *testing.T) {
	ok := auth.Bearer("a", verify)
	for want, s := range map[string]*auth.Scheme[user]{
		"no name":                    auth.Bearer("", verify),
		"is nil":                     auth.Bearer[user]("a", nil),
		"other than Authorization":   auth.HeaderKey("a", "authorization", verify),
		"valid cookie name":          auth.Cookie("a", "a b", verify),
		"two schemes called":         auth.AnyOf(ok, ok),
		"needs a scheme":             auth.AnyOf[user](),
		"a scheme that is nil":       auth.AnyOf(ok, nil),
		"call Document before AnyOf": auth.AnyOf(ok, auth.Bearer("b", verify)).Document(goflow.SecurityScheme{}),
	} {
		r := router()
		r.GET("/me", whoami(s))
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
	r := router()
	r.GET("/me", goflow.Procedure().Auth(nil).Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }))
	r.Auth(nil)
	if err := r.Finalize(); err == nil || strings.Count(err.Error(), "authenticator is nil") < 2 {
		t.Errorf("error %v", err)
	}
}

func TestAUTH8_Document(t *testing.T) {
	config := goflow.WithOpenAPI(goflow.OpenAPIConfig{Title: "t", Version: "1", Security: []string{"bearer"}})
	users := auth.Bearer("bearer", verify).Document(goflow.SecurityScheme{Type: "oauth2", Flows: &goflow.OAuthFlows{
		AuthorizationCode: &goflow.OAuthFlow{AuthorizationURL: "https://a/auth", TokenURL: "https://a/token", Scopes: map[string]string{"read": "Read"}},
		ClientCredentials: &goflow.OAuthFlow{TokenURL: "https://a/token"},
	}})
	keys := auth.HeaderKey("key", "X-Key", verify)
	r := router(config)
	r.GET("/one", whoami(users))
	r.GET("/optional", whoami(users.Optional()))
	r.GET("/any", whoami(auth.AnyOf(users, keys)))
	g := r.Group("/both")
	g.Auth(users)
	g.GET("/", whoami(keys))
	g.GET("/raw", func(c *goflow.Context) error { return nil })
	b, err := r.OpenAPI()
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Security  json.RawMessage
			Responses map[string]any
		}
		Components struct{ SecuritySchemes map[string]json.RawMessage }
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]string{
		"/one": `[{"bearer":[]}]`, "/optional": `[{"bearer":[]},{}]`, "/any": `[{"bearer":[]},{"key":[]}]`,
		"/both": `[{"bearer":[],"key":[]}]`, "/both/raw": `[{"bearer":[]}]`,
	} {
		op := doc.Paths[path]["get"]
		if string(op.Security) != want || path != "/both/raw" && op.Responses["401"] == nil {
			t.Errorf("%s: %s, want %s; responses %v", path, op.Security, want, op.Responses)
		}
	}
	if got := string(doc.Components.SecuritySchemes["bearer"]); got != `{"type":"oauth2","flows":{"authorizationCode":{"authorizationUrl":"https://a/auth","tokenUrl":"https://a/token","scopes":{"read":"Read"}},"clientCredentials":{"tokenUrl":"https://a/token","scopes":{}}}}` {
		t.Error(got)
	}

	for want, h := range map[string]*goflow.Endpoint{
		"two different security schemes": whoami(auth.HeaderKey("bearer", "X", verify)),
		"documents itself":               goflow.Procedure().Auth(users).Security().Handler(func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }),
		"needs a TokenURL":               whoami(auth.Bearer("x", verify).Document(goflow.SecurityScheme{Type: "oauth2", Flows: &goflow.OAuthFlows{ClientCredentials: &goflow.OAuthFlow{}}})),
	} {
		r := router(config)
		r.GET("/one", whoami(users))
		r.GET("/two", h)
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}
