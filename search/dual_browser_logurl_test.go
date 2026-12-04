package search

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
)

// captureHandler records every log record so a test can read the attrs.
type captureHandler struct {
	mu   sync.Mutex
	recs []slog.Record
}

func (h *captureHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *captureHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.recs = append(h.recs, r.Clone())
	return nil
}
func (h *captureHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *captureHandler) WithGroup(string) slog.Handler      { return h }

// TestDualBrowser_FallbackLogOmitsKeyInURL: a fallback warning must not carry
// the path or query, where engines such as Marginalia keep their API key.
func TestDualBrowser_FallbackLogOmitsKeyInURL(t *testing.T) {
	const keyURL = "https://api.marginalia.example/SECRETKEY123/search?q=go&api_key=SECRETKEY123"
	primary := &stubDoer{err: errors.New("dial: connection refused")}
	fallback := &stubDoer{status: 200, body: "fb"}
	h := &captureHandler{}
	d := newDualBrowserWithLogger(primary, fallback, slog.New(h))

	if _, _, _, err := d.Do("GET", keyURL, nil, nil); err != nil {
		t.Fatalf("fallback path failed: %v", err)
	}

	var warned int
	for _, r := range h.recs {
		r.Attrs(func(a slog.Attr) bool {
			if a.Key != "url" {
				return true
			}
			warned++
			got := a.Value.String()
			if got != "https://api.marginalia.example" {
				t.Errorf("logged url = %q, want %q", got, "https://api.marginalia.example")
			}
			if strings.Contains(got, "SECRETKEY123") || strings.Contains(got, "/search") {
				t.Errorf("logged url leaks path or query: %q", got)
			}
			return true
		})
	}
	if warned != 1 {
		t.Fatalf("expected exactly one url attr in the fallback warning, got %d", warned)
	}
}
