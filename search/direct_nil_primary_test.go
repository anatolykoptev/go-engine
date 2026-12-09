package search

import (
	"context"
	"errors"
	"io"
	"testing"
)

// TestSearchDirect_NilPrimaryWithFallbackDoesNotPanic: a typed-nil primary
// browser with a non-nil fallback must not reach the dual-browser wrapper.
// The single-browser path treats a nil cfg.Browser as "skip all scrapers", so
// a nil primary is a misconfiguration: SearchDirect leaves it unwrapped and
// returns zero stats instead of building a wrapper whose Do dereferences the
// nil primary.
//
// Mutation: in SearchDirect (search/direct.go) revert `isNilInterface(cfg.Browser)` to `cfg.Browser == nil` — the typed-nil primary then reaches the dual-browser wrapper and Do panics on the nil dereference, so this test fails.
func TestSearchDirect_NilPrimaryWithFallbackDoesNotPanic(t *testing.T) {
	// Typed nil: the interface is NOT == nil, so the pre-fix `cfg.Browser == nil`
	// entry guard passed it through to the wrapper, and dualBrowser.Do panicked
	// on the nil primary dereference.
	var typedNil *HTTPDoer

	fallback := &mockBrowser{fn: func(_, _ string, _ map[string]string, _ io.Reader) ([]byte, map[string]string, int, error) {
		return nil, nil, 0, errors.New("fallback must not be called for a nil-primary misconfiguration")
	}}

	cfg := DirectConfig{
		Browser:         typedNil,
		FallbackBrowser: fallback,
		DDG:             true,
		Retry:           noRetry(),
	}

	results, stats := SearchDirect(context.Background(), cfg, "test", "en")

	// Observable behaviour of the chosen semantics: a nil primary is a
	// misconfiguration, so SearchDirect skips all scrapers exactly as the
	// single-browser path does for a nil cfg.Browser.
	if len(results) != 0 {
		t.Errorf("results = %d, want 0 (nil primary means skip, not fallback)", len(results))
	}
	if stats.Attempted != 0 || stats.OK != 0 || stats.Empty != 0 || stats.Failed != 0 {
		t.Errorf("nil primary: want zero stats, got %+v", stats)
	}
}
