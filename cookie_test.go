package goflow_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/z"
)

func TestCOOKIE1(t *testing.T) {
	r := newRouter()
	r.GET("/set", func(c *goflow.Context) error {
		if err := c.SetCookie("sid", "abc", goflow.CookieOptions{MaxAge: time.Hour}); err != nil {
			return err
		}
		c.SetCookie("theme", "dark", goflow.CookieOptions{Readable: true, Insecure: true, Path: "/a", SameSite: http.SameSiteStrictMode})
		c.ClearCookie("old", goflow.CookieOptions{})
		for _, bad := range []error{
			c.SetCookie("a b", "x", goflow.CookieOptions{}), c.SetCookie("a", "x;y", goflow.CookieOptions{}),
			c.SetCookie("a", "x", goflow.CookieOptions{SameSite: http.SameSiteNoneMode, Insecure: true}),
		} {
			if bad == nil {
				t.Error("a bad cookie was accepted")
			}
		}
		return c.Text(200, c.Cookie("in")+c.Cookie("none"))
	})
	w := send(r, "GET", "/set", "", "Cookie", "in=1")
	if got := strings.Join(w.Header().Values("Set-Cookie"), "\n"); w.Body.String() != "1" || got != "sid=abc; Path=/; Max-Age=3600; HttpOnly; Secure; SameSite=Lax\ntheme=dark; Path=/a; SameSite=Strict\nold=; Path=/; Max-Age=0; HttpOnly; Secure; SameSite=Lax" {
		t.Errorf("%s\n%s", w.Body, got)
	}

	type in struct {
		Theme string `json:"theme"`
	}
	r = newRouter()
	r.POST("/", goflow.Procedure().Input(z.For(func(v *in, r *z.Rules) { r.Field(&v.Theme, z.Enum([]string{"dark", "light"}).Default("light")) }), goflow.FromCookie("theme", "t")).
		Handler(func(c *goflow.Context, v in) (goflow.None, error) { return goflow.None{}, c.Text(200, v.Theme) }))
	wantBody(t, send(r, "POST", "/", "", "Cookie", "t=dark"), 200, "dark")
	wantBody(t, send(r, "POST", "/", ""), 200, "light")
	if got := issueList(t, send(r, "POST", "/", "", "Cookie", "t=x")); got != "cookie [t] invalid_value" {
		t.Error(got)
	}
	wantProblem(t, send(r, "POST", "/", "", "Cookie", "t=dark", "Sec-Fetch-Site", "cross-site"), 403, "cross_origin")
}
