package queryclass

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	kitmetrics "github.com/anatolykoptev/go-kit/metrics"
)

func TestMetricsCountMethodsAndTagsWithoutQueryText(t *testing.T) {
	reg := kitmetrics.NewRegistry()
	for _, q := range []Query{
		{Text: "wordpress zebra4242 hooks"},
		{Text: "zebra4242 plain question"},
		{Text: "zebra4242", Asserted: []Tag{TagNews}},
	} {
		Classify(context.Background(), q, WithMetrics(reg))
	}
	want := map[string]int64{
		kitmetrics.Label(metricTotal, labelMethod, "rules"):          1,
		kitmetrics.Label(metricTotal, labelMethod, "fallback"):       1,
		kitmetrics.Label(metricTotal, labelMethod, "asserted"):       1,
		kitmetrics.Label(metricTagTotal, labelTag, "code.wordpress"): 1,
		kitmetrics.Label(metricTagTotal, labelTag, "news"):           1,
	}
	for k, n := range want {
		if got := reg.Value(k); got != n {
			t.Errorf("%s = %d, want %d", k, got, n)
		}
	}
	for k := range reg.Snapshot() {
		if strings.Contains(k, "zebra4242") {
			t.Errorf("query text leaked into metric name %q", k)
		}
	}
}

// Fitness function 2: queryclass imports no other go-engine package, so search,
// sources and every consumer can depend on it without a cycle.
func TestImportsNoOtherGoEnginePackage(t *testing.T) {
	out, err := exec.CommandContext(context.Background(), "go", "list", "-deps", "-f", "{{.ImportPath}}", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	self := "github.com/anatolykoptev/go-engine/queryclass"
	for _, p := range strings.Fields(string(out)) {
		if strings.HasPrefix(p, "github.com/anatolykoptev/go-engine/") && p != self {
			t.Errorf("queryclass depends on %s", p)
		}
	}
}
