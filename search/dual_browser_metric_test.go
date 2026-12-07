package search

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/anatolykoptev/go-engine/metrics"
)

// TestDualBrowser_FallbackCounter verifies that every fallback increments
// dual_browser_fallback_total exactly once with the bounded reason label,
// and that a successful primary bumps nothing.
//
// Mutation: remove the increment in dualBrowser.Do — every row's counter
// stays 0 and the test fails by assertion.
func TestDualBrowser_FallbackCounter(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		err       error
		wantLabel string
	}{
		{"402 bandwidth exhausted", http.StatusPaymentRequired, nil, "402"},
		{"407 proxy auth", http.StatusProxyAuthRequired, nil, "407"},
		{"503 gateway overloaded", http.StatusServiceUnavailable, nil, "5xx"},
		{"transport error", 0, errors.New("dial: connection refused"), "net_err"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := metrics.New()
			primary := &stubDoer{status: tt.status, err: tt.err}
			fallback := &stubDoer{status: http.StatusOK, body: "fb"}
			d := newDualBrowserWithMetrics(primary, fallback, m)

			if _, _, _, err := d.Do("GET", "http://x", nil, nil); err != nil {
				t.Fatalf("Do: %v", err)
			}
			key := "dual_browser_fallback_total{reason=" + tt.wantLabel + "}"
			if got := m.Snapshot()[key]; got != 1 {
				t.Errorf("%s = %d, want 1 (snapshot: %v)", key, got, m.Snapshot())
			}
		})
	}

	t.Run("primary 200 bumps nothing", func(t *testing.T) {
		m := metrics.New()
		primary := &stubDoer{status: http.StatusOK, body: "ok"}
		fallback := &stubDoer{status: http.StatusOK, body: "fb"}
		d := newDualBrowserWithMetrics(primary, fallback, m)

		if _, _, _, err := d.Do("GET", "http://x", nil, nil); err != nil {
			t.Fatalf("Do: %v", err)
		}
		for key, v := range m.Snapshot() {
			if v != 0 {
				t.Errorf("unexpected counter %s=%d after primary success", key, v)
			}
		}
	})
}

// TestDualBrowser_FallbackCounter_NilRegistry guards the nil-registry path:
// SearchDirect may run with cfg.Metrics == nil.
func TestDualBrowser_FallbackCounter_NilRegistry(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("Do panicked with nil registry: %v", r)
		}
	}()
	primary := &stubDoer{status: http.StatusPaymentRequired}
	fallback := &stubDoer{status: http.StatusOK, body: "fb"}
	d := newDualBrowserWithMetrics(primary, fallback, nil)
	if _, _, _, err := d.Do("GET", "http://x", nil, nil); err != nil {
		t.Fatalf("Do: %v", err)
	}
}

// TestSearchDirect_DualBrowserFallbackCounter is the call-site test: SearchDirect
// must build the dual-browser wrapper with cfg.Metrics so a proxy-quota failure
// on the primary reaches the registry.
//
// Mutation: restore newDualBrowser(cfg.Browser, cfg.FallbackBrowser) in
// SearchDirect — the wrapper carries no registry, the counter never appears
// and the test fails by assertion.
func TestSearchDirect_DualBrowserFallbackCounter(t *testing.T) {
	m := metrics.New()
	primary := &mockBrowser{fn: func(_, _ string, _ map[string]string, _ io.Reader) ([]byte, map[string]string, int, error) {
		return nil, nil, http.StatusPaymentRequired, nil
	}}
	fallback := &mockBrowser{fn: func(_, _ string, _ map[string]string, _ io.Reader) ([]byte, map[string]string, int, error) {
		return []byte(ddgHTML(1)), nil, http.StatusOK, nil
	}}

	cfg := DirectConfig{
		Browser:         primary,
		FallbackBrowser: fallback,
		DDG:             true,
		Retry:           noRetry(),
		Metrics:         m,
	}

	_, _ = SearchDirect(context.Background(), cfg, "test", "en")

	key := "dual_browser_fallback_total{reason=402}"
	if got := m.Snapshot()[key]; got < 1 {
		t.Errorf("%s = %d, want >= 1 (counter must reach the registry through SearchDirect; snapshot: %v)", key, got, m.Snapshot())
	}
}
