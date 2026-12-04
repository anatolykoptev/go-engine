//nolint:goconst
package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	stealth "github.com/anatolykoptev/go-stealth"

	kithttputil "github.com/anatolykoptev/go-kit/httputil"
	kitmetrics "github.com/anatolykoptev/go-kit/metrics"

	"github.com/anatolykoptev/go-engine/metrics"
	"github.com/anatolykoptev/go-engine/sources"
	"github.com/anatolykoptev/go-engine/websearch"
)

const (
	metricMarginaliaRequests = "marginalia_requests"
	marginaliaDirectScore    = 1.0

	// DefaultMarginaliaDailyBudget is the default per-calendar-day query cap
	// enforced by MarginaliaBudget when NewMarginaliaBudget is called with a
	// non-positive limit, and the ceiling consumers should clamp operator
	// overrides to. It equals the daily cap the Marginalia maintainer granted
	// for the personal non-commercial key. One budget Acquire is exactly one
	// upstream request (runMarginalia is single-attempt), so the cap is the
	// true upstream ceiling.
	DefaultMarginaliaDailyBudget = 1000

	// marginaliaResultCount is the number of results requested from the
	// Marginalia API per query. It is a shared constant because it is part of
	// the upstream response shape: the request URL and the response-cache key
	// are both built from it, so changing it invalidates prior cache entries
	// automatically.
	marginaliaResultCount = 10

	// marginaliaIntentMaxTokens is the length ceiling for the intent-keyword
	// rules: longer queries are questions or technical descriptions by shape.
	marginaliaIntentMaxTokens = 4

	// marginaliaSignInMaxTokens is the length ceiling for the sign-in/up
	// navigational rule ("github sign in" fits, "implement github sign in"
	// does not).
	marginaliaSignInMaxTokens = 3

	// marginaliaLocalMaxTokens is the length ceiling for the bare map-lookup
	// rule ("google maps" fits, "python google maps api" does not).
	marginaliaLocalMaxTokens = 2

	// marginaliaCacheTTL is how long a cached Marginalia response is served.
	// Marginalia indexes the independent web, blogs, docs and long-tail pages,
	// which change slowly, so 24 h staleness is acceptable for a repeat query.
	marginaliaCacheTTL = 24 * time.Hour

	// metricMarginaliaCache is the response-cache outcome counter, encoded as
	// marginalia_cache_total{outcome=hit|miss}. A hit is served without
	// spending budget or issuing an upstream request; a miss is any lookup
	// that proceeded to the upstream path (absent entry, corrupt entry, or a
	// cache outage — the cache fails open, so an outage reads as misses).
	metricMarginaliaCache = "marginalia_cache_total"

	// metricMarginaliaSkip is the intent-routing skip counter, encoded as
	// marginalia_skip_total{rule=news_fresh|shopping|local|navigational|time_range}.
	// Each SearchDirect call whose query is routed away from Marginalia
	// increments exactly one rule — the one that fired.
	metricMarginaliaSkip = "marginalia_skip_total"

	// MetricMarginaliaBudgetRemaining is the gauge exposing the remaining
	// Marginalia queries for the current UTC calendar day. The registry
	// namespace supplies the prefix at exposition time so it groups with
	// the sibling fan-out metrics in go-search dashboards. Exhaustion is observable as
	// this gauge reaching 0, rather than inferred from an absence of results.
	MetricMarginaliaBudgetRemaining = "marginalia_budget_remaining"

	// marginaliaSourceURL is the link-back the operator promised the
	// Marginalia maintainer in exchange for the personal key. Surfaced in
	// every result's Metadata so a consumer can credit + link the source.
	marginaliaSourceURL = "https://search.marginalia.nu/"
)

// marginaliaAPIBase is the Marginalia API origin. A var so tests can point it
// at an httptest server and count real upstream requests.
var marginaliaAPIBase = "https://api.marginalia.nu/"

// marginaliaDirectDoer is the default doer for Marginalia: a plain,
// SSRF-guarded http.Client with no proxy, no fallback replay and no retry.
// Marginalia is a keyed API, so the key must not travel through a proxy and a
// failed request must not be replayed (each replay would spend granted quota
// the budget gate did not count).
var marginaliaDirectDoer BrowserDoer = newMarginaliaDoer()

// newMarginaliaBase returns the base client for the Marginalia doer: an
// explicit transport with Proxy=nil (http.DefaultTransport honours
// HTTP(S)_PROXY from the environment, which would carry the keyed URL through
// a proxy) and redirects disabled (each hop would be another upstream
// request, one Acquire must stay one request).
func newMarginaliaBase() *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// newMarginaliaDoer wraps newMarginaliaBase with the go-kit SSRF guard, which
// keeps the explicit transport (Proxy stays nil) and CheckRedirect.
func newMarginaliaDoer() *HTTPDoer {
	return &HTTPDoer{Client: kithttputil.NewSSRFGuardedClient(newMarginaliaBase())}
}

// ErrMarginaliaQuotaExhausted is returned by runMarginalia when the daily
// Marginalia budget is spent. It is a deliberate shed outcome, NOT an engine
// failure: callers can errors.Is it to distinguish "out of courtesy quota"
// from a genuine transport/parse error. It is returned promptly (non-blocking)
// and the outbound HTTP request is never issued.
var ErrMarginaliaQuotaExhausted = errors.New("marginalia: daily quota exhausted")

// marginaliaResp is the decoded shape of the Marginalia Nu public search API
// response. The top-level License field (CC-BY-NC-SA 4.0) is surfaced into
// each result's Metadata so consumers can credit + link the source as the
// maintainer's usage terms require.
type marginaliaResp struct {
	License string `json:"license"`
	Results []struct {
		URL         string  `json:"url"`
		Title       string  `json:"title"`
		Description string  `json:"description"`
		Quality     float64 `json:"quality"`
	} `json:"results"`
}

// searchMarginaliaDirect queries the Marginalia Nu search API.
//
// Unexported deliberately: this function issues the HTTP call with no budget
// guard — the per-call quota gate lives in runMarginalia (the sole caller).
// Keeping the HTTP caller package-private is defense-in-depth: no external
// code can reach the transport layer without going through runMarginalia's
// budget.Acquire check, so the quota cannot be spent unguarded. The
// structural invariant (HTTP caller is unexported) is asserted by
// TestMarginalia_HTTPCallerNotExported.
//
// key is the API key path segment (the maintainer grants a personal
// non-commercial key); an empty or whitespace-only key defaults to "public",
// the shared heavily-rate-limited demo key, preserving prior behaviour. The
// key is url.PathEscape'd exactly like the query so a key with an unexpected
// character cannot produce a malformed URL or silently hit a different path.
// Returns nil, nil on 429 (rate-limited) so callers degrade gracefully.
//
// The key is never logged and never included in a returned error: the key is
// redacted from any error string unconditionally (regardless of the error's
// concrete type), not only from *url.Error — a custom BrowserDoer may return
// an error whose text embeds the request URL, and the key is a path segment.
func searchMarginaliaDirect(ctx context.Context, bc BrowserDoer, query, key string, m *metrics.Registry) ([]sources.Result, error) {
	if m != nil {
		m.Incr(metricMarginaliaRequests)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Trim before the empty check so a whitespace-only key falls back to
	// "public" instead of escaping to "%20" and producing a 404.
	key = strings.TrimSpace(key)
	if key == "" {
		key = "public"
	}
	apiURL := marginaliaAPIBase + url.PathEscape(key) + "/search/" + url.PathEscape(query) + "?count=" + strconv.Itoa(marginaliaResultCount)

	// redactKey is the sensitive key value to scrub from error strings. "public"
	// is not sensitive. Both the raw and the url.PathEscape'd form appear in
	// the URL path, so both must be redacted.
	redactKey := key
	if redactKey == "public" {
		redactKey = ""
	}

	// A fetch() of the API from its own origin: a same-origin CORS request,
	// which carries the page as Referer and no Origin.
	headers := websearch.ChromeFetchHeadersFor(bc, stealth.FetchSiteSameOrigin)
	headers["accept"] = "application/json"
	headers["referer"] = "https://api.marginalia.nu/"
	// The Chrome header set carries an explicit Accept-Encoding. Setting it
	// by hand makes Go's transport skip transparent decompression, so the
	// gzip body would reach the JSON decoder undecoded. Drop it (any case) and
	// let the transport negotiate and decode gzip itself.
	for k := range headers {
		if strings.EqualFold(k, "accept-encoding") {
			delete(headers, k)
		}
	}

	data, _, status, err := bc.Do(http.MethodGet, apiURL, headers, nil)
	if err != nil {
		// Redact the key from the error string unconditionally, regardless of
		// the error's concrete type. The key is a path segment, so any error
		// text carrying the request URL carries the key. The prior code only
		// stripped *url.Error; a custom BrowserDoer returning a plain error
		// whose text embeds the URL would leak the key through handleSourceError
		// logging. The underlying error chain is preserved (via Unwrap) so
		// errors.Is(err, context.Canceled/DeadlineExceeded) and errors.As for
		// *ErrRateLimited still hold for upstream classification.
		// The text still carries the request path and query, so the log sites
		// (handleSourceError) print it through safeurl.RedactErr as well.
		return nil, &redactedError{
			err: err,
			msg: "marginalia: request failed: " + redactKeyFromString(err.Error(), redactKey),
		}
	}
	if status == http.StatusTooManyRequests {
		slog.Warn("marginalia: rate limited (429), skipping")
		return nil, nil
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("marginalia: unexpected status %d", status)
	}

	return ParseMarginaliaJSON(data)
}

// redactedError wraps an error with a sanitized message while preserving the
// underlying error chain via Unwrap. This keeps errors.Is / errors.As working
// (so handleSourceError can still classify context.Canceled, *ErrRateLimited,
// etc.) while guaranteeing the key never appears in the error string.
type redactedError struct {
	err error
	msg string
}

func (e *redactedError) Error() string { return e.msg }
func (e *redactedError) Unwrap() error { return e.err }

// redactKeyFromString replaces both the raw and the url.PathEscape'd form of
// key with "[redacted]" in s. If key is empty, s is returned unchanged.
func redactKeyFromString(s, key string) string {
	if key == "" {
		return s
	}
	s = strings.ReplaceAll(s, key, "[redacted]")
	if escaped := url.PathEscape(key); escaped != key {
		s = strings.ReplaceAll(s, escaped, "[redacted]")
	}
	return s
}

// ParseMarginaliaJSON decodes Marginalia public API JSON into sources.Result slice.
// Exported for unit tests.
func ParseMarginaliaJSON(data []byte) ([]sources.Result, error) {
	var resp marginaliaResp
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("marginalia: json decode: %w", err)
	}

	results := make([]sources.Result, 0, len(resp.Results))
	for _, item := range resp.Results {
		if item.URL == "" || item.Title == "" {
			continue
		}
		md := map[string]string{
			"engine":     "marginalia",
			"source_url": marginaliaSourceURL,
			"license":    resp.License,
		}
		results = append(results, sources.Result{
			Title:    item.Title,
			URL:      item.URL,
			Content:  item.Description,
			Score:    marginaliaDirectScore,
			Metadata: md,
		})
	}
	return results, nil
}

// MarginaliaBudgetGate is the per-call quota gate consulted by runMarginalia
// before the Marginalia HTTP request is issued. Acquire returns true if the
// call is permitted (and records the spend), or false if the budget is
// exhausted or unavailable.
//
// Fail-closed contract (mirrors the Brave API Redis cap in the consuming repo):
// when the gate cannot count — e.g. the backing store (Redis) is down, the
// client is nil, or the counter is unreadable — Acquire MUST return false. An
// outage must never amplify spend. Do not invert this to fail-open.
//
// The default in-memory implementation is *MarginaliaBudget (resets on process
// restart, limit = DefaultMarginaliaDailyBudget). A restart-surviving
// implementation (Redis-backed, UTC calendar day) is injected by the consuming
// repo at composition time — see the report for exactly what the consuming repo
// must provide. When nothing is injected, the package-level default
// (defaultMarginaliaBudget) is used so the courtesy quota is still protected.
type MarginaliaBudgetGate interface {
	Acquire() bool
}

// MarginaliaBudget is a self-imposed per-calendar-day query cap for the
// Marginalia source, enforcing the daily cap the maintainer granted for the
// personal non-commercial key (DefaultMarginaliaDailyBudget).
//
// Window: per UTC calendar day (reset at 00:00 UTC). UTC is chosen over a
// host-local timezone because the search service runs on a server where UTC
// is deterministic and host-independent, and a calendar-day boundary (vs a
// rolling 24h window) prevents a burst at a local-TZ midnight from consuming
// 2× the budget across the boundary.
//
// Restart behaviour: the in-memory counter resets to the full limit on every
// process restart. Worst-case daily spend = limit × (restarts+1).
// This repo does NOT carry a Redis dependency for one source; instead the
// budget is exposed as the MarginaliaBudgetGate interface so the consuming repo
// can inject a restart-surviving Redis-backed gate at composition time (same
// shape as internal/engine/brave_api_cap.go). When a persistent gate is
// injected, the default of DefaultMarginaliaDailyBudget is the per-calendar-day
// cap that survives restarts. When nothing is injected, the in-memory
// default applies and the operator controls deploy frequency.
//
// Acquire is non-blocking: when the budget is exhausted it returns false
// promptly so the source sheds load rather than queueing. The remaining budget
// is published to the MetricMarginaliaBudgetRemaining gauge so exhaustion is
// observable (gauge → 0) rather than inferred from an absence of results.
//
// A nil *MarginaliaBudget in DirectConfig falls back to a package-level
// default instance (limit = DefaultMarginaliaDailyBudget, no metrics registry)
// so the quota is enforced even when the consumer has not wired one; wiring
// NewMarginaliaBudget with the consumer's *metrics.Registry additionally
// publishes the remaining-budget gauge.
type MarginaliaBudget struct {
	limit int
	now   func() time.Time
	m     *metrics.Registry

	mu    sync.Mutex
	day   string // "2006-01-02" UTC of the current window
	spent int    // calls issued in the current window
}

// NewMarginaliaBudget returns a MarginaliaBudget with the given per-day limit.
// A non-positive limit defaults to DefaultMarginaliaDailyBudget. When m is
// non-nil the remaining-budget gauge is published.
func NewMarginaliaBudget(limit int, m *metrics.Registry) *MarginaliaBudget {
	return newMarginaliaBudget(limit, m, time.Now)
}

// newMarginaliaBudget is the testable constructor with an injectable clock.
func newMarginaliaBudget(limit int, m *metrics.Registry, now func() time.Time) *MarginaliaBudget {
	if limit <= 0 {
		limit = DefaultMarginaliaDailyBudget
	}
	b := &MarginaliaBudget{limit: limit, now: now, m: m}
	b.reset(now())
	return b
}

// reset starts a fresh window for the given time's UTC calendar day.
func (b *MarginaliaBudget) reset(t time.Time) {
	b.day = t.UTC().Format("2006-01-02")
	b.spent = 0
	b.publishRemaining()
}

// Acquire records one query against the daily budget. It returns true if the
// query is permitted (and decrements remaining), or false if the budget is
// exhausted — non-blocking, never waits. On UTC calendar-day rollover the
// counter resets to the full limit before evaluating the call.
func (b *MarginaliaBudget) Acquire() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	today := b.now().UTC().Format("2006-01-02")
	if today != b.day {
		b.day = today
		b.spent = 0
	}
	if b.spent >= b.limit {
		b.publishRemaining()
		return false
	}
	b.spent++
	b.publishRemaining()
	return true
}

// publishRemaining sets the gauge to limit-spent. Called under b.mu.
func (b *MarginaliaBudget) publishRemaining() {
	if b.m == nil {
		return
	}
	b.m.Gauge(MetricMarginaliaBudgetRemaining).Set(float64(b.limit - b.spent))
}

// defaultMarginaliaBudget is the package-level fallback used when a
// DirectConfig enables Marginalia without wiring a *MarginaliaBudget. It
// enforces the default limit so the courtesy quota is protected even under
// operator misconfiguration, but it has no metrics registry and so does not
// publish the remaining-budget gauge (wire NewMarginaliaBudget with the
// consumer's registry for observability).
var defaultMarginaliaBudget = newMarginaliaBudget(DefaultMarginaliaDailyBudget, nil, time.Now)

// MarginaliaCache is the response-cache store the consuming service injects
// (this module carries no store of its own — no in-process map, no Redis
// dependency). Implementations are typically Redis-backed with a per-entry
// TTL, shared across restarts and replicas.
//
// Contract:
//   - Get returns (nil, nil) on a cache miss. Any non-nil error is an outage:
//     runMarginalia fails open and proceeds to the upstream path, so a cache
//     outage never blocks a search.
//   - Set stores value under key with the given TTL (24 h for Marginalia).
//     A Set error is logged and swallowed for the same fail-open reason.
//
// Keys never contain the API key (see marginaliaCacheKey), so a shared cache
// is safe across key rotations.
type MarginaliaCache interface {
	Get(ctx context.Context, key string) ([]byte, error)
	Set(ctx context.Context, key string, value []byte, ttl time.Duration) error
}

// normalizeMarginaliaQuery collapses the query for cache-key use: case and
// whitespace insensitive, so "Golang", " golang  " and "GOLANG" share one
// entry. Whitespace runs collapse to a single space.
func normalizeMarginaliaQuery(query string) string {
	return strings.ToLower(strings.Join(strings.Fields(query), " "))
}

// marginaliaCacheKey builds the response-cache key for a query. The key is
// the normalised query plus every parameter that changes the upstream
// response — currently only the result count, which is why the count is the
// shared marginaliaResultCount constant rather than a literal in the URL.
// The API key is deliberately NOT part of the cache key: it is a secret, and
// the upstream response does not depend on which granted key asked.
func marginaliaCacheKey(query string) string {
	return "marginalia:v1:count=" + strconv.Itoa(marginaliaResultCount) + ":" + normalizeMarginaliaQuery(query)
}

// recordMarginaliaCache increments the cache outcome counter. Nil-safe.
func recordMarginaliaCache(m *metrics.Registry, outcome string) {
	if m == nil {
		return
	}
	m.Incr(kitmetrics.Label(metricMarginaliaCache, "outcome", outcome))
}

// recordMarginaliaSkip increments the intent-routing skip counter for the
// rule that fired. Nil-safe.
func recordMarginaliaSkip(m *metrics.Registry, rule string) {
	if m == nil {
		return
	}
	m.Incr(kitmetrics.Label(metricMarginaliaSkip, "rule", rule))
}

// marginaliaTechnicalTokens is the stoplist of question/imperative/dev-term
// tokens. A query containing any of them is treated as technical and never
// routed away from Marginalia by the keyword rules below: a technical query
// merely containing a news, shopping or navigation word ("how to implement
// sign in with oauth", "python news parser") must still reach Marginalia.
// This makes the router precision-first: it only skips queries it is sure
// about. Navigational URL detection is exempt — a bare URL or domain is
// unambiguous regardless.
var marginaliaTechnicalTokens = map[string]bool{
	"how": true, "what": true, "why": true, "which": true, "when": true,
	"implement": true, "implementing": true, "implementation": true,
	"build": true, "building": true, "create": true, "creating": true,
	"add": true, "adding": true, "write": true, "writing": true,
	"fix": true, "fixing": true, "debug": true, "debugging": true,
	"use": true, "using": true, "install": true, "installing": true,
	"configure": true, "configuring": true, "migrate": true, "deploy": true,
	"tutorial": true, "example": true, "examples": true, "error": true,
	"python": true, "golang": true, "go": true, "rust": true, "java": true,
	"javascript": true, "typescript": true, "node": true, "react": true,
	"api": true, "library": true, "lib": true, "package": true, "module": true,
	"code": true, "source": true, "git": true, "docker": true,
	"sql": true, "linux": true, "sdk": true, "cli": true, "json": true,
	"regex": true, "function": true, "class": true, "compile": true,
	"kubernetes": true, "npm": true, "pip": true, "cargo": true,
	"framework": true, "vs": true, "versus": true, "alternative": true,
	"alternatives": true, "docs": true, "documentation": true, "guide": true,
	"integration": true, "button": true, "scrape": true, "scraping": true,
	"parser": true, "parsing": true, "crawler": true,
}

// marginaliaWebTLDs is the set of real web TLDs used by bare-domain
// navigational detection. Source-file and library names that merely look
// like domains ("main.go", "index.js", "app.py", "lib.rs", "mod.ts") end in
// code extensions that are not web TLDs, so a whitelist (rather than
// "any dotted token") is what keeps them reaching Marginalia.
var marginaliaWebTLDs = map[string]bool{
	"com": true, "net": true, "org": true, "io": true, "dev": true,
	"ai": true, "app": true, "co": true, "me": true, "info": true,
	"biz": true, "xyz": true, "site": true, "online": true, "tech": true,
	"cloud": true, "edu": true, "gov": true, "ru": true, "de": true,
	"fr": true, "uk": true, "us": true, "ca": true, "au": true, "jp": true,
	"nl": true, "se": true, "no": true, "fi": true, "es": true, "it": true,
	"ch": true, "at": true, "be": true, "gg": true, "fm": true, "tv": true,
}

// isMarginaliaBareDomain reports whether token is a bare domain or host with
// a real web TLD ("github.com", "news.ycombinator.com"), including a host
// with a path ("github.com/user/repo"). Code-file lookalikes are excluded by
// the TLD whitelist.
func isMarginaliaBareDomain(token string) bool {
	host := token
	if i := strings.IndexByte(host, '/'); i >= 0 {
		host = host[:i]
	}
	host = strings.TrimPrefix(host, "www.")
	if !strings.Contains(host, ".") {
		return false
	}
	for _, c := range host {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '.' && c != '-' {
			return false
		}
	}
	tld := host[strings.LastIndexByte(host, '.')+1:]
	return marginaliaWebTLDs[tld]
}

// Edge-anchored intent keyword sets for marginaliaKeywordRule. Anchored
// position matters: the closer/opener role decides intent, while a keyword
// in the middle of a query is incidental.
var (
	marginaliaNewsOpeners     = map[string]bool{"latest": true, "breaking": true}
	marginaliaNewsClosers     = map[string]bool{"news": true, "headlines": true}
	marginaliaShoppingOpeners = map[string]bool{"buy": true, "shop": true, "order": true, "purchase": true}
	marginaliaShoppingClosers = map[string]bool{"price": true, "prices": true, "deal": true, "deals": true, "sale": true, "cheap": true}
)

// marginaliaSkipRule is the single intent-routing decision point for the
// Marginalia source (a planned universal query classifier will replace it;
// until then ALL Marginalia routing logic lives here, so there is exactly
// one place to change).
//
// Marginalia indexes the independent web, blogs, docs and long-tail pages, so
// it adds nothing for news/fresh, shopping, local/maps and navigational
// queries, nor for time-bounded searches (the API has no recency filter).
// The function returns the name of the rule that fired — "time_range",
// "news_fresh", "shopping", "local", "navigational" — or "" when the query
// should reach Marginalia. SearchDirect counts each skip under that rule.
//
// The classifier is deliberately precision-first and crude: it fires only on
// short queries (≤4 tokens) whose intent keyword is anchored at the query's
// edge (first or last token), and never fires at all when any token is a
// technical marker. That is what lets "tech news" skip while "python news
// parser library" reaches Marginalia, and lets "github sign in" skip while
// "implement github oauth sign in" reaches it.
func marginaliaSkipRule(query, timeRange string) string {
	if timeRange != "" {
		return "time_range"
	}
	q := normalizeMarginaliaQuery(query)
	tokens := strings.Fields(q)
	if len(tokens) == 0 {
		return ""
	}

	// Navigational URL/bare-domain detection is exempt from the technical
	// stoplist: a lone URL or domain token is unambiguous (there is no
	// technical question hiding inside one token). A file or library name
	// that looks like a domain ("main.go", "index.js") does not match — its
	// extension is not a web TLD.
	if len(tokens) == 1 && marginaliaIsURLToken(tokens[0]) {
		return "navigational"
	}

	// Keyword rules apply to short queries only; longer queries are
	// questions or technical descriptions by shape.
	if len(tokens) > marginaliaIntentMaxTokens {
		return ""
	}
	// Technical-marker guard: any dev/question token anywhere in the query
	// means the intent keyword is incidental, not the intent.
	for _, tok := range tokens {
		if marginaliaTechnicalTokens[tok] {
			return ""
		}
	}
	return marginaliaKeywordRule(q, tokens)
}

// marginaliaIsURLToken reports whether a lone query token is a URL or a bare
// domain with a real web TLD.
func marginaliaIsURLToken(t string) bool {
	if strings.HasPrefix(t, "http://") || strings.HasPrefix(t, "https://") || strings.HasPrefix(t, "www.") {
		return true
	}
	return isMarginaliaBareDomain(t)
}

// marginaliaKeywordRule evaluates the edge-anchored keyword rules for a short
// query that has already passed the length and technical-marker guards.
func marginaliaKeywordRule(q string, tokens []string) string {
	first, last := tokens[0], tokens[len(tokens)-1]
	if rule := marginaliaSignInRule(q, len(tokens)); rule != "" {
		return rule
	}
	if marginaliaNewsClosers[last] || marginaliaNewsOpeners[first] {
		return "news_fresh"
	}
	if marginaliaShoppingOpeners[first] || marginaliaShoppingClosers[last] {
		return "shopping"
	}
	return marginaliaLocalRule(q, first, last, len(tokens))
}

// marginaliaSignInRule matches a very short query ending in a sign-in phrase
// ("github sign in", "twitter login"). The technical guard keeps
// "implement sign in" and "how to implement sign in" reaching Marginalia.
func marginaliaSignInRule(q string, nTokens int) string {
	if nTokens > marginaliaSignInMaxTokens {
		return ""
	}
	for _, phrase := range []string{"sign in", "signin", "log in", "login", "sign up", "signup"} {
		if strings.HasSuffix(q, phrase) {
			return "navigational"
		}
	}
	return ""
}

// marginaliaLocalRule matches "near me" phrasing, a directions request, or a
// short bare map lookup ("google maps" — two tokens, closer "maps").
func marginaliaLocalRule(q, first, last string, nTokens int) string {
	if strings.Contains(q, "near me") || first == "directions" || last == "directions" {
		return "local"
	}
	if nTokens <= marginaliaLocalMaxTokens && (last == "map" || last == "maps") {
		return "local"
	}
	return ""
}

// marginaliaRouteRule computes the intent-routing verdict for one SearchDirect
// call and counts the skip under the rule that fired (exactly once per call,
// only when Marginalia is enabled).
func marginaliaRouteRule(cfg DirectConfig, query string) string {
	rule := marginaliaSkipRule(query, cfg.TimeRange)
	if cfg.Marginalia && rule != "" {
		recordMarginaliaSkip(cfg.Metrics, rule)
	}
	return rule
}
