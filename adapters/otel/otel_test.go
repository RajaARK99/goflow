package otelgoflow

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/RajaARK99/goflow"
)

func setup(tb testing.TB, sampler sdktrace.Sampler) (http.Handler, *tracetest.SpanRecorder, *sdkmetric.ManualReader, *bytes.Buffer) {
	spans := tracetest.NewSpanRecorder()
	reader := sdkmetric.NewManualReader()
	log := new(bytes.Buffer)
	api := goflow.New(goflow.WithLogger(slog.New(slog.NewTextHandler(log, nil))))
	api.Use(Middleware(Config{
		TracerProvider: sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans), sdktrace.WithSampler(sampler)),
		MeterProvider:  sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)),
		Propagator:     propagation.TraceContext{},
	}))
	api.GET("/users/:id", func(c *goflow.Context) error {
		switch c.Param("id") {
		case "taken":
			return goflow.NewError(409, "taken", "Taken")
		case "broken":
			return errors.New("no database")
		case "panic":
			panic("oh")
		case "child":
			_, child := trace.SpanFromContext(c.Context()).TracerProvider().Tracer("x").Start(c.Context(), "query")
			child.End()
		}
		return c.Text(201, "ok")
	})
	if err := api.Finalize(); err != nil {
		tb.Fatal(err)
	}
	return api, spans, reader, log
}

func TestOTEL1_SpansAndMetrics(t *testing.T) {
	api, spans, reader, log := setup(t, sdktrace.AlwaysSample())
	for _, tt := range []struct {
		method, target, name string
		status               int
		failed               bool
	}{
		{"GET", "/users/7?token=secret", "GET /users/:id", 201, false},
		{"GET", "/users/taken", "GET /users/:id", 409, false},
		{"GET", "/users/broken", "GET /users/:id", 500, true},
		{"GET", "/users/panic", "GET /users/:id", 500, true},
		{"GET", "/missing", "GET", 404, false},
		{"MADEUP", "/users/7", "HTTP", 405, false},
	} {
		spans.Reset()
		r := httptest.NewRequest(tt.method, tt.target, nil)
		r.Header.Set("Traceparent", "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01")
		w := httptest.NewRecorder()
		api.ServeHTTP(w, r)
		ended := spans.Ended()
		if w.Code != tt.status || len(ended) != 1 {
			t.Fatalf("%s: %d, %d spans", tt.target, w.Code, len(ended))
		}
		s := ended[0]
		attrs := fmt.Sprint(s.Attributes())
		if s.Name() != tt.name || s.Parent().SpanID().String() != "b7ad6b7169203331" || (s.Status().Code.String() == "Error") != tt.failed ||
			!strings.Contains(attrs, fmt.Sprint(tt.status)) || strings.Contains(attrs, "secret") {
			t.Errorf("%s: %q, %v, %v", tt.target, s.Name(), s.Status(), attrs)
		}
	}
	if !strings.Contains(log.String(), "trace_id=0af7651916cd43dd8448eb211c80319c") {
		t.Errorf("no trace in the log: %s", log)
	}

	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range data.ScopeMetrics[0].Metrics[0].Data.(metricdata.Histogram[float64]).DataPoints {
		method, _ := p.Attributes.Value("http.request.method")
		route, _ := p.Attributes.Value("http.route")
		status, _ := p.Attributes.Value("http.response.status_code")
		got = append(got, fmt.Sprintf("%s %s %d %d", method.AsString(), route.AsString(), status.AsInt64(), p.Count))
	}
	slices.Sort(got)
	if want := "GET  404 1|GET /users/:id 201 1|GET /users/:id 409 1|GET /users/:id 500 2|_OTHER  405 1"; strings.Join(got, "|") != want || data.ScopeMetrics[0].Metrics[0].Name != "http.server.request.duration" {
		t.Errorf("%s", strings.Join(got, "|"))
	}
}

func TestOTEL2_Children(t *testing.T) {
	api, spans, _, _ := setup(t, sdktrace.AlwaysSample())
	api.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/users/child", nil))
	ended := spans.Ended()
	if len(ended) != 2 || ended[0].Parent().SpanID() != ended[1].SpanContext().SpanID() {
		t.Errorf("%v", ended)
	}
	// Without the SDK, the global providers do nothing.
	quiet := goflow.New()
	quiet.Use(Middleware(Config{}))
	quiet.GET("/", func(c *goflow.Context) error { return c.Text(200, "ok") })
	w := httptest.NewRecorder()
	if quiet.ServeHTTP(w, httptest.NewRequest("GET", "/", nil)); w.Code != 200 {
		t.Errorf("%d", w.Code)
	}
}

func BenchmarkMiddleware(b *testing.B) {
	for name, sampler := range map[string]sdktrace.Sampler{"sampled": sdktrace.AlwaysSample(), "not-sampled": sdktrace.NeverSample()} {
		api, spans, _, _ := setup(b, sampler)
		run(b, name, api, spans)
	}
	plain := goflow.New()
	plain.GET("/users/:id", func(c *goflow.Context) error { return c.Text(201, "ok") })
	run(b, "without", plain, tracetest.NewSpanRecorder())
}

func run(b *testing.B, name string, h http.Handler, spans *tracetest.SpanRecorder) {
	b.Run(name, func(b *testing.B) {
		b.ReportAllocs()
		r := httptest.NewRequest("GET", "/users/7", nil)
		for i := 0; b.Loop(); i++ {
			h.ServeHTTP(httptest.NewRecorder(), r)
			if i%1000 == 0 {
				spans.Reset()
			}
		}
	})
}
