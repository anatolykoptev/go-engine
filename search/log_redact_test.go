package search

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/anatolykoptev/go-engine/internal/logcapture"
)

// TestSearchBraveAPI_FetchErrorLogOmitsURL: a closed server makes the real
// http.Client return a *url.Error that quotes the request URL; here the
// sentinel rides in the query string.
func TestSearchBraveAPI_FetchErrorLogOmitsURL(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	restore := withTestServer(srv)
	defer restore()
	srv.Close()
	buf := logcapture.Default(t)

	res, err := SearchBraveAPI(context.Background(), "k", logcapture.KeySentinel+" /search/ count=10", newTestMetrics())
	if err != nil || res != nil {
		t.Fatalf("a fetch failure is non-fatal: res=%v err=%v", res, err)
	}
	if !strings.Contains(buf.String(), "brave_api fetch error") {
		t.Fatalf("fetch-error warning not logged:\n%s", buf.String())
	}
	logcapture.AssertNoKey(t, buf.String())
}

// TestHandleSourceError_LogOmitsURL covers both branches that log the source
// error: the ox-escalation "blocked" one and the default "failed" one.
func TestHandleSourceError_LogOmitsURL(t *testing.T) {
	keyURL := logcapture.KeyURL("api.example.test")
	cases := []struct {
		name     string
		escalate []string
		want     string
	}{
		{"failed", nil, "search source failed"},
		{"blocked", []string{"ddg"}, "search source blocked"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := logcapture.Default(t)
			handleSourceError(directResult{label: "ddg", err: logcapture.URLError(keyURL)}, nil, nil, tc.escalate)
			if !strings.Contains(buf.String(), tc.want) {
				t.Fatalf("expected %q in log:\n%s", tc.want, buf.String())
			}
			logcapture.AssertNoKey(t, buf.String())
		})
	}
}

// TestSearchDirect_MarginaliaFailureLogOmitsKey drives the real path: the key
// goes into the Marginalia URL path, the transport fails with a *url.Error, and
// the failure reaches handleSourceError. The key scrub in marginalia.go is not
// the only guard: the path and query must be gone from the log too.
func TestSearchDirect_MarginaliaFailureLogOmitsKey(t *testing.T) {
	buf := logcapture.Default(t)
	bc := &mockBrowser{fn: func(_, u string, _ map[string]string, _ io.Reader) ([]byte, map[string]string, int, error) {
		return nil, nil, 0, logcapture.URLError(u)
	}}
	cfg := DirectConfig{
		Browser:          bc,
		Marginalia:       true,
		MarginaliaKey:    logcapture.KeySentinel,
		MarginaliaBudget: NewMarginaliaBudget(0, nil),
	}

	SearchDirect(context.Background(), cfg, "go", "en")

	if !strings.Contains(buf.String(), "search source failed") {
		t.Fatalf("source failure not logged:\n%s", buf.String())
	}
	logcapture.AssertNoKey(t, buf.String())
}

// TestRunOxEngines_FetchErrorLogOmitsURL: the ox escalation runners log the
// transport error of the render call.
func TestRunOxEngines_FetchErrorLogOmitsURL(t *testing.T) {
	for _, label := range []string{"ddg", "brave", "bing"} {
		t.Run(label, func(t *testing.T) {
			buf := logcapture.Default(t)
			cfg := DirectConfig{OxBrowserFetch: func(_ context.Context, u string) (string, error) {
				return "", logcapture.URLError(u + "&k=" + logcapture.KeySentinel + "/search/&count=10")
			}}

			_, outcome := runOxEngine(context.Background(), cfg, "go", label)

			if outcome != "fail" {
				t.Fatalf("outcome = %q, want fail", outcome)
			}
			if !strings.Contains(buf.String(), "fetch error") {
				t.Fatalf("fetch-error warning not logged:\n%s", buf.String())
			}
			logcapture.AssertNoKey(t, buf.String())
		})
	}
}
