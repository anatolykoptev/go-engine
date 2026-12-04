package websearch

import (
	"context"
	"io"
	"testing"

	"github.com/anatolykoptev/go-engine/internal/logcapture"
)

// directMockBrowser returns canned responses for direct_test.
type directMockBrowser struct {
	handler func(method, url string) ([]byte, int)
}

func (m *directMockBrowser) Do(method, url string, _ map[string]string, _ io.Reader) ([]byte, map[string]string, int, error) {
	body, status := m.handler(method, url)
	return body, nil, status, nil
}

func TestSearchDirect_NilBrowser(t *testing.T) {
	results := SearchDirect(context.Background(), DirectConfig{}, "test", "en")
	if results != nil {
		t.Errorf("expected nil with nil browser, got %d results", len(results))
	}
}

func TestSearchDirect_NoEnginesEnabled(t *testing.T) {
	cfg := DirectConfig{
		Browser: &directMockBrowser{handler: func(_, _ string) ([]byte, int) {
			return nil, 200
		}},
	}
	results := SearchDirect(context.Background(), cfg, "test", "en")
	if len(results) != 0 {
		t.Errorf("expected 0 results with no engines, got %d", len(results))
	}
}

func TestSearchDirect_ContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cfg := DirectConfig{
		Browser: &directMockBrowser{handler: func(_, _ string) ([]byte, int) {
			return nil, 200
		}},
		DDG:       true,
		Startpage: true,
	}
	// Should not hang — context already cancelled.
	results := SearchDirect(ctx, cfg, "test", "en")
	// Results may be nil or empty, both are fine.
	_ = results
}

// TestSearchDirect_FailureLogOmitsURL: a scraper failing with a transport error
// is logged without the request URL it quotes.
func TestSearchDirect_FailureLogOmitsURL(t *testing.T) {
	buf := logcapture.Default(t)
	cfg := DirectConfig{
		DDG: true,
		Browser: &mockBrowser{fn: func(_, u string, _ map[string]string, _ io.Reader) ([]byte, map[string]string, int, error) {
			return nil, nil, 0, logcapture.URLError(u + "?k=" + logcapture.KeySentinel + "/search/&count=10")
		}},
	}

	SearchDirect(context.Background(), cfg, "go", "en")

	logcapture.AssertNoKey(t, buf.String())
}
