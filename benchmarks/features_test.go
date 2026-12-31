package benchmarks

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/auth"
	"github.com/RajaARK99/goflow/middleware"
	"github.com/RajaARK99/goflow/z"
)

// flusher is a discard that streams accept.
type flusher struct{ discard }

func (flusher) FlushError() error { return nil }

// BenchmarkFeature shows what the features cost that a route can use. All
// answer with 1 KB, except those with another size in the name.
func BenchmarkFeature(b *testing.B) {
	body := func(n int) []byte {
		var s strings.Builder
		for i := 0; s.Len() < n; i++ {
			fmt.Fprintf(&s, `{"id":%d,"name":"user %d","email":"user%d@example.com"},`, i, i*7919, i*31)
		}
		return []byte(s.String()[:n])
	}
	small, large := body(1<<10), body(10<<10)
	answer := func(data []byte) goflow.HandlerFunc {
		return func(c *goflow.Context) error { return c.Bytes(200, "application/json", data) }
	}
	cors := goflow.WithCORS(goflow.CORSConfig{Origins: []string{"https://app.example.com"}})
	users := auth.Bearer("bearer", func(_ context.Context, token string) (string, error) { return token, nil })
	for _, tt := range []struct {
		name   string
		opts   []goflow.Option
		mw     []goflow.Middleware
		data   []byte
		header []string
	}{
		{name: "none", data: small},
		{name: "cors-same-site", opts: []goflow.Option{cors}, data: small},
		{name: "cors-other-site", opts: []goflow.Option{cors}, data: small, header: []string{"Origin", "https://app.example.com"}},
		{name: "request-id", mw: []goflow.Middleware{middleware.RequestID(middleware.RequestIDConfig{})}, data: small},
		{name: "rate-limit", mw: []goflow.Middleware{middleware.RateLimit(middleware.Limit{Requests: 1e6, Per: time.Millisecond})}, data: small},
		{name: "timeout", mw: []goflow.Middleware{middleware.Timeout(time.Minute)}, data: small},
		{name: "bearer", mw: []goflow.Middleware{users.Middleware()}, data: small, header: []string{"Authorization", "Bearer abc"}},
		{name: "none-10KB", data: large},
		{name: "compress", mw: []goflow.Middleware{middleware.Compress()}, data: small, header: []string{"Accept-Encoding", "gzip"}},
		{name: "compress-10KB", mw: []goflow.Middleware{middleware.Compress()}, data: large, header: []string{"Accept-Encoding", "gzip"}},
	} {
		b.Run(tt.name, func(b *testing.B) {
			r := goflow.New(tt.opts...)
			r.Use(tt.mw...)
			r.GET("/", answer(tt.data))
			req := httptest.NewRequest("GET", "/", nil)
			for i := 0; i < len(tt.header); i += 2 {
				req.Header.Set(tt.header[i], tt.header[i+1])
			}
			w := httptest.NewRecorder()
			if r.ServeHTTP(w, req); w.Code != 200 {
				b.Fatal(w.Code, w.Body)
			}
			b.ReportAllocs()
			for b.Loop() {
				r.ServeHTTP(discard{http.Header{}}, req)
			}
		})
	}
}

type payment interface{ isPayment() }

type card struct {
	Type   string `json:"type"`
	Number string `json:"number"`
	Expiry string `json:"expiry"`
}

func (card) isPayment() {}

// BenchmarkUnion reads a list of 10 objects.
func BenchmarkUnion(b *testing.B) {
	object := func(tag string) *z.ObjectSchema {
		return z.For(func(c *card, r *z.Rules) { r.Field(&c.Type, z.Literal(tag)) })
	}
	var variants []z.VariantDef
	for _, tag := range []string{"a", "b", "c", "card"} {
		variants = append(variants, z.Variant[card](object(tag)))
	}
	item := `{"type":"card","number":"4111111111111111","expiry":"12/29"}`
	data := []byte("[" + strings.Repeat(item+",", 9) + item + "]")
	run := func(name string, parse func() error) {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := parse(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	one, err := z.Compile[[]card](z.Array(object("card")))
	if err != nil {
		b.Fatal(err)
	}
	run("one-type", func() error { _, err := one.Parse(data); return err })
	for name, s := range map[string]z.Schema{"discriminated-4": z.DiscriminatedUnion[payment]("type", variants), "plain-4": z.Union[payment](variants)} {
		v, err := z.Compile[[]payment](z.Array(s))
		if err != nil {
			b.Fatal(err)
		}
		run(name, func() error { _, err := v.Parse(data); return err })
	}
}

// BenchmarkStream sends 1000 events in each iteration.
func BenchmarkStream(b *testing.B) {
	type price struct {
		Symbol string `json:"symbol"`
		Cents  int    `json:"cents"`
	}
	const n = 1000
	all := make([]price, n)
	shared := make([]*goflow.Event[price], n)
	for i := range all {
		all[i] = price{"ABC", i}
		shared[i] = &goflow.Event[price]{Data: all[i]}
	}
	for name, send := range map[string]func(*goflow.Stream[price]) error{
		"one-by-one": func(s *goflow.Stream[price]) error {
			for _, p := range all {
				if err := s.Send(p); err != nil {
					return err
				}
			}
			return nil
		},
		"together": func(s *goflow.Stream[price]) error { return s.SendAll(all...) },
		"shared": func(s *goflow.Stream[price]) error {
			for _, ev := range shared {
				if err := s.SendEvent(ev); err != nil {
					return err
				}
			}
			return nil
		},
	} {
		r := goflow.New()
		r.GET("/", goflow.Procedure().Events(z.For[price]()).Stream(func(_ *goflow.Context, _ goflow.None, s *goflow.Stream[price]) error {
			err := send(s)
			if err != nil {
				b.Error(err)
			}
			return err
		}))
		b.Run("memory/"+name, func(b *testing.B) {
			b.ReportAllocs()
			req := httptest.NewRequest("GET", "/", nil)
			for b.Loop() {
				r.ServeHTTP(flusher{discard{http.Header{}}}, req)
			}
		})
		b.Run("connection/"+name, func(b *testing.B) {
			s := httptest.NewServer(r)
			defer s.Close()
			for b.Loop() {
				res, err := http.Get(s.URL)
				if err != nil {
					b.Fatal(err)
				}
				if _, err := io.Copy(io.Discard, res.Body); err != nil {
					b.Fatal(err)
				}
				res.Body.Close()
			}
		})
	}
}

func BenchmarkUpload(b *testing.B) {
	type in struct {
		F goflow.File `json:"f"`
	}
	r := goflow.New()
	r.POST("/orders", goflow.Procedure().Input(z.For[in](), goflow.Multipart()).
		Handler(func(*goflow.Context, in) (goflow.None, error) { return goflow.None{}, nil }))
	for _, size := range []int{100 << 10, 10 << 20} {
		data := slicesConcat("--b\r\nContent-Disposition: form-data; name=\"f\"; filename=\"f\"\r\n\r\n", size, "\r\n--b--\r\n")
		b.Run(fmt.Sprintf("%dKB", size>>10), func(b *testing.B) {
			b.SetBytes(int64(size))
			b.ReportAllocs()
			for b.Loop() {
				req := httptest.NewRequest("POST", "/orders", bytes.NewReader(data))
				req.Header.Set("Content-Type", "multipart/form-data; boundary=b")
				r.ServeHTTP(discard{http.Header{}}, req)
			}
		})
	}
}

func slicesConcat(before string, size int, after string) []byte {
	return append(append([]byte(before), bytes.Repeat([]byte("x"), size)...), after...)
}
