// Package jwtauth authenticates requests with JSON Web Tokens, for example
// those of an OpenID Connect provider:
//
//	var users = jwtauth.Bearer("bearerAuth", jwtauth.Config{
//		JWKSURL:  "https://login.example.com/.well-known/jwks.json",
//		Issuer:   "https://login.example.com/",
//		Audience: "https://api.example.com",
//	}, func(ctx context.Context, c jwtauth.Claims) (User, error) {
//		return User{ID: c.Subject}, nil
//	})
//
// It checks tokens and does not create them. The signature is checked by
// github.com/golang-jwt/jwt.
package jwtauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/auth"
)

// Config says which tokens are accepted. One of Key and JWKSURL is required.
type Config struct {
	// Key checks the signatures. Its type decides about the algorithm, so a
	// token cannot choose a weaker one: a []byte of at least 32 bytes is for
	// HS256, HS384, and HS512, an *rsa.PublicKey for RS and PS, an
	// *ecdsa.PublicKey for ES, and an ed25519.PublicKey for EdDSA.
	Key any
	// JWKSURL is where the provider publishes its keys. They are fetched with
	// the first token, and again after an hour or if a token names an unknown
	// key, but not more often than every 10 seconds.
	JWKSURL string
	// Client fetches the keys. The default gives up after 10 seconds.
	Client *http.Client

	// Issuer must be the "iss" of a token.
	Issuer string
	// Audience must be in the "aud" of a token. Without this check, a token
	// that a user gave to another service would work here too.
	Audience string
	// AnyAudience turns the check of the audience off.
	AnyAudience bool
	// Leeway allows for clocks that differ. At most 5 minutes.
	Leeway time.Duration
	// NoCache checks the signature on every request. By default a token that
	// was found valid is remembered for up to a minute, because checking a
	// signature takes longer than the rest of a small request.
	NoCache bool
}

// Claims are the contents of a valid token.
type Claims struct {
	Subject   string
	Issuer    string
	Audience  []string
	ExpiresAt time.Time
	ID        string
	raw       []byte
}

// Decode stores all claims in v, a pointer to a struct with json tags.
func (c Claims) Decode(v any) error { return json.Unmarshal(c.raw, v) }

// ErrKeysUnavailable is the response if the keys of the provider are needed
// and cannot be fetched.
var ErrKeysUnavailable = goflow.NewError(http.StatusServiceUnavailable, "auth_unavailable", "Authentication is not available. Try again later.")

const (
	maxToken       = 8 << 10
	maxRemembered  = 10_000
	rememberedTime = time.Minute
	maxLeeway      = 5 * time.Minute
)

// Bearer accepts tokens in the header "Authorization: Bearer ...". The
// function principal turns the claims of a valid token into what the handler
// gets. It is called for every request, and can return [auth.ErrInvalid] to
// refuse a user. Wrong settings are reported by [goflow.Router.Finalize].
func Bearer[P any](name string, cfg Config, principal func(ctx context.Context, c Claims) (P, error)) *auth.Scheme[P] {
	v, err := newVerifier(cfg)
	if err == nil && principal == nil {
		err = errors.New("the principal function is nil")
	}
	if err != nil {
		return auth.Invalid[P](fmt.Errorf("jwtauth: %q: %w", name, err))
	}
	return auth.Bearer(name, func(ctx context.Context, token string) (P, error) {
		c, err := v.verify(ctx, token)
		if err != nil {
			var zero P
			return zero, err
		}
		return principal(ctx, c)
	}).Document(goflow.SecurityScheme{Type: "http", Scheme: "bearer", BearerFormat: "JWT"})
}

// key is a key together with the algorithms that it may be used with.
type key struct {
	key        any
	algorithms []string
}

func newKey(k any) (key, error) {
	switch k := k.(type) {
	case []byte:
		if len(k) < 32 {
			return key{}, errors.New("a secret needs at least 32 bytes")
		}
		return key{slices.Clone(k), []string{"HS256", "HS384", "HS512"}}, nil
	case *rsa.PublicKey:
		if k == nil || k.N == nil || k.N.BitLen() < 2048 {
			return key{}, errors.New("an RSA key needs at least 2048 bits")
		}
		return key{k, []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512"}}, nil
	case *ecdsa.PublicKey:
		if k != nil && k.Curve != nil {
			if alg := map[int]string{256: "ES256", 384: "ES384", 521: "ES512"}[k.Curve.Params().BitSize]; alg != "" {
				return key{k, []string{alg}}, nil
			}
		}
		return key{}, errors.New("an ECDSA key needs the curve P-256, P-384, or P-521")
	case ed25519.PublicKey:
		if len(k) != ed25519.PublicKeySize {
			return key{}, errors.New("the Ed25519 key has the wrong size")
		}
		return key{k, []string{"EdDSA"}}, nil
	}
	return key{}, fmt.Errorf("a %T is not a supported key; use the public key to check signatures", k)
}

type verifier struct {
	cfg    Config
	parser *jwt.Parser
	fixed  *key    // or
	keys   *keySet // the keys of JWKSURL
	now    func() time.Time

	mu    sync.Mutex
	known map[[sha256.Size]byte]remembered
}

type remembered struct {
	claims Claims
	until  time.Time
}

func newVerifier(cfg Config) (*verifier, error) {
	v := &verifier{cfg: cfg, now: time.Now, known: map[[sha256.Size]byte]remembered{}}
	var errs []error
	fail := func(s string) { errs = append(errs, errors.New(s)) }
	switch {
	case (cfg.Key == nil) == (cfg.JWKSURL == ""):
		fail("exactly one of Key and JWKSURL is required")
	case cfg.Key != nil:
		k, err := newKey(cfg.Key)
		if err != nil {
			errs = append(errs, err)
		}
		v.fixed = &k
	default:
		var err error
		if v.keys, err = newKeySet(cfg.JWKSURL, cfg.Client); err != nil {
			errs = append(errs, err)
		}
	}
	if cfg.Issuer == "" {
		fail("Issuer is required")
	}
	if (cfg.Audience == "") != cfg.AnyAudience {
		fail("either Audience or AnyAudience is required")
	}
	if cfg.Leeway < 0 || cfg.Leeway > maxLeeway {
		fail("Leeway must be from 0 to 5 minutes")
	}
	opts := []jwt.ParserOption{
		jwt.WithExpirationRequired(), jwt.WithIssuer(cfg.Issuer), jwt.WithLeeway(cfg.Leeway), jwt.WithStrictDecoding(),
		jwt.WithTimeFunc(func() time.Time { return v.now() }),
	}
	if cfg.Audience != "" {
		opts = append(opts, jwt.WithAudience(cfg.Audience))
	}
	v.parser = jwt.NewParser(opts...)
	return v, errors.Join(errs...)
}

func (v *verifier) verify(ctx context.Context, token string) (Claims, error) {
	if len(token) > maxToken {
		return Claims{}, auth.ErrInvalid.WithCause(errors.New("the token is too long"))
	}
	if v.cfg.NoCache {
		return v.check(ctx, token)
	}
	id, now := sha256.Sum256([]byte(token)), v.now()
	v.mu.Lock()
	r, ok := v.known[id]
	v.mu.Unlock()
	if ok && now.Before(r.until) {
		return r.claims, nil
	}
	c, err := v.check(ctx, token)
	if err != nil {
		return Claims{}, err
	}
	until := now.Add(rememberedTime)
	if end := c.ExpiresAt.Add(v.cfg.Leeway); end.Before(until) {
		until = end
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	looked := 0
	for k, old := range v.known { // starts at a random entry
		if !now.Before(old.until) || len(v.known) >= maxRemembered {
			delete(v.known, k)
		}
		if looked++; looked >= 4 {
			break
		}
	}
	v.known[id] = remembered{c, until}
	return c, nil
}

func (v *verifier) check(ctx context.Context, token string) (Claims, error) {
	var claims tokenClaims
	var unavailable error
	_, err := v.parser.ParseWithClaims(token, &claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Header["crit"]; ok {
			return nil, errors.New("the token needs an extension that is not supported")
		}
		k := v.fixed
		if k == nil {
			kid, _ := t.Header["kid"].(string)
			var err error
			if k, err = v.keys.find(ctx, kid, v.now); err != nil {
				if errors.Is(err, ErrKeysUnavailable) {
					unavailable = err
				}
				return nil, err
			}
		}
		if !slices.Contains(k.algorithms, t.Method.Alg()) {
			return nil, fmt.Errorf("the key is not for the algorithm %s", t.Method.Alg())
		}
		return k.key, nil
	})
	if unavailable != nil {
		return Claims{}, unavailable
	}
	if err != nil {
		return Claims{}, auth.ErrInvalid.WithCause(err)
	}
	return Claims{
		Subject: claims.Subject, Issuer: claims.Issuer, Audience: claims.Audience, ID: claims.ID,
		ExpiresAt: claims.ExpiresAt.Time, raw: claims.raw,
	}, nil
}

// tokenClaims keeps the JSON text of all claims.
type tokenClaims struct {
	jwt.RegisteredClaims
	raw []byte
}

func (c *tokenClaims) UnmarshalJSON(b []byte) error {
	c.raw = slices.Clone(b)
	return json.Unmarshal(b, &c.RegisteredClaims)
}
