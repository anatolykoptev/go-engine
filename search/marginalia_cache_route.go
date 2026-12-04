package search

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"strings"
	"time"
	"unicode"

	kitmetrics "github.com/anatolykoptev/go-kit/metrics"

	"github.com/anatolykoptev/go-engine/metrics"
	"github.com/anatolykoptev/go-engine/sources"
)

// MarginaliaCache stores raw Marginalia responses across calls and restarts.
// The consuming repo injects a Redis-backed implementation (same shape as
// MarginaliaBudgetGate); this package carries no Redis dependency.
//
// Fail-open contract, the opposite of the budget gate: when the store cannot
// answer, Get returns (nil, false) and Set is a no-op. A cache outage costs one
// budgeted upstream request, it never blocks a search and never spends more
// than the budget allows.
type MarginaliaCache interface {
	// Get returns the bytes stored under key, or (nil, false) on a miss or any
	// store error.
	Get(ctx context.Context, key string) ([]byte, bool)
	// Set stores val under key for ttl. Errors are swallowed by the
	// implementation.
	Set(ctx context.Context, key string, val []byte, ttl time.Duration)
}

// metricMarginaliaRoutedSkip counts queries kept away from Marginalia by the
// routing rule, labelled by the rule that fired (reason=news|shopping|local|
// navigational).
const metricMarginaliaRoutedSkip = "marginalia_routed_skip"

// marginaliaCacheKey builds the cache key from the normalised query (lowercase,
// whitespace collapsed) plus every parameter that changes the upstream result:
// the result count and the page. Marginalia's search API takes no language
// parameter, so none is part of the key (adding one would only fragment it).
// The API key is never part of the key.
func marginaliaCacheKey(query string) string {
	q := strings.Join(strings.Fields(strings.ToLower(query)), " ")
	return "marginalia:resp:v1:count=" + strconv.Itoa(marginaliaResultCount) + ":page=1:q=" + q
}

// marginaliaCacheGet returns a cached response, counting the hit or miss.
func marginaliaCacheGet(ctx context.Context, c MarginaliaCache, key string, m *metrics.Registry) ([]sources.Result, bool) {
	if raw, ok := c.Get(ctx, key); ok {
		var res []sources.Result
		if err := json.Unmarshal(raw, &res); err == nil && len(res) > 0 {
			if m != nil {
				m.Incr(metricMarginaliaCacheHits)
			}
			return res, true
		}
		slog.Warn("marginalia: undecodable cache entry, treating as miss")
	}
	if m != nil {
		m.Incr(metricMarginaliaCacheMisses)
	}
	return nil, false
}

// marginaliaCacheSet stores a response. Empty results are not cached: a 429 is
// reported as (nil, nil) by searchMarginaliaDirect and must not be pinned for
// 24 h as "no results".
func marginaliaCacheSet(ctx context.Context, c MarginaliaCache, key string, res []sources.Result) {
	if len(res) == 0 {
		return
	}
	raw, err := json.Marshal(res)
	if err != nil {
		slog.Warn("marginalia: cache encode failed", slog.Any("error", err))
		return
	}
	c.Set(ctx, key, raw, MarginaliaCacheTTL)
}

// marginaliaSkipRule is one skip class. A query matches when it holds any
// strong signal (whole token, token prefix or whole-token phrase), or enough
// weak signals: words that also occur in technical queries ("latest rust
// features", "deals with errors in go", "oauth login flow") and so count only
// when the query is at most weakMaxTokens long or holds two distinct weak words.
type marginaliaSkipRule struct {
	reason   string
	tokens   []string
	prefixes []string
	phrases  []string
	weak     []string
}

// weakMaxTokens is the longest query a single weak word can skip on its own.
const weakMaxTokens = 2

// marginaliaSkipRules is checked in order; the first match wins.
var marginaliaSkipRules = []marginaliaSkipRule{
	{
		reason:  "navigational",
		phrases: []string{"official site", "sign in"},
		weak:    []string{"login"},
	},
	{
		reason:   "news",
		tokens:   []string{"сегодня", "погода"},
		prefixes: []string{"новост"},
		weak:     []string{"news", "breaking", "latest", "today", "weather"},
	},
	{
		reason:  "shopping",
		tokens:  []string{"купить", "скидки", "промокод"},
		phrases: []string{"where to buy", "for sale"},
		weak:    []string{"buy", "cheap", "deals", "discount", "coupon", "sale", "shop"},
	},
	{
		reason:  "local",
		tokens:  []string{"nearby", "directions", "рядом"},
		phrases: []string{"near me", "opening hours"},
	},
}

// commonTLDs backs the bare-domain navigational check ("github.com"): a
// dotted single token is a site name only when its last label is a real TLD,
// so file names like "main.go" and library names like "socket.io" stay
// searchable. io, net, ai, dev and app are left out: too many libraries and
// tools are named that way.
var commonTLDs = map[string]struct{}{
	"com": {}, "org": {}, "ru": {}, "co": {}, "edu": {}, "gov": {}, "info": {}, "me": {}, "tv": {}, "xyz": {},
}

func isWordSep(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }

// isSiteName reports a URL, a www. host or a bare "name.tld" query.
func isSiteName(q string) bool {
	if strings.Contains(q, "://") || strings.Contains(q, "www.") {
		return true
	}
	f := strings.Fields(q)
	if len(f) != 1 {
		return false
	}
	i := strings.LastIndex(f[0], ".")
	if i <= 0 {
		return false
	}
	_, ok := commonTLDs[f[0][i+1:]]
	return ok
}

// matches reports whether the tokenised query satisfies the rule. Phrases match
// whole-token sequences, so "sign in" does not fire on "design in rust".
func (r marginaliaSkipRule) matches(tokens []string) bool {
	set := make(map[string]struct{}, len(tokens))
	for _, t := range tokens {
		set[t] = struct{}{}
	}
	for _, w := range r.tokens {
		if _, ok := set[w]; ok {
			return true
		}
	}
	weakHits := 0
	for _, w := range r.weak {
		if _, ok := set[w]; ok {
			weakHits++
		}
	}
	if weakHits >= 2 || (weakHits == 1 && len(tokens) <= weakMaxTokens) {
		return true
	}
	for _, t := range tokens {
		for _, p := range r.prefixes {
			if strings.HasPrefix(t, p) {
				return true
			}
		}
	}
	padded := " " + strings.Join(tokens, " ") + " "
	for _, p := range r.phrases {
		if strings.Contains(padded, " "+strings.Join(strings.FieldsFunc(p, isWordSep), " ")+" ") {
			return true
		}
	}
	return false
}

// marginaliaSkipReason decides, from the query alone, whether Marginalia adds
// value. It indexes independent web, blogs, docs, technical and long-tail
// pages; it is the wrong source for news/fresh, shopping/product, local/maps
// and navigational queries, so those return the rule name that fires ("" =
// call Marginalia).
//
// Deliberately minimal and kept in this one place: the planned universal
// query classifier (query -> tags, sources attached to tags) is meant to
// replace marginaliaSkipReason. The existing classifiers do not cover these
// intents (text.DetectQueryType shapes the answer format, DetectQueryDomain
// routes technical sources), and the keywords here avoid theirs. The freshness
// signal that exists, DirectConfig.TimeRange, is honoured separately in
// SearchDirect. Pure string matching on whole tokens, no IO.
func marginaliaSkipReason(query string) string {
	q := strings.ToLower(query)
	if isSiteName(q) {
		return "navigational"
	}
	tokens := strings.FieldsFunc(q, isWordSep)
	for _, r := range marginaliaSkipRules {
		if r.matches(tokens) {
			return r.reason
		}
	}
	return ""
}

// marginaliaRouteAllows reports whether Marginalia should run for query and
// counts a skip under its rule name.
func marginaliaRouteAllows(query string, m *metrics.Registry) bool {
	reason := marginaliaSkipReason(query)
	if reason == "" {
		return true
	}
	if m != nil {
		m.Incr(kitmetrics.Label(metricMarginaliaRoutedSkip, "reason", reason))
	}
	return false
}
