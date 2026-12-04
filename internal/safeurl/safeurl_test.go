package safeurl

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"
)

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

const keySentinel = "KEY-SENTINEL-123"

func TestRedactErr(t *testing.T) {
	inner := errors.New("dial tcp 127.0.0.1:1: connect: connection refused")

	t.Run("url.Error key in path", func(t *testing.T) {
		err := &url.Error{Op: "Get", URL: "https://marginalia.example/api/" + keySentinel + "/search/go?count=10", Err: inner}
		got := RedactErr(err)
		want := `Get "https://marginalia.example": dial tcp 127.0.0.1:1: connect: connection refused`
		if got.Error() != want {
			t.Fatalf("got %q, want %q", got.Error(), want)
		}
	})

	t.Run("url.Error key in query", func(t *testing.T) {
		err := &url.Error{Op: "Get", URL: "https://api.example.com/search?api_key=" + keySentinel + "&q=go", Err: inner}
		got := RedactErr(err).Error()
		if strings.Contains(got, keySentinel) || !strings.Contains(got, `"https://api.example.com"`) {
			t.Fatalf("got %q", got)
		}
	})

	t.Run("wrapped with %w and a bracket in the path", func(t *testing.T) {
		ue := &url.Error{Op: "Get", URL: "https://h.example/a]b/" + keySentinel + "/x", Err: inner}
		err := fmt.Errorf("fetch failed (see https://h.example/p)%s): %w", keySentinel, ue)
		got := RedactErr(err).Error()
		if strings.Contains(got, keySentinel) {
			t.Fatalf("key survived: %q", got)
		}
	})

	t.Run("several URLs", func(t *testing.T) {
		err := fmt.Errorf("a http://x.example/%s b https://y.example:8443/%s", keySentinel, keySentinel)
		want := "a http://x.example b https://y.example:8443"
		if got := RedactErr(err).Error(); got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("errors.Is and errors.As survive", func(t *testing.T) {
		ue := &url.Error{Op: "Get", URL: "https://h.example/" + keySentinel, Err: context.DeadlineExceeded}
		got := RedactErr(fmt.Errorf("wrap: %w", ue))
		if !errors.Is(got, context.DeadlineExceeded) {
			t.Fatal("errors.Is lost the cause")
		}
		var target *url.Error
		if !errors.As(got, &target) || target != ue {
			t.Fatal("errors.As lost *url.Error")
		}
	})

	t.Run("nil", func(t *testing.T) {
		if RedactErr(nil) != nil {
			t.Fatal("nil must stay nil")
		}
	})

	t.Run("no URL: identity", func(t *testing.T) {
		if got := RedactErr(inner); got != inner { //nolint:errorlint // identity is the property under test
			t.Fatalf("error without a URL must be returned as is, got %#v", got)
		}
	})

	t.Run("idempotent", func(t *testing.T) {
		err := &url.Error{Op: "Get", URL: "https://h.example/" + keySentinel, Err: inner}
		once := RedactErr(err)
		if twice := RedactErr(once); twice != once { //nolint:errorlint // identity is the property under test
			t.Fatalf("second pass changed the error: %q", twice)
		}
	})
}
