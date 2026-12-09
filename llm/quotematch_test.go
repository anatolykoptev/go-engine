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

// The page/quote strings in the TestCitationProfile_* cases below come
// straight from the citation gate oracle: cite_gate.py's norm/has_quote
// (deep-research-local) was run on each pair and its verdict is the
// expected Citation verdict, so the tests pin the ported gate, not a guess.

// TestCitationProfile_YoNotFolded: the gate keeps ё distinct from е, so a
// quote written with е against a page with ё is held under Citation, while
// the research profile (zero opts) folds ё→е and verifies. Mutation: drop
// the Citation branch of normalizeFactTextOpts and this fails on the
// Citation verdict (a false OK).
func TestCitationProfile_YoNotFolded(t *testing.T) {
	const page = "Ёжик зелёный и весёлый живёт в старом лесу"
	const plainQuote = "Ежик зеленый и веселый живет в старом лесу" // oracle: has_quote = False
	const exactQuote = "Ёжик зелёный и весёлый живёт в старом лесу" // oracle: has_quote = True
	cit := NewHaystack(page, MatchOpts{Citation: true})
	if found, reason := cit.Has(plainQuote); found || reason != HeldQuoteNotInSource {
		t.Errorf("Citation Has(е-quote) = (%t, %q), want (false, %q) — ё must stay distinct",
			found, reason, HeldQuoteNotInSource)
	}
	if found, reason := cit.Has(exactQuote); !found || reason != "" {
		t.Errorf("Citation Has(ё-exact quote) = (%t, %q), want (true, \"\")", found, reason)
	}
	zero := NewHaystack(page, MatchOpts{})
	if found, reason := zero.Has(plainQuote); !found || reason != "" {
		t.Errorf("zero-opts Has(е-quote) = (%t, %q), want (true, \"\") — research profile folds ё→е",
			found, reason)
	}
}

// TestCitationProfile_DigitsNotFolded: the gate keeps ٣ distinct from 3 (no
// Unicode-digit-to-ASCII fold), so an ASCII-digit quote against an
// Arabic-Indic-digit page is held under Citation, while the research
// profile's digit fold verifies it. Mutation: drop the Citation branch and
// this fails on the Citation verdict (a false OK).
func TestCitationProfile_DigitsNotFolded(t *testing.T) {
	const page = "Отчёт за ٣ квартал показал рост на ١٥ процентов"
	const arabicQuote = "Отчёт за 3 квартал показал рост на 15 процентов" // oracle: has_quote = False
	const asciiPage = "Отчёт за 3 квартал показал рост на 15 процентов"   // oracle: has_quote = True
	cit := NewHaystack(page, MatchOpts{Citation: true})
	if found, reason := cit.Has(arabicQuote); found || reason != HeldQuoteNotInSource {
		t.Errorf("Citation Has(ASCII-digit quote) = (%t, %q), want (false, %q) — digits must stay distinct",
			found, reason, HeldQuoteNotInSource)
	}
	asciiCit := NewHaystack(asciiPage, MatchOpts{Citation: true})
	if found, reason := asciiCit.Has(arabicQuote); !found || reason != "" {
		t.Errorf("Citation Has(ASCII both) = (%t, %q), want (true, \"\")", found, reason)
	}
	zero := NewHaystack(page, MatchOpts{})
	if found, reason := zero.Has(arabicQuote); !found || reason != "" {
		t.Errorf("zero-opts Has(ASCII-digit quote) = (%t, %q), want (true, \"\") — research profile folds digits",
			found, reason)
	}
}

// TestCitationProfile_NFKCCompatibility: the gate NFKC-folds compatibility
// forms, so a page with the ﬁ ligature and full-width letters matches a
// plain quote under Citation; the research profile's NFC does not, and the
// same quote is held there (never a false OK on either profile).
func TestCitationProfile_NFKCCompatibility(t *testing.T) {
	const compatPage = "The ﬁnal ＡＢＣ verdict was delivered on time" // oracle: has_quote = True
	const plainQuote = "The final ABC verdict was delivered on time"
	cit := NewHaystack(compatPage, MatchOpts{Citation: true})
	if found, reason := cit.Has(plainQuote); !found || reason != "" {
		t.Errorf("Citation Has(ligature/full-width page) = (%t, %q), want (true, \"\") — NFKC must fold",
			found, reason)
	}
	zero := NewHaystack(compatPage, MatchOpts{})
	if found, reason := zero.Has(plainQuote); found || reason != HeldQuoteNotInSource {
		t.Errorf("zero-opts Has(ligature/full-width page) = (%t, %q), want (false, %q) — NFC does not fold",
			found, reason, HeldQuoteNotInSource)
	}
}

// TestCitationProfile_GatePairs: the gate's pair map (curly quotes, en/em
// dash, NBSP) folds to ASCII, so a typographic page matches an ASCII quote
// under Citation. «» are NOT in the gate's map and stay distinct there,
// while the research rune map folds them — the two profiles diverge on
// exactly the pairs the gate does and does not carry.
func TestCitationProfile_GatePairs(t *testing.T) {
	const typographicPage = "Committee issued the \u201cfinal report\u201d \u2014 a \u2018quiet\u2019 verdict \u2013 at once"
	const asciiQuote = "Committee issued the \"final report\" - a 'quiet' verdict - at once" // oracle: True
	cit := NewHaystack(typographicPage, MatchOpts{Citation: true})
	if found, reason := cit.Has(asciiQuote); !found || reason != "" {
		t.Errorf("Citation Has(pair-map page) = (%t, %q), want (true, \"\")", found, reason)
	}
	const nbspPage = "Committee\u00a0issued\u00a0the final report at once" // oracle: True
	nbspCit := NewHaystack(nbspPage, MatchOpts{Citation: true})
	if found, reason := nbspCit.Has("Committee issued the final report at once"); !found || reason != "" {
		t.Errorf("Citation Has(NBSP page) = (%t, %q), want (true, \"\")", found, reason)
	}
	const guillemetPage = "Committee issued the \u00abfinal report\u00bb at once today"
	const guillemetQuote = "Committee issued the \"final report\" at once today" // oracle: False
	guillemetCit := NewHaystack(guillemetPage, MatchOpts{Citation: true})
	if found, reason := guillemetCit.Has(guillemetQuote); found || reason != HeldQuoteNotInSource {
		t.Errorf("Citation Has(«» page, ASCII quote) = (%t, %q), want (false, %q) — «» is not in the gate's pair map",
			found, reason, HeldQuoteNotInSource)
	}
	zero := NewHaystack(guillemetPage, MatchOpts{})
	if found, reason := zero.Has(guillemetQuote); !found || reason != "" {
		t.Errorf("zero-opts Has(«» page) = (%t, %q), want (true, \"\") — research rune map folds «»",
			found, reason)
	}
}

// TestCitationProfile_StreamSafeCGJMatchesGate pins the one place where
// x/text NFKC is not Python NFKC: x/text keeps text stream-safe by inserting
// U+034F after 30 consecutive non-starters, while the gate does not. Oracle:
// cite_gate.py has_quote = True for the plain pair and False when exactly one
// side carries the literal CGJ. Mutation: restore a bare norm.NFKC.String in
// the Citation branch and both false rows fail by assertion (x/text inserts
// the same CGJ into both sides, so they verify).
func TestCitationProfile_StreamSafeCGJMatchesGate(t *testing.T) {
	const cgj = "\u034f"
	plain := "e" + strings.Repeat("\u0301", 31)
	withCGJ := "e" + strings.Repeat("\u0301", 30) + cgj + "\u0301"
	plainPage := "prefix " + plain + " suffix"
	cgjPage := "prefix " + withCGJ + " suffix"
	cases := []struct {
		name, page, quote string
		want              bool
	}{
		{"plain text", plainPage, plain, true},
		{"literal CGJ in quote", plainPage, withCGJ, false},
		{"literal CGJ in page", cgjPage, plain, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			found, reason := NewHaystack(tc.page, MatchOpts{Citation: true}).Has(tc.quote)
			if found != tc.want {
				t.Errorf("Citation Has = (%t, %q), want found=%t", found, reason, tc.want)
			}
		})
	}
}

// TestCitationProfile_LowercaseMatchesGate: Python's str.lower() is full and
// context-sensitive (İ -> i + U+0307, word-final Σ -> ς); Go's simple
// lowercase is not, so without the cases.Lower branch a page the gate holds
// verified here. Oracle: cite_gate.py has_quote = False for both pairs, and
// True for the exact-case twins.
func TestCitationProfile_LowercaseMatchesGate(t *testing.T) {
	cases := []struct {
		name, page, quote string
		want              bool
	}{
		{"dotted capital I held", "The official İstanbul report was published today", "The official Istanbul report was published today", false},
		{"dotted capital I exact", "The official İstanbul report was published today", "The official İstanbul report was published today", true},
		{"final sigma held", "Ο λόγος ΟΣ ήταν σαφής και πλήρης", "Ο λόγος οσ ήταν σαφής και πλήρης", false},
		{"final sigma exact", "Ο λόγος ΟΣ ήταν σαφής και πλήρης", "Ο λόγος ος ήταν σαφής και πλήρης", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			found, _ := NewHaystack(c.page, MatchOpts{Citation: true}).Has(c.quote)
			if found != c.want {
				t.Errorf("Citation Has = %t, want %t", found, c.want)
			}
		})
	}
}

// TestCitationProfile_LowercaseAfterMarkup: with StripMarkup the gate deletes
// markdown characters BEFORE it lowercases, so the Σ in "ΟΣ**Α**" is not
// word-final and lowers to σ (οσα), never ς. Oracle: cite_gate.py has_quote
// = False for the ς quote, True for the σ quote.
func TestCitationProfile_LowercaseAfterMarkup(t *testing.T) {
	const page = "Ο λόγος ΟΣ**Α** ήταν σαφής και πλήρης"
	h := NewHaystack(page, MatchOpts{Citation: true, StripMarkup: true})
	if found, _ := h.Has("Ο λόγος οςα ήταν σαφής και πλήρης"); found {
		t.Error("Citation+StripMarkup verified the final-sigma quote the gate holds")
	}
	if found, _ := h.Has("Ο λόγος οσα ήταν σαφής και πλήρης"); !found {
		t.Error("Citation+StripMarkup held the quote the gate verifies")
	}
	const spaced = "Ο λόγος ΟΣ. Α ήταν σαφής και πλήρης ναι" // oracle norm: "ος.α ..."
	h2 := NewHaystack(spaced, MatchOpts{Citation: true, StripMarkup: true})
	if found, _ := h2.Has("Ο λόγος ος.α ήταν σαφής και πλήρης ναι"); !found {
		t.Error("punctuation spacing must be removed after lowercase, as in the gate")
	}
}
