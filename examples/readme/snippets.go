// Package readme has the parts of the README that are not complete programs,
// so that they are compiled and tested. README_test compares the two.
package readme

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/RajaARK99/goflow"
	jwtauth "github.com/RajaARK99/goflow/adapters/jwt"
	otelgoflow "github.com/RajaARK99/goflow/adapters/otel"
	ws "github.com/RajaARK99/goflow/adapters/websocket"
	"github.com/RajaARK99/goflow/auth"
	"github.com/RajaARK99/goflow/middleware"
	"github.com/RajaARK99/goflow/z"
)

func hello(ctx *goflow.Context) error {
	return ctx.JSON(http.StatusOK, map[string]string{"id": ctx.Param("id")})
}

func routes(api *goflow.Router) {
	api.GET("/health", hello)
	api.GET("/users/:id", hello)   // ctx.Param("id")
	api.GET("/files/*path", hello) // ctx.Param("path"), the rest of the path
	api.POST("/users", hello, goflow.MaxBodyBytes(64<<10))
	api.Handle("PURGE", "/cache", hello, goflow.Hidden()) // not in the OpenAPI document
}

type User struct {
	ID   string
	Role string
}

var currentUser = goflow.NewKey[User]("user")

var ErrUnauthorized = goflow.NewError(http.StatusUnauthorized, "unauthorized", "Please sign in")

func verify(token string) (User, bool) { return User{ID: "1", Role: "admin"}, token == "secret" }

func requireUser(next goflow.HandlerFunc) goflow.HandlerFunc {
	return func(ctx *goflow.Context) error {
		token := strings.TrimPrefix(ctx.Header("Authorization"), "Bearer ")
		user, ok := verify(token)
		if !ok {
			return ErrUnauthorized // the handler does not run
		}
		currentUser.Set(ctx, user)
		return next(ctx)
	}
}

func groups(api *goflow.Router, logRequests goflow.Middleware) {
	api.Use(logRequests) // every request

	admin := api.Group("/admin", requireUser) // every route of the group
	admin.GET("/me", func(ctx *goflow.Context) error {
		user, _ := currentUser.Get(ctx)
		return ctx.JSON(http.StatusOK, user)
	})
}

func logRequests(logger *slog.Logger) goflow.Middleware {
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(ctx *goflow.Context) error {
			start := time.Now()
			err := next(ctx)
			logger.Info("request", "route", ctx.RoutePattern(), "took", time.Since(start))
			return err
		}
	}
}

type SearchUsers struct {
	TeamID  int64    `json:"teamId"`
	Tags    []string `json:"tags"`
	Page    int      `json:"page"`
	TraceID *string  `json:"traceId"`
}

type UserPage struct {
	Names []string `json:"names"`
}

var searchUsers = goflow.Procedure().
	Input(z.For(func(in *SearchUsers, r *z.Rules) {
		r.Int(&in.TeamID).Min(1)
		r.Field(&in.Tags, z.Array(z.String()).Max(10).Optional())
		r.Int(&in.Page).Min(1).Default(1)
	}), goflow.FromHeader("traceId", "X-Trace-Id")).
	Output(z.For[UserPage]()).
	Handler(func(ctx *goflow.Context, in SearchUsers) (UserPage, error) {
		return UserPage{Names: in.Tags}, nil
	})

func search(api *goflow.Router) {
	// GET /teams/7/users?tags=go&tags=api&page=2
	api.GET("/teams/:teamId/users", searchUsers)
}

var ping = goflow.Procedure().Handler(
	func(ctx *goflow.Context, _ goflow.None) (goflow.None, error) {
		return goflow.None{}, nil // 204 No Content
	})

type Status string

type Address struct {
	City string `json:"city"`
	Zip  string `json:"zip"`
}

type Item struct {
	SKU   string `json:"sku"`
	Count int    `json:"count"`
}

type CreateOrder struct {
	Email    string            `json:"email"`
	Status   Status            `json:"status"`
	Address  Address           `json:"address"`
	Items    []Item            `json:"items"`
	Labels   map[string]string `json:"labels"`
	Discount *float64          `json:"discount"`
	Gift     bool              `json:"gift"`
	ShipAt   time.Time         `json:"shipAt"`
}

var AddressSchema = z.For(func(a *Address, r *z.Rules) {
	r.String(&a.Zip).Regex(`^[0-9]{5}$`, "Enter a 5-digit zip code")
})

var ItemSchema = z.For(func(i *Item, r *z.Rules) {
	r.String(&i.SKU).Nonempty()
	r.Int(&i.Count).Min(1).Max(100)
})

var CreateOrderSchema = z.For(func(o *CreateOrder, r *z.Rules) {
	r.Field(&o.Email, z.Email("Enter a valid email address"))
	r.Field(&o.Status, z.Enum([]Status{"draft", "paid"}).Default("draft"))
	r.Field(&o.Address, AddressSchema)
	r.Field(&o.Items, z.Array(ItemSchema).Min(1, "Add at least one item"))
	r.Number(&o.Discount).Min(0).Max(0.5).Nullable()
	// Labels, Gift, and ShipAt need no line.
})

type Signup struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Confirm  string `json:"confirm"`
}

var SignupSchema = z.For(func(s *Signup, r *z.Rules) {
	r.String(&s.Name, "Name must be text").Min(2, "Name is too short")
	r.String(&s.Password).Min(8).Error(func(iss z.Issue) string {
		return fmt.Sprintf("Use at least %v characters", iss.Minimum)
	})
}).Refine(func(s Signup) bool {
	return s.Password == s.Confirm
}, "Passwords do not match").Path("confirm")

type UpdateUser struct {
	Name z.Opt[string] `json:"name,omitzero"`
	Note z.Opt[string] `json:"note,omitzero"`
}

var UpdateUserSchema = z.For(func(u *UpdateUser, r *z.Rules) {
	r.String(&u.Name).Min(2)
	r.String(&u.Note).Nullable()
})

func apply(in UpdateUser) string {
	switch {
	case !in.Note.Set:
		return "leave the note unchanged"
	case in.Note.Null:
		return "delete the note"
	default:
		return "set the note to " + in.Note.Value
	}
}

var AddressByHand = z.Object(
	z.Field("city", z.String()),
	z.Field("zip", z.String().Regex(`^[0-9]{5}$`, "Enter a 5-digit zip code")),
)

func standalone(data []byte) (Signup, error) {
	signups, err := z.Compile[Signup](SignupSchema) // once, at startup
	if err != nil {
		return Signup{}, err
	}
	signup, err := signups.Parse(data)
	if invalid, ok := errors.AsType[*z.Error](err); ok {
		fmt.Println(invalid.Pretty())
	}
	return signup, err
}

type Account struct {
	ID int64 `json:"id"`
}

type AccountStore interface {
	Find(ctx context.Context, id int64) (Account, error)
}

var ErrAccountNotFound = goflow.NewError(http.StatusNotFound, "account_not_found", "Account not found")

func getAccount(store AccountStore) *goflow.Endpoint {
	return goflow.Procedure().
		Input(z.For[Account]()).
		Output(z.For[Account]()).
		Errors(ErrAccountNotFound). // for the OpenAPI document
		Handler(func(ctx *goflow.Context, in Account) (Account, error) {
			account, err := store.Find(ctx.Context(), in.ID)
			if errors.Is(err, errNoRows) {
				return Account{}, ErrAccountNotFound.WithCause(err) // the cause is only logged
			}
			return account, err // any other error is a generic 500
		})
}

var errNoRows = errors.New("no rows")

func documented() *goflow.Router {
	api := goflow.New(goflow.WithOpenAPI(goflow.OpenAPIConfig{
		Path:    "/openapi.json",
		Title:   "Users API",
		Version: "1.0.0",
	}))

	signup := goflow.Procedure().
		Summary("Create an account").
		Tags("accounts").
		OperationID("signup").
		Input(SignupSchema.Meta(z.Meta{ID: "Signup"})). // an ID makes it a shared component
		Handler(func(ctx *goflow.Context, in Signup) (goflow.None, error) {
			return goflow.None{}, nil
		})
	api.POST("/signup", signup)
	return api
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func interop(api *goflow.Router, existingHandler http.Handler) http.Handler {
	api.Use(goflow.WrapHTTP(securityHeaders))                 // net/http middleware
	api.GET("/reports/:id", goflow.FromHTTP(existingHandler)) // r.PathValue("id") works

	mux := http.NewServeMux()
	mux.Handle("/v1/", http.StripPrefix("/v1", api)) // a router is an http.Handler
	return mux
}

func ownServer(api *goflow.Router) error {
	if err := api.Finalize(); err != nil {
		return err
	}
	server := &http.Server{
		Addr:              ":8443",
		Handler:           api,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
	}
	return server.ListenAndServeTLS("cert.pem", "key.pem")
}

var _ = ownServer

func production() *goflow.Router {
	api := goflow.New(goflow.WithCORS(goflow.CORSConfig{
		Origins:     []string{"https://app.example.com"},
		Credentials: true,
	}))
	api.Use(
		middleware.RequestID(middleware.RequestIDConfig{}),
		middleware.Compress(),
		middleware.RateLimit(middleware.Limit{Requests: 100, Per: time.Minute}),
		middleware.Timeout(10*time.Second),
	)
	return api
}

var users = auth.Bearer("bearerAuth", func(ctx context.Context, token string) (User, error) {
	user, ok := verify(token)
	if !ok {
		return User{}, auth.ErrInvalid
	}
	return user, nil
})

var profile = goflow.Procedure().
	Auth(users). // checks the token and documents it
	Handler(func(ctx *goflow.Context, _ goflow.None) (User, error) {
		return users.Principal(ctx), nil
	})

func protect(api *goflow.Router) {
	private := api.Group("/private")
	private.Auth(users) // for every route of the group
	private.GET("/profile", profile)
}

var staff = jwtauth.Bearer("staff", jwtauth.Config{
	JWKSURL:  "https://login.example.com/.well-known/jwks.json",
	Issuer:   "https://login.example.com/",
	Audience: "https://api.example.com",
}, func(ctx context.Context, c jwtauth.Claims) (User, error) {
	return User{ID: c.Subject}, nil
})

type NewAccount struct {
	Name  string `json:"name" z:"trim, min=2 'Name is too short', max=100"`
	Email string `json:"email" z:"email 'Enter a valid email address'"`
	Role  string `json:"role" z:"enum=admin|member, default=member"`
}

var NewAccountSchema = z.For[NewAccount]()

type Payment interface{ isPayment() }

type Card struct {
	Type   string `json:"type" z:"literal=card"`
	Number string `json:"number"`
}

type Bank struct {
	Type string `json:"type" z:"literal=bank"`
	IBAN string `json:"iban"`
}

func (Card) isPayment() {}
func (Bank) isPayment() {}

var PaymentSchema = z.DiscriminatedUnion[Payment]("type", []z.VariantDef{
	z.Variant[Card](z.For[Card]()),
	z.Variant[Bank](z.For[Bank]()),
})

type Purchase struct {
	Pay  Payment       `json:"pay"`
	Wait time.Duration `json:"wait"`
}

var PurchaseSchema = z.For(func(p *Purchase, r *z.Rules) {
	r.Field(&p.Pay, PaymentSchema)
	r.Field(&p.Wait, z.Transform(z.String(), time.ParseDuration, "Enter a duration such as 1h30m"))
})

func describe(p Payment) string {
	switch p := p.(type) {
	case Card:
		return "card " + p.Number
	case Bank:
		return "bank account " + p.IBAN
	}
	return "nothing"
}

type UploadAvatar struct {
	UserID int64       `json:"userId"`
	Title  string      `json:"title"`
	Avatar goflow.File `json:"avatar"`
}

var uploadAvatar = goflow.Procedure().
	Input(z.For(func(in *UploadAvatar, r *z.Rules) {
		r.String(&in.Title).Max(100)
		r.Field(&in.Avatar, z.File().Max(5<<20).Types("image/png", "image/jpeg"))
	}), goflow.Multipart()).
	Handler(func(ctx *goflow.Context, in UploadAvatar) (goflow.None, error) {
		path := filepath.Join(avatars, strconv.FormatInt(in.UserID, 10)) // not from in.Avatar.Name
		return goflow.None{}, in.Avatar.SaveTo(path)
	})

var avatars = os.TempDir()

func files(api *goflow.Router) {
	api.POST("/users/:userId/avatar", uploadAvatar)

	api.Static("/", os.DirFS("public"), goflow.StaticOptions{})
}

func signIn(ctx *goflow.Context, sessionID string) error {
	return ctx.SetCookie("sid", sessionID, goflow.CookieOptions{MaxAge: 24 * time.Hour})
}

type GetReport struct {
	ID int64 `json:"id"`
}

type Report struct {
	Owner string `json:"owner"`
	Text  string `json:"text"`
	ETag  string `json:"etag"`
}

type Job struct {
	Progress int `json:"progress"`
}

var ErrNotYours = goflow.NewError(http.StatusForbidden, "not_yours", "This report belongs to somebody else")

func getReport(owns func(User, int64) bool, load func(int64) (Report, int)) *goflow.Endpoint {
	return goflow.Procedure().
		Auth(users).
		Input(z.For[GetReport]()).
		Check(func(ctx *goflow.Context, in GetReport) error {
			if !owns(users.Principal(ctx), in.ID) {
				return ErrNotYours
			}
			return nil
		}).
		Responses(
			goflow.On[Report](http.StatusOK, z.For[Report](), goflow.ToHeader("etag", "ETag")),
			goflow.On[Job](http.StatusAccepted, z.For[Job]()), // not ready yet
		).
		Handler(func(ctx *goflow.Context, in GetReport) (any, error) {
			report, progress := load(in.ID)
			if progress < 100 {
				return Job{progress}, nil
			}
			return report, nil
		})
}

type Watch struct {
	Symbol string `json:"symbol"`
}

type Price struct {
	Cents int `json:"cents"`
}

func watchPrices(subscribe func(ctx context.Context, symbol string) iter.Seq[Price]) *goflow.Endpoint {
	return goflow.Procedure().
		Input(z.For[Watch]()).
		Events(z.For[Price]()).
		Stream(func(ctx *goflow.Context, in Watch, out *goflow.Stream[Price]) error {
			for price := range subscribe(ctx.Context(), in.Symbol) {
				if err := out.Send(price); err != nil {
					return err
				}
			}
			return nil
		})
}

var echo = ws.Handler(ws.Config{}, AddressSchema, AddressSchema,
	func(ctx *goflow.Context, conn *ws.Conn[Address, Address]) error {
		for {
			message, err := conn.Receive()
			if err != nil {
				return err
			}
			if err := conn.Send(message); err != nil {
				return err
			}
		}
	})

func live(api *goflow.Router) {
	api.GET("/echo", echo, goflow.Hidden())
}

func observed(api *goflow.Router) {
	api.Use(otelgoflow.Middleware(otelgoflow.Config{})) // before other middleware
}
