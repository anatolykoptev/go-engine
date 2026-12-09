package llm

import (
	"strings"
	"testing"

	"github.com/anatolykoptev/go-engine/sources"
)

// The page text below mirrors the deep-research-local fixture
// (fixture/static.html) after HTML extraction, with markdown emphasis
// standing in for the <b> tags, plus a bullet line and the filler paragraph
// that made the fixture count as a real page.
const skillPage = `Foo 4.2 release notes
Foo 4.2 shipped on **12 March 2026** and adds native support for widgets.
Filler paragraph so the page is long enough to count as a real page, not a block page.
- Foo 4.2 also ships a dark mode for small screens`

// TestMatchQuote_SkillCases ports the citation gate's behaviour (test.sh +
// cite_gate.py has_quote/norm) onto the exported matcher: real quote OK,
// invented quote not found, ellipsis parts in wrong order not found,
// markdown emphasis matches a plain quote only with StripMarkup, and a
// quote under MinQuoteRunes is refused.
func TestMatchQuote_SkillCases(t *testing.T) {
	const realQuote = "Foo 4.2 shipped on 12 March 2026 and adds native support for widgets"
	h := NewHaystack(skillPage, MatchOpts{Ellipsis: true, StripMarkup: true})
	hPlain := NewHaystack(skillPage, MatchOpts{})
	cases := []struct {
		name       string
		hay        Haystack
		quote      string
		wantFound  bool
		wantReason string
	}{
		{"real_quote_ok", h, realQuote, true, ""},
		// The gate pre-stripped HTML; the matcher's StripMarkup is the
		// equivalent step, and without it the emphasis residue blocks the match.
		{"real_quote_needs_strip_markup", hPlain, realQuote, false, HeldQuoteNotInSource},
		{"invented_quote", h, "Foo 4.2 removed the plugin API entirely and doubled throughput", false, HeldQuoteNotInSource},
		{"ellipsis_parts_in_order", h, "Foo 4.2 shipped ... native support for widgets", true, ""},
		{"ellipsis_unicode_char", h, "Foo 4.2 shipped … native support for widgets", true, ""},
		// Each part must appear in order: reversed parts never match.
		{"ellipsis_wrong_order", h, "native support for widgets ... Foo 4.2 shipped on 12 March 2026", false, HeldQuoteNotInSource},
		// Without Ellipsis the separator is literal text and cannot match.
		{"ellipsis_off_is_literal", NewHaystack(skillPage, MatchOpts{StripMarkup: true}),
			"Foo 4.2 shipped ... native support for widgets", false, HeldQuoteNotInSource},
		// A quote whose parts are all empty never matches, however long.
		{"ellipsis_all_parts_empty", h, strings.Repeat("...", MinQuoteRunes), false, HeldQuoteNotInSource},
		{"bullet_matches_with_strip_markup", h, "Foo 4.2 also ships a dark mode for small screens", true, ""},
		// A leading bullet never blocks a substring match anyway (the quote
		// does not carry it); StripMarkup matters for emphasis, not bullets.
		{"bullet_ignores_leading_dash", hPlain, "Foo 4.2 also ships a dark mode for small screens", true, ""},
		{"quote_too_short", h, "short quote", false, HeldQuoteTooShort},
		// Boundary: exactly MinQuoteRunes runes verifies when present.
		{"quote_at_min_length", h, strings.Repeat("a", MinQuoteRunes-1), false, HeldQuoteTooShort},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			found, reason := tc.hay.Has(tc.quote)
			if found != tc.wantFound || reason != tc.wantReason {
				t.Errorf("Has(%q) = (%t, %q), want (%t, %q)", tc.quote, found, reason, tc.wantFound, tc.wantReason)
			}
		})
	}
	// The at-min boundary from the other side.
	if found, reason := h.Has(strings.Repeat("a", MinQuoteRunes)); found || reason != HeldQuoteNotInSource {
		t.Errorf("Has(%d a-runes) = (%t, %q), want (false, %q) — not in the page but not too short",
			MinQuoteRunes, found, reason, HeldQuoteNotInSource)
	}
}

// TestMatchQuote_EllipsisAloneTrimsParts: the separator is written with
// spaces ("A ... B", "... B"); with Ellipsis alone the spaces must not become
// part of the parts, or adjacent text and a leading/trailing separator fail.
// Mutation: search the raw part instead of normalizeFactTextOpts(raw, ...) in
// hasEllipsis and this fails.
func TestMatchQuote_EllipsisAloneTrimsParts(t *testing.T) {
	h := NewHaystack("Foo 4.2 shipped on 12 March 2026 and adds native support for widgets.", MatchOpts{Ellipsis: true})
	for _, q := range []string{
		"Foo 4.2 shipped on 12 March 2026 and adds ... native support for widgets",
		"Foo 4.2 shipped on 12 March ... 2026 and adds native support for widgets",
		"... Foo 4.2 shipped on 12 March 2026 and adds native support",
		"Foo 4.2 shipped on 12 March 2026 and adds native support ...",
	} {
		if found, reason := h.Has(q); !found {
			t.Errorf("Has(%q) = (false, %q), want found", q, reason)
		}
	}
	if found, _ := h.Has("native support for widgets ... Foo 4.2 shipped on 12 March 2026"); found {
		t.Error("parts in wrong order matched")
	}
}

// TestMatchQuote_CitationGateParity pins the places where normalizing the
// quote before splitting it, or a narrower bullet or word-character class,
// would diverge from the citation gate (cite_gate.py norm/has_quote).
// Mutation: split the normalized quote instead of the raw one in hasEllipsis
// and the fused-separator case fails (a false OK).
func TestMatchQuote_CitationGateParity(t *testing.T) {
	page := "The committee approved the budget after discussion the motion passed unanimously. Appendix \u2167 describes the procedure"
	both := NewHaystack(page, MatchOpts{Ellipsis: true, StripMarkup: true})
	cases := []struct {
		name  string
		quote string
		want  bool
	}{
		// "*" is stripped AFTER the split, so ".*.." never becomes a separator.
		{"fused_separator_is_not_a_separator", "The committee approved the budget.*..the motion passed unanimously", false},
		{"real_separator_still_splits", "The committee approved the budget ... the motion passed unanimously", true},
		// A bullet marker alone on its line, newline in the whitespace run.
		{"bullet_across_newline", "-\nThe committee approved the budget after discussion", true},
		{"bullet_with_unicode_space", "-\u2003The committee approved the budget after discussion", true},
		// Roman numeral is a word character (Unicode number), so the spaces
		// around it are kept and a fused spelling is a different text.
		{"unicode_number_keeps_spaces", "Appendix \u2167 describes the procedure", true},
		{"unicode_number_fused_spelling", "Appendix\u2167describes the procedure", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if found, reason := both.Has(tc.quote); found != tc.want {
				t.Errorf("Has(%q) = (%t, %q), want found=%t", tc.quote, found, reason, tc.want)
			}
		})
	}
}

// TestHaystack_ZeroOptsEqualsVerbatim pins the contract the exported matcher
// shares with the verify path: the zero MatchOpts is exactly the old
// normalize + length + Contains behaviour, including the ё/guillemet/dash
// folding of normalizeFactText.
func TestHaystack_ZeroOptsEqualsVerbatim(t *testing.T) {
	const source = "По данным «Интерфакса», объём продаж вырос на 15% за год"
	h := NewHaystack(source, MatchOpts{})
	found, reason := h.Has("по данным \"интерфакса\", объем продаж вырос на 15% за год")
	if !found || reason != "" {
		t.Errorf("zero-opts Has = (%t, %q), want (true, \"\")", found, reason)
	}
}

// TestVerifyFacts_ZeroOptsUnchanged is the golden: every verdict shape the
// existing factverify_test.go pins must survive the Haystack refactor
// unchanged, because the research verify path builds haystacks with the
// zero MatchOpts. It calls verifyFacts directly (no HTTP, nil metrics are
// safe), so a regression in normalizeFactTextOpts / Has shows up here
// without the LLM-mock machinery.
func TestVerifyFacts_ZeroOptsUnchanged(t *testing.T) {
	results := []sources.Result{
		{Title: "T1", URL: "http://a.com", Content: "The committee met on Tuesday to discuss."},
		{Title: "T2", URL: "http://b.com"},
		{Title: "T3", URL: "http://c.com", Content: "The library reached version 2.0 in March, the maintainers announced."},
		{Title: "T4", URL: "http://d.com"}, // no content anywhere: no haystack
		{Title: "T5", URL: "http://e.com"},
	}
	contents := map[string]string{
		"http://a.com": "Acme said revenue grew 15% in 2024 according to the filing published Monday.",
		"http://b.com": "По данным «Интерфакса», объём продаж вырос на 15% за год, сообщает агентство.",
		"http://e.com": "Acme reported revenue grew significantly year over year, jumping 24.4% in Q3.",
	}
	cases := []struct {
		name       string
		point      string
		quote      string
		sources    []int
		wantStatus string
		wantReason string
	}{
		{"verified_basic", "Revenue grew 15% in 2024.",
			"revenue grew 15% in 2024 according to the filing", []int{1},
			FactStatusVerified, ""},
		{"verified_russian_normalization", "Продажи выросли на 15% за год.",
			"По данным \"Интерфакса\", объем продаж вырос на 15% за год", []int{2},
			FactStatusVerified, ""},
		{"verified_snippet_only", "The library reached version 2.0.",
			"the library reached version 2.0 in march", []int{3},
			FactStatusVerified, ""},
		{"held_no_quote", "P.", "", []int{1}, FactStatusHeld, HeldNoQuote},
		{"held_empty_quote", "P.", "  ", []int{1}, FactStatusHeld, HeldNoQuote},
		{"held_bad_source_index_zero", "P.", "The committee met on Tuesday to discuss", []int{0},
			FactStatusHeld, HeldBadSourceIndex},
		{"held_bad_source_index_over_len", "P.", "The committee met on Tuesday to discuss", []int{6},
			FactStatusHeld, HeldBadSourceIndex},
		{"held_quote_too_short", "P.", "committee met", []int{1}, FactStatusHeld, HeldQuoteTooShort},
		{"held_quote_not_in_source", "The committee approved the plan.",
			"a fabricated span that never appeared anywhere", []int{1},
			FactStatusHeld, HeldQuoteNotInSource},
		{"held_number_not_in_quote", "Revenue jumped 24.4 percent.",
			"revenue grew significantly year over year", []int{5},
			FactStatusHeld, HeldNumberNotInQuote},
		// Parity edge: the old code checked the min length BEFORE the source
		// loop, so a short quote citing a source with no haystack was still
		// held quote_too_short, never quote_not_in_source.
		{"held_quote_too_short_no_haystack", "P.", "committee met", []int{4},
			FactStatusHeld, HeldQuoteTooShort},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var c Client // zero Client: verifyFacts only touches nil-safe metrics
			facts := []FactItem{{Point: tc.point, Sources: tc.sources, Quote: tc.quote}}
			c.verifyFacts(facts, results, contents)
			if facts[0].Status != tc.wantStatus || facts[0].HeldReason != tc.wantReason {
				t.Errorf("status=%q reason=%q, want %q/%q",
					facts[0].Status, facts[0].HeldReason, tc.wantStatus, tc.wantReason)
			}
		})
	}
}
