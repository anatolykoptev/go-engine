package safeurl

import "testing"

// Expected values are literal, hand-checked: a key in the path or query, or
// userinfo, must never survive into the log string.
func TestForLog(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"key in path", "https://marginalia.example/api/v1/SECRETKEY123/search?q=go", "https://marginalia.example"},
		{"key in query", "https://api.example.com/search?api_key=SECRETKEY123&q=go", "https://api.example.com"},
		{"userinfo", "https://user:SECRETKEY123@api.example.com:8443/x", "https://api.example.com:8443"},
		{"plain host", "http://example.org", "http://example.org"},
		{"bad URL", "http://[::1", "<unparseable>"},
		{"no host", "/relative/SECRETKEY123", "<unparseable>"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ForLog(tc.raw); got != tc.want {
				t.Fatalf("ForLog(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}
