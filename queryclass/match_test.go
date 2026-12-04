package queryclass

import "testing"

func TestPhraseMatchesWholeTokensUnlessStarred(t *testing.T) {
	cases := []struct {
		phrase, query string
		want          bool
	}{
		{"near me", "coffee near me", true},
		{"near me", "coffee near measure", false}, // last word must be a whole token
		{"sign in", "design in rust", false},      // first word too
		{"claude hook*", "claude hooks config", true},
		{"claude hook*", "claude hoo", false},
		{"claude hook*", "claude hook", true},
		{"knowledge work plugins", "knowledge-work-plugins repo", true},
	}
	for _, tc := range cases {
		if got := newView(tc.query).hasPhrase(compilePhrase(tc.phrase)); got != tc.want {
			t.Errorf("phrase %q in %q = %v, want %v", tc.phrase, tc.query, got, tc.want)
		}
	}
}

func TestTokenizerKeepsIdentifiersWhole(t *testing.T) {
	got := tokenize("WP_Query, add_action() and wp-cli")
	want := []string{"wp_query", "add_action", "and", "wp", "cli"}
	if len(got) != len(want) {
		t.Fatalf("tokens = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tokens = %v, want %v", got, want)
		}
	}
}
