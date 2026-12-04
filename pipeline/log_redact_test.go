package pipeline

import (
	"testing"

	"github.com/anatolykoptev/go-engine/internal/logcapture"
)

// TestCollectPipelineResults_FailureLogOmitsURL: a source failing with a
// transport error is logged without the request URL it quotes.
func TestCollectPipelineResults_FailureLogOmitsURL(t *testing.T) {
	buf := logcapture.Default(t)
	ch := make(chan pipelineSourceResult, 1)
	ch <- pipelineSourceResult{name: "s", err: logcapture.URLError(logcapture.KeyURL("api.example.test"))}
	close(ch)

	collectPipelineResults(ch, nil, 1000, func() {})

	logcapture.AssertNoKey(t, buf.String())
}
