package jwtauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/auth"
)

var (
	secret      = []byte(strings.Repeat("s", 32))
	rsaKey, _   = rsa.GenerateKey(rand.Reader, 2048)
	ecKey, _    = ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	_, edKey, _ = ed25519.GenerateKey(rand.Reader)
	start       = time.Unix(2_000_000_000, 0)
)

func claims(change ...func(jwt.MapClaims)) jwt.MapClaims {
	c := jwt.MapClaims{"iss": "me", "aud": "api", "sub": "7", "jti": "id", "role": "admin", "exp": start.Add(time.Hour).Unix()}
	for _, f := range change {
		f(c)
	}
	return c
}

func set(name string, v any) func(jwt.MapClaims) { return func(c jwt.MapClaims) { c[name] = v } }
func drop(name string) func(jwt.MapClaims)       { return func(c jwt.MapClaims) { delete(c, name) } }

func sign(t testing.TB, m jwt.SigningMethod, key any, c jwt.MapClaims, header ...string) string {
	t.Helper()
	token := jwt.NewWithClaims(m, c)
	for i := 0; i < len(header); i += 2 {
		token.Header[header[i]] = header[i+1]
	}
	s, err := token.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func build(t testing.TB, change func(*Config)) *verifier {
	t.Helper()
	cfg := Config{Key: secret, Issuer: "me", Audience: "api"}
	if change != nil {
		change(&cfg)
	}
	v, err := newVerifier(cfg)
	if err != nil {
		t.Fatal(err)
	}
	v.now = func() time.Time { return start }
	return v
}

func TestJWT1_Algorithms(t *testing.T) {
	for _, tt := range []struct {
		method       jwt.SigningMethod
		private, pub any
	}{
		{jwt.SigningMethodHS256, secret, secret}, {jwt.SigningMethodHS512, secret, secret},
		{jwt.SigningMethodRS256, rsaKey, &rsaKey.PublicKey}, {jwt.SigningMethodPS256, rsaKey, &rsaKey.PublicKey},
		{jwt.SigningMethodES256, ecKey, &ecKey.PublicKey}, {jwt.SigningMethodEdDSA, edKey, edKey.Public()},
	} {
		v := build(t, func(c *Config) { c.Key = tt.pub })
		c, err := v.verify(t.Context(), sign(t, tt.method, tt.private, claims()))
		var own struct{ Role string }
		if err != nil || c.Subject != "7" || c.ID != "id" || c.Audience[0] != "api" || c.Decode(&own) != nil || own.Role != "admin" {
			t.Errorf("%s: %+v, %v, %v", tt.method.Alg(), c, own, err)
		}
	}
}

func TestJWT2_Refused(t *testing.T) {
	good := sign(t, jwt.SigningMethodHS256, secret, claims())
	parts := strings.Split(good, ".")
	der, _ := x509.MarshalPKIXPublicKey(&rsaKey.PublicKey)
	public := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	rsaOnly := func(c *Config) { c.Key = &rsaKey.PublicKey }
	hs := func(change ...func(jwt.MapClaims)) string {
		return sign(t, jwt.SigningMethodHS256, secret, claims(change...))
	}
	for name, tt := range map[string]struct {
		cfg   func(*Config)
		token string
	}{
		"expired":             {nil, hs(set("exp", start.Unix()-1))},
		"no expiry":           {nil, hs(drop("exp"))},
		"not yet":             {nil, hs(set("nbf", start.Unix()+10))},
		"issuer":              {nil, hs(set("iss", "you"))},
		"no issuer":           {nil, hs(drop("iss"))},
		"audience":            {nil, hs(set("aud", "other"))},
		"no audience":         {nil, hs(drop("aud"))},
		"other secret":        {nil, sign(t, jwt.SigningMethodHS256, []byte(strings.Repeat("x", 32)), claims())},
		"no signature":        {nil, parts[0] + "." + parts[1] + "."},
		"changed":             {nil, parts[0] + "." + strings.Split(hs(set("sub", "8")), ".")[1] + "." + parts[2]},
		"none":                {nil, sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, claims())},
		"none for RSA":        {rsaOnly, sign(t, jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, claims())},
		"public key as HMAC":  {rsaOnly, sign(t, jwt.SigningMethodHS256, public, claims())},
		"modulus as HMAC":     {rsaOnly, sign(t, jwt.SigningMethodHS256, rsaKey.N.Bytes(), claims())},
		"critical extension":  {nil, sign(t, jwt.SigningMethodHS256, secret, claims(), "crit", "x")},
		"too long":            {nil, hs(set("x", strings.Repeat("x", 9000)))},
		"empty":               {nil, ""},
		"nonsense":            {nil, "a.b.c"},
		"expired with leeway": {func(c *Config) { c.Leeway = time.Second }, hs(set("exp", start.Unix()-2))},
	} {
		for _, noCache := range []bool{false, true} {
			v := build(t, func(c *Config) {
				c.NoCache = noCache
				if tt.cfg != nil {
					tt.cfg(c)
				}
			})
			for range 2 {
				if c, err := v.verify(t.Context(), tt.token); !errors.Is(err, auth.ErrInvalid) || c.Subject != "" {
					t.Errorf("%s: %+v, %v", name, c, err)
				}
			}
		}
	}
	if _, err := build(t, func(c *Config) { c.Leeway = time.Minute }).verify(t.Context(), hs(set("exp", start.Unix()-30))); err != nil {
		t.Errorf("within the leeway: %v", err)
	}
	if _, err := build(t, func(c *Config) { c.Audience, c.AnyAudience = "", true }).verify(t.Context(), hs(drop("aud"))); err != nil {
		t.Errorf("any audience: %v", err)
	}
}

func TestJWT3_RememberedTokensExpire(t *testing.T) {
	v := build(t, nil)
	at := start
	v.now = func() time.Time { return at }
	short := sign(t, jwt.SigningMethodHS256, secret, claims(set("exp", start.Add(10*time.Second).Unix())))
	long := sign(t, jwt.SigningMethodHS256, secret, claims())
	for _, token := range []string{short, long} {
		if _, err := v.verify(t.Context(), token); err != nil {
			t.Fatal(err)
		}
	}
	v.fixed.key = []byte("another key that would refuse them")
	if _, err := v.verify(t.Context(), short); err != nil {
		t.Errorf("was not remembered: %v", err)
	}
	at = start.Add(11 * time.Second)
	if _, err := v.verify(t.Context(), short); err == nil {
		t.Error("an expired token was remembered")
	}
	at = start.Add(61 * time.Second)
	if _, err := v.verify(t.Context(), long); err == nil {
		t.Error("remembered for more than a minute")
	}
	v = build(t, nil)
	for i := range maxRemembered + 100 {
		v.verify(t.Context(), sign(t, jwt.SigningMethodHS256, secret, claims(set("n", i))))
	}
	if len(v.known) > maxRemembered {
		t.Errorf("%d tokens are remembered", len(v.known))
	}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func document(kid string) string {
	point, _ := ecKey.PublicKey.Bytes()
	return fmt.Sprintf(`{"keys":[
		{"kty":"RSA","kid":%q,"use":"sig","alg":"RS256","n":%q,"e":"AQAB"},
		{"kty":"EC","kid":"ec","crv":"P-256","x":%q,"y":%q},
		{"kty":"OKP","kid":"ed","crv":"Ed25519","x":%q},
		{"kty":"RSA","kid":"enc","use":"enc","n":%[2]q,"e":"AQAB"},
		{"kty":"oct","kid":"oct","k":%[6]q},
		{"kty":"EC","kid":"off","crv":"P-256","x":%[4]q,"y":%[4]q},
		{"kty":"zz","kid":"zz"}]}`,
		kid, b64(rsaKey.N.Bytes()), b64(point[1:33]), b64(point[33:]), b64(edKey.Public().(ed25519.PublicKey)), b64(secret))
}

func TestJWT4_KeySet(t *testing.T) {
	var fetches atomic.Int32
	var mu sync.Mutex
	kid, status := "one", 200
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetches.Add(1)
		time.Sleep(10 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		w.WriteHeader(status)
		fmt.Fprint(w, document(kid))
	}))
	defer s.Close()
	v := build(t, func(c *Config) { c.Key, c.JWKSURL, c.NoCache = nil, s.URL, true })
	at := start
	v.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return at }
	move := func(d time.Duration, newKid string, newStatus int) {
		mu.Lock()
		at, kid, status = at.Add(d), newKid, newStatus
		mu.Unlock()
	}
	one := sign(t, jwt.SigningMethodRS256, rsaKey, claims(set("exp", start.Add(1000*time.Hour).Unix())), "kid", "one")
	two := sign(t, jwt.SigningMethodRS256, rsaKey, claims(set("exp", start.Add(1000*time.Hour).Unix())), "kid", "two")
	expect := func(what, token string, want error, count int32) {
		t.Helper()
		if _, err := v.verify(t.Context(), token); !errors.Is(err, want) || (want == nil) != (err == nil) {
			t.Errorf("%s: %v, want %v", what, err, want)
		}
		if n := fetches.Load(); n != count {
			t.Errorf("%s: %d fetches, want %d", what, n, count)
		}
	}

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() { v.verify(context.Background(), one) })
	}
	wg.Wait()
	expect("the first requests share a fetch", one, nil, 1)
	expect("EC", sign(t, jwt.SigningMethodES256, ecKey, claims(), "kid", "ec"), nil, 1)
	expect("Ed25519", sign(t, jwt.SigningMethodEdDSA, edKey, claims(), "kid", "ed"), nil, 1)
	expect("the algorithm of the key", sign(t, jwt.SigningMethodRS512, rsaKey, claims(), "kid", "one"), auth.ErrInvalid, 1)
	expect("unknown key, too soon", two, auth.ErrInvalid, 1)
	move(11*time.Second, "two", 200)
	expect("unknown key", two, nil, 2)
	expect("removed key", one, auth.ErrInvalid, 2)
	for _, kid := range []string{"enc", "oct", "off", "zz", ""} {
		expect(kid, sign(t, jwt.SigningMethodRS256, rsaKey, claims(), "kid", kid), auth.ErrInvalid, 2)
	}
	expect("secret in the set", sign(t, jwt.SigningMethodHS256, secret, claims(), "kid", "oct"), auth.ErrInvalid, 2)

	move(2*time.Hour, "two", 500)
	if _, err := v.verify(t.Context(), two); err != nil { // starts a fetch in the background
		t.Errorf("provider is down: %v", err)
	}
	for v.keys.isRunning() {
		time.Sleep(time.Millisecond)
	}
	expect("provider is still down", two, nil, 3)
	move(25*time.Hour, "two", 500)
	expect("keys are too old", two, ErrKeysUnavailable, 4)
	move(11*time.Second, "two", 200)
	expect("provider is back", two, nil, 5)
}

func (s *keySet) isRunning() bool { s.mu.Lock(); defer s.mu.Unlock(); return s.running != nil }

func TestJWT5_Mistakes(t *testing.T) {
	small, _ := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	for want, change := range map[string]func(*Config){
		"exactly one":               func(c *Config) { c.JWKSURL = "https://a" },
		"exactly one of":            func(c *Config) { c.Key = nil },
		"at least 32 bytes":         func(c *Config) { c.Key = []byte("short") },
		"not a supported key":       func(c *Config) { c.Key = rsaKey },
		"at least 2048 bits":        func(c *Config) { c.Key = &rsa.PublicKey{} },
		"needs the curve":           func(c *Config) { c.Key = &small.PublicKey },
		"wrong size":                func(c *Config) { c.Key = ed25519.PublicKey("x") },
		"must use https":            func(c *Config) { c.Key, c.JWKSURL = nil, "http://a.b" },
		"Issuer is required":        func(c *Config) { c.Issuer = "" },
		"either Audience":           func(c *Config) { c.Audience = "" },
		"Leeway must be":            func(c *Config) { c.Leeway = time.Hour },
		"principal function is nil": nil,
	} {
		cfg := Config{Key: secret, Issuer: "me", Audience: "api"}
		principal := func(context.Context, Claims) (string, error) { return "", nil }
		if change == nil {
			principal = nil
		} else {
			change(&cfg)
		}
		r := goflow.New()
		r.Auth(Bearer("jwt", cfg, principal))
		if err := r.Finalize(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error %v, want %s", err, want)
		}
	}
}

func TestJWT6_Bearer(t *testing.T) {
	users := Bearer("jwt", Config{Key: secret, Issuer: "me", Audience: "api"}, func(_ context.Context, c Claims) (string, error) {
		if c.Subject == "blocked" {
			return "", auth.ErrInvalid
		}
		return c.Subject, nil
	})
	r := goflow.New(goflow.WithLogger(slog.New(slog.DiscardHandler)), goflow.WithOpenAPI(goflow.OpenAPIConfig{Title: "t", Version: "1"}))
	r.GET("/me", goflow.Procedure().Auth(users).Handler(func(c *goflow.Context, _ goflow.None) (goflow.None, error) {
		return goflow.None{}, c.Text(200, users.Principal(c))
	}))
	later := set("exp", time.Now().Add(time.Hour).Unix())
	for token, status := range map[string]int{
		sign(t, jwt.SigningMethodHS256, secret, claims(later)):                        200,
		sign(t, jwt.SigningMethodHS256, secret, claims(later, set("sub", "blocked"))): 401,
		"x": 401,
	} {
		for range 2 {
			req := httptest.NewRequest("GET", "/me", nil)
			req.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			if r.ServeHTTP(w, req); w.Code != status {
				t.Errorf("%d %s, want %d", w.Code, w.Body, status)
			}
		}
	}
	if doc, err := r.OpenAPI(); err != nil || !strings.Contains(string(doc), `"bearerFormat":"JWT"`) {
		t.Errorf("%v %s", err, doc)
	}
}

func BenchmarkVerify(b *testing.B) {
	token := sign(b, jwt.SigningMethodES256, ecKey, claims())
	for _, noCache := range []bool{false, true} {
		v := build(b, func(c *Config) { c.Key, c.NoCache = &ecKey.PublicKey, noCache })
		b.Run(fmt.Sprintf("ES256/cache=%v", !noCache), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := v.verify(b.Context(), token); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
