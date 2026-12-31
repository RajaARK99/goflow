// Package website has the parts of the website that are not in another
// example, so that they are compiled and tested. The test compares the two.
package website

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/auth"
	"github.com/RajaARK99/goflow/middleware"
	"github.com/RajaARK99/goflow/z"
)

// Routes and handlers.

func greet(api *goflow.Router) {
	api.GET("/hello/:name", func(ctx *goflow.Context) error {
		return ctx.JSON(http.StatusOK, map[string]string{
			"message": "Hello, " + ctx.Param("name"),
		})
	})
}

func versions(api *goflow.Router, listUsers, listUsersV2 *goflow.Endpoint) {
	v1 := api.Group("/v1")
	v1.GET("/users", listUsers)

	v2 := api.Group("/v2")
	v2.GET("/users", listUsersV2)
}

const maxWebhookBytes = 256 << 10

var ErrBadSignature = goflow.NewError(http.StatusUnauthorized, "bad_signature", "The signature is not valid")

func webhook(secret []byte) goflow.HandlerFunc {
	return func(ctx *goflow.Context) error {
		body, err := ctx.Body() // the exact bytes that were signed
		if err != nil {
			return err
		}
		mac := hmac.New(sha256.New, secret)
		mac.Write(body)
		want := hex.EncodeToString(mac.Sum(nil))
		if !hmac.Equal([]byte(want), []byte(ctx.Header("X-Signature"))) {
			return ErrBadSignature
		}
		return ctx.NoContent()
	}
}

func hooks(api *goflow.Router, secret []byte) {
	api.POST("/webhooks/payments", webhook(secret), goflow.MaxBodyBytes(maxWebhookBytes))
}

// Middleware.

func accessLog(log *slog.Logger) goflow.Middleware {
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(ctx *goflow.Context) error {
			start := time.Now()
			err := next(ctx)
			log.Info("request",
				"method", ctx.Request().Method,
				"route", ctx.RoutePattern(), // "/users/:id", not "/users/42"
				"took", time.Since(start),
				"failed", err != nil)
			return err
		}
	}
}

// Errors.

var ErrOutOfStock = goflow.NewError(http.StatusConflict, "out_of_stock", "Not enough items in stock")

type Stock struct {
	Available int `json:"available"`
}

func reserve(wanted, available int) error {
	if wanted > available {
		return ErrOutOfStock.WithDetails(Stock{Available: available})
	}
	return nil
}

var (
	errNoRows   = errors.New("no rows")
	ErrNotFound = goflow.NewError(http.StatusNotFound, "not_found", "There is no such record")
)

func mapped() *goflow.Router {
	return goflow.New(goflow.WithErrorMapper(func(err error) *goflow.Error {
		switch {
		case errors.Is(err, errNoRows):
			return ErrNotFound
		default:
			return nil // the usual rules
		}
	}))
}

func observed(count func(route, code string)) *goflow.Router {
	return goflow.New(goflow.WithErrorHook(func(ctx *goflow.Context, ev goflow.ErrorEvent) {
		count(ctx.RoutePattern(), ev.Public.Code)
	}))
}

func translated() *goflow.Router {
	return goflow.New(goflow.WithMessages(func(ctx *goflow.Context, iss z.Issue) string {
		if ctx.Header("Accept-Language") != "de" {
			return "" // the built-in English text
		}
		switch iss.Code {
		case z.InvalidType:
			return "Dieses Feld fehlt oder hat den falschen Typ"
		case z.TooSmall:
			return fmt.Sprintf("Mindestens %v", iss.Minimum)
		default:
			return ""
		}
	}))
}

// Validation.

type Booking struct {
	Room   string    `json:"room"`
	Guests int       `json:"guests"`
	From   time.Time `json:"from"`
	To     time.Time `json:"to"`
}

const maxNights = 30

var BookingSchema = z.For(func(b *Booking, r *z.Rules) {
	r.String(&b.Room).Nonempty()
	r.Int(&b.Guests).Min(1).Max(8)
}).SuperRefine(func(b Booking, ctx *z.RefineCtx) {
	if !b.To.After(b.From) {
		ctx.AddIssue(z.Issue{Path: []any{"to"}, Message: "Must be after the arrival"})
	}
	if b.To.Sub(b.From) > maxNights*24*time.Hour {
		ctx.AddIssue(z.Issue{Path: []any{"to"}, Message: "At most 30 nights"})
	}
})

type Product struct {
	SKU   string            `json:"sku"`
	Name  string            `json:"name"`
	Slug  string            `json:"slug"`
	Price float64           `json:"price"`
	Stock map[string]int    `json:"stock"`
	Links map[string]string `json:"links"`
}

var ProductSchema = z.For(func(p *Product, r *z.Rules) {
	r.String(&p.SKU).Regex(`^[A-Z]{3}-[0-9]{4}$`, "Use the form ABC-1234")
	r.String(&p.Name).Trim().Min(2).Max(120)
	r.String(&p.Slug).ToLowerCase().Refine(func(s string) bool {
		return s != "new" // is a page of its own
	}, "This name is reserved")
	r.Number(&p.Price).Positive("Must cost something")
	r.Field(&p.Stock, z.Record(z.String().Length(2), z.Int().Nonnegative()))
	r.Field(&p.Links, z.Record(z.String(), z.URL()))
})

type Point struct {
	Name     string     `json:"name"`
	Position [2]float64 `json:"position"`
}

var PointSchema = z.For(func(p *Point, r *z.Rules) {
	r.Field(&p.Position, z.Tuple([]z.Schema{
		z.Number().Min(-90).Max(90),   // latitude
		z.Number().Min(-180).Max(180), // longitude
	}))
})

type Contact struct {
	Name  string `json:"name"`
	Email string `json:"email"`
	Phone string `json:"phone"`
}

type ContactName struct {
	Name string `json:"name"`
}

var ContactSchema = z.For(func(c *Contact, r *z.Rules) {
	r.String(&c.Name).Trim().Min(2)
	r.Field(&c.Email, z.Email())
})

var ContactNameSchema = ContactSchema.Pick("name") // for ContactName

func messagesByField(err error) map[string][]string {
	if invalid, ok := errors.AsType[*z.Error](err); ok {
		return invalid.Flatten().FieldErrors
	}
	return nil
}

// Security.

type Client struct{ Name string }

var clients = auth.HeaderKey("apiKey", "X-API-Key", auth.Keys(map[string]Client{
	os.Getenv("BILLING_API_KEY"): {Name: "billing"},
	os.Getenv("REPORTS_API_KEY"): {Name: "reports"},
}))

type User struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Sessions interface {
	Create(ctx context.Context, user User) (id string, err error)
	Find(ctx context.Context, id string) (User, error) // errNoRows if there is none
	Delete(ctx context.Context, id string) error
}

const (
	sessionCookie = "sid"
	sessionTime   = 24 * time.Hour
)

func sessionAuth(sessions Sessions) *auth.Scheme[User] {
	return auth.Cookie("session", sessionCookie, func(ctx context.Context, id string) (User, error) {
		user, err := sessions.Find(ctx, id)
		if errors.Is(err, errNoRows) {
			return User{}, auth.ErrInvalid
		}
		return user, err // a failing database is a 500, not a 401
	})
}

func signOut(sessions Sessions) goflow.HandlerFunc {
	return func(ctx *goflow.Context) error {
		if err := ctx.CheckCrossOrigin(); err != nil {
			return err
		}
		if err := sessions.Delete(ctx.Context(), ctx.Cookie(sessionCookie)); err != nil {
			return err
		}
		if err := ctx.ClearCookie(sessionCookie, goflow.CookieOptions{}); err != nil {
			return err
		}
		return ctx.NoContent()
	}
}

func limits(api *goflow.Router, users *auth.Scheme[User], login *goflow.Endpoint) {
	// Few attempts make it hard to guess passwords.
	api.POST("/login", login, goflow.With(
		middleware.RateLimit(middleware.Limit{Requests: 5, Per: time.Minute}),
	))

	// Count by user instead of address. The user is known after Auth.
	private := api.Group("/private")
	private.Auth(users)
	private.Use(middleware.RateLimit(middleware.Limit{
		Requests: 1000,
		Per:      time.Hour,
		Key:      func(ctx *goflow.Context) string { return users.Principal(ctx).ID },
	}))
}

func behindProxy(api *goflow.Router) {
	api.Use(middleware.RateLimit(middleware.Limit{
		Requests:       100,
		Per:            time.Minute,
		TrustedProxies: []string{"10.0.0.0/8"}, // the addresses of your proxies
	}))
}

// Files and streams.

func app(api *goflow.Router, build fs.FS) {
	api.Static("/", build, goflow.StaticOptions{Fallback: "index.html"})
}

const maxVideoBytes = 2 << 30

func uploadVideo(save func(ctx context.Context, name string, r io.Reader) error) goflow.HandlerFunc {
	return func(ctx *goflow.Context) error {
		for part, err := range ctx.Parts() {
			if err != nil {
				return err
			}
			if err := save(ctx.Context(), part.FormName(), part); err != nil {
				return err
			}
		}
		return ctx.NoContent()
	}
}

func videos(api *goflow.Router, save func(context.Context, string, io.Reader) error) {
	api.POST("/videos", uploadVideo(save), goflow.MaxBodyBytes(maxVideoBytes))
}

type Row struct {
	ID    int    `json:"id"`
	Email string `json:"email"`
}

func export(rows func(yield func(Row) bool)) *goflow.Endpoint {
	return goflow.Procedure().
		Summary("Export all users").
		Events(z.For[Row](), goflow.JSONLines()).
		Stream(func(ctx *goflow.Context, _ goflow.None, out *goflow.Stream[Row]) error {
			for row := range rows {
				if err := out.Send(row); err != nil {
					return err // the client is gone
				}
			}
			return nil
		})
}

type Progress struct {
	Percent int `json:"percent"`
}

func progress() *goflow.Endpoint {
	return goflow.Procedure().
		Summary("Follow a job").
		Events(z.For[Progress]()).
		Stream(func(ctx *goflow.Context, _ goflow.None, out *goflow.Stream[Progress]) error {
			tick := time.NewTicker(100 * time.Millisecond)
			defer tick.Stop()
			for percent := 0; percent <= 100; percent += 50 {
				if err := out.Send(Progress{percent}); err != nil {
					return err
				}
				select {
				case <-tick.C:
				case <-ctx.Context().Done(): // the client left, or the server stops
					return nil
				}
			}
			return nil
		})
}

// Production.

var ErrNotReady = goflow.NewError(http.StatusServiceUnavailable, "not_ready", "The service is not ready")

func health(api *goflow.Router, ping func(context.Context) error) {
	// The process runs.
	api.GET("/livez", func(ctx *goflow.Context) error {
		return ctx.Text(http.StatusOK, "ok")
	}, goflow.Hidden())

	// It can also do its work.
	api.GET("/readyz", func(ctx *goflow.Context) error {
		if err := ping(ctx.Context()); err != nil {
			return ErrNotReady.WithCause(err)
		}
		return ctx.Text(http.StatusOK, "ok")
	}, goflow.Hidden())
}

func jsonLogs() *goflow.Router {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	return goflow.New(goflow.WithLogger(log))
}

type LoggedUser struct{ ID string }

func (u LoggedUser) LogAttr() slog.Attr { return slog.String("user", u.ID) }

var loggedUser = goflow.NewKey[LoggedUser]("user")

func writeOpenAPI(api *goflow.Router, path string) error {
	if err := api.Finalize(); err != nil {
		return err
	}
	for _, d := range api.Diagnostics() {
		fmt.Fprintln(os.Stderr, d.Route, d.Message)
	}
	doc, err := api.OpenAPI()
	if err != nil {
		return err
	}
	return os.WriteFile(path, doc, 0o644)
}
