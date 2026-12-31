// Package otelgoflow reports the requests of a goflow API to OpenTelemetry:
//
//	api.Use(otelgoflow.Middleware(otelgoflow.Config{}))
//
// Set up the OpenTelemetry SDK as usual; without it, nothing is reported.
// Every request gets a span with the name and attributes of the semantic
// conventions for HTTP servers, and counts for the metric
// http.server.request.duration.
//
// Spans and metrics have the pattern of the route, such as "/users/:id". The
// path is only in the span, and the query is left out, because it may contain
// secrets.
package otelgoflow

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/propagation"
	semconv "go.opentelemetry.io/otel/semconv/v1.45.0"
	"go.opentelemetry.io/otel/semconv/v1.45.0/httpconv"
	"go.opentelemetry.io/otel/trace"

	"github.com/RajaARK99/goflow"
)

const name = "github.com/RajaARK99/goflow/adapters/otel"

// Config replaces the global providers of OpenTelemetry.
type Config struct {
	TracerProvider trace.TracerProvider
	MeterProvider  metric.MeterProvider
	Propagator     propagation.TextMapPropagator
}

// requestTrace adds the ID of the trace to what goflow logs.
type requestTrace struct{ id trace.TraceID }

func (t requestTrace) LogAttr() slog.Attr { return slog.String("trace_id", t.id.String()) }

var traceKey = goflow.NewKey[requestTrace]("trace")

// Middleware reports requests. Add it to the router and before other
// middleware, so that it sees all of them.
//
// The span is in [goflow.Context.Context], so libraries that get this context
// add their own spans to it. The ID of the trace is added to what goflow logs
// about a request.
func Middleware(cfg Config) goflow.Middleware {
	if cfg.TracerProvider == nil {
		cfg.TracerProvider = otel.GetTracerProvider()
	}
	if cfg.MeterProvider == nil {
		cfg.MeterProvider = otel.GetMeterProvider()
	}
	if cfg.Propagator == nil {
		cfg.Propagator = otel.GetTextMapPropagator()
	}
	tracer := cfg.TracerProvider.Tracer(name, trace.WithSchemaURL(semconv.SchemaURL))
	duration, err := httpconv.NewServerRequestDuration(cfg.MeterProvider.Meter(name, metric.WithSchemaURL(semconv.SchemaURL)))
	if err != nil {
		return goflow.InvalidMiddleware(fmt.Errorf("otelgoflow: %w", err))
	}
	m := &reporter{tracer: tracer, duration: duration, propagator: cfg.Propagator}
	return func(next goflow.HandlerFunc) goflow.HandlerFunc {
		// Inside WrapHTTP, errors have become responses when next returns, so
		// that the status is known.
		next = goflow.WrapHTTP(func(h http.Handler) http.Handler { return h })(next)
		if next == nil {
			return nil
		}
		return func(c *goflow.Context) error { return m.serve(c, next) }
	}
}

type reporter struct {
	tracer     trace.Tracer
	duration   httpconv.ServerRequestDuration
	propagator propagation.TextMapPropagator
	sets       sync.Map // series => attribute.Set, of which there are few
}

// series identifies a line in the metrics.
type series struct {
	method, route, scheme string
	status                int
}

func (m *reporter) serve(c *goflow.Context, next goflow.HandlerFunc) (err error) {
	start := time.Now()
	r := c.Request()
	s := series{knownMethod(r.Method), c.RoutePattern(), "http", 0}
	if r.TLS != nil {
		s.scheme = "https"
	}

	spanName := s.method
	if spanName == "_OTHER" {
		spanName = "HTTP"
	}
	if s.route != "" {
		spanName += " " + s.route
	}
	ctx := m.propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
	ctx, span := m.tracer.Start(ctx, spanName, trace.WithSpanKind(trace.SpanKindServer), trace.WithTimestamp(start))
	if span.IsRecording() {
		host, _, splitErr := net.SplitHostPort(r.Host)
		if splitErr != nil {
			host = r.Host
		}
		attrs := []attribute.KeyValue{
			semconv.HTTPRequestMethodKey.String(s.method), semconv.URLScheme(s.scheme), semconv.URLPath(r.URL.Path), semconv.ServerAddress(host),
		}
		if s.method == "_OTHER" {
			attrs = append(attrs, semconv.HTTPRequestMethodOriginal(r.Method))
		}
		if s.route != "" {
			attrs = append(attrs, semconv.HTTPRoute(s.route))
		}
		span.SetAttributes(attrs...)
	}
	c.SetContext(ctx)
	if id := span.SpanContext().TraceID(); id.IsValid() {
		traceKey.Set(c, requestTrace{id})
	}

	panicked := true
	defer func() {
		s.status = c.Status()
		if panicked && s.status == 0 {
			s.status = http.StatusInternalServerError // what goflow is about to send
		}
		if span.IsRecording() {
			if s.status != 0 {
				span.SetAttributes(semconv.HTTPResponseStatusCode(s.status))
			}
			if err != nil && s.status >= http.StatusInternalServerError {
				span.RecordError(err)
			}
			if panicked || s.status >= http.StatusInternalServerError {
				span.SetStatus(codes.Error, "")
				span.SetAttributes(errorType(s.status))
			}
		}
		span.End()
		m.duration.RecordSet(ctx, time.Since(start).Seconds(), m.set(s))
	}()
	err = next(c)
	panicked = false
	return err
}

func errorType(status int) attribute.KeyValue {
	return semconv.ErrorTypeKey.String(fmt.Sprint(status))
}

func (m *reporter) set(s series) attribute.Set {
	if v, ok := m.sets.Load(s); ok {
		return v.(attribute.Set)
	}
	attrs := []attribute.KeyValue{semconv.HTTPRequestMethodKey.String(s.method), semconv.URLScheme(s.scheme)}
	if s.route != "" {
		attrs = append(attrs, semconv.HTTPRoute(s.route))
	}
	if s.status != 0 { // otherwise the client had gone
		attrs = append(attrs, semconv.HTTPResponseStatusCode(s.status))
	}
	if s.status >= http.StatusInternalServerError {
		attrs = append(attrs, errorType(s.status))
	}
	set := attribute.NewSet(attrs...)
	m.sets.Store(s, set)
	return set
}

// knownMethod keeps clients from making up any number of methods.
func knownMethod(method string) string {
	if strings.Contains(" GET HEAD POST PUT PATCH DELETE OPTIONS CONNECT TRACE QUERY ", " "+method+" ") {
		return method
	}
	return "_OTHER"
}
