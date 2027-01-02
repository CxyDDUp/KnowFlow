// Package observe owns the private monitoring listener. It never uses the public router.
package observe

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdk "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

var latency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "knowflow_http_seconds", Help: "Server duration by route template.", Buckets: []float64{.001, .005, .01, .025, .05, .1, .2, .3, .5, .8, 1, 2, 5, 10, 30}}, []string{"route", "method", "status", "interrupted"})
var details = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "knowflow_detail_reads_total", Help: "Version-authorized public document reads."}, []string{"result"})

func Detail(result string) { details.WithLabelValues(result).Inc() }

var cache = prometheus.NewCounterVec(prometheus.CounterOpts{Name: "knowflow_feed_reads_total", Help: "Resolved Feed lookups after coalescing."}, []string{"source"})

func Cache(source string) { cache.WithLabelValues(source).Inc() }
func HTTP(span trace.Span, path, method string, status int, d time.Duration, interrupted bool) {
	latency.WithLabelValues(path, method, strconv.Itoa(status), strconv.FormatBool(interrupted)).Observe(d.Seconds())
	span.SetAttributes(attribute.Int("http.response.status_code", status), attribute.Bool("interrupted", interrupted))
	if status >= 500 || interrupted {
		span.SetStatus(codes.Error, "request failed")
	}
}

func Start(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer("knowflow").Start(ctx, name)
}

// A server-generated trace and parent span fit the existing 64-byte request ID
// column. Only read this value from canonical database rows, never client headers.
func Parent(ctx context.Context, id string) context.Context {
	if len(id) != 48 {
		return ctx
	}
	tid, e := trace.TraceIDFromHex(id[:32])
	sid, f := trace.SpanIDFromHex(id[32:])
	if e != nil || f != nil {
		return ctx
	}
	return trace.ContextWithRemoteSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid, SpanID: sid, Remote: true, TraceFlags: trace.FlagsSampled}))
}

func admin(db *sql.DB, token, role string) http.Handler {
	reg := prometheus.NewRegistry()
	reg.MustRegister(latency, details, cache, collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	if db != nil {
		reg.MustRegister(collectors.NewDBStatsCollector(db, "mysql"), business{db, role})
	}
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", promhttp.HandlerFor(reg, promhttp.HandlerOpts{MaxRequestsInFlight: 1, Timeout: 3 * time.Second}))
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	for _, p := range []string{"heap", "goroutine", "allocs", "block", "mutex"} {
		mux.Handle("GET /debug/pprof/"+p, pprof.Handler(p))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if len(token) < 24 || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", 401)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func Open(ctx context.Context, db *sql.DB, role string) (func(), error) {
	var server *http.Server
	var tp *sdk.TracerProvider
	closeFn := func() {
		shutdown, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		if server != nil {
			_ = server.Shutdown(shutdown)
		}
		if tp != nil {
			_ = tp.Shutdown(shutdown)
		}
	}
	if addr := os.Getenv("KNOWFLOW_ADMIN_ADDR"); addr != "" {
		token := os.Getenv("KNOWFLOW_ADMIN_TOKEN")
		if len(token) < 24 {
			return nil, errors.New("monitoring requires a private token of at least 24 bytes")
		}
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return nil, errors.New("admin listener unavailable")
		}
		server = &http.Server{Handler: admin(db, token, role), ReadHeaderTimeout: 3 * time.Second, IdleTimeout: 30 * time.Second, WriteTimeout: 65 * time.Second}
		go func() {
			if err := server.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
				slog.Error("admin.failed")
			}
		}()
	}
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" || os.Getenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT") != "" {
		exp, err := otlptracehttp.New(ctx)
		if err != nil {
			closeFn()
			return nil, errors.New("trace exporter unavailable")
		}
		tp = sdk.NewTracerProvider(sdk.WithBatcher(exp), sdk.WithResource(resource.NewSchemaless(attribute.String("service.name", "knowflow-"+role))))
		otel.SetTracerProvider(tp)
	}
	return closeFn, nil
}

type business struct {
	db   *sql.DB
	role string
}

func (b business) Describe(ch chan<- *prometheus.Desc) {} // Dynamic per-process gauges.
func (b business) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	query := func(name, sql string, params ...any) {
		var v float64
		if err := b.db.QueryRowContext(ctx, sql, params...).Scan(&v); err != nil {
			ch <- prometheus.NewInvalidMetric(prometheus.NewDesc("knowflow_"+name, name, nil, nil), errors.New("business metrics unavailable"))
			return
		}
		ch <- prometheus.MustNewConstMetric(prometheus.NewDesc("knowflow_"+name, name, nil, prometheus.Labels{"role": b.role}), prometheus.GaugeValue, v)
	}
	switch b.role {
	case "api":
		query("dead_letters", "SELECT COUNT(*) FROM dead_letters WHERE resolved_at IS NULL")
		query("rebuild_checked", "SELECT COALESCE((SELECT checked FROM rebuild_runs ORDER BY id DESC LIMIT 1),0)")
		query("index_builds_active", "SELECT COUNT(*) FROM index_builds WHERE completed_at IS NULL AND active")
		query("ai_input_today", "SELECT COALESCE(SUM(input_tokens),0) FROM model_usage WHERE day_utc=UTC_DATE()")
		query("ai_output_today", "SELECT COALESCE(SUM(output_tokens),0) FROM model_usage WHERE day_utc=UTC_DATE()")
	case "reactions":
		query("pending", "SELECT COUNT(*) FROM reaction_ops WHERE status IN ('unconfirmed','queued')")
	default:
		query("pending", "SELECT COUNT(*) FROM outbox o LEFT JOIN event_receipts r ON r.event_id=o.id AND r.consumer=? WHERE r.event_id IS NULL", b.role)
	}
}
