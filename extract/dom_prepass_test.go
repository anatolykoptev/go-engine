package extract

import (
	"context"
	"os"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func extractHTML(t *testing.T, page string) string {
	t.Helper()
	res, err := New(WithFormat(FormatMarkdown)).Extract(context.Background(), []byte(page), nil)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	return res.Content
}

const prose = `<p>This article explains how the system behaves under load and why the defaults were chosen, with enough running text for the extractor to treat the page body as main content rather than boilerplate.</p>`

func wrap(body string) string {
	return `<!DOCTYPE html><html><head><title>t</title></head><body><main><h1>Title</h1>` + prose + body + prose + `</main></body></html>`
}

// Trimmed copy of https://en.wikipedia.org/wiki/Valkey: the infobox plus the
// paragraph with the fork sentence (issue #425).
func TestExtract_WikipediaInfoboxAndCitations(t *testing.T) {
	body, err := os.ReadFile("testdata/valkey_infobox.html")
	if err != nil {
		t.Fatal(err)
	}
	got := extractHTML(t, string(body))
	for _, want := range []string{
		"Developer: Linux Foundation",
		"Original author: Salvatore Sanfilippo",
		"License: BSD license",
		"under the new name Valkey, retaining the BSD license.",
		"Release: March 28, 2024\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "DeveloperLinux") {
		t.Errorf("cells still glued:\n%s", got)
	}
	// Hidden and print-only parts of the release cell must not surface.
	for _, hidden := range []string{"years ago", "2024-03-28"} {
		if strings.Contains(got, hidden) {
			t.Errorf("hidden cell content %q surfaced:\n%s", hidden, got)
		}
	}
	for _, marker := range []string{"[4]", "[3]", "[28]"} {
		if strings.Contains(got, marker) {
			t.Errorf("citation marker %s remains:\n%s", marker, got)
		}
	}
}

func TestExtract_CitationRefsByStructure(t *testing.T) {
	cases := []struct{ name, html, want, wantNot string }{
		{"sup.reference", `<p>Valkey is fast.<sup class="reference"><a href="#n1">[1]</a></sup> It is free.</p>`, "Valkey is fast. It is free.", "[1]"},
		{"aria doc-noteref", `<p>Valkey is fast.<a role="doc-noteref" href="#fn1">2</a> It is free.</p>`, "Valkey is fast. It is free.", "fast.2"},
		{"cite_note anchor in bare sup", `<p>Valkey is fast.<sup><a href="#cite_note-3">[3]</a></sup> It is free.</p>`, "Valkey is fast. It is free.", "[3]"},
		// Mutation: dropping the #cite_ref prefix condition in citationRef -> both new rows RED.
		{"cite_ref anchor", `<p>Valkey is fast.<a href="#cite_ref-3">[3]</a> It is free.</p>`, "Valkey is fast. It is free.", "[3]"},
		{"cite_ref anchor in bare sup", `<p>Valkey is fast.<sup><a href="#cite_ref-4">[4]</a></sup> It is free.</p>`, "Valkey is fast. It is free.", "[4]"},
		// Wiki marker shapes (go-search#473), matched by class only:
		// Mutation: drop the mw-editsection case in citationRef -> the fixture test and this row go RED.
		{"mw-editsection span", `<p>Valkey is fast.</p><div class="mw-heading mw-heading2"><h2 id="History">History</h2><span class="mw-editsection"><span class="mw-editsection-bracket">[</span><a href="/w/index.php?title=X&amp;action=edit&amp;section=1" title="Edit section: History"><span>edit</span></a><span class="mw-editsection-bracket">]</span></span></div>`, "History", "["},
		// Mutation: drop the Inline-Template case in citationRef -> the fixture test and this row go RED.
		{"Inline-Template sup", `<p>It is free.<sup class="noprint Inline-Template Template-Fact" style="white-space:nowrap;">[<i><a href="/wiki/Wikipedia:Citation_needed" title="Wikipedia:Citation needed"><span>citation needed</span></a></i>]</sup> It is fast.</p>`, "It is free. It is fast.", "citation needed"},
		// Mutation: drop the footnote-ref case in citationRef -> the two footnote-ref rows go RED.
		{"footnote-ref on sup", `<p>It is free.<sup class="footnote-ref"><a href="#fn1">1</a></sup> It is fast.</p>`, "It is free. It is fast.", "1"},
		{"footnote-ref on anchor", `<p>It is free.<a class="footnote-ref" href="#fn1">1</a> It is fast.</p>`, "It is free. It is fast.", "1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := extractHTML(t, wrap(tc.html))
			if !strings.Contains(got, tc.want) || strings.Contains(got, tc.wantNot) {
				t.Errorf("want %q without %q in:\n%s", tc.want, tc.wantNot, got)
			}
		})
	}
}

// Trimmed real MediaWiki page (issue #473): the [edit] section marker, the
// [citation needed] maintenance tag and the cite_note reference must all
// disappear while the heading and the surrounding prose survive.
// Mutation: drop any of the three cases in citationRef -> this test goes RED.
func TestExtract_WikiMarkersFixture(t *testing.T) {
	body, err := os.ReadFile("testdata/wiki_markers.html")
	if err != nil {
		t.Fatal(err)
	}
	got := extractHTML(t, string(body))
	for _, want := range []string{"History", "retaining the BSD license. Valkey 8.0 followed."} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %q in:\n%s", want, got)
		}
	}
	for _, bad := range []string{"edit", "citation needed", "[4]", `\[4\]`} {
		if strings.Contains(got, bad) {
			t.Errorf("marker survived as %q in:\n%s", bad, got)
		}
	}
}

// Marker look-alikes are content, not structure: the removal must key on
// element and class only.
func TestExtract_MarkerLookalikesSurvive(t *testing.T) {
	cases := []struct{ name, html, want string }{
		{"literal [edit] text in prose", `<p>Some editors type [edit] into the text field.</p>`, "[edit]"},
		{"unrelated editor-note span", `<p>See <span class="editor-note">[edit]</span> now.</p>`, "[edit]"},
		{"content paragraph with Inline-Template class", `<p class="Inline-Template">Upgrade instructions for Valkey 8.0 are below.</p>`, "Upgrade instructions for Valkey 8.0 are below."},
		{"content paragraph with footnote-ref class", `<p class="footnote-ref">Keep this paragraph too.</p>`, "Keep this paragraph too."},
		{"content div with mw-editsection class", `<div class="mw-editsection">Section editing guide text.</div>`, "Section editing guide text."},
		{"literal x[1]", `<p>Read arr and x[1] carefully.</p>`, "x[1]"},
		{"literal [2019] UKSC 1", `<p>The case [2019] UKSC 1 is cited.</p>`, "[2019] UKSC 1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := extractHTML(t, wrap(tc.html))
			flat := strings.ReplaceAll(got, `\`, "")
			if !strings.Contains(flat, tc.want) {
				t.Errorf("lost %q in:\n%s", tc.want, got)
			}
		})
	}
}

// Text that merely looks like a marker is data, not a citation.
func TestExtract_BracketTextUntouched(t *testing.T) {
	got := extractHTML(t, wrap(`<p>Read the first item with arr[0] and then x[1], see the
<a href="https://example.test/api?field[1]=name">API</a> or the year [2019] UKSC 1.</p>`))
	// The markdown converter may backslash-escape brackets; compare without them.
	flat := strings.ReplaceAll(got, `\`, "")
	for _, want := range []string{"arr[0]", "x[1]", "[2019] UKSC 1"} {
		if !strings.Contains(flat, want) {
			t.Errorf("lost %q in:\n%s", want, got)
		}
	}
}

// The pre-pass itself must leave bracketed text and link destinations alone
// (trafilatura later drops hrefs, so the DOM is where this is observable).
func TestPrepareDOM_LeavesBracketsAndHrefs(t *testing.T) {
	src := `<html><body><p>use arr[0] and <a href="https://example.test/api?field[1]=name">API [2]</a></p></body></html>`
	doc := parseForTest(t, src)
	prepareDOM(doc)
	var buf strings.Builder
	if err := html.Render(&buf, doc); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"arr[0]", `href="https://example.test/api?field[1]=name"`, "API [2]"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("pre-pass altered %q:\n%s", want, buf.String())
		}
	}
}

// A data table (blank top-left header, row headers, a named value column)
// is not key/value: flattening it would detach the values from their heading.
func TestExtract_DataTableNotFlattened(t *testing.T) {
	got := extractHTML(t, wrap(`<table>
<tr><th></th><th scope="col">Latency (ms)</th></tr>
<tr><th scope="row">GET</th><td>12</td></tr>
<tr><th scope="row">POST</th><td>24</td></tr></table>`))
	for _, bad := range []string{"GET: 12", "POST: 24"} {
		if strings.Contains(got, bad) {
			t.Errorf("data table was flattened (%q):\n%s", bad, got)
		}
	}
}

// The same scope=row shape with a <caption> carrying the units must keep
// the table: "GET: 12" alone would drop "Latency (ms)".
func TestExtract_CaptionedRowHeaderTableNotFlattened(t *testing.T) {
	got := extractHTML(t, wrap(`<table><caption>Latency (ms)</caption>
<tr><th scope="row">GET</th><td>12</td></tr>
<tr><th scope="row">POST</th><td>24</td></tr></table>`))
	for _, bad := range []string{"GET: 12", "POST: 24"} {
		if strings.Contains(got, bad) {
			t.Errorf("captioned table was flattened (%q):\n%s", bad, got)
		}
	}
	if !strings.Contains(got, "Latency (ms)") {
		t.Errorf("caption lost:\n%s", got)
	}
}

func TestKeyValueLines_Caption(t *testing.T) {
	tbl := findFirst(parseForTest(t, `<table class="infobox"><caption>Valkey</caption><tr><th>A</th><td>1</td></tr><tr><th>B</th><td>2</td></tr></table>`), "table")
	lines, ok := keyValueLines(tbl)
	if !ok || len(lines) != 3 || lines[0] != "Valkey" || lines[1] != "A: 1" {
		t.Errorf("caption must be the first line: ok=%v lines=%q", ok, lines)
	}
}

func TestKeyValueEvidence(t *testing.T) {
	cases := []struct {
		name, table string
		want        bool
	}{
		{"infobox class", `<table class="infobox"><tr><th>A</th><td>1</td></tr><tr><th>B</th><td>2</td></tr></table>`, true},
		{"th scope=row rows", `<table><tr><th scope="row">A</th><td>1</td></tr><tr><th scope="row">B</th><td>2</td></tr></table>`, true},
		{"plain th/td without evidence", `<table><tr><th>A</th><td>1</td></tr><tr><th>B</th><td>2</td></tr></table>`, false},
		{"scope=row plus a header row", `<table><tr><th></th><th>H</th></tr><tr><th scope="row">A</th><td>1</td></tr><tr><th scope="row">B</th><td>2</td></tr></table>`, false},
		{"infobox lone cell spanning the row", `<table class="infobox"><tr><td colspan="2">Title</td></tr><tr><th>A</th><td>1</td></tr><tr><th>B</th><td>2</td></tr></table>`, true},
		{"infobox lone cell without colspan", `<table class="infobox"><tr><td>Title</td></tr><tr><th>A</th><td>1</td></tr><tr><th>B</th><td>2</td></tr></table>`, false},
		{"scope=row with caption", `<table><caption>Units</caption><tr><th scope="row">A</th><td>1</td></tr><tr><th scope="row">B</th><td>2</td></tr></table>`, false},
		{"scope=row with thead", `<table><thead><tr><td colspan="2">H</td></tr></thead><tr><th scope="row">A</th><td>1</td></tr><tr><th scope="row">B</th><td>2</td></tr></table>`, false},
		{"hidden row ignored", `<table class="infobox"><tr style="display: none"><td>x</td><td>y</td></tr><tr><th>A</th><td>1</td></tr><tr><th>B</th><td>2</td></tr></table>`, true},
		{"single pair", `<table class="infobox"><tr><th>A</th><td>1</td></tr></table>`, false},
		{"nested table", `<table class="infobox"><tr><th>A</th><td><table><tr><td>x</td></tr></table></td></tr><tr><th>B</th><td>2</td></tr></table>`, false},
		{"infobox with odd row", `<table class="infobox"><tr><th>A</th><td>1</td></tr><tr><td>x</td><td>y</td></tr><tr><th>B</th><td>2</td></tr></table>`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := parseForTest(t, tc.table)
			tbl := findFirst(doc, "table")
			_, ok := keyValueLines(tbl)
			if ok != tc.want {
				t.Errorf("keyValueLines ok=%v want %v", ok, tc.want)
			}
		})
	}
}

func parseForTest(t *testing.T, s string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(s))
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

// Wikipedia reference-list backlinks wrap the cite anchor in <b>/<i>/<sup>
// shells; removing the anchor must remove the empty shells too.
// Mutation: skip the removeEmptyShells call in removeCitationRefs -> the
// empty-shell assertion goes RED.
func TestPrepareDOM_CiteRefShellsRemoved(t *testing.T) {
	src := `<html><body><ol>` +
		`<li>Smith, J. <b><a href="#cite_ref-1">^</a></b> First reference.</li>` +
		`<li>Jones, A. <sup><i><b><a href="#cite_ref-x_2-0">a</a></b></i></sup> Second reference.</li>` +
		`</ol></body></html>`
	doc := parseForTest(t, src)
	prepareDOM(doc)
	var buf strings.Builder
	if err := html.Render(&buf, doc); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	for _, gone := range []string{"cite_ref", "<b>", "<i>", "<sup>"} {
		if strings.Contains(got, gone) {
			t.Errorf("citation remnant %q in:\n%s", gone, got)
		}
	}
	for _, want := range []string{"First reference.", "Second reference."} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %q in:\n%s", want, got)
		}
	}
}

// Whitespace left around a removed cite anchor is part of the empty shell,
// not content that keeps it alive.
// Mutation: restore the FirstChild != nil emptiness test in removeEmptyShells
// -> the <b> assertion goes RED because the whitespace-only shell remains.
func TestPrepareDOM_WhitespaceOnlyCiteShellRemoved(t *testing.T) {
	src := `<html><body><ol><li>Smith, J. <b>` + "\n" + `<a href="#cite_ref-1">^</a>` + "\n" + `</b> First reference.</li></ol></body></html>`
	doc := parseForTest(t, src)
	prepareDOM(doc)
	var buf strings.Builder
	if err := html.Render(&buf, doc); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	for _, gone := range []string{"cite_ref", "<b>"} {
		if strings.Contains(got, gone) {
			t.Errorf("citation remnant %q in:\n%s", gone, got)
		}
	}
	for _, want := range []string{"Smith, J.", "First reference."} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %q in:\n%s", want, got)
		}
	}
}

// With two anchors in one <sup>, the shell must survive the first removal
// and disappear only after the last anchor is gone.
func TestPrepareDOM_TwoCiteAnchorsInOneSup(t *testing.T) {
	src := `<html><body><ol><li><sup><a href="#cite_ref-1">^</a><a href="#cite_ref-2">^</a></sup> Reference text.</li></ol></body></html>`
	doc := parseForTest(t, src)
	prepareDOM(doc)
	var buf strings.Builder
	if err := html.Render(&buf, doc); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	for _, gone := range []string{"cite_ref", "<sup>"} {
		if strings.Contains(got, gone) {
			t.Errorf("citation remnant %q in:\n%s", gone, got)
		}
	}
	if !strings.Contains(got, "Reference text.") {
		t.Errorf("lost reference text in:\n%s", got)
	}
}

// A shell with non-whitespace sibling content is not empty: only the cite
// anchor is removed.
func TestPrepareDOM_CiteShellKeepsSiblingContent(t *testing.T) {
	src := `<html><body><ol><li><b><a href="#cite_ref-1">^</a> kept words</b> Reference text.</li></ol></body></html>`
	doc := parseForTest(t, src)
	prepareDOM(doc)
	var buf strings.Builder
	if err := html.Render(&buf, doc); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	if strings.Contains(got, "cite_ref") {
		t.Errorf("cite anchor remains in:\n%s", got)
	}
	for _, want := range []string{"<b>", "kept words", "Reference text."} {
		if !strings.Contains(got, want) {
			t.Errorf("lost %q in:\n%s", want, got)
		}
	}
}

// Only the dashed form #cite_note-/ #cite_ref- is a citation anchor; a href
// that merely starts with the same letters is an ordinary link.
// Mutation: restore the bare prefixes in citationRef -> the href and text of
// the #cite_reference link are dropped, assertions go RED.
func TestPrepareDOM_NonDashedCiteHrefKept(t *testing.T) {
	src := `<html><body><p>See the <a href="#cite_reference">reference section</a> and the <a href="#cite_notes">notes</a>.</p></body></html>`
	doc := parseForTest(t, src)
	prepareDOM(doc)
	var buf strings.Builder
	if err := html.Render(&buf, doc); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	for _, want := range []string{`href="#cite_reference"`, `href="#cite_notes"`, "reference section", "notes"} {
		if !strings.Contains(got, want) {
			t.Errorf("pre-pass altered %q:\n%s", want, got)
		}
	}
}

func findFirst(n *html.Node, tag string) *html.Node {
	if n.Type == html.ElementNode && n.Data == tag {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if r := findFirst(c, tag); r != nil {
			return r
		}
	}
	return nil
}
