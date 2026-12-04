package search

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	kitmetrics "github.com/anatolykoptev/go-kit/metrics"

	"github.com/anatolykoptev/go-engine/metrics"
	"github.com/anatolykoptev/go-engine/sources"
)

// memMarginaliaCache is an in-memory MarginaliaCache implementation for tests.
// getErr/setErr simulate a cache outage.
type memMarginaliaCache struct {
	mu     sync.Mutex
	store  map[string][]byte
	getErr error
	setErr error
	gets   int
	sets   int
	ttls   []time.Duration
}

func newMemMarginaliaCache() *memMarginaliaCache {
	return &memMarginaliaCache{store: map[string][]byte{}}
}

func (c *memMarginaliaCache) Get(_ context.Context, key string) ([]byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gets++
	if c.getErr != nil {
		return nil, c.getErr
	}
	return c.store[key], nil
}

func (c *memMarginaliaCache) Set(_ context.Context, key string, value []byte, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sets++
	c.ttls = append(c.ttls, ttl)
	if c.setErr != nil {
		return c.setErr
	}
	c.store[key] = value
	return nil
}

const marginaliaCacheTestBody = `{"license":"CC","results":[{"url":"https://example.com","title":"T","description":"D","quality":1}]}`

// TestMarginaliaBudget_DefaultIs1000 asserts the default daily budget is the
// 1000/day the maintainer's key allows.
//
// Mutation: revert DefaultMarginaliaDailyBudget to 100 in marginalia.go →
// the 101st Acquire sheds → the loop assertion fails.
func TestMarginaliaBudget_DefaultIs1000(t *testing.T) {
	if DefaultMarginaliaDailyBudget != 1000 {
		t.Fatalf("DefaultMarginaliaDailyBudget = %d, want 1000", DefaultMarginaliaDailyBudget)
	}
	b := NewMarginaliaBudget(0, nil) // non-positive limit → default
	for i := 0; i < 1000; i++ {
		if !b.Acquire() {
			t.Fatalf("acquire %d shed: default budget must allow 1000/day", i+1)
		}
	}
	if b.Acquire() {
		t.Fatal("acquire 1001 within the same day must shed")
	}
}

// TestRunMarginalia_CacheHitSkipsUpstreamAndBudget asserts a repeated query is
// served from the injected cache: no second upstream request and no second
// budget spend.
//
// Mutation: neuter the cache lookup in runMarginalia (drop the hit return, so
// execution always falls through to the budget/upstream path) → the second
// query reaches the budget and the upstream → bc.called becomes 2 and the
// gauge drops to 8 → both assertions fail.
func TestRunMarginalia_CacheHitSkipsUpstreamAndBudget(t *testing.T) {
	m := metrics.New()
	cache := newMemMarginaliaCache()
	bc := &stubDoer{status: 200, body: marginaliaCacheTestBody}
	cfg := DirectConfig{
		MarginaliaDoer:   bc,
		MarginaliaBudget: NewMarginaliaBudget(10, m),
		MarginaliaCache:  cache,
		Metrics:          m,
	}

	res, err := runMarginalia(context.Background(), cfg, "golang iterators")
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	if len(res) != 1 {
		t.Fatalf("first call: got %d results, want 1", len(res))
	}
	if bc.called != 1 {
		t.Fatalf("first call: upstream hits = %d, want 1", bc.called)
	}
	if got := m.Gauge(MetricMarginaliaBudgetRemaining).Value(); got != 9 {
		t.Fatalf("after first call: remaining = %v, want 9", got)
	}

	res2, err := runMarginalia(context.Background(), cfg, "golang iterators")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if len(res2) != 1 || res2[0].URL != "https://example.com" {
		t.Fatalf("second call: results = %+v, want the cached example.com result", res2)
	}
	if bc.called != 1 {
		t.Errorf("cache hit must not reach the upstream: hits = %d, want 1", bc.called)
	}
	if got := m.Gauge(MetricMarginaliaBudgetRemaining).Value(); got != 9 {
		t.Errorf("cache hit must not spend budget: remaining = %v, want 9", got)
	}

	// The entry must carry the 24 h TTL.
	if len(cache.ttls) != 1 || cache.ttls[0] != 24*time.Hour {
		t.Errorf("cache Set TTLs = %v, want exactly one 24h write", cache.ttls)
	}
}

// TestRunMarginalia_CacheKeyNormalizesCaseAndWhitespace asserts the cache key
// is case- and whitespace-insensitive: "golang iterators", "  GOLANG
// Iterators " and "golang   iterators" share one entry.
//
// Mutation: key the cache on the raw query in marginaliaCacheKey (drop
// normalizeMarginaliaQuery) → the differently-cased repeat misses → upstream
// hits become 2 → the assertion fails.
func TestRunMarginalia_CacheKeyNormalizesCaseAndWhitespace(t *testing.T) {
	cache := newMemMarginaliaCache()
	bc := &stubDoer{status: 200, body: marginaliaCacheTestBody}
	cfg := DirectConfig{
		MarginaliaDoer:   bc,
		MarginaliaBudget: NewMarginaliaBudget(10, nil),
		MarginaliaCache:  cache,
	}
	queries := []string{"golang iterators", "  GOLANG   Iterators ", "Golang iterators"}
	for i, q := range queries {
		if _, err := runMarginalia(context.Background(), cfg, q); err != nil {
			t.Fatalf("call %d (%q): %v", i, q, err)
		}
	}
	if bc.called != 1 {
		t.Errorf("normalised repeats must share one cache entry: upstream hits = %d, want 1", bc.called)
	}
}

// TestRunMarginalia_RateLimitedEmptyNotCached asserts the empty degrade of a
// 429 (rate-limited) response is never pinned in the cache: the next query
// must go upstream again and pick up the real results.
//
// Mutation: drop the results != nil guard on the cache write in runMarginalia
// → the 429's nil result is cached as an empty entry → the second call is a
// hit on the pinned empty entry → upstream hits stay 1 and the result set is
// empty → both assertions fail.
func TestRunMarginalia_RateLimitedEmptyNotCached(t *testing.T) {
	calls := 0
	bc := &mockBrowser{fn: func(_, _ string, _ map[string]string, _ io.Reader) ([]byte, map[string]string, int, error) {
		calls++
		if calls == 1 {
			return nil, nil, http.StatusTooManyRequests, nil
		}
		return []byte(marginaliaCacheTestBody), nil, http.StatusOK, nil
	}}
	cache := newMemMarginaliaCache()
	cfg := DirectConfig{
		MarginaliaDoer:   bc,
		MarginaliaBudget: NewMarginaliaBudget(10, nil),
		MarginaliaCache:  cache,
	}

	res, err := runMarginalia(context.Background(), cfg, "golang iterators")
	if err != nil || res != nil {
		t.Fatalf("first call (429): res=%v err=%v, want nil,nil degrade", res, err)
	}

	res2, err := runMarginalia(context.Background(), cfg, "golang iterators")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if len(res2) != 1 || res2[0].URL != "https://example.com" {
		t.Errorf("second call must reach upstream for real results, got %+v", res2)
	}
	if calls != 2 {
		t.Errorf("upstream hits = %d, want 2 (the 429 empty must not be cached)", calls)
	}
}

// TestRunMarginalia_CacheOutageFailsOpen asserts a cache whose Get and Set
// both error never blocks a search: results still come back from upstream.
//
// Mutation: return the Get error from runMarginalia instead of failing open →
// the first call errors → the err assertion fails.
func TestRunMarginalia_CacheOutageFailsOpen(t *testing.T) {
	cache := newMemMarginaliaCache()
	cache.getErr = errors.New("redis: connection refused")
	cache.setErr = errors.New("redis: connection refused")
	bc := &stubDoer{status: 200, body: marginaliaCacheTestBody}
	cfg := DirectConfig{
		MarginaliaDoer:   bc,
		MarginaliaBudget: NewMarginaliaBudget(10, nil),
		MarginaliaCache:  cache,
	}
	res, err := runMarginalia(context.Background(), cfg, "golang iterators")
	if err != nil {
		t.Fatalf("cache outage must not block the search: %v", err)
	}
	if len(res) != 1 {
		t.Fatalf("got %d results, want 1 from upstream despite the outage", len(res))
	}
	if bc.called != 1 {
		t.Errorf("upstream hits = %d, want 1", bc.called)
	}
}

// TestRunMarginalia_CacheMetrics asserts hits and misses are counted with the
// metrics registry.
//
// Mutation: drop the recordMarginaliaCache hit/miss calls in runMarginalia →
// the counters stay 0 → the assertions fail.
func TestRunMarginalia_CacheMetrics(t *testing.T) {
	m := metrics.New()
	cache := newMemMarginaliaCache()
	bc := &stubDoer{status: 200, body: marginaliaCacheTestBody}
	cfg := DirectConfig{
		MarginaliaDoer:   bc,
		MarginaliaBudget: NewMarginaliaBudget(10, nil),
		MarginaliaCache:  cache,
		Metrics:          m,
	}
	if _, err := runMarginalia(context.Background(), cfg, "golang iterators"); err != nil {
		t.Fatalf("first call: %v", err)
	}
	if _, err := runMarginalia(context.Background(), cfg, "golang iterators"); err != nil {
		t.Fatalf("second call: %v", err)
	}
	hits := m.Value(kitmetrics.Label(metricMarginaliaCache, "outcome", "hit"))
	misses := m.Value(kitmetrics.Label(metricMarginaliaCache, "outcome", "miss"))
	if hits != 1 || misses != 1 {
		t.Errorf("cache metrics: hits=%d misses=%d, want 1 and 1", hits, misses)
	}
}

// marginaliaSearchDirectFixture builds a DirectConfig with only Marginalia
// enabled, returning the upstream-counting doer and the registry.
func marginaliaSearchDirectFixture(m *metrics.Registry) (DirectConfig, *stubDoer) {
	bc := &stubDoer{status: 200, body: marginaliaCacheTestBody}
	cfg := DirectConfig{
		Browser:          &stubDoer{status: 200, body: "{}"},
		Marginalia:       true,
		MarginaliaDoer:   bc,
		MarginaliaBudget: NewMarginaliaBudget(50, nil),
		Metrics:          m,
	}
	return cfg, bc
}

// TestSearchDirect_MarginaliaIntentSkips asserts SearchDirect never calls
// Marginalia for news/fresh, shopping, local/maps and navigational queries —
// nor when TimeRange is set — and counts each skip under the rule that fired.
//
// Mutation: neuter the routing gate in SearchDirect (force marginaliaRule = ""
// so the job is always enabled) → the news query reaches the upstream →
// bc.called becomes 1 and the skip counter stays 0 → the assertions fail.
func TestSearchDirect_MarginaliaIntentSkips(t *testing.T) {
	cases := []struct {
		query     string
		timeRange string
		rule      string
	}{
		{"tech news", "", "news_fresh"},
		{"breaking ai developments", "", "news_fresh"},
		{"buy iphone 15", "", "shopping"},
		{"iphone 15 price", "", "shopping"},
		{"coffee near me", "", "local"},
		{"directions to central park", "", "local"},
		{"github.com", "", "navigational"},
		{"https://github.com/user/repo", "", "navigational"},
		{"github sign in", "", "navigational"},
		{"golang iterators", "week", "time_range"},
	}
	for _, tc := range cases {
		t.Run(tc.rule+"/"+tc.query, func(t *testing.T) {
			m := metrics.New()
			cfg, bc := marginaliaSearchDirectFixture(m)
			cfg.TimeRange = tc.timeRange
			SearchDirect(context.Background(), cfg, tc.query, "en")
			if bc.called != 0 {
				t.Errorf("query %q: Marginalia upstream must not be called (rule %q), hits = %d", tc.query, tc.rule, bc.called)
			}
			if got := m.Value(kitmetrics.Label(metricMarginaliaSkip, "rule", tc.rule)); got != 1 {
				t.Errorf("query %q: skip counter for rule %q = %d, want 1", tc.query, tc.rule, got)
			}
		})
	}
}

// TestSearchDirect_MarginaliaTechnicalQueriesPass asserts a technical query
// that merely contains a news, shopping or navigation word — or a file or
// library name that looks like a domain — still reaches Marginalia.
//
// Mutation: neuter the technical-token guard in marginaliaSkipRule (empty the
// marginaliaTechnicalTokens stoplist) → "implement sign in" matches the
// sign-in suffix rule and is skipped → upstream hits become 0 → the
// assertions fail.
func TestSearchDirect_MarginaliaTechnicalQueriesPass(t *testing.T) {
	queries := []string{
		"implement sign in",                   // sign-in phrase, but imperative technical
		"how to implement sign in with oauth", // long technical question
		"python release news",                 // ends in "news", but technical subject
		"buy stripe integration",              // starts with "buy", but technical subject
		"python google maps api",              // maps lookup words in a dev query
		"main.go",                             // file name that looks like a domain
		"index.js",                            // library file name that looks like a domain
		"golang iterators",                    // plain technical query, control case
	}
	for _, q := range queries {
		t.Run(q, func(t *testing.T) {
			m := metrics.New()
			cfg, bc := marginaliaSearchDirectFixture(m)
			res, _ := SearchDirect(context.Background(), cfg, q, "en")
			if bc.called != 1 {
				t.Errorf("technical query %q must reach Marginalia: upstream hits = %d, want 1", q, bc.called)
			}
			if len(res) == 0 {
				t.Errorf("technical query %q: expected results from Marginalia", q)
			}
		})
	}
}

// TestMarginaliaCacheKey_NoAPIKey asserts the cache key carries the
// normalised query and the shared result-count parameter, and never the API
// key — it is built from the query alone.
func TestMarginaliaCacheKey_NoAPIKey(t *testing.T) {
	key := marginaliaCacheKey("  Golang   Iterators ")
	want := "marginalia:v1:count=10:golang iterators"
	if key != want {
		t.Errorf("marginaliaCacheKey = %q, want %q", key, want)
	}
	for _, secret := range []string{"personal-key", "public"} {
		if json.Valid([]byte(key)) || len(key) == 0 {
			t.Fatalf("impossible key shape %q", key)
		}
		if key == secret || len(secret) == 0 {
			t.Errorf("key %q must never be the api key", key)
		}
	}
}

// ensure sources.Result JSON round-trips through the cache path (the cached
// value is the marshalled result slice).
func TestRunMarginalia_CachedResultsRoundTrip(t *testing.T) {
	cache := newMemMarginaliaCache()
	bc := &stubDoer{status: 200, body: marginaliaCacheTestBody}
	cfg := DirectConfig{
		MarginaliaDoer:   bc,
		MarginaliaBudget: NewMarginaliaBudget(10, nil),
		MarginaliaCache:  cache,
	}
	first, err := runMarginalia(context.Background(), cfg, "golang iterators")
	if err != nil {
		t.Fatalf("first call: %v", err)
	}
	second, err := runMarginalia(context.Background(), cfg, "golang iterators")
	if err != nil {
		t.Fatalf("second call: %v", err)
	}
	if len(first) != len(second) || first[0].Title != second[0].Title || first[0].Metadata["license"] != second[0].Metadata["license"] {
		t.Errorf("cached results differ from fresh: %+v vs %+v", first, second)
	}
	var probe []sources.Result
	if err := json.Unmarshal(cache.store[marginaliaCacheKey("golang iterators")], &probe); err != nil {
		t.Errorf("cached payload is not a valid result slice: %v", err)
	}
}
