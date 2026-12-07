package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// noContentTypeServer serves body with no Content-Type header at all:
// clearing the header slot suppresses Go's automatic sniffed Content-Type.
func noContentTypeServer(t *testing.T, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header()["Content-Type"] = nil
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestFetchBody_NoContentTypeInterstitialReturnsError covers issue #127 item 1:
// a 200 with no Content-Type whose body starts with `<section>` is sniffed by
// the standard library as text/plain, so the bounded heading check must still
// run and catch the challenge.
//
// Mutation: restoring `strings.HasPrefix(http.DetectContentType(body),
// "text/html")` for the empty-content-type branch -> the first test goes RED.
func TestFetchBody_NoContentTypeInterstitialReturnsError(t *testing.T) {
	challenge := `<section><h2>Prove your humanity</h2><p>Complete the security check to continue.</p></section>`
	srv := noContentTypeServer(t, challenge)

	f := New(withFixtureNetwork(t, srv), WithTimeout(5*time.Second), noRetry())
	body, err := f.FetchBody(context.Background(), fixtureURL(srv)+"/r/test/comments/abc123/thread")
	if err == nil {
		t.Fatalf("FetchBody succeeded with body len %d, want anti-bot interstitial error", len(body))
	}
	if !errors.Is(err, ErrInterstitial) {
		t.Fatalf("error = %v, want errors.Is ErrInterstitial", err)
	}
	if body != nil {
		t.Fatalf("body len = %d, want nil on interstitial", len(body))
	}
}

// TestFetchBody_NoContentTypeLongArticleAccepted: the size bounds
// (interstitialMaxBodyBytes / interstitialMaxVisibleChars) still protect real
// pages, so a no-Content-Type article exceeding them is returned unchanged
// even though its heading matches.
func TestFetchBody_NoContentTypeLongArticleAccepted(t *testing.T) {
	paragraph := `<p>` + strings.Repeat(
		"The discussion continues with enough ordinary article text to make this a substantive page rather than a stub. ",
		10,
	) + `</p>`
	article := `<html><head><title>Community thread</title></head><body><article><h2>Prove your humanity</h2>` +
		strings.Repeat(paragraph, 20) + `</article></body></html>`
	if len(article) <= interstitialMaxBodyBytes {
		t.Fatalf("article len = %d, want > interstitialMaxBodyBytes (%d) to exercise the size bound", len(article), interstitialMaxBodyBytes)
	}
	srv := noContentTypeServer(t, article)

	f := New(withFixtureNetwork(t, srv), WithTimeout(5*time.Second), noRetry())
	body, err := f.FetchBody(context.Background(), fixtureURL(srv)+"/r/test/comments/abc123/thread")
	if err != nil {
		t.Fatalf("FetchBody: %v", err)
	}
	if string(body) != article {
		t.Fatalf("body len = %d, want original article len %d", len(body), len(article))
	}
}
