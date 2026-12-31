package benchmarks

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RajaARK99/goflow"
	"github.com/RajaARK99/goflow/benchmarks/internal/payload"
	"github.com/RajaARK99/goflow/z"
)

type size struct {
	name string
	n    int
}

var sizes = []size{{"100B", 100}, {"1KB", 1 << 10}, {"10KB", 10 << 10}, {"100KB", 100 << 10}}

func BenchmarkInput(b *testing.B) {
	v, err := z.Compile[payload.Order](payload.Schema)
	if err != nil {
		b.Fatal(err)
	}
	fromStruct, err := z.Compile[payload.Order](payload.StructSchema)
	if err != nil {
		b.Fatal(err)
	}
	for _, s := range sizes {
		data := payload.JSON(payload.New(s.n))
		run := func(how string, f func() error) {
			b.Run(fmt.Sprintf("valid-%s/how=%s", s.name, how), func(b *testing.B) {
				b.ReportAllocs()
				b.SetBytes(int64(len(data)))
				for b.Loop() {
					if err := f(); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
		// Neither validates nor refuses unknown fields.
		run("unmarshal", func() error { var o payload.Order; return json.Unmarshal(data, &o) })
		run("by-hand", func() error { _, err := payload.Decode(data); return err })
		run("goflow", func() error { _, err := v.Parse(data); return err })
		run("goflow-for", func() error { _, err := fromStruct.Parse(data); return err })
	}

	valid := string(payload.JSON(payload.New(1 << 10)))
	unknown := new(strings.Builder)
	for i := range 100 {
		fmt.Fprintf(unknown, `"unknown%d":%d,`, i, i)
	}
	for name, data := range map[string]string{
		"invalid-first-1KB": strings.Replace(valid, "Ada Lovelace", "A", 1),
		"unknown-100":       "{" + unknown.String() + valid[1:],
	} {
		for how, f := range map[string]func([]byte) error{
			"by-hand": func(d []byte) error { _, err := payload.Decode(d); return err },
			"goflow":  func(d []byte) error { _, err := v.Parse(d); return err },
		} {
			b.Run(name+"/how="+how, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if f([]byte(data)) == nil {
						b.Fatal("accepted")
					}
				}
			})
		}
	}
}

// post sends the same request again and again.
func post(b *testing.B, h http.Handler, data []byte, status int) {
	b.Helper()
	body := bytes.NewReader(data)
	req := httptest.NewRequest("POST", "/orders", nil)
	req.Header.Set("Content-Type", "application/json")
	send := func(w http.ResponseWriter) {
		body.Reset(data)
		req.Body, req.ContentLength = io.NopCloser(body), int64(len(data))
		h.ServeHTTP(w, req)
	}
	if w := httptest.NewRecorder(); true {
		if send(w); w.Code != status {
			b.Fatalf("status %d: %s", w.Code, w.Body)
		}
	}
	w := discard{http.Header{}}
	b.ReportAllocs()
	for b.Loop() {
		send(w)
	}
}

func BenchmarkOutput(b *testing.B) {
	for _, s := range sizes[1:3] {
		out := payload.New(s.n)
		h := func(*goflow.Context, goflow.None) (payload.Order, error) { return out, nil }
		for name, target := range map[string]*goflow.Endpoint{
			"checked":   goflow.Procedure().Output(payload.Schema).Handler(h),
			"unchecked": goflow.Procedure().Handler(h),
		} {
			b.Run(fmt.Sprintf("%s/how=%s", s.name, name), func(b *testing.B) {
				r := goflow.New()
				r.POST("/orders", target)
				post(b, r, nil, 200)
			})
		}
		b.Run(s.name+"/how=raw-handler", func(b *testing.B) {
			r := goflow.New()
			r.POST("/orders", func(c *goflow.Context) error { return c.JSON(200, out) })
			post(b, r, nil, 200)
		})
	}
}

func BenchmarkRequest(b *testing.B) {
	for _, s := range sizes {
		data := payload.JSON(payload.New(s.n))
		b.Run(s.name+"/how=goflow", func(b *testing.B) { post(b, Goflow(), data, 200) })
		b.Run(s.name+"/how=goflow-input", func(b *testing.B) { post(b, GoflowInput(), data, 200) })
		b.Run(s.name+"/how=by-hand", func(b *testing.B) { post(b, http.HandlerFunc(ByHand), data, 200) })
	}
}

func BenchmarkParallel(b *testing.B) {
	data := payload.JSON(payload.New(1 << 10))
	for name, h := range map[string]http.Handler{"goflow": Goflow(), "by-hand": http.HandlerFunc(ByHand)} {
		b.Run("1KB/how="+name, func(b *testing.B) {
			b.ReportAllocs()
			b.RunParallel(func(pb *testing.PB) {
				body := bytes.NewReader(data)
				req := httptest.NewRequest("POST", "/orders", nil)
				req.Header.Set("Content-Type", "application/json")
				w := discard{http.Header{}}
				for pb.Next() {
					body.Reset(data)
					req.Body, req.ContentLength = io.NopCloser(body), int64(len(data))
					h.ServeHTTP(w, req)
				}
			})
		})
	}
}
