package queryclass

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	kitmetrics "github.com/anatolykoptev/go-kit/metrics"
)

const testDim = 32

// topicEmbedder is a deterministic fake: every utterance maps to the one-hot
// vector of its owning tag; a query maps to whatever the test registered.
type topicEmbedder struct {
	byText  map[string][]float32
	calls   atomic.Int32
	err     error
	block   chan struct{} // when set, Embed blocks on it and ignores ctx
	badDim  bool
	tagDims map[Tag]int
}

func newTopicEmbedder() *topicEmbedder {
	e := &topicEmbedder{byText: map[string][]float32{}, tagDims: map[Tag]int{}}
	for i, u := range utterances {
		e.tagDims[u.tag] = i
		for _, tx := range u.texts {
			e.byText[tx] = e.vec(map[Tag]float32{u.tag: 1})
		}
	}
	return e
}

func (e *topicEmbedder) vec(w map[Tag]float32) []float32 {
	v := make([]float32, testDim)
	for t, x := range w {
		v[e.tagDims[t]] = x
	}
	return v
}

func (e *topicEmbedder) query(text string, w map[Tag]float32) { e.byText[text] = e.vec(w) }

func (e *topicEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.calls.Add(1)
	if e.block != nil {
		<-e.block
	}
	if e.err != nil {
		return nil, e.err
	}
	out := make([][]float32, len(texts))
	for i, tx := range texts {
		v, ok := e.byText[tx]
		if !ok {
			v = make([]float32, testDim) // unknown text: zero vector
		}
		if e.badDim {
			v = v[:3]
		}
		out[i] = v
	}
	return out, nil
}

const abstainQuery = "quarterly profit report" // no rule fires on it

func classifyWith(e Embedder, mode EmbedMode, q string, extra ...Option) Result {
	opts := append([]Option{WithEmbedder(e, mode), WithEmbedTimeout(50 * time.Millisecond)}, extra...)
	return Classify(context.Background(), Query{Text: q}, opts...)
}

func TestEmbedOnFillsAbstainedDomain(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainQuery, map[Tag]float32{TagFinance: 1})
	r := classifyWith(e, EmbedOn, abstainQuery)
	if len(r.Tags) != 1 || r.Tags[0].Tag != TagFinance || r.Tags[0].Method != MethodEmbed {
		t.Fatalf("tags = %+v, want one embed finance tag", r.Tags)
	}
}

func TestEmbedOnSkipsWhenRulesDecided(t *testing.T) {
	e := newTopicEmbedder()
	r := classifyWith(e, EmbedOn, "wordpress hooks")
	if e.calls.Load() != 0 {
		t.Errorf("embedder called %d times although the rules matched", e.calls.Load())
	}
	if r.Top() != TagCodeWordPress {
		t.Errorf("top = %s", r.Top())
	}
}

func TestEmbedAssertedNeverCallsEmbedder(t *testing.T) {
	e := newTopicEmbedder()
	Classify(context.Background(), Query{Text: abstainQuery, Asserted: []Tag{TagNews}}, WithEmbedder(e, EmbedOn))
	if e.calls.Load() != 0 {
		t.Errorf("embedder called %d times for an asserted query", e.calls.Load())
	}
}

func TestEmbedAbstainsOnLowMargin(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainQuery, map[Tag]float32{TagFinance: 1, TagNews: 1}) // cosine ~0.707 each, below min
	if r := classifyWith(e, EmbedOn, abstainQuery); len(r.Tags) != 0 {
		t.Errorf("ambiguous query tagged %+v, want abstain", r.Tags)
	}
	e.query(abstainQuery, map[Tag]float32{TagFinance: 1, TagNews: 0.9}) // close runner-up
	if r := classifyWith(e, EmbedOn, abstainQuery); len(r.Tags) != 0 {
		t.Errorf("tiny margin tagged %+v, want abstain", r.Tags)
	}
}

func TestEmbedShadowNeverChangesResultAndCountsDisagreement(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainQuery, map[Tag]float32{TagFinance: 1})
	reg := kitmetrics.NewRegistry()
	r := classifyWith(e, EmbedShadow, abstainQuery, WithMetrics(reg))
	if len(r.Tags) != 0 {
		t.Fatalf("shadow changed the result: %+v", r.Tags)
	}
	if got := reg.Value(metricShadowTotal); got != 1 {
		t.Errorf("shadow total = %d, want 1", got)
	}
	diff := kitmetrics.Label(metricShadowDiff, "rules_tag", "none", "embed_tag", "finance")
	if got := reg.Value(diff); got != 1 {
		t.Errorf("%s = %d, want 1 (snapshot %v)", diff, got, reg.Snapshot())
	}
}

func TestEmbedShadowAgreementIsNotADisagreement(t *testing.T) {
	e := newTopicEmbedder()
	e.query("курс доллара сегодня", map[Tag]float32{TagFinance: 1})
	reg := kitmetrics.NewRegistry()
	classifyWith(e, EmbedShadow, "курс доллара сегодня", WithMetrics(reg))
	for k := range reg.Snapshot() {
		if len(k) >= len(metricShadowDiff) && k[:len(metricShadowDiff)] == metricShadowDiff {
			t.Errorf("agreement counted as disagreement: %s", k)
		}
	}
}

// Fail open: an erroring embedder yields exactly the rules-only result, and the
// cooldown keeps the next searches from calling it again.
func TestEmbedFailOpenOnErrorThenCooldown(t *testing.T) {
	e := newTopicEmbedder()
	e.err = errors.New("embedder down")
	reg := kitmetrics.NewRegistry()
	opt := WithEmbedder(e, EmbedOn)
	run := func() Result {
		return Classify(context.Background(), Query{Text: abstainQuery}, opt, WithEmbedTimeout(50*time.Millisecond), WithMetrics(reg))
	}
	rulesOnly := Classify(context.Background(), Query{Text: abstainQuery})
	if got := run(); len(got.Tags) != len(rulesOnly.Tags) || got.Format != rulesOnly.Format {
		t.Fatalf("result with failing embedder %+v != rules-only %+v", got, rulesOnly)
	}
	first := e.calls.Load()
	run()
	if e.calls.Load() != first {
		t.Errorf("embedder called again during cooldown: %d -> %d", first, e.calls.Load())
	}
	if got := reg.Value(kitmetrics.Label(metricEmbedError, "reason", reasonError)); got != 1 {
		t.Errorf("error counter = %d, want 1", got)
	}
	if got := reg.Value(kitmetrics.Label(metricEmbedError, "reason", reasonCooldown)); got != 1 {
		t.Errorf("cooldown counter = %d, want 1", got)
	}
}

func TestEmbedFailOpenOnHang(t *testing.T) {
	e := newTopicEmbedder()
	e.block = make(chan struct{})
	t.Cleanup(func() { close(e.block) })
	reg := kitmetrics.NewRegistry()
	done := make(chan Result, 1)
	go func() { done <- classifyWith(e, EmbedOn, abstainQuery, WithMetrics(reg)) }()
	select {
	case r := <-done:
		if len(r.Tags) != 0 {
			t.Errorf("hung embedder changed the result: %+v", r.Tags)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Classify blocked on a hung embedder")
	}
	if got := reg.Value(kitmetrics.Label(metricEmbedError, "reason", reasonTimeout)); got != 1 {
		t.Errorf("timeout counter = %d, want 1", got)
	}
}

func TestEmbedFailOpenOnBadVectors(t *testing.T) {
	e := newTopicEmbedder()
	e.badDim = true
	if r := classifyWith(e, EmbedOn, abstainQuery); len(r.Tags) != 0 {
		t.Errorf("truncated vectors produced tags %+v", r.Tags)
	}
	e2 := newTopicEmbedder() // unknown text -> zero vector
	if r := classifyWith(e2, EmbedOn, "something never registered"); len(r.Tags) != 0 {
		t.Errorf("zero vector produced tags %+v", r.Tags)
	}
}

func TestEmbedOffAndNilAreInert(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainQuery, map[Tag]float32{TagFinance: 1})
	if r := classifyWith(e, EmbedOff, abstainQuery); len(r.Tags) != 0 || e.calls.Load() != 0 {
		t.Errorf("EmbedOff acted: %+v calls=%d", r.Tags, e.calls.Load())
	}
	if r := classifyWith(nil, EmbedOn, abstainQuery); len(r.Tags) != 0 {
		t.Errorf("nil embedder acted: %+v", r.Tags)
	}
}

func TestEmbedCentroidsBuiltOncePerOption(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainQuery, map[Tag]float32{TagNews: 1})
	opt := WithEmbedder(e, EmbedOn)
	for range 3 {
		Classify(context.Background(), Query{Text: abstainQuery}, opt, WithEmbedTimeout(50*time.Millisecond))
	}
	// 1 batched centroid call + 3 query calls.
	if got := e.calls.Load(); got != 4 {
		t.Errorf("embedder calls = %d, want 4 (centroids cached)", got)
	}
}
