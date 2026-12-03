package fetch

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func redditProveHumanityHTML() string {
	return `<!doctype html><html><head><title>Prove your humanity</title>` +
		`<script>` + strings.Repeat("window.__reddit_challenge=1;", 300) + `</script>` +
		`</head><body><main><h1>Prove your humanity</h1><p>Complete the security check to continue.</p></main></body></html>`
}

func redditNetworkSecurityHTML() string {
	return `<!doctype html><html><head><title>You've been blocked by network security</title></head>` +
		`<body><main><h1>You’ve been blocked by network security.</h1>` +
		`<p>If you believe this is a mistake, contact the site owner.</p></main></body></html>`
}

func interstitialArticleHTML(title, lead string) string {
	paragraph := `<p>` + lead + ` The discussion continues with enough ordinary article text to make this a substantive page rather than an interstitial stub.</p>`
	return `<!doctype html><html><head><title>` + title + `</title></head><body><article><h1>` + title + `</h1>` + strings.Repeat(paragraph, 24) + `</article></body></html>`
}

func newInterstitialFixtureFetcher(t *testing.T, pageHTML string) (*Fetcher, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(pageHTML))
	}))
	t.Cleanup(srv.Close)
	f := New(withFixtureNetwork(t, srv), WithTimeout(5*time.Second), noRetry())
	return f, fixtureURL(srv) + "/r/test/comments/abc123/thread"
}

func TestFetchBody_RedditInterstitialsReturnError(t *testing.T) {
	tests := []struct {
		name string
		html string
	}{
		{"prove_your_humanity", redditProveHumanityHTML()},
		{"blocked_by_network_security", redditNetworkSecurityHTML()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, u := newInterstitialFixtureFetcher(t, tt.html)
			body, err := f.FetchBody(context.Background(), u)
			if err == nil {
				t.Fatalf("FetchBody succeeded with body len %d, want anti-bot interstitial error", len(body))
			}
			if !errors.Is(err, ErrInterstitial) {
				t.Fatalf("error = %v, want errors.Is ErrInterstitial", err)
			}
			if !strings.Contains(err.Error(), u) {
				t.Fatalf("error = %v, want URL %q", err, u)
			}
			if body != nil {
				t.Fatalf("body len = %d, want nil on interstitial", len(body))
			}
		})
	}
}

func TestFetchBody_DirectFirstRedditInterstitialReturnsError(t *testing.T) {
	direct := &fakeDoer{
		status: http.StatusOK,
		body:   []byte(redditProveHumanityHTML()),
		hdrs:   map[string]string{"content-type": "text/html"},
	}
	f := newDirectFirstBase()
	f.directClient = direct
	u := "https://www.reddit.com/r/test/comments/abc123/thread"

	body, err := f.FetchBody(context.Background(), u)
	if err == nil {
		t.Fatalf("FetchBody succeeded with body len %d, want anti-bot interstitial error", len(body))
	}
	if !errors.Is(err, ErrInterstitial) {
		t.Fatalf("error = %v, want errors.Is ErrInterstitial", err)
	}
	if !strings.Contains(err.Error(), u) {
		t.Fatalf("error = %v, want URL %q", err, u)
	}
}

func TestFetchBody_DirectFirstRedditInterstitialEscalatesToProxy(t *testing.T) {
	wantBody := largeHTML("real reddit thread content")
	direct := &fakeDoer{
		status: http.StatusOK,
		body:   []byte(redditProveHumanityHTML()),
		hdrs:   map[string]string{"content-type": "text/html"},
	}
	proxy := &fakeDoer{
		status: http.StatusOK,
		body:   wantBody,
		hdrs:   map[string]string{"content-type": "text/html"},
	}
	f := newDirectFirstBase()
	f.directClient = direct
	f.proxyClient = proxy

	body, err := f.FetchBody(context.Background(), "https://www.reddit.com/r/test/comments/abc123/thread")
	if err != nil {
		t.Fatalf("FetchBody: %v", err)
	}
	if string(body) != string(wantBody) {
		t.Fatalf("body len = %d, want proxy body len %d", len(body), len(wantBody))
	}
	if got := direct.calls.Load(); got != 1 {
		t.Fatalf("direct calls = %d, want 1", got)
	}
	if got := proxy.calls.Load(); got != 1 {
		t.Fatalf("proxy calls = %d, want 1", got)
	}
}

func TestFetchBody_LongArticleQuotingProveYourHumanityAccepted(t *testing.T) {
	article := interstitialArticleHTML(
		"Moderators discuss account verification",
		`One commenter wrote the phrase "prove your humanity" while criticizing the captcha flow.`,
	)
	f, u := newInterstitialFixtureFetcher(t, article)
	body, err := f.FetchBody(context.Background(), u)
	if err != nil {
		t.Fatalf("FetchBody: %v", err)
	}
	if string(body) != article {
		t.Fatalf("body len = %d, want original article len %d", len(body), len(article))
	}
}

func TestFetchBody_ShortArticleMentioningPhraseOnlyInParagraphAccepted(t *testing.T) {
	article := `<!doctype html><html><head><title>Captcha discussion</title></head><body><article><h1>Captcha discussion</h1><p>A user wrote "prove your humanity" in a comment quoted by this article.</p></article></body></html>`
	f, u := newInterstitialFixtureFetcher(t, article)
	body, err := f.FetchBody(context.Background(), u)
	if err != nil {
		t.Fatalf("FetchBody: %v", err)
	}
	if string(body) != article {
		t.Fatalf("body len = %d, want original article len %d", len(body), len(article))
	}
}

func TestFetchBody_LongPageTitledProveYourHumanityAccepted(t *testing.T) {
	article := interstitialArticleHTML(
		"Prove your humanity",
		"This long essay uses the phrase as its headline and then develops the topic at length.",
	)
	f, u := newInterstitialFixtureFetcher(t, article)
	body, err := f.FetchBody(context.Background(), u)
	if err != nil {
		t.Fatalf("FetchBody: %v", err)
	}
	if string(body) != article {
		t.Fatalf("body len = %d, want original article len %d", len(body), len(article))
	}
}

func TestFetchBody_PrimaryInterstitialFallsBackToRenderer(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(redditProveHumanityHTML()))
	}))
	t.Cleanup(primary.Close)

	realPage := "<html><body>real reddit thread content" + strings.Repeat(" ", 600) + "</body></html>"
	oxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(oxFetchResponse{Status: http.StatusOK, Body: realPage})
	}))
	t.Cleanup(oxSrv.Close)

	f := New(
		withFixtureNetwork(t, primary),
		WithTimeout(2*time.Second),
		noRetry(),
		WithOxBrowser(oxSrv.URL),
	)
	body, err := f.FetchBody(context.Background(), fixtureURL(primary)+"/r/test/comments/abc123/thread")
	if err != nil {
		t.Fatalf("FetchBody: %v", err)
	}
	if string(body) != realPage {
		t.Fatalf("body len = %d, want fallback real page len %d", len(body), len(realPage))
	}
}

func TestFetchBody_RendererInterstitialAdvancesFallbackChain(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(redditProveHumanityHTML()))
	}))
	t.Cleanup(primary.Close)

	oxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(oxFetchResponse{Status: http.StatusOK, Body: redditProveHumanityHTML()})
	}))
	t.Cleanup(oxSrv.Close)

	realPage := "<html><body>rendered real page" + strings.Repeat(" ", 600) + "</body></html>"
	gbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(goBrowserRenderResponse{HTML: realPage, Title: "real page"})
	}))
	t.Cleanup(gbSrv.Close)

	f := New(
		withFixtureNetwork(t, primary),
		WithTimeout(2*time.Second),
		noRetry(),
		WithOxBrowser(oxSrv.URL),
		WithGoBrowserFallback(gbSrv.URL),
	)
	body, err := f.FetchBody(context.Background(), fixtureURL(primary)+"/r/test/comments/abc123/thread")
	if err != nil {
		t.Fatalf("FetchBody: %v", err)
	}
	if string(body) != realPage {
		t.Fatalf("body len = %d, want go-browser real page len %d", len(body), len(realPage))
	}
}

func TestFetchBody_AllTierInterstitialsReturnErrInterstitial(t *testing.T) {
	challenge := redditProveHumanityHTML()
	var oxCalls, goBrowserCalls, byparrCalls atomic.Int32
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(challenge))
	}))
	t.Cleanup(primary.Close)

	oxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		oxCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(oxFetchResponse{Status: http.StatusOK, Body: challenge})
	}))
	t.Cleanup(oxSrv.Close)

	gbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		goBrowserCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(goBrowserRenderResponse{HTML: challenge, Title: "Prove your humanity"})
	}))
	t.Cleanup(gbSrv.Close)

	byparrSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		byparrCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(byparrResponse{
			Status:   "ok",
			Solution: &byparrSolution{Status: http.StatusOK, Response: challenge},
		})
	}))
	t.Cleanup(byparrSrv.Close)

	f := New(
		withFixtureNetwork(t, primary),
		WithTimeout(2*time.Second),
		noRetry(),
		WithOxBrowser(oxSrv.URL),
		WithGoBrowserFallback(gbSrv.URL),
		WithByparrFallback(byparrSrv.URL),
	)
	u := fixtureURL(primary) + "/r/test/comments/abc123/thread"
	body, err := f.FetchBody(context.Background(), u)
	if err == nil {
		t.Fatalf("FetchBody succeeded with body len %d, want anti-bot interstitial error", len(body))
	}
	if !errors.Is(err, ErrInterstitial) {
		t.Fatalf("error = %v, want errors.Is ErrInterstitial", err)
	}
	for name, calls := range map[string]*atomic.Int32{"ox-browser": &oxCalls, "go-browser": &goBrowserCalls, "byparr": &byparrCalls} {
		if got := calls.Load(); got != 1 {
			t.Fatalf("%s calls = %d, want 1", name, got)
		}
	}
}

func TestFetchBody_TextPlainHTMLLookingBodyReturnedUnchanged(t *testing.T) {
	raw := redditProveHumanityHTML()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(raw))
	}))
	t.Cleanup(srv.Close)

	f := New(withFixtureNetwork(t, srv), WithTimeout(2*time.Second), noRetry())
	body, err := f.FetchBody(context.Background(), fixtureURL(srv)+"/raw/file.html")
	if err != nil {
		t.Fatalf("FetchBody: %v", err)
	}
	if string(body) != raw {
		t.Fatalf("body len = %d, want unchanged text/plain body len %d", len(body), len(raw))
	}
}
