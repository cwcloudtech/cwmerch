package seo

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// a fake UI: answers index.html after delay, version n, or 500 when failing
func fakeUI(delay time.Duration, failing *atomic.Bool, hits *atomic.Int32) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		time.Sleep(delay)
		if failing.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("<html>v" + string(rune('0'+n)) + "</html>"))
	}))
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("condition not met")
}

func TestTemplateSurvivesACallerHangingUp(t *testing.T) {
	var failing atomic.Bool
	var hits atomic.Int32
	ui := fakeUI(150*time.Millisecond, &failing, &hits)
	defer ui.Close()
	r := New(nil, ui.URL, ui.URL)

	// the caller goes before index.html arrives: its own error, not a fetch error
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := r.Template(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want the caller's deadline", err)
	}
	// the fetch went on and was cached: the next caller gets it at once
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return r.template != "" })
	start := time.Now()
	tpl, err := r.Template(context.Background())
	if err != nil || tpl != "<html>v1</html>" || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("got %q %v in %v", tpl, err, time.Since(start))
	}
	if hits.Load() != 1 {
		t.Fatalf("%d fetches, want 1", hits.Load())
	}
}

func TestTemplateStaleWhileRevalidate(t *testing.T) {
	var failing atomic.Bool
	var hits atomic.Int32
	ui := fakeUI(100*time.Millisecond, &failing, &hits)
	defer ui.Close()
	r := New(nil, ui.URL, ui.URL)
	if _, err := r.Template(context.Background()); err != nil {
		t.Fatal(err)
	}
	// stale: served at once, refreshed in the background
	r.mu.Lock()
	r.templateAt = time.Now().Add(-2 * templateFresh)
	r.mu.Unlock()
	start := time.Now()
	tpl, err := r.Template(context.Background())
	if err != nil || tpl != "<html>v1</html>" || time.Since(start) > 50*time.Millisecond {
		t.Fatalf("stale: got %q %v in %v", tpl, err, time.Since(start))
	}
	waitFor(t, func() bool { tpl, _ := r.Template(context.Background()); return tpl == "<html>v2</html>" })

	// a failed refresh keeps the stale copy, and isn't retried at once
	failing.Store(true)
	r.mu.Lock()
	r.templateAt = time.Now().Add(-2 * templateFresh)
	r.mu.Unlock()
	if tpl, err := r.Template(context.Background()); err != nil || tpl != "<html>v2</html>" {
		t.Fatalf("failing: got %q %v", tpl, err)
	}
	waitFor(t, func() bool { r.mu.Lock(); defer r.mu.Unlock(); return !r.failedAt.IsZero() })
	before := hits.Load()
	if tpl, _ := r.Template(context.Background()); tpl != "<html>v2</html>" {
		t.Fatalf("after failure: %q", tpl)
	}
	time.Sleep(150 * time.Millisecond)
	if hits.Load() != before {
		t.Fatalf("retried within %v", templateRetry)
	}
}

func TestTemplateColdFailureIsAnError(t *testing.T) {
	var failing atomic.Bool
	var hits atomic.Int32
	failing.Store(true)
	ui := fakeUI(0, &failing, &hits)
	defer ui.Close()
	if _, err := New(nil, ui.URL, ui.URL).Template(context.Background()); err == nil {
		t.Fatal("no error without any template")
	}
}
