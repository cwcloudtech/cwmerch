package middleware_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"cwmerch-api/internal/metrics"
	"cwmerch-api/internal/middleware"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/trace/noop"
)

// Bots' addresses (bytes that are not UTF-8, unknown paths and methods) must
// neither break GET /metrics nor add a series each.
func TestMetricsSurviveBots(t *testing.T) {
	m, err := metrics.Setup(context.Background(), metrics.Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Use(middleware.Instrument(noop.NewTracerProvider().Tracer("test"), slog.New(slog.NewTextHandler(io.Discard, nil)), m.Observe, nil))
	r.Get("/items/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	r.Get("/metrics", m.Handler.ServeHTTP)
	call := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	call("GET", "/%c0")
	call("GET", "/items/%c0")
	call("GET", "/wp-config.php")
	call("BREW", "/items/1")
	w := call("GET", "/metrics")
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("GET /metrics = %d: %s", w.Code, body)
	}
	for _, want := range []string{`route="/items/{id}"`, `route="unmatched"`, `method="OTHER"`} {
		if !strings.Contains(body, want) {
			t.Errorf("%s is missing", want)
		}
	}
	for _, no := range []string{"wp-config", "BREW"} {
		if strings.Contains(body, no) {
			t.Errorf("%q must not be a label", no)
		}
	}
}
