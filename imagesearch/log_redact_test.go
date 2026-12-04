package imagesearch

import (
	"context"
	"testing"

	"github.com/anatolykoptev/go-engine/internal/logcapture"
)

// TestMultiSearch_FailureLogsOmitURL: an engine failing with a transport error
// logs it on the primary-failed and the engine-failed lines; neither may quote
// the request URL.
func TestMultiSearch_FailureLogsOmitURL(t *testing.T) {
	keyErr := logcapture.URLError(logcapture.KeyURL("images.example.test"))
	cases := []struct {
		name     string
		fallback BrowserDoer
	}{
		{"primary failed, fallback tried", &fakeDoer{}},
		{"engine failed, no fallback", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			buf := logcapture.Default(t)
			ms := &MultiSearch{
				Engines:      []ImageEngine{&fakeEngine{name: "e", err: keyErr}},
				Doer:         &fakeDoer{},
				FallbackDoer: tc.fallback,
			}

			ms.Search(context.Background(), "go", 5)

			logcapture.AssertNoKey(t, buf.String())
		})
	}
}
