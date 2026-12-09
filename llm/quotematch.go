package llm

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// MatchOpts tunes quote matching for consumers whose page text still carries
// presentation markup. The zero value keeps the verbatim behaviour the
// research verify path has always had: both sides go through
// normalizeFactText and the match is a single substring check.
type MatchOpts struct {
	// Ellipsis lets a quote skip text: the quote is split on "..." and "…"
	// and every part (at least one rune after normalization) must appear
	// in the haystack, in order.
	Ellipsis bool
	// StripMarkup removes residue that differs between renderings of the
	// same text: leading list bullets, markdown characters (`*_#>|), and
	// spaces around punctuation. Applied to both the haystack and the
	// quote — the exact rules the deep-research-local citation gate used.
	StripMarkup bool
}

// MinQuoteRunes is the minimum normalized quote length in runes for a quote
// to be matchable at all. Exported view of minFactQuoteLen; see that
// constant for why short quotes are refused (a false verify is silent).
const MinQuoteRunes = minFactQuoteLen

// quoteTooShort reports whether the normalized quote is under
// MinQuoteRunes. Quote-only state, independent of any haystack — the
// research verify path checks it even when no cited source produced one.
func (o MatchOpts) quoteTooShort(quote string) bool {
	return utf8.RuneCountInString(normalizeFactTextOpts(quote, o)) < MinQuoteRunes
}

// Haystack is page text normalized once per MatchOpts so a caller that
// checks many quotes against one page pays the normalization once.
type Haystack struct {
	text string
	opts MatchOpts
}

// NewHaystack normalizes text for matching under opts.
func NewHaystack(text string, o MatchOpts) Haystack {
	return Haystack{text: normalizeFactTextOpts(text, o), opts: o}
}

// Has reports whether quote is found in the haystack. The reason is "" when
// found, otherwise HeldQuoteTooShort (normalized quote under MinQuoteRunes)
// or HeldQuoteNotInSource. With opts.Ellipsis, every part between "..." /
// "…" separators must appear in the haystack in order; a quote whose parts
// are all empty never matches.
func (h Haystack) Has(quote string) (found bool, reason string) {
	q := normalizeFactTextOpts(quote, h.opts)
	if utf8.RuneCountInString(q) < MinQuoteRunes {
		return false, HeldQuoteTooShort
	}
	if h.opts.Ellipsis {
		if h.hasEllipsis(q) {
			return true, ""
		}
		return false, HeldQuoteNotInSource
	}
	if strings.Contains(h.text, q) {
		return true, ""
	}
	return false, HeldQuoteNotInSource
}

// hasEllipsis matches a quote whose "..." / "…" parts must each appear in
// the haystack at or after the end of the previous part. q is already
// normalized; empty parts are skipped (a quote may legitimately start or
// end with a separator).
func (h Haystack) hasEllipsis(q string) bool {
	parts := strings.Split(strings.ReplaceAll(q, "…", "..."), "...")
	pos := 0
	matched := false
	for _, part := range parts {
		// Trim the spaces the separator was written with ("A ... B"): the
		// citation gate normalizes each part on its own, so a part never
		// carries edge whitespace, with or without StripMarkup.
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		i := strings.Index(h.text[pos:], part)
		if i < 0 {
			return false
		}
		pos += i + len(part)
		matched = true
	}
	return matched
}

// factMarkupChars are the markdown residues StripMarkup deletes anywhere in
// the text; leading list bullets are handled separately (factListBulletRe)
// because a "-" mid-line is a hyphen, not a bullet.
const factMarkupChars = "`*_#>|"

// isFactSpace reports whether r is a whitespace rune.
func isFactSpace(r rune) bool { return unicode.IsSpace(r) }

// isFactPunct reports whether r is punctuation-like for spacing purposes:
// neither a letter, a digit, nor whitespace. This is the Go reading of the
// citation gate's [^\w\s] class (word characters are letters, digits and
// underscore; markup characters are already deleted by then).
func isFactPunct(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !isFactSpace(r)
}
