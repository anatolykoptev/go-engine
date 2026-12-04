package queryclass_test

import (
	"context"
	"testing"

	"github.com/anatolykoptev/go-engine/queryclass"
	"github.com/anatolykoptev/go-engine/text"
)

func classify(q string) queryclass.Result {
	return queryclass.Classify(context.Background(), queryclass.Query{Text: q})
}

// marginaliaReason replays #138's first-match-wins reason from the tags:
// the rule order there is navigational, news, shopping, local.
func marginaliaReason(r queryclass.Result) string {
	for _, t := range []queryclass.Tag{queryclass.TagNavigational, queryclass.TagNews, queryclass.TagShopping, queryclass.TagLocal} {
		if r.Has(t) {
			return string(t)
		}
	}
	return ""
}

// The oracle is #138's own table (go-engine branch feat/marginalia-budget-1000,
// search/marginalia_cache_route_test.go, TestMarginaliaSkipReason and
// TestSearchDirect_RoutesMarginaliaByIntent), plus the reviewer's must-call
// cases. Expected values are copied from it, not computed here.
func TestMarginaliaIntentParity(t *testing.T) {
	cases := map[string]string{
		"rust async runtime internals":     "",
		"indieweb blog about zettelkasten": "",
		"свежие новости":                   "news",
		"weather paris":                    "news",
		"news":                             "news",
		"latest ai news today":             "news",
		"latest rust features":             "",
		"async rust today":                 "",
		"hacker news algorithm":            "",
		"weather station arduino":          "",
		"buy vs build":                     "",
		"sale of goods act":                "",
		"deals with errors in go":          "",
		"oauth login flow":                 "",
		"socket.io":                        "",
		"vite.dev":                         "",
		"cheap flights deals":              "shopping",
		"купить ноутбук":                   "shopping",
		"restaurants nearby":               "local",
		"кафе рядом":                       "local",
		"https://example.com/a":            "navigational",
		"youtube login":                    "navigational",
		"news.ycombinator.com":             "navigational",
		"sqlite3.h header":                 "",
		// TestSearchDirect_RoutesMarginaliaByIntent
		"sqlite wal checkpoint internals": "",
		"design in rust":                  "",
		"main.go build tags":              "",
		"buy mechanical keyboard cheap":   "shopping",
		"coffee near me":                  "local",
		"github.com":                      "navigational",
	}
	for q, want := range cases {
		if got := marginaliaReason(classify(q)); got != want {
			t.Errorf("intent reason for %q = %q, want %q (tags %+v)", q, got, want, classify(q).Tags)
		}
	}
}

var legacyToTag = map[text.QueryDomain]queryclass.Tag{
	text.QdWordPress:   queryclass.TagCodeWordPress,
	text.QdClaudeCode:  queryclass.TagCodeClaude,
	text.QdGitHubRepo:  queryclass.TagCodeRepo,
	text.QdHuggingFace: queryclass.TagCodeModel,
	text.QdLibDocs:     queryclass.TagCodeLibDocs,
}

// legacyCorpus is synthetic: positives for every legacy pattern family, plus
// the documented misroutes. Each query is also checked against the legacy
// function itself, so the oracle is the legacy code, not a hand-typed label.
var legacyCorpus = []string{
	"wordpress custom post type", "add_action init", "add_filter the_content", "wp_enqueue_script footer", "wp-cli plugin list",
	"gutenberg block api", "woocommerce hooks", "register_post_type args", "shortcode attributes", "wp rest api auth", "wp-json routes",
	"claude code hooks", "claude-code plugin", "anthropic plugin directory", "pretooluse matcher", "claude.md tips", "claude hook example",
	"claude skill folder", "claude command custom", "knowledge-work-plugins",
	"library for go sqlite", "package for retries", "github repo for pdf", "find repo grpc", "recommend library websocket",
	"best library dates", "suggest package queue", "npm package for qr", "go module for cron", "pip package for ocr", "crate for channels",
	"найди репо grpc", "alternatives to postman",
	"huggingface models", "hugging face datasets", "hf model summarization", "найди модель речи", "модель для ocr", "best model for code",
	"speech model small", "gguf model 8gb", "local llm offline", "open source model ocr",
	"react hooks", "next.js routing", "nextjs app router", "vue composition api", "svelte stores", "angular signals", "tailwind config",
	"prisma migrate", "zod refine", "vitest mocks", "docker healthcheck", "kubernetes ingress", "redis streams", "django orm", "fastapi deps",
	"pytorch dataloader", "tokio spawn", "gin middleware go", "echo framework go", "stripe webhook", "graphql apollo", "terraform s3 backend",
	"socket.io rooms", "express.js middleware", "scikit-learn pipeline", "react native navigation", "d3 scales", "three.js camera",
	"history of rome", "рецепт борща", "best pizza", "coffee near me", "курс доллара", "rust borrow checker", "sqlite wal mode",
	// documented misroutes of the legacy substring matcher:
	"reaction time test", "payment methods in europe", "astronomy photos", "bunny cake recipe", "fast fiber internet price",
	"echo in the mountains", "express shipping to canada", "remix culture essay", "gin cocktail recipe",
}

// Documented, intended differences: the legacy function misroutes these (see
// TestSubstringMisroutesStayGeneral); queryclass leaves them general. Anything
// that differs and is NOT listed here fails the parity test.
var documentedMisroutes = map[string]string{
	"reaction time test":         "substring react in reaction",
	"payment methods in europe":  "substring 'ent ' in payment",
	"astronomy photos":           "substring astro in astronomy",
	"bunny cake recipe":          "substring bun in bunny",
	"fast fiber internet price":  "ambiguous fiber needs a library context token",
	"echo in the mountains":      "ambiguous echo needs a library context token",
	"express shipping to canada": "ambiguous express needs a library context token",
	"remix culture essay":        "ambiguous remix needs a library context token",
	"gin cocktail recipe":        "ambiguous gin needs a library context token",
}

func TestLegacyDomainParity(t *testing.T) {
	differ, same := 0, 0
	for _, q := range legacyCorpus {
		old := text.DetectQueryDomain(q)
		r := classify(q)
		var ok bool
		if old == text.QdGeneral {
			ok = !r.Has(queryclass.TagCode)
		} else {
			ok = r.Top() == legacyToTag[old]
		}
		if ok {
			same++
			if _, listed := documentedMisroutes[q]; listed {
				t.Errorf("%q is listed as a documented misroute but now agrees with legacy", q)
			}
			continue
		}
		differ++
		if why, listed := documentedMisroutes[q]; !listed {
			t.Errorf("undocumented parity diff for %q: legacy=%d new tags=%+v", q, old, r.Tags)
		} else {
			t.Logf("documented diff %q: %s", q, why)
		}
	}
	t.Logf("legacy domain parity: %d same, %d documented diffs of %d", same, differ, len(legacyCorpus))
	if differ != len(documentedMisroutes) {
		t.Errorf("diffs = %d, documented = %d", differ, len(documentedMisroutes))
	}
}

// Every one of the six legacy domains maps to exactly one code.* tag.
func TestSixDomainsMapOneToOne(t *testing.T) {
	seen := map[queryclass.Tag]bool{}
	for d, tag := range legacyToTag {
		if !tag.Within(queryclass.TagCode) || tag == queryclass.TagCode {
			t.Errorf("domain %d maps to %s, want a code.* child", d, tag)
		}
		if seen[tag] {
			t.Errorf("tag %s mapped twice", tag)
		}
		seen[tag] = true
	}
	if len(legacyToTag) != 5 { // the sixth, QdGeneral, is the empty result
		t.Errorf("mapped domains = %d, want 5 plus general", len(legacyToTag))
	}
}

// Library-name misroutes that never changed a legacy domain (an earlier domain
// won) but still fed ExtractLibraryName: "gin " matches inside "plugin ".
var documentedLibraryMisroutes = map[string]string{
	"wp-cli plugin list":         "substring 'gin ' in plugin",
	"anthropic plugin directory": "substring 'gin ' in plugin",
}

func TestLegacyLibraryNameParity(t *testing.T) {
	for _, q := range legacyCorpus {
		if _, listed := documentedMisroutes[q]; listed {
			continue
		}
		if _, listed := documentedLibraryMisroutes[q]; listed {
			if got := classify(q).Library; got != "" {
				t.Errorf("Library(%q) = %q, want empty (legacy misroute)", q, got)
			}
			continue
		}
		if old, got := text.ExtractLibraryName(q), classify(q).Library; old != got {
			t.Errorf("Library(%q) = %q, legacy %q", q, got, old)
		}
	}
}

// Format parity: one deliberate difference class, listed.
func TestLegacyFormatParity(t *testing.T) {
	corpus := []string{
		"rust vs go", "цена биткоина", "сколько стоит macbook", "top 10 rust frameworks", "how to install postgres",
		"установить docker на ubuntu", "history of rome", "лучшие редакторы кода", "best pizza", "step by step guide to sourdough",
		"кто такой линус", "когда вышел go 1.22", "compare tcp udp", "список команд git", "чем отличается map от slice",
	}
	toLegacy := map[queryclass.Format]text.QueryType{
		queryclass.FormatGeneral: text.QtGeneral, queryclass.FormatFact: text.QtFact,
		queryclass.FormatComparison: text.QtComparison, queryclass.FormatList: text.QtList, queryclass.FormatHowTo: text.QtHowTo,
	}
	for _, q := range corpus {
		if got, old := toLegacy[queryclass.DetectFormat(q)], text.DetectQueryType(q); got != old {
			t.Errorf("DetectFormat(%q) = %d, legacy %d", q, got, old)
		}
	}
	// The deliberate difference: comparison words beat fact words.
	if text.DetectQueryType("what is the difference between tcp and udp") != text.QtFact {
		t.Fatal("legacy no longer reads this as fact: update the documented difference")
	}
	if queryclass.DetectFormat("what is the difference between tcp and udp") != queryclass.FormatComparison {
		t.Error("difference-between must be a comparison")
	}
}
