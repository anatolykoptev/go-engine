package fetch

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type logCapture struct {
	mu   sync.Mutex
	urls []string
}

func (c *logCapture) Enabled(context.Context, slog.Level) bool { return true }
func (c *logCapture) Handle(_ context.Context, r slog.Record) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "url" {
			c.urls = append(c.urls, a.Value.String())
		}
		return true
	})
	return nil
}
func (c *logCapture) WithAttrs([]slog.Attr) slog.Handler { return c }
func (c *logCapture) WithGroup(string) slog.Handler      { return c }

// TestFetchViaByparr_LogOmitsKeyInURL: the byparr success log must carry only
// scheme://host, never the page path or query that may hold an API key.
func TestFetchViaByparr_LogOmitsKeyInURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(byparrResponse{
			Status:   "ok",
			Solution: &byparrSolution{Status: http.StatusOK, Response: "<html>ok</html>"},
		})
	}))
	t.Cleanup(srv.Close)

	h := &logCapture{}
	prev := slog.Default()
	slog.SetDefault(slog.New(h))
	t.Cleanup(func() { slog.SetDefault(prev) })

	f := New(WithByparrFallback(srv.URL))
	const keyURL = "https://api.example.test/SECRETKEY123/page?api_key=SECRETKEY123"
	if _, err := f.fetchViaByparr(context.Background(), keyURL); err != nil {
		t.Fatalf("fetchViaByparr: %v", err)
	}

	if len(h.urls) != 1 {
		t.Fatalf("expected one url attr, got %d: %v", len(h.urls), h.urls)
	}
	if h.urls[0] != "https://api.example.test" {
		t.Errorf("logged url = %q, want %q", h.urls[0], "https://api.example.test")
	}
	if strings.Contains(h.urls[0], "SECRETKEY123") {
		t.Errorf("logged url leaks key: %q", h.urls[0])
	}
}
