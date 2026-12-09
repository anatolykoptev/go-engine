package queryclass

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	kitmetrics "github.com/anatolykoptev/go-kit/metrics"
)

const (
	testDim     = 32
	abstainText = "quarterly profit report" // no rule fires on it
	pollTimeout = 5 * time.Second
	longTimeout = 5 * time.Second // a per-query deadline an inline call would burn
	fastReturn  = time.Second     // far under longTimeout: proves nothing waited
)

// topicEmbedder is a deterministic fake: every utterance maps to the one-hot
// vector of its owning tag; a query maps to whatever the test registered.
type topicEmbedder struct {
	mu      sync.Mutex
	byText  map[string][]float32
	tagDims map[Tag]int
	err     error
	block   chan struct{} // when set, Embed blocks on it and ignores ctx
	badDim  bool
	calls   atomic.Int32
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

func (e *topicEmbedder) query(text string, w map[Tag]float32) {
	e.mu.Lock()
	e.byText[text] = e.vec(w)
	e.mu.Unlock()
}

func (e *topicEmbedder) setErr(err error) { e.mu.Lock(); e.err = err; e.mu.Unlock() }
func (e *topicEmbedder) setBadDim()       { e.mu.Lock(); e.badDim = true; e.mu.Unlock() }

// hang makes every later Embed block until the returned func is called.
func (e *topicEmbedder) hang() (release func()) {
	ch := make(chan struct{})
	e.mu.Lock()
	e.block = ch
	e.mu.Unlock()
	var once sync.Once
	release = func() {
		once.Do(func() {
			e.mu.Lock()
			e.block = nil
			e.mu.Unlock()
			close(ch)
		})
	}
	return release
}

func (e *topicEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	e.calls.Add(1)
	e.mu.Lock()
	block, err, bad := e.block, e.err, e.badDim
	e.mu.Unlock()
	if block != nil {
		<-block
	}
	if err != nil {
		return nil, err
	}
	out := make([][]float32, len(texts))
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, tx := range texts {
		v, ok := e.byText[tx]
		if !ok {
			v = make([]float32, testDim) // unknown text: zero vector
		}
		if bad {
			v = v[:3]
		}
		out[i] = v
	}
	return out, nil
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(pollTimeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

func readyLayer(t *testing.T, e Embedder) *EmbedLayer {
	t.Helper()
	l := NewEmbedLayer(e, WithWarmRetry(5*time.Millisecond))
	t.Cleanup(l.Close)
	waitFor(t, "centroids", l.Ready)
	return l
}

func classifyWith(l *EmbedLayer, mode EmbedMode, q string, extra ...Option) Result {
	opts := append([]Option{WithEmbedder(l, mode), WithEmbedTimeout(50 * time.Millisecond)}, extra...)
	return Classify(context.Background(), Query{Text: q}, opts...)
}

func TestEmbedOnFillsAbstainedDomain(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainText, map[Tag]float32{TagFinance: 1})
	r := classifyWith(readyLayer(t, e), EmbedOn, abstainText)
	if len(r.Tags) != 1 || r.Tags[0].Tag != TagFinance || r.Tags[0].Method != MethodEmbed {
		t.Fatalf("tags = %+v, want one embed finance tag", r.Tags)
	}
}

func TestEmbedOnSkipsWhenRulesDecided(t *testing.T) {
	e := newTopicEmbedder()
	l := readyLayer(t, e)
	warm := e.calls.Load()
	r := classifyWith(l, EmbedOn, "wordpress hooks")
	if got := e.calls.Load(); got != warm {
		t.Errorf("embedder queried %d times although the rules matched", got-warm)
	}
	if r.Top() != TagCodeWordPress {
		t.Errorf("top = %s", r.Top())
	}
}

func TestEmbedAssertedNeverCallsEmbedder(t *testing.T) {
	e := newTopicEmbedder()
	l := readyLayer(t, e)
	warm := e.calls.Load()
	Classify(context.Background(), Query{Text: abstainText, Asserted: []Tag{TagNews}}, WithEmbedder(l, EmbedOn))
	Classify(context.Background(), Query{Text: abstainText, Asserted: []Tag{TagNews}}, WithEmbedder(l, EmbedShadow))
	time.Sleep(20 * time.Millisecond) // a shadow goroutine, if wrongly started, would have called by now
	if got := e.calls.Load(); got != warm {
		t.Errorf("embedder queried %d times for asserted queries", got-warm)
	}
}

func TestEmbedAbstainsOnLowMargin(t *testing.T) {
	e := newTopicEmbedder()
	l := readyLayer(t, e)
	e.query(abstainText, map[Tag]float32{TagFinance: 1, TagNews: 1}) // cosine ~0.707 each, below min
	if r := classifyWith(l, EmbedOn, abstainText); len(r.Tags) != 0 {
		t.Errorf("ambiguous query tagged %+v, want abstain", r.Tags)
	}
	e.query(abstainText, map[Tag]float32{TagFinance: 1, TagNews: 0.9}) // close runner-up
	if r := classifyWith(l, EmbedOn, abstainText); len(r.Tags) != 0 {
		t.Errorf("tiny margin tagged %+v, want abstain", r.Tags)
	}
}

// The caller pays nothing for shadow scoring: with an embedder that hangs and a
// long per-query deadline, Classify still returns at once.
func TestEmbedShadowCostsTheCallerNothing(t *testing.T) {
	e := newTopicEmbedder()
	l := readyLayer(t, e)
	release := e.hang()
	t.Cleanup(release)
	start := time.Now()
	r := Classify(context.Background(), Query{Text: abstainText}, WithEmbedder(l, EmbedShadow), WithEmbedTimeout(longTimeout))
	if d := time.Since(start); d > fastReturn {
		t.Errorf("shadow Classify took %v with a hung embedder, want near zero", d)
	}
	if len(r.Tags) != 0 {
		t.Errorf("shadow changed the result: %+v", r.Tags)
	}
}

func TestEmbedShadowDropsWhenBusy(t *testing.T) {
	e := newTopicEmbedder()
	l := readyLayer(t, e)
	release := e.hang()
	t.Cleanup(release)
	reg := kitmetrics.NewRegistry()
	const extra = 3
	for range shadowMaxInflight + extra {
		Classify(context.Background(), Query{Text: abstainText}, WithEmbedder(l, EmbedShadow),
			WithEmbedTimeout(longTimeout), WithMetrics(reg))
	}
	if got := reg.Value(metricShadowDropped); got != extra {
		t.Errorf("dropped = %d, want %d (cap %d in flight)", got, extra, shadowMaxInflight)
	}
}

func TestEmbedShadowRecordsDisagreementOffPath(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainText, map[Tag]float32{TagFinance: 1})
	l := readyLayer(t, e)
	reg := kitmetrics.NewRegistry()
	r := classifyWith(l, EmbedShadow, abstainText, WithMetrics(reg))
	if len(r.Tags) != 0 {
		t.Fatalf("shadow changed the result: %+v", r.Tags)
	}
	diff := kitmetrics.Label(metricShadowDiff, "rules_tag", "none", "embed_tag", "finance")
	waitFor(t, "shadow disagreement", func() bool { return reg.Value(diff) == 1 })
	if got := reg.Value(metricShadowTotal); got != 1 {
		t.Errorf("shadow total = %d, want 1", got)
	}
}

func TestEmbedShadowAgreementIsNotADisagreement(t *testing.T) {
	e := newTopicEmbedder()
	e.query("курс доллара сегодня", map[Tag]float32{TagFinance: 1})
	l := readyLayer(t, e)
	reg := kitmetrics.NewRegistry()
	classifyWith(l, EmbedShadow, "курс доллара сегодня", WithMetrics(reg))
	waitFor(t, "shadow sample", func() bool { return reg.Value(metricShadowTotal) == 1 })
	for k := range reg.Snapshot() {
		if strings.HasPrefix(k, metricShadowDiff) {
			t.Errorf("agreement counted as disagreement: %s", k)
		}
	}
}

// Fail open: an erroring embedder yields exactly the rules-only result, and the
// cooldown keeps the next searches from calling it again.
func TestEmbedFailOpenOnErrorThenCooldown(t *testing.T) {
	e := newTopicEmbedder()
	l := readyLayer(t, e)
	e.setErr(errors.New("embedder down"))
	reg := kitmetrics.NewRegistry()
	run := func() Result { return classifyWith(l, EmbedOn, abstainText, WithMetrics(reg)) }
	rulesOnly := Classify(context.Background(), Query{Text: abstainText})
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
	l := readyLayer(t, e)
	release := e.hang()
	t.Cleanup(release)
	reg := kitmetrics.NewRegistry()
	done := make(chan Result, 1)
	go func() { done <- classifyWith(l, EmbedOn, abstainText, WithMetrics(reg)) }()
	select {
	case r := <-done:
		if len(r.Tags) != 0 {
			t.Errorf("hung embedder changed the result: %+v", r.Tags)
		}
	case <-time.After(pollTimeout):
		t.Fatal("Classify blocked on a hung embedder")
	}
	if got := reg.Value(kitmetrics.Label(metricEmbedError, "reason", reasonTimeout)); got != 1 {
		t.Errorf("timeout counter = %d, want 1", got)
	}
}

// A caller that gives up is not the embedder's fault: no error count, no cooldown.
func TestEmbedCallerCancelDoesNotStartCooldown(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainText, map[Tag]float32{TagFinance: 1})
	l := readyLayer(t, e)
	reg := kitmetrics.NewRegistry()
	release := e.hang()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		Classify(ctx, Query{Text: abstainText}, WithEmbedder(l, EmbedOn), WithEmbedTimeout(longTimeout), WithMetrics(reg))
	}()
	time.Sleep(20 * time.Millisecond) // let the query reach the hung embedder; the cancel below is the trigger
	cancel()
	select {
	case <-done:
	case <-time.After(pollTimeout):
		t.Fatal("Classify ignored the caller's cancellation")
	}
	release()
	if l.coolingDown() {
		t.Fatal("caller cancellation started the embedder cooldown")
	}
	for k := range reg.Snapshot() {
		if strings.HasPrefix(k, metricEmbedError) {
			t.Errorf("caller cancellation counted as embedder failure: %s", k)
		}
	}
	if r := classifyWith(l, EmbedOn, abstainText); r.Top() != TagFinance {
		t.Errorf("after a cancelled caller the layer must still score, got %+v", r.Tags)
	}
}

func TestEmbedFailOpenOnBadVectors(t *testing.T) {
	e := newTopicEmbedder()
	l := readyLayer(t, e)
	e.setBadDim()
	if r := classifyWith(l, EmbedOn, abstainText); len(r.Tags) != 0 {
		t.Errorf("truncated vectors produced tags %+v", r.Tags)
	}
	e2 := newTopicEmbedder() // unknown text -> zero vector
	reg := kitmetrics.NewRegistry()
	if r := classifyWith(readyLayer(t, e2), EmbedOn, "something never registered", WithMetrics(reg)); len(r.Tags) != 0 {
		t.Errorf("zero vector produced tags %+v", r.Tags)
	}
	if got := reg.Value(kitmetrics.Label(metricEmbedError, "reason", reasonError)); got != 1 {
		t.Errorf("zero vector error counter = %d, want 1", got)
	}
}

func TestEmbedOffAndNilAreInert(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainText, map[Tag]float32{TagFinance: 1})
	l := readyLayer(t, e)
	warm := e.calls.Load()
	if r := classifyWith(l, EmbedOff, abstainText); len(r.Tags) != 0 || e.calls.Load() != warm {
		t.Errorf("EmbedOff acted: %+v", r.Tags)
	}
	if r := classifyWith(nil, EmbedOn, abstainText); len(r.Tags) != 0 {
		t.Errorf("nil layer acted: %+v", r.Tags)
	}
	if nl := NewEmbedLayer(nil); nl.Ready() {
		t.Error("layer without an embedder must never be ready")
	}
}

func TestEmbedCentroidsBuiltOnce(t *testing.T) {
	e := newTopicEmbedder()
	e.query(abstainText, map[Tag]float32{TagNews: 1})
	l := readyLayer(t, e)
	warm := e.calls.Load()
	const n = 3
	for range n {
		classifyWith(l, EmbedOn, abstainText)
	}
	if got := e.calls.Load() - warm; got != n {
		t.Errorf("embedder calls after warm-up = %d, want %d (one per query, centroids cached)", got, n)
	}
}

// ctxEmbedder blocks inside Embed on its context: unlike topicEmbedder.hang,
// it observes cancellation, so Close cancelling the warm-up is visible.
type ctxEmbedder struct {
	calls      atomic.Int32
	started    chan struct{}
	cancelled  chan struct{}
	startOnce  sync.Once
	cancelOnce sync.Once
}

func newCtxEmbedder() *ctxEmbedder {
	return &ctxEmbedder{started: make(chan struct{}), cancelled: make(chan struct{})}
}

func (e *ctxEmbedder) Embed(ctx context.Context, _ []string) ([][]float32, error) {
	e.calls.Add(1)
	e.startOnce.Do(func() { close(e.started) })
	<-ctx.Done()
	e.cancelOnce.Do(func() { close(e.cancelled) })
	return nil, ctx.Err()
}

// Mutation: deriving the warm attempt from context.Background() again leaves
// cancelled never closing inside fastReturn -> RED by assertion, not a compile
// error.
func TestEmbedCloseCancelsInflightBuild(t *testing.T) {
	e := newCtxEmbedder()
	l := NewEmbedLayer(e, WithWarmTimeout(longTimeout), WithWarmRetry(5*time.Millisecond))
	select {
	case <-e.started:
	case <-time.After(pollTimeout):
		t.Fatal("embedder never started")
	}
	l.Close()
	select {
	case <-e.cancelled:
	case <-time.After(fastReturn):
		t.Fatal("Close did not cancel the in-flight centroid build")
	}
	time.Sleep(20 * time.Millisecond) // let any retry fire
	if got := e.calls.Load(); got != 1 {
		t.Errorf("embedder calls = %d, want 1 (no retry after Close)", got)
	}
	if l.Ready() {
		t.Error("ready despite the cancelled build")
	}
}

// Mutation: putting context.Background() back in scoreShadow leaves the
// shadow score running after Close, so cancelled never closes -> RED by
// assertion, not a compile error.
func TestEmbedCloseCancelsInflightShadowScore(t *testing.T) {
	e := newCtxEmbedder()
	l := NewEmbedLayer(e, WithWarmTimeout(longTimeout))
	t.Cleanup(l.Close)
	select {
	case <-e.started:
	case <-time.After(pollTimeout):
		t.Fatal("embedder never started")
	}
	// ctxEmbedder never completes a warm-up; mark the layer ready anyway so
	// shadow scoring is allowed and parks inside Embed, waiting on its ctx.
	l.ready.Store(true)
	reg := kitmetrics.NewRegistry()
	Classify(context.Background(), Query{Text: abstainText}, WithEmbedder(l, EmbedShadow),
		WithEmbedTimeout(longTimeout), WithMetrics(reg))
	waitFor(t, "the shadow score to reach the embedder", func() bool { return e.calls.Load() >= 2 })
	l.Close()
	select {
	case <-e.cancelled:
	case <-time.After(fastReturn):
		t.Fatal("Close did not cancel the in-flight shadow score")
	}
	if l.coolingDown() {
		t.Error("layer shutdown started the embedder cooldown")
	}
	for k := range reg.Snapshot() {
		if strings.HasPrefix(k, metricEmbedError) {
			t.Errorf("layer shutdown counted as embed error: %s", k)
		}
	}
	// The shadow goroutine must have exited within fastReturn and released
	// its slot: with context.Background() back in scoreShadow it holds the
	// slot for the whole per-query timeout instead. (cancelled alone cannot
	// prove this: the warm-up build closes it too.)
	deadline := time.After(fastReturn)
	for range shadowMaxInflight {
		select {
		case l.shadow <- struct{}{}:
		case <-deadline:
			t.Fatal("the in-flight shadow score still held its slot after Close")
		}
	}
}

// signalEmbedder wraps topicEmbedder and closes called the first time Embed
// runs, so a warm goroutine that reaches the embedder after Close is caught
// the moment it is scheduled, not on a poll deadline.
type signalEmbedder struct {
	*topicEmbedder
	called chan struct{}
	once   sync.Once
}

func (e *signalEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	e.once.Do(func() { close(e.called) })
	return e.topicEmbedder.Embed(ctx, texts)
}

// Pins: a closed layer's warm returns without calling the embedder.
// NewEmbedLayer (nil embedder: no warm goroutine of its own) shares the
// constructor's initialisation, so the fixture cannot diverge from production.
// Mutation: removing the l.ctx.Err() check at the top of warm makes this fail
// by assertion on every run: the signalEmbedder fires as soon as the embed
// goroutine runs, and the calls check backs it up.
func TestEmbedNoEmbedAfterClose(t *testing.T) {
	l := NewEmbedLayer(nil, WithWarmTimeout(longTimeout), WithWarmRetry(time.Hour))
	l.Close()
	e := &signalEmbedder{topicEmbedder: newTopicEmbedder(), called: make(chan struct{})}
	l.e = e
	l.warm() // a closed layer must return before reaching callEmbed
	// callEmbed runs Embed in a goroutine of its own: wait for the signal
	// instead of polling, then require 0 calls.
	select {
	case <-e.called:
		t.Fatal("embedder called after Close: warm reached the embedder")
	case <-time.After(fastReturn):
	}
	if got := e.calls.Load(); got != 0 {
		t.Fatalf("embedder calls = %d, want 0: warm reached the embedder after Close", got)
	}
}

// Warm-up never runs on a request: while the centroid batch hangs, searches
// proceed rules-only at once and count not_ready.
func TestEmbedWarmUpIsOffTheRequestPath(t *testing.T) {
	e := newTopicEmbedder()
	release := e.hang()
	t.Cleanup(release)
	l := NewEmbedLayer(e, WithWarmTimeout(longTimeout), WithWarmRetry(time.Hour))
	t.Cleanup(l.Close)
	reg := kitmetrics.NewRegistry()
	start := time.Now()
	r := Classify(context.Background(), Query{Text: abstainText}, WithEmbedder(l, EmbedOn), WithEmbedTimeout(longTimeout), WithMetrics(reg))
	if d := time.Since(start); d > fastReturn {
		t.Errorf("Classify waited %v on centroid warm-up", d)
	}
	if len(r.Tags) != 0 || l.Ready() {
		t.Errorf("tags %+v ready %v while warm-up is blocked", r.Tags, l.Ready())
	}
	if got := reg.Value(kitmetrics.Label(metricEmbedError, "reason", reasonNotReady)); got != 1 {
		t.Errorf("not_ready counter = %d, want 1", got)
	}
}

// Warm-up has its own timeout and retries: a slow or failing first batch does
// not leave the layer dead.
func TestEmbedWarmUpRetriesAfterFailure(t *testing.T) {
	e := newTopicEmbedder()
	e.setErr(errors.New("embedder starting"))
	l := NewEmbedLayer(e, WithWarmRetry(5*time.Millisecond))
	t.Cleanup(l.Close)
	waitFor(t, "a failed warm attempt", func() bool { return e.calls.Load() >= 2 })
	if l.Ready() {
		t.Fatal("ready despite a failing embedder")
	}
	e.setErr(nil)
	waitFor(t, "centroids after recovery", l.Ready)
}

// A cooperative embedder returns ctx.Err() at the deadline; the metric reason
// must be timeout every time, not whichever select branch won.
type deadlineEmbedder struct{ *topicEmbedder }

func (d deadlineEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if len(texts) == 1 { // a query; the warm-up batch is longer
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return d.topicEmbedder.Embed(ctx, texts)
}

func TestEmbedDeadlineReasonIsDeterministic(t *testing.T) {
	l := readyLayer(t, deadlineEmbedder{newTopicEmbedder()})
	reg := kitmetrics.NewRegistry()
	const runs = 20
	for range runs {
		l.failedAt.Store(0) // clear the cooldown so every run reaches the embedder
		classifyWith(l, EmbedOn, abstainText, WithEmbedTimeout(2*time.Millisecond), WithMetrics(reg))
	}
	if got := reg.Value(kitmetrics.Label(metricEmbedError, "reason", reasonTimeout)); got != runs {
		t.Errorf("timeout reason = %d of %d runs; snapshot %v", got, runs, reg.Snapshot())
	}
}
