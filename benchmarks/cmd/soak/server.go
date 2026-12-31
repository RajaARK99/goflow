package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/RajaARK99/goflow"
	jwtauth "github.com/RajaARK99/goflow/adapters/jwt"
	ws "github.com/RajaARK99/goflow/adapters/websocket"
	"github.com/RajaARK99/goflow/middleware"
	"github.com/RajaARK99/goflow/z"
)

var secret = []byte(strings.Repeat("s", 32))

type payment interface{ isPayment() }

type card struct {
	Type   string `json:"type" z:"literal=card"`
	Number string `json:"number" z:"min=4"`
}

type bank struct {
	Type string `json:"type" z:"literal=bank"`
	IBAN string `json:"iban"`
}

func (card) isPayment() {}
func (bank) isPayment() {}

type item struct {
	SKU   string `json:"sku" z:"min=3"`
	Count int    `json:"count" z:"min=1, max=1000"`
}

type order struct {
	Email string  `json:"email" z:"email"`
	Note  string  `json:"note" z:"trim, max=500"`
	Pay   payment `json:"pay"`
	Items []item  `json:"items"`
}

type upload struct {
	Title string      `json:"title"`
	File  goflow.File `json:"file"`
}

type tick struct {
	N  int   `json:"n"`
	At int64 `json:"at"`
}

// stats is what the server knows about itself, after a garbage collection.
type stats struct {
	HeapKB     int `json:"heapKB"`
	Objects    int `json:"objects"`
	ResidentKB int `json:"residentKB"`
	Goroutines int `json:"goroutines"`
	Files      int `json:"files"`
	Uploads    int `json:"uploads"`
	Listeners  int `json:"listeners"`
}

type room struct {
	mu        sync.Mutex
	n         int
	listeners map[chan *goflow.Event[tick]]bool
}

func (r *room) join() (chan *goflow.Event[tick], func()) {
	ch := make(chan *goflow.Event[tick], 8)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.listeners[ch] = true
	return ch, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		delete(r.listeners, ch)
	}
}

func (r *room) say() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.n++
	ev := &goflow.Event[tick]{ID: strconv.Itoa(r.n), Data: tick{r.n, time.Now().UnixMicro()}}
	for ch := range r.listeners {
		select {
		case ch <- ev:
		default:
		}
	}
	return len(r.listeners)
}

func residentKB() int {
	b, _ := os.ReadFile("/proc/self/status")
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			n, _ := strconv.Atoi(strings.Fields(v)[0])
			return n
		}
	}
	return 0
}

func newServer() *goflow.Router {
	live := &room{listeners: map[chan *goflow.Event[tick]]bool{}}
	orders := z.For(func(o *order, r *z.Rules) {
		r.Field(&o.Pay, z.DiscriminatedUnion[payment]("type", []z.VariantDef{z.Variant[card](z.For[card]()), z.Variant[bank](z.For[bank]())}))
		r.Field(&o.Items, z.Array(z.For[item]()).Min(1))
	})
	users := jwtauth.Bearer("jwt", jwtauth.Config{Key: secret, Issuer: "soak", Audience: "soak"},
		func(_ context.Context, c jwtauth.Claims) (string, error) { return c.Subject, nil })
	none := func(*goflow.Context, goflow.None) (goflow.None, error) { return goflow.None{}, nil }

	api := goflow.New(
		goflow.WithLogger(slog.New(slog.DiscardHandler)),
		goflow.WithCORS(goflow.CORSConfig{Origins: []string{"https://app.example.com"}, Credentials: true}),
		goflow.WithOpenAPI(goflow.OpenAPIConfig{Path: "/openapi.json", Title: "Soak", Version: "1"}),
	)
	api.Use(middleware.RequestID(middleware.RequestIDConfig{}), middleware.Compress())
	api.POST("/orders", goflow.Procedure().Input(orders).Output(orders).
		Handler(func(_ *goflow.Context, in order) (order, error) { return in, nil }), goflow.With(middleware.Timeout(time.Minute)))
	api.GET("/me", goflow.Procedure().Auth(users).Handler(func(c *goflow.Context, _ goflow.None) (goflow.None, error) {
		return goflow.None{}, c.Text(200, users.Principal(c))
	}))
	api.GET("/limited", goflow.Procedure().Handler(none),
		goflow.With(middleware.RateLimit(middleware.Limit{Requests: 5, Per: time.Second, TrustedProxies: []string{"127.0.0.0/8", "::1"}})))
	api.POST("/files", goflow.Procedure().Input(z.For[upload](), goflow.Multipart()).
		Handler(func(c *goflow.Context, in upload) (goflow.None, error) {
			f, err := in.File.Open()
			if err != nil {
				return goflow.None{}, err
			}
			defer f.Close()
			n, err := io.Copy(io.Discard, f)
			if err != nil {
				return goflow.None{}, err
			}
			return goflow.None{}, c.Text(200, strconv.FormatInt(n, 10))
		}))
	api.GET("/error", func(*goflow.Context) error { return errors.New("broken") }, goflow.Hidden())
	api.GET("/panic", func(*goflow.Context) error { panic("broken") }, goflow.Hidden())
	api.GET("/live", goflow.Procedure().Events(z.For[tick]()).
		Stream(func(c *goflow.Context, _ goflow.None, out *goflow.Stream[tick]) error {
			ticks, leave := live.join()
			defer leave()
			if err := out.Open(); err != nil {
				return err
			}
			for {
				select {
				case <-c.Context().Done():
					return nil
				case ev := <-ticks:
					if err := out.SendEvent(ev); err != nil {
						return err
					}
				}
			}
		}))
	api.GET("/echo", ws.Handler(ws.Config{}, z.For[tick](), z.For[tick](), func(_ *goflow.Context, c *ws.Conn[tick, tick]) error {
		for {
			t, err := c.Receive()
			if err != nil {
				return err
			}
			if err := c.Send(t); err != nil {
				return err
			}
		}
	}), goflow.Hidden())
	api.POST("/say", func(c *goflow.Context) error { return c.Text(200, strconv.Itoa(live.say())) }, goflow.Hidden())
	api.GET("/stats", func(c *goflow.Context) error {
		runtime.GC()
		runtime.GC() // a sync.Pool is emptied by the second one
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		files, _ := os.ReadDir("/proc/self/fd")
		uploads, _ := filepath.Glob(filepath.Join(os.TempDir(), "goflow-upload-*"))
		live.mu.Lock()
		defer live.mu.Unlock()
		return c.JSON(http.StatusOK, stats{
			HeapKB: int(m.HeapAlloc >> 10), Objects: int(m.HeapObjects), ResidentKB: residentKB(),
			Goroutines: runtime.NumGoroutine(), Files: len(files), Uploads: len(uploads), Listeners: len(live.listeners),
		})
	}, goflow.Hidden())
	return api
}
