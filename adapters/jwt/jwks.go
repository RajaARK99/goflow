package jwtauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"
)

var errUnknownKey = errors.New("the token was signed with an unknown key")

// keySet holds the keys of a provider.
type keySet struct {
	url    string
	client *http.Client

	mu      sync.Mutex
	keys    map[string]*key
	fetched time.Time // the last success
	tried   time.Time
	failure error         // of the last attempt
	running chan struct{} // closed when the attempt that is under way ends
}

func newKeySet(address string, client *http.Client) (*keySet, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("JWKSURL: %w", err)
	}
	ip := net.ParseIP(u.Hostname())
	local := u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
	if u.Host == "" || u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return nil, errors.New("JWKSURL must use https, because whoever changes the keys can sign tokens")
	}
	if client == nil {
		client = &http.Client{Timeout: clientTimeout}
	}
	return &keySet{url: address, client: client}, nil
}

// find returns the key with the ID kid. It waits for the provider only if
// there is no usable key.
func (s *keySet) find(ctx context.Context, kid string, now func() time.Time) (*key, error) {
	s.mu.Lock()
	at := now()
	k := s.lookup(kid)
	age := at.Sub(s.fetched)
	if k != nil && age < freshTime {
		s.mu.Unlock()
		return k, nil
	}
	if s.running == nil && at.Sub(s.tried) >= retryTime {
		s.tried, s.running = at, make(chan struct{})
		go s.refresh(now) // continues if this request ends
	}
	running := s.running
	s.mu.Unlock()
	if k != nil && age < usableTime {
		return k, nil
	}
	if running != nil {
		select {
		case <-running:
		case <-ctx.Done():
			return nil, ErrKeysUnavailable.WithCause(ctx.Err())
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure != nil {
		return nil, ErrKeysUnavailable.WithCause(s.failure)
	}
	if k = s.lookup(kid); k == nil {
		return nil, errUnknownKey
	}
	return k, nil
}

// lookup returns the only key for a token that names none.
func (s *keySet) lookup(kid string) *key {
	if kid == "" && len(s.keys) == 1 {
		for _, k := range s.keys {
			return k
		}
	}
	return s.keys[kid]
}

func (s *keySet) refresh(now func() time.Time) {
	keys, err := s.fetch()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure = err; err == nil {
		s.keys, s.fetched = keys, now()
	}
	close(s.running)
	s.running = nil
}

func (s *keySet) fetch() (map[string]*key, error) {
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch keys: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch keys: status %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxKeySet))
	if err != nil {
		return nil, fmt.Errorf("fetch keys: %w", err)
	}
	return parseKeySet(b)
}

// uncompressedPoint comes before the coordinates of a point (SEC 1).
const uncompressedPoint = 4

type jwk struct {
	Kty, Kid, Use, Alg, Crv string
	N, E, X, Y              string
}

// parseKeySet reads a JWK Set (RFC 7517). Keys that cannot check a signature
// are left out, because a set may contain keys for other purposes.
func parseKeySet(b []byte) (map[string]*key, error) {
	var set struct{ Keys []jwk }
	if err := json.Unmarshal(b, &set); err != nil {
		return nil, fmt.Errorf("the keys are not valid JSON: %w", err)
	}
	keys := map[string]*key{}
	for _, j := range set.Keys {
		if j.Use != "" && j.Use != "sig" {
			continue
		}
		public, err := j.public()
		if err != nil {
			continue
		}
		k, err := newKey(public)
		if err != nil {
			continue
		}
		if j.Alg != "" {
			if !slices.Contains(k.algorithms, j.Alg) {
				continue
			}
			k.algorithms = []string{j.Alg}
		}
		keys[j.Kid] = &k
	}
	if len(keys) == 0 {
		return nil, errors.New("the provider has no key that can check signatures")
	}
	return keys, nil
}

func (j jwk) public() (any, error) {
	number := func(s string) []byte {
		b, err := base64.RawURLEncoding.DecodeString(s)
		if err != nil {
			return nil
		}
		return b
	}
	switch j.Kty {
	case "RSA":
		e := new(big.Int).SetBytes(number(j.E))
		if !e.IsInt64() || e.Int64() < minRSAExponent || e.Int64() > math.MaxInt32 {
			return nil, errors.New("invalid exponent")
		}
		return &rsa.PublicKey{N: new(big.Int).SetBytes(number(j.N)), E: int(e.Int64())}, nil
	case "EC":
		curve := map[string]elliptic.Curve{"P-256": elliptic.P256(), "P-384": elliptic.P384(), "P-521": elliptic.P521()}[j.Crv]
		if curve == nil {
			return nil, errors.New("unknown curve")
		}
		const bitsPerByte = 8
		size := (curve.Params().BitSize + bitsPerByte - 1) / bitsPerByte // rounded up
		x, y := number(j.X), number(j.Y)
		if len(x) != size || len(y) != size {
			return nil, errors.New("invalid point")
		}
		return ecdsa.ParseUncompressedPublicKey(curve, slices.Concat([]byte{uncompressedPoint}, x, y)) // checks the point
	case "OKP":
		if j.Crv != "Ed25519" {
			return nil, errors.New("unknown curve")
		}
		return ed25519.PublicKey(number(j.X)), nil
	}
	return nil, errors.New("not a public key") // in particular "oct", which is a secret
}
