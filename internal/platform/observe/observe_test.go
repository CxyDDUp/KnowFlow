package observe

import (
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/trace"
)

func TestPrivate(t *testing.T) {
	token := strings.Repeat("k", 32)
	h := admin(nil, token, "api")
	for _, target := range []string{"/metrics", "/debug/pprof/heap", "/debug/pprof/goroutine"} {
		r := httptest.NewRequest("GET", target, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 401 {
			t.Fatal(target, w.Code)
		}
	}
	_, span := Start(t.Context(), "test")
	defer span.End()
	HTTP(span, "/articles/:id", "GET", 200, time.Second, false)
	r := httptest.NewRequest("GET", "/metrics", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "knowflow_http_seconds_bucket") || strings.Contains(w.Body.String(), token) {
		t.Fatal(w.Code)
	}
}
func TestWorkerParent(t *testing.T) {
	provider := trace.NewTracerProvider()
	tr := provider.Tracer("test")
	_, api := tr.Start(t.Context(), "http")
	sc := api.SpanContext()
	api.End()
	p := Parent(t.Context(), sc.TraceID().String()+sc.SpanID().String())
	_, worker := tr.Start(p, "project")
	defer worker.End()
	if worker.SpanContext().TraceID() != sc.TraceID() {
		t.Fatal("lost trace")
	}
}
