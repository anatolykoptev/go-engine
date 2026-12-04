package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/anatolykoptev/go-engine/metrics"
)

// memCache is an in-memory MarginaliaCache that records its TTL.
type memCache struct {
	mu  sync.Mutex
	m   map[string][]byte
	ttl time.Duration
}

func (c *memCache) Get(_ context.Context, k string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok
}

func (c *memCache) Set(_ context.Context, k string, v []byte, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string][]byte{}
	}
	c.m[k] = v
	c.ttl = ttl
}

// countingBudget counts Acquire calls and always allows.
type countingBudget struct{ n atomic.Int32 }

func (b *countingBudget) Acquire() bool { b.n.Add(1); return true }

func marginaliaServer(t *testing.T, hits *atomic.Int32) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"license":"CC","results":[{"url":"https://a.example/x","title":"A","description":"d"}]}`))
	}))
	t.Cleanup(srv.Close)
	old := marginaliaAPIBase
	marginaliaAPIBase = srv.URL + "/"
	t.Cleanup(func() { marginaliaAPIBase = old })
}

// RED-ON-REVERT: remove the cache lookup in runMarginalia -> the second query
// reaches Acquire and the server: hits = 2, budget = 2 -> both assertions fail.
func TestRunMarginalia_CacheHitSpendsNoBudgetNoRequest(t *testing.T) {
	var hits atomic.Int32
	marginaliaServer(t, &hits)
	m := metrics.New()
	budget := &countingBudget{}
	cache := &memCache{}
	plain := &HTTPDoer{Client: http.DefaultClient}
	cfg := DirectConfig{MarginaliaDoer: plain, MarginaliaBudget: budget, MarginaliaCache: cache, Metrics: m}

	first, err := runMarginalia(context.Background(), cfg, "Rust  Borrow Checker")
	if err != nil || len(first) != 1 {
		t.Fatalf("first: %v %v", first, err)
	}
	// Same query, different case and spacing: the normalised key matches.
	second, err := runMarginalia(context.Background(), cfg, "rust borrow checker")
	if err != nil || len(second) != 1 || second[0].URL != "https://a.example/x" {
		t.Fatalf("second: %v %v", second, err)
	}

	if got := hits.Load(); got != 1 {
		t.Errorf("upstream requests = %d, want 1", got)
	}
	if got := budget.n.Load(); got != 1 {
		t.Errorf("budget Acquire count = %d, want 1", got)
	}
	if got := m.Value(metricMarginaliaCacheHits); got != 1 {
		t.Errorf("cache hits = %d, want 1", got)
	}
	if got := m.Value(metricMarginaliaCacheMisses); got != 1 {
		t.Errorf("cache misses = %d, want 1", got)
	}
	if cache.ttl != 24*time.Hour {
		t.Errorf("cache TTL = %v, want 24h", cache.ttl)
	}
}

func TestRunMarginalia_DifferentQueriesDoNotShareCache(t *testing.T) {
	var hits atomic.Int32
	marginaliaServer(t, &hits)
	cfg := DirectConfig{
		MarginaliaDoer: &HTTPDoer{Client: http.DefaultClient}, MarginaliaBudget: &countingBudget{},
		MarginaliaCache: &memCache{},
	}
	for _, q := range []string{"golang", "rustlang"} {
		if _, err := runMarginalia(context.Background(), cfg, q); err != nil {
			t.Fatal(err)
		}
	}
	if got := hits.Load(); got != 2 {
		t.Errorf("upstream requests = %d, want 2", got)
	}
}

// A 429 comes back as (nil, nil); pinning it for 24 h would hide the source.
func TestRunMarginalia_EmptyResultNotCached(t *testing.T) {
	cache := &memCache{}
	bc := &stubDoer{status: 429}
	cfg := DirectConfig{MarginaliaDoer: bc, MarginaliaBudget: &countingBudget{}, MarginaliaCache: cache}
	for i := 0; i < 2; i++ {
		_, _ = runMarginalia(context.Background(), cfg, "golang")
	}
	if bc.called != 2 {
		t.Errorf("upstream calls = %d, want 2 (429 must not be cached)", bc.called)
	}
}

// RED-ON-REVERT: drop marginaliaRouteAllows from the job's enable condition ->
// the news query reaches the server: hits = 1 -> the == 0 assertion fails.
func TestSearchDirect_RoutesMarginaliaByIntent(t *testing.T) {
	cases := []struct {
		query string
		want  int32
	}{
		{"sqlite wal checkpoint internals", 1},
		{"design in rust", 1}, // "sign in" must not match inside "design"
		{"main.go build tags", 1},
		{"latest ai news today", 0},
		{"buy mechanical keyboard cheap", 0},
		{"coffee near me", 0},
		{"github.com", 0},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			var hits atomic.Int32
			marginaliaServer(t, &hits)
			cfg := DirectConfig{
				Browser:        &stubDoer{status: 200},
				Marginalia:     true,
				MarginaliaDoer: &HTTPDoer{Client: http.DefaultClient},
				Metrics:        metrics.New(),
			}
			SearchDirect(context.Background(), cfg, tc.query, "en")
			if got := hits.Load(); got != tc.want {
				t.Errorf("upstream requests for %q = %d, want %d", tc.query, got, tc.want)
			}
		})
	}
}

func TestMarginaliaSkipReason(t *testing.T) {
	cases := map[string]string{
		"rust async runtime internals":     "",
		"indieweb blog about zettelkasten": "",
		"свежие новости":                   "news",
		"weather paris":                    "news",
		"news":                             "news",
		"latest ai news today":             "news",
		// Weak words inside technical queries must still reach Marginalia.
		"latest rust features":    "",
		"async rust today":        "",
		"hacker news algorithm":   "",
		"weather station arduino": "",
		"buy vs build":            "",
		"sale of goods act":       "",
		"deals with errors in go": "",
		"oauth login flow":        "",
		"socket.io":               "",
		"vite.dev":                "",
		"cheap flights deals":     "shopping",
		"купить ноутбук":          "shopping",
		"restaurants nearby":      "local",
		"кафе рядом":              "local",
		"https://example.com/a":   "navigational",
		"youtube login":           "navigational",
		"news.ycombinator.com":    "navigational",
		"sqlite3.h header":        "",
	}
	for q, want := range cases {
		if got := marginaliaSkipReason(q); got != want {
			t.Errorf("marginaliaSkipReason(%q) = %q, want %q", q, got, want)
		}
	}
}
