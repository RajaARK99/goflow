package middleware

import (
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"math"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/RajaARK99/goflow"
)

// Limit configures [RateLimit].
type Limit struct {
	// Requests is how many requests a client may send in the time Per. They
	// may come at once; after that, they are allowed at an even rate.
	Requests int
	Per      time.Duration
	// Key names the client. Requests with the key "" are not limited. The
	// default is the address of the client, or its /64 network for IPv6,
	// because a client usually has all of that.
	Key func(*goflow.Context) string
	// TrustedProxies are the addresses or networks of your proxies, such as
	// "10.0.0.0/8". Behind a proxy, all connections come from it, so without
	// this setting all clients share one limit. With it, the default Key uses
	// the X-Forwarded-For header of the proxy. The header is ignored in
	// requests from elsewhere, because clients can write anything into it.
	TrustedProxies []string
	// Store counts the requests. The default is a new MemoryStore, which
	// belongs to this process alone.
	Store Store
	// Refuse answers with 503 if the store fails. By default the request is
	// allowed, so that a failure of the store does not stop the API.
	Refuse bool
	// OnError is told about failures of the store, for example to log them.
	OnError func(*goflow.Context, error)
}

// Store counts requests, for example in a database that several processes
// share. It must be safe for concurrent use.
type Store interface {
	// Take counts a request of key, of which requests are allowed in the time
	// per. If it is one too many, Take returns how long to wait for the next
	// one, and otherwise zero. The context ends after 100 milliseconds.
	Take(ctx context.Context, key string, requests int, per time.Duration) (wait time.Duration, err error)
}

// Errors of [RateLimit]. Pass them to the Errors method of a procedure to
// document them.
var (
	ErrRateLimited        = goflow.NewError(http.StatusTooManyRequests, "rate_limited", "Too many requests. Try again later.")
	ErrLimiterUnavailable = goflow.NewError(http.StatusServiceUnavailable, "limiter_unavailable", "The service is not available. Try again later.")
)

const storeTimeout = 100 * time.Millisecond

// RateLimit refuses requests of clients that send too many, with status 429
// and a Retry-After header. Every call has its own count, unless it is given
// a Store that is used elsewhere with the same keys.
func RateLimit(l Limit) goflow.Middleware {
	if l.Requests <= 0 || l.Per <= 0 {
		return goflow.InvalidMiddleware(errors.New("RateLimit: Requests and Per must be positive"))
	}
	if l.Per/time.Duration(l.Requests) == 0 {
		return goflow.InvalidMiddleware(errors.New("RateLimit: more than one request per nanosecond"))
	}
	key := l.Key
	switch trusted, err := parseNetworks(l.TrustedProxies); {
	case err != nil:
		return goflow.InvalidMiddleware(fmt.Errorf("RateLimit: %w", err))
	case key == nil:
		key = clientIP(trusted)
	case len(trusted) > 0:
		return goflow.InvalidMiddleware(errors.New("RateLimit: TrustedProxies has no effect together with Key"))
	}
	memory, inMemory := l.Store.(*MemoryStore)
	if l.Store == nil {
		memory, inMemory = new(MemoryStore), true
	}
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		return func(c *goflow.Context) error {
			k := key(c)
			if k == "" {
				return next(c)
			}
			var wait time.Duration
			if inMemory {
				wait = memory.take(k, l.Requests, l.Per, time.Now())
			} else {
				ctx, cancel := context.WithTimeout(c.Context(), storeTimeout)
				var err error
				wait, err = l.Store.Take(ctx, k, l.Requests, l.Per)
				cancel()
				if err != nil {
					if l.OnError != nil {
						l.OnError(c, err)
					}
					if l.Refuse {
						return ErrLimiterUnavailable.WithCause(err)
					}
					wait = 0
				}
			}
			if wait > 0 {
				c.SetHeader("Retry-After", strconv.FormatInt(int64(math.Ceil(wait.Seconds())), 10))
				return ErrRateLimited
			}
			return next(c)
		}
	}
}

func parseNetworks(list []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, s := range list {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, addrErr := netip.ParseAddr(s)
			if addrErr != nil {
				return nil, fmt.Errorf("%q is not an address or network", s)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// clientIP returns a function that finds the address of the client.
func clientIP(trusted []netip.Prefix) func(*goflow.Context) string {
	isTrusted := func(a netip.Addr) bool {
		for _, p := range trusted {
			if p.Contains(a) {
				return true
			}
		}
		return false
	}
	return func(c *goflow.Context) string {
		r := c.Request()
		ap, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr // not TCP, for example a Unix socket
		}
		addr := ap.Addr().Unmap()
		if len(trusted) > 0 && isTrusted(addr) {
			// Every proxy appends the address it saw. Going back from the
			// end, the first one that is not a proxy is the client.
			hops := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
			for i := len(hops) - 1; i >= 0; i-- {
				a, err := netip.ParseAddr(strings.TrimSpace(hops[i]))
				if err != nil {
					break
				}
				if addr = a.Unmap(); !isTrusted(addr) {
					break
				}
			}
		}
		if addr.Is6() {
			p, _ := addr.WithZone("").Prefix(64)
			addr = p.Addr()
		}
		return addr.String()
	}
}

const (
	shards      = 64
	maxPerShard = 100_000 / shards
)

// MemoryStore counts requests in the memory of the process, for up to 100,000
// clients at a time. The zero value is ready for use.
type MemoryStore struct {
	once   sync.Once
	seed   maphash.Seed
	shards [shards]shard
}

type shard struct {
	mu sync.Mutex
	// full holds, for each client, the time at which all of its requests are
	// available again. A time in the past is the same as no entry.
	full map[string]int64
	_    [48]byte // keeps the locks of two shards out of one cache line
}

// Take implements [Store].
func (s *MemoryStore) Take(_ context.Context, key string, requests int, per time.Duration) (time.Duration, error) {
	return s.take(key, requests, per, time.Now()), nil
}

func (s *MemoryStore) take(key string, requests int, per time.Duration, at time.Time) time.Duration {
	s.once.Do(func() { s.seed = maphash.MakeSeed() })
	sh := &s.shards[maphash.String(s.seed, key)%shards]
	now, cost := at.UnixNano(), int64(per)/int64(requests)

	sh.mu.Lock()
	defer sh.mu.Unlock()
	full, known := sh.full[key]
	next := max(full, now) + cost
	if wait := next - now - int64(per); wait > 0 {
		return time.Duration(wait)
	}
	if !known {
		if sh.full == nil {
			sh.full = map[string]int64{}
		}
		sh.makeRoom(now)
	}
	sh.full[key] = next
	return 0
}

// makeRoom looks at a few entries and removes those that no longer matter. If
// the shard is full of clients that do, one of them is forgotten: that is
// better than using all memory or refusing new clients.
func (sh *shard) makeRoom(now int64) {
	looked := 0
	for k, full := range sh.full { // starts at a random entry
		if full <= now {
			delete(sh.full, k)
		} else if looked >= 8 {
			if len(sh.full) >= maxPerShard {
				delete(sh.full, k)
			}
			return
		}
		if looked++; looked >= 16 {
			return
		}
	}
}
