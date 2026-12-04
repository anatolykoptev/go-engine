package search

import (
	"strings"
	"testing"

	"github.com/anatolykoptev/go-engine/internal/logcapture"
)

// TestDualBrowser_FallbackLogOmitsKeyInURL: a fallback warning must carry
// neither the URL attr's path or query nor the full URL a transport error quotes,
// where engines such as Marginalia keep their API key.
func TestDualBrowser_FallbackLogOmitsKeyInURL(t *testing.T) {
	keyURL := logcapture.KeyURL("api.marginalia.example")
	primary := &stubDoer{err: logcapture.URLError(keyURL)}
	fallback := &stubDoer{status: 200, body: "fb"}
	logger, buf := logcapture.Logger()
	d := newDualBrowserWithLogger(primary, fallback, logger)

	if _, _, _, err := d.Do("GET", keyURL, nil, nil); err != nil {
		t.Fatalf("fallback path failed: %v", err)
	}

	logcapture.AssertNoKey(t, buf.String())
	if !strings.Contains(buf.String(), "url=https://api.marginalia.example ") {
		t.Errorf("log must keep scheme://host for diagnosis:\n%s", buf.String())
	}
}
