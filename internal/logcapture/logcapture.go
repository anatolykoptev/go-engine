// Package logcapture routes the default slog logger into a buffer for tests,
// so a test can assert on everything a code path wrote, not on chosen attrs.
package logcapture

import (
	"bytes"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// KeySentinel stands in for an API key carried in a request URL.
const KeySentinel = "KEY-SENTINEL-123"

// leaks are the strings that must never reach a log: the key, and the path and
// query fragments the tests put around it (a key scrub alone would miss these).
var leaks = []string{KeySentinel, "/search/", "count=10"}

// URLError is what net/http returns for a transport failure: *url.Error quotes
// the full request URL, key included, in its text.
func URLError(rawURL string) error {
	return &url.Error{Op: "Get", URL: rawURL, Err: errors.New("dial tcp 127.0.0.1:1: connect: connection refused")}
}

// KeyURL returns a request URL for host with the sentinel in the path and the
// marker fragments in path and query.
func KeyURL(host string) string {
	return "https://" + host + "/" + KeySentinel + "/search/go?count=10"
}

// AssertNoKey fails when the whole captured log mentions the key or the path or
// query that carried it. An empty log fails too: the test missed its log site.
func AssertNoKey(t testing.TB, logged string) {
	t.Helper()
	if logged == "" {
		t.Fatal("nothing was logged: the test did not reach the log site")
	}
	for _, leak := range leaks {
		if strings.Contains(logged, leak) {
			t.Errorf("log leaks %q:\n%s", leak, logged)
		}
	}
}

// Buffer is a goroutine-safe log sink.
type Buffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *Buffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

// String returns everything logged so far.
func (b *Buffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Logger returns a debug-level text logger writing to a new Buffer.
func Logger() (*slog.Logger, *Buffer) {
	b := &Buffer{}
	return slog.New(slog.NewTextHandler(b, &slog.HandlerOptions{Level: slog.LevelDebug})), b
}

// Default makes a capturing logger the slog default for the test and restores
// the previous one on cleanup. Tests using it must not run in parallel.
func Default(t testing.TB) *Buffer {
	t.Helper()
	l, b := Logger()
	prev := slog.Default()
	slog.SetDefault(l)
	t.Cleanup(func() { slog.SetDefault(prev) })
	return b
}
