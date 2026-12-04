package queryclass

import (
	"slices"
	"strings"
	"testing"
)

func ids(ds []Descriptor) string {
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = d.ID
	}
	return strings.Join(out, ",")
}

func asserted(ts ...Tag) Result {
	r := Result{}
	for _, t := range ts {
		r.Tags = append(r.Tags, TagScore{Tag: t, Score: scoreAssert, Method: MethodAsserted})
	}
	return r
}

func ruled(score float64, ts ...Tag) Result {
	r := Result{}
	for _, t := range ts {
		r.Tags = append(r.Tags, TagScore{Tag: t, Score: score, Method: MethodRules})
	}
	return r
}

var testRegistry = []Descriptor{
	{ID: "ddg", Default: true},
	{ID: "marginalia", Default: true, Avoids: []Tag{TagNavigational, TagNews, TagShopping, TagLocal, TagSiteRestricted}},
	{ID: "github", Serves: []Tag{TagCode}},
	{ID: "context7", Serves: []Tag{TagCodeLibDocs}},
	{ID: "arxiv", Serves: []Tag{TagAcademic}},
	{ID: "youtube", Serves: []Tag{TagSocial}, Cost: Expensive},
}

// S2: a default leg is removed only by an Avoids hit, whatever the tag.
func TestSelectOnlyAvoidsRemoves(t *testing.T) {
	for _, tag := range Tags() {
		chosen, _ := Select(testRegistry, asserted(tag))
		if !slices.Contains(strings.Split(ids(chosen), ","), "ddg") {
			t.Errorf("tag %s removed the default leg ddg: %s", tag, ids(chosen))
		}
		avoided := slices.Contains(testRegistry[1].Avoids, tag)
		hasMarg := slices.Contains(strings.Split(ids(chosen), ","), "marginalia")
		if avoided == hasMarg {
			t.Errorf("tag %s: marginalia avoided=%v but chosen=%v", tag, avoided, hasMarg)
		}
	}
}

// S3: an empty result selects exactly today's default legs.
func TestSelectEmptyResultIsDefaultSet(t *testing.T) {
	chosen, skipped := Select(testRegistry, Result{})
	if got := ids(chosen); got != "ddg,marginalia" || len(skipped) != 0 {
		t.Errorf("chosen = %s skipped = %v, want ddg,marginalia and none", got, skipped)
	}
}

func TestSelectServesAddsAndParentMatches(t *testing.T) {
	chosen, _ := Select(testRegistry, ruled(scoreStrong, TagCodeLibDocs))
	if got := ids(chosen); got != "ddg,marginalia,github,context7" {
		t.Errorf("code.libdocs chose %s, want parent code and child serves added", got)
	}
	chosen, _ = Select(testRegistry, ruled(scoreStrong, TagCodeWordPress))
	if got := ids(chosen); got != "ddg,marginalia,github" {
		t.Errorf("code.wordpress chose %s, context7 (code.libdocs) must not match a sibling", got)
	}
}

func TestSelectIgnoresTagsBelowTau(t *testing.T) {
	chosen, _ := Select(testRegistry, ruled(tau-0.01, TagAcademic, TagNews))
	if got := ids(chosen); got != "ddg,marginalia" {
		t.Errorf("sub-tau tags changed the leg set: %s", got)
	}
}

func TestSelectAvoidsBeatsServes(t *testing.T) {
	reg := []Descriptor{{ID: "x", Serves: []Tag{TagNews}, Avoids: []Tag{TagNews}}}
	chosen, skipped := Select(reg, ruled(scoreStrong, TagNews))
	if len(chosen) != 0 || len(skipped) != 1 || skipped[0].Reason != string(TagNews) {
		t.Errorf("chosen=%v skipped=%v, want avoid to win with reason news", chosen, skipped)
	}
}

func TestSelectExpensiveNeedsAssertedOrStrong(t *testing.T) {
	cases := []struct {
		name string
		r    Result
		want string
		skip string
	}{
		{"weak rules", ruled(scoreWeak, TagSocial), "ddg,marginalia", SkipCost},
		{"strong rules", ruled(scoreStrong, TagSocial), "ddg,marginalia,youtube", ""},
		{"asserted", asserted(TagSocial), "ddg,marginalia,youtube", ""},
	}
	for _, tc := range cases {
		chosen, skipped := Select(testRegistry, tc.r)
		if ids(chosen) != tc.want {
			t.Errorf("%s: chosen %s, want %s", tc.name, ids(chosen), tc.want)
		}
		if (tc.skip == "") != (len(skipped) == 0) || (len(skipped) == 1 && skipped[0].Reason != tc.skip) {
			t.Errorf("%s: skipped %v, want reason %q", tc.name, skipped, tc.skip)
		}
	}
}

func TestValidate(t *testing.T) {
	if err := Validate(testRegistry); err != nil {
		t.Fatalf("valid registry rejected: %v", err)
	}
	bad := []Descriptor{
		{ID: "", Default: true},
		{ID: "orphan"}, // neither Default nor Serves: would never route
		{ID: "dup", Default: true}, {ID: "dup", Default: true},
		{ID: "typo", Serves: []Tag{"finnance"}},
	}
	err := Validate(bad)
	if err == nil {
		t.Fatal("invalid registry accepted")
	}
	for _, want := range []string{"empty ID", `"orphan"`, `duplicate descriptor "dup"`, `unknown tag "finnance"`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %v", want, err)
		}
	}
}
