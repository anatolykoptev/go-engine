package queryclass

import (
	"bufio"
	"context"
	"os"
	"sort"
	"strings"
	"testing"
)

func tagSet(r Result) []string {
	out := make([]string, 0, len(r.Tags))
	for _, t := range r.Tags {
		out = append(out, string(t.Tag))
	}
	sort.Strings(out)
	return out
}

func classify(q string) Result { return Classify(context.Background(), Query{Text: q}) }

// Golden bounds. Provisional: the set is hand-written to the lexicon, so it
// guards regressions, it does not prove accuracy. PR 2 re-fits both against
// shadow traffic.
const (
	goldenMinTagRecall   = 0.90 // per tag: share of rows expecting it that got it
	goldenMinNegativeOK  = 0.95 // share of general rows that got no tag at all
	goldenMinTotalRows   = 200
	goldenMinNegativeRow = 40
)

type goldenRow struct {
	query string
	want  []string
}

func loadGolden(t *testing.T) []goldenRow {
	t.Helper()
	f, err := os.Open("testdata/golden.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var rows []goldenRow
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		q, tags, ok := strings.Cut(line, "\t")
		if !ok {
			t.Fatalf("golden row without tab: %q", line)
		}
		var want []string
		if tags != "" {
			want = strings.Split(tags, ",")
			sort.Strings(want)
		}
		rows = append(rows, goldenRow{q, want})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestClassifyGolden(t *testing.T) {
	rows := loadGolden(t)
	if len(rows) < goldenMinTotalRows {
		t.Fatalf("golden set has %d rows, want >= %d", len(rows), goldenMinTotalRows)
	}
	expected, hit := map[string]int{}, map[string]int{}
	neg, negOK := 0, 0
	for _, row := range rows {
		got := tagSet(classify(row.query))
		if len(row.want) == 0 {
			neg++
			if len(got) == 0 {
				negOK++
			} else {
				t.Logf("negative %q got %v", row.query, got)
			}
			continue
		}
		for _, w := range row.want {
			expected[w]++
			if contains(got, w) {
				hit[w]++
			}
		}
		if strings.Join(got, ",") != strings.Join(row.want, ",") {
			t.Logf("row %q got %v want %v", row.query, got, row.want)
		}
	}
	if neg < goldenMinNegativeRow {
		t.Fatalf("golden set has %d negatives, want >= %d", neg, goldenMinNegativeRow)
	}
	if r := float64(negOK) / float64(neg); r < goldenMinNegativeOK {
		t.Errorf("negatives untagged = %.3f (%d/%d), want >= %.2f", r, negOK, neg, goldenMinNegativeOK)
	}
	for tag, n := range expected {
		if r := float64(hit[tag]) / float64(n); r < goldenMinTagRecall {
			t.Errorf("tag %s recall = %.3f (%d/%d), want >= %.2f", tag, r, hit[tag], n, goldenMinTagRecall)
		}
	}
	// Every non-parent tag in the vocabulary must be exercised by the set.
	for _, tag := range Tags() {
		if tag != TagCode && expected[string(tag)] == 0 {
			t.Errorf("golden set never expects tag %s", tag)
		}
	}
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

// The substring misroutes listed in the plan (F1): each must stay out of code.*.
func TestSubstringMisroutesStayGeneral(t *testing.T) {
	for _, q := range []string{
		"reaction time test",         // "react" inside "reaction"
		"payment methods in europe",  // "ent " inside "payment "
		"astronomy photos",           // "astro" inside "astronomy"
		"bunny cake recipe",          // "bun" inside "bunny"
		"fast fiber internet price",  // "fiber " as an ordinary word
		"echo in the mountains",      // "echo " as an ordinary word
		"express shipping to canada", // bare "express" without library context
	} {
		r := classify(q)
		if r.Has(TagCode) {
			t.Errorf("%q tagged %v, want no code.*", q, tagSet(r))
		}
		if r.Library != "" {
			t.Errorf("%q Library = %q, want empty", q, r.Library)
		}
	}
}

func TestLibraryNeedsContextOnlyWhenAmbiguous(t *testing.T) {
	cases := map[string]string{
		"gin middleware example":    "gin-gonic",
		"gin binding validation":    "gin-gonic",
		"gin vs echo":               "gin-gonic",
		"cobra subcommands":         "cobra",
		"viper config":              "viper",
		"echo framework cors":       "echo",
		"bun install lockfile":      "bun",
		"react hooks":               "react",
		"react useeffect cleanup":   "react",
		"pandas dataframe merge":    "pandas",
		"amazon echo api":           "",
		"express delivery docs":     "",
		"fiber optic cable install": "",
		"celery soup recipe":        "",
		"pandas at the zoo":         "",
		"react native navigation":   "react-native",
		"next.js caching":           "next.js",
		"socket.io rooms":           "socket.io",
		"express.js body parser":    "express",
		"scikit-learn pipeline":     "scikit-learn",
		"how to use remix loaders":  "remix",
		"remix culture essay":       "",
	}
	for q, want := range cases {
		if got := classify(q).Library; got != want {
			t.Errorf("Library(%q) = %q, want %q", q, got, want)
		}
	}
}

func TestSiteOperatorTag(t *testing.T) {
	if r := classify("crdt papers site:arxiv.org"); !r.Has(TagSiteRestricted) {
		t.Errorf("site: query tags = %v, want site-restricted", tagSet(r))
	}
	if r := classify("how to write a site: section"); r.Has(TagSiteRestricted) {
		t.Errorf("bare 'site:' tagged site-restricted: %v", tagSet(r))
	}
}

func TestFreshAndLang(t *testing.T) {
	cases := []struct {
		q         Query
		fresh     bool
		lang      string
		wantNoTag bool
	}{
		{Query{Text: "async rust today"}, true, "en", true},
		{Query{Text: "rust borrow checker"}, false, "en", true},
		{Query{Text: "latest rust features"}, false, "en", true},
		{Query{Text: "rust borrow checker", TimeRange: "week"}, true, "en", true},
		{Query{Text: "рецепт борща"}, false, "ru", true},
		{Query{Text: "рецепт борща", Lang: "EN"}, false, "en", true},
	}
	for _, tc := range cases {
		r := Classify(context.Background(), tc.q)
		if r.Fresh != tc.fresh || r.Lang != tc.lang {
			t.Errorf("%+v: Fresh=%v Lang=%q, want %v %q", tc.q, r.Fresh, r.Lang, tc.fresh, tc.lang)
		}
	}
}

func TestAssertedWinsAndKeepsIntent(t *testing.T) {
	r := Classify(context.Background(), Query{
		Text:     "coffee near me latest rust news",
		Asserted: []Tag{TagCodeRepo, "bogus", TagCodeRepo},
	})
	if got := r.Top(); got != TagCodeRepo || r.Tags[0].Score != scoreAssert || r.Tags[0].Method != MethodAsserted {
		t.Fatalf("top = %+v, want asserted code.repo at 1.0", r.Tags)
	}
	if !r.Has(TagLocal) {
		t.Errorf("intent tag local must still be computed: %v", tagSet(r))
	}
	if r.Has(TagFinance) || r.Has(TagSocial) {
		t.Errorf("other domain rules must be skipped for asserted queries: %v", tagSet(r))
	}
	if n := countTag(r, TagCodeRepo); n != 1 {
		t.Errorf("duplicate asserted tag kept %d times", n)
	}
	if r2 := Classify(context.Background(), Query{Text: "x", Asserted: []Tag{"bogus"}}); len(r2.Tags) != 0 {
		t.Errorf("only-unknown asserted must yield no tags, got %+v", r2.Tags)
	}
}

// Marginalia's skip classes must survive an asserted tag: a caller asserting
// code still must not get Marginalia for a news or shopping query.
func TestAssertedKeepsNewsAndShopping(t *testing.T) {
	r := Classify(context.Background(), Query{Text: "latest ai news today", Asserted: []Tag{TagCode}})
	if !r.Has(TagNews) || !r.Has(TagCode) {
		t.Errorf("asserted code + news query tags = %v, want code and news", tagSet(r))
	}
	r = Classify(context.Background(), Query{Text: "buy cheap headphones", Asserted: []Tag{TagCodeRepo}})
	if !r.Has(TagShopping) {
		t.Errorf("asserted code.repo + shopping query tags = %v, want shopping", tagSet(r))
	}
}

func countTag(r Result, t Tag) int {
	n := 0
	for _, ts := range r.Tags {
		if ts.Tag == t {
			n++
		}
	}
	return n
}

func TestTagsCappedAndOrdered(t *testing.T) {
	r := classify("wordpress react docker nasdaq reddit site:x.org")
	if len(r.Tags) != maxTags {
		t.Fatalf("len(Tags) = %d, want %d: %+v", len(r.Tags), maxTags, r.Tags)
	}
	for i := 1; i < len(r.Tags); i++ {
		if r.Tags[i].Score > r.Tags[i-1].Score {
			t.Errorf("tags not ordered by score: %+v", r.Tags)
		}
	}
	if r.Top() != TagCodeWordPress {
		t.Errorf("top = %s, want code.wordpress (legacy priority)", r.Top())
	}
}

func TestTagWithinAndParse(t *testing.T) {
	if !TagCodeWordPress.Within(TagCode) || TagCode.Within(TagCodeWordPress) || Tag("codex").Within(TagCode) {
		t.Error("Within must follow the dot hierarchy only")
	}
	if _, ok := ParseTag(" Code.WordPress "); !ok {
		t.Error("ParseTag should normalise case and space")
	}
	if _, ok := ParseTag("general"); ok {
		t.Error("general is not a tag")
	}
}

func TestDetectFormat(t *testing.T) {
	cases := map[string]Format{
		"what is the difference between tcp and udp": FormatComparison,
		"rust vs go":    FormatComparison,
		"цена биткоина": FormatFact,
		"курсы английского языка":       FormatGeneral,
		"сколько стоит macbook":         FormatFact,
		"top 10 rust frameworks":        FormatList,
		"how to install postgres":       FormatHowTo,
		"установить docker на ubuntu":   FormatHowTo,
		"history of rome":               FormatGeneral,
		"чем отличается map от slice":   FormatComparison,
		"what is the capital of france": FormatFact,
	}
	for q, want := range cases {
		if got := DetectFormat(q); got != want {
			t.Errorf("DetectFormat(%q) = %s, want %s", q, got, want)
		}
	}
}

func TestContextRoundTrip(t *testing.T) {
	if _, ok := FromContext(context.Background()); ok {
		t.Fatal("empty context must report absent")
	}
	want := classify("wordpress hooks")
	got, ok := FromContext(WithResult(context.Background(), want))
	if !ok || got.Top() != want.Top() {
		t.Fatalf("FromContext = %+v %v", got, ok)
	}
}

// S1 budget: rules path under 1 ms per classification, measured as a mean over
// a loop so -race and a loaded CI box stay green (the benchmark has the real number).
func TestClassifyRulesBudget(t *testing.T) {
	const n, budgetPerCall = 2000, 1_000_000 // ns
	qs := []string{"wordpress custom post type tutorial", "курс доллара сегодня", "latest rust features", "react useeffect cleanup"}
	start := nowNano()
	for i := range n {
		classify(qs[i%len(qs)])
	}
	if per := (nowNano() - start) / n; per > budgetPerCall {
		t.Errorf("mean classify = %d ns, want < %d", per, budgetPerCall)
	}
}

func BenchmarkClassifyRules(b *testing.B) {
	qs := []string{"wordpress custom post type tutorial", "курс доллара сегодня", "latest rust features", "react useeffect cleanup", "reaction time test"}
	b.ReportAllocs()
	for i := range b.N {
		classify(qs[i%len(qs)])
	}
}
