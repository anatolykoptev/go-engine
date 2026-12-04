package gosearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anatolykoptev/go-engine/internal/logcapture"
)

// rawSearchFixtureSSE wraps a raw_web_search tool response (results array) in an
// MCP Streamable-HTTP SSE frame: "event: message\ndata: {json}\n\n".
func rawSearchFixtureSSE(results []Result) string {
	inner, _ := json.Marshal(map[string]any{"results": results})
	outer, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"result": map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": string(inner)},
			},
		},
	})
	return "event: message\ndata: " + string(outer) + "\n\n"
}

// TestSearch_UsesRawWebSearchToolAndBothAcceptTypes guards the regression where
// Client.Search called the renamed-away "searxng_web_search" tool (go-search
// renamed it to "raw_web_search") and sent only "text/event-stream" in the
// Accept header, which the MCP Streamable-HTTP transport rejects with HTTP 400.
func TestSearch_UsesRawWebSearchToolAndBothAcceptTypes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		accept := r.Header.Get("Accept")
		if !strings.Contains(accept, "application/json") || !strings.Contains(accept, "text/event-stream") {
			http.Error(w, "Accept must contain both application/json and text/event-stream", http.StatusBadRequest)
			return
		}
		var rpc struct {
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&rpc); err != nil {
			http.Error(w, "bad body", http.StatusBadRequest)
			return
		}
		if rpc.Params.Name != "raw_web_search" {
			http.Error(w, "tool must be raw_web_search, got "+rpc.Params.Name, http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, rawSearchFixtureSSE([]Result{
			{URL: "https://example.com", Title: "Example", Description: "snippet", Score: 1.0},
		}))
	}))
	defer srv.Close()

	c := NewClient(srv.URL, nil)
	c.ok.Store(true)

	results, err := c.Search(context.Background(), "test query", "")
	if err != nil {
		t.Fatalf("Search must call raw_web_search with both Accept types and succeed; got: %v", err)
	}
	if len(results) != 1 || results[0].URL != "https://example.com" {
		t.Fatalf("unexpected results: %+v", results)
	}
}

// TestClient_BearerToken: both /mcp call paths (Search, Discover) carry
// "Authorization: Bearer <token>" when WithToken is set, and no Authorization
// header at all when it is not (go-search MCP_AUTH_MODE=enforce).
func TestClient_BearerToken(t *testing.T) {
	calls := map[string]func(*Client) error{
		"search": func(c *Client) error {
			_, err := c.Search(context.Background(), "q", "")
			return err
		},
		"discover": func(c *Client) error {
			_, err := c.Discover(context.Background(), "q", DiscoverOpts{})
			return err
		},
	}
	for name, call := range calls {
		for _, tc := range []struct{ label, token, want string }{
			{"set", "k-123", "Bearer k-123"},
			{"unset", "", ""},
		} {
			t.Run(name+"/"+tc.label, func(t *testing.T) {
				var got string
				var present bool
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					got = r.Header.Get("Authorization")
					_, present = r.Header["Authorization"]
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, rawSearchFixtureSSE(nil))
				}))
				defer srv.Close()

				_ = call(NewClient(srv.URL, nil, WithToken(tc.token))) // response shape irrelevant; header is the contract
				if got != tc.want {
					t.Errorf("Authorization = %q, want %q", got, tc.want)
				}
				if tc.token == "" && present {
					t.Error("Authorization header must be absent when token unset")
				}
			})
		}
	}
}

// A 401/403 is a bad consumer key, not an outage: the client stays Available,
// the error is errors.Is ErrUnauthorized, and a 500 still latches unavailable.
func TestClient_Unauthorized_DoesNotLatchUnavailable(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/health" {
				return
			}
			w.WriteHeader(status)
		}))
		c := NewClient(srv.URL, nil, WithToken("bad"))
		if !c.CheckHealth(context.Background()) {
			t.Fatal("health should pass")
		}
		for name, call := range map[string]func() error{
			"search":   func() error { _, err := c.Search(context.Background(), "q", ""); return err },
			"discover": func() error { _, err := c.Discover(context.Background(), "q", DiscoverOpts{}); return err },
		} {
			if err := call(); !errors.Is(err, ErrUnauthorized) {
				t.Errorf("%s %d: err = %v, want ErrUnauthorized", name, status, err)
			}
			if !c.Available() {
				t.Errorf("%s %d: client latched unavailable", name, status)
			}
		}
		srv.Close()
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	defer srv.Close()
	c := NewClient(srv.URL, nil)
	c.ok.Store(true)
	_, err := c.Search(context.Background(), "q", "")
	if err == nil || errors.Is(err, ErrUnauthorized) || c.Available() {
		t.Errorf("500: err=%v available=%v, want plain error and unavailable", err, c.Available())
	}
}

func TestWithToken_TrimsWhitespace(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, rawSearchFixtureSSE(nil))
	}))
	defer srv.Close()
	_, _ = NewClient(srv.URL, nil, WithToken(" k-1\n")).Search(context.Background(), "q", "")
	if got != "Bearer k-1" {
		t.Errorf("Authorization = %q, want %q", got, "Bearer k-1")
	}
}

// TestCheckHealth_FailureLogOmitsURL: the health URL is built from the
// configured base URL, which can carry a credential; the transport error quotes
// it and must not reach the log.
func TestCheckHealth_FailureLogOmitsURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	base := srv.URL + "/" + logcapture.KeySentinel + "/search/?count=10"
	srv.Close()
	buf := logcapture.Default(t)

	c := NewClient(base, nil)
	if c.CheckHealth(context.Background()) {
		t.Fatal("a closed server must not report healthy")
	}

	logcapture.AssertNoKey(t, buf.String())
}
