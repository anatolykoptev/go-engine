package search

import (
	"bufio"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/anatolykoptev/go-engine/queryclass"
)

// skipReasonFromTags replays marginaliaSkipReason's first-match-wins order
// (navigational, news, shopping, local) from queryclass tags.
func skipReasonFromTags(q string) string {
	r := queryclass.Classify(context.Background(), queryclass.Query{Text: q})
	for _, t := range []queryclass.Tag{queryclass.TagNavigational, queryclass.TagNews, queryclass.TagShopping, queryclass.TagLocal} {
		if r.Has(t) {
			return string(t)
		}
	}
	return ""
}

// parityCorpus is #138's own query lists (TestMarginaliaSkipReason and
// TestSearchDirect_RoutesMarginaliaByIntent) including the must-call cases, the
// queryclass golden set, and underscore queries (tokenizer difference).
func parityCorpus(t *testing.T) []string {
	t.Helper()
	qs := []string{
		"rust async runtime internals", "indieweb blog about zettelkasten", "свежие новости", "weather paris", "news",
		"latest ai news today", "latest rust features", "async rust today", "hacker news algorithm",
		"weather station arduino", "buy vs build", "sale of goods act", "deals with errors in go", "oauth login flow",
		"socket.io", "vite.dev", "cheap flights deals", "купить ноутбук", "restaurants nearby", "кафе рядом",
		"https://example.com/a", "youtube login", "news.ycombinator.com", "sqlite3.h header",
		"sqlite wal checkpoint internals", "design in rust", "main.go build tags", "buy mechanical keyboard cheap",
		"coffee near me", "github.com", "latest_news", "buy_cheap_laptop", "wp_query login",
	}
	f, err := os.Open("../queryclass/testdata/golden.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		q, _, _ := strings.Cut(line, "\t")
		qs = append(qs, q)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return qs
}

// documentedIntentDiffs are the queries on which queryclass intentionally
// differs from marginaliaSkipReason. Anything else that differs fails.
var documentedIntentDiffs = map[string]string{
	// tokenizer: #138 splits on '_', queryclass keeps it so code identifiers stay whole
	"latest_news":      "underscore joins tokens in queryclass",
	"buy_cheap_laptop": "underscore joins tokens in queryclass",
	"wp_query login":   "underscore joins tokens in queryclass (wp_query)",
	// "новост" was a bare prefix in #138
	"новостройка":          "prefix 'новост' matches новостройка (new-build flat) in #138",
	"новостройка в москве": "prefix 'новост' matches новостройка (new-build flat) in #138",
}

// The oracle is the live #138 function, run on the same corpus, not a copy of
// its table.
func TestQueryclassIntentParityWithMarginaliaSkipReason(t *testing.T) {
	seen := map[string]bool{}
	for _, q := range parityCorpus(t) {
		if seen[q] {
			continue
		}
		seen[q] = true
		want, got := marginaliaSkipReason(q), skipReasonFromTags(q)
		why, documented := documentedIntentDiffs[q]
		switch {
		case want == got && documented:
			t.Errorf("%q is documented as a diff (%s) but now agrees", q, why)
		case want != got && !documented:
			t.Errorf("undocumented intent diff for %q: marginaliaSkipReason=%q queryclass=%q", q, want, got)
		}
	}
	for q := range documentedIntentDiffs {
		if !seen[q] {
			t.Errorf("documented diff %q is not in the corpus", q)
		}
	}
}
