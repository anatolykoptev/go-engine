package queryclass

import (
	"context"
	"errors"
	"math"
	"sync"
	"time"

	kitmetrics "github.com/anatolykoptev/go-kit/metrics"
)

// Embedder turns texts into vectors. The consuming service injects its own
// (go-search wraps its e5 embedder); go-engine carries no embedding client.
// Implementations should honour ctx, but Classify does not rely on it: a call
// that outlives the timeout is abandoned.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// EmbedMode selects what the embedding layer may do.
type EmbedMode int

// Embed modes. The zero value is Off so a forgotten flag cannot reroute traffic.
const (
	// EmbedOff never calls the embedder.
	EmbedOff EmbedMode = iota
	// EmbedShadow scores every unasserted query and records agreement with
	// the rules; the result is never changed.
	EmbedShadow
	// EmbedOn fills in a domain tag when the rules abstained.
	EmbedOn
)

// Provisional embedding thresholds. Nothing is fitted yet: PR 2 measures them
// on the golden set in shadow before EmbedOn is allowed anywhere.
const (
	defaultEmbedTimeout = 150 * time.Millisecond
	embedCooldown       = 30 * time.Second
	embedMinCosine      = 0.80
	embedMinMargin      = 0.03
)

const (
	reasonTimeout  = "timeout"
	reasonError    = "error"
	reasonCooldown = "cooldown"
)

var (
	errEmbedTimeout  = errors.New("queryclass: embedder timed out")
	errEmbedCooldown = errors.New("queryclass: embedder cooling down after a failure")
	errEmbedShape    = errors.New("queryclass: embedder returned an unusable vector")
)

// WithEmbedder enables the embedding layer. Build the Option ONCE and reuse it
// across calls: the per-tag centroids are computed lazily from the utterances
// (one batched Embed call) and cached inside it. After a failure the scorer
// stays out of the way for embedCooldown, so an embedder outage costs one
// timeout per cooldown window, not one per search.
func WithEmbedder(e Embedder, mode EmbedMode) Option {
	s := &embedScorer{e: e, now: time.Now}
	return func(c *config) {
		if e == nil || mode == EmbedOff {
			return
		}
		c.embed, c.mode = s, mode
	}
}

// WithEmbedTimeout overrides the per-query embedder deadline.
func WithEmbedTimeout(d time.Duration) Option {
	return func(c *config) {
		if d > 0 {
			c.timeout = d
		}
	}
}

type centroid struct {
	tag Tag
	vec []float32
}

type embedScorer struct {
	e   Embedder
	now func() time.Time

	mu        sync.Mutex
	centroids []centroid
	failedAt  time.Time
}

// applyEmbed runs layer 2 and returns the tags to use.
func applyEmbed(ctx context.Context, cfg *config, lower string, tags []TagScore) []TagScore {
	if cfg.embed == nil {
		return tags
	}
	if cfg.mode == EmbedOn && hasDomain(tags) {
		return tags // rules decided; the embedder is only for abstentions
	}
	tag, cos, err := cfg.embed.score(ctx, lower, cfg.timeout)
	if err != nil {
		countEmbedError(cfg, err)
		return tags // fail open: rules-only result
	}
	if cfg.mode == EmbedShadow {
		recordShadow(cfg, topDomain(tags), tag)
		return tags
	}
	if tag == "" {
		return tags
	}
	return finalize(append(append([]TagScore(nil), tags...), TagScore{Tag: tag, Score: cos, Method: MethodEmbed}))
}

func countEmbedError(cfg *config, err error) {
	if cfg.metrics == nil {
		return
	}
	reason := reasonError
	switch {
	case errors.Is(err, errEmbedTimeout):
		reason = reasonTimeout
	case errors.Is(err, errEmbedCooldown):
		reason = reasonCooldown
	}
	cfg.metrics.Incr(kitmetrics.Label(metricEmbedError, "reason", reason))
}

func recordShadow(cfg *config, rulesTag, embedTag Tag) {
	if cfg.metrics == nil {
		return
	}
	cfg.metrics.Incr(metricShadowTotal)
	if rulesTag == embedTag {
		return
	}
	cfg.metrics.Incr(kitmetrics.Label(metricShadowDiff, "rules_tag", orNone(rulesTag), "embed_tag", orNone(embedTag)))
}

func orNone(t Tag) string {
	if t == "" {
		return labelNone
	}
	return string(t)
}

// score returns the best-matching domain tag and its cosine, or "" when the
// query clears neither embedMinCosine nor embedMinMargin. A non-nil error means
// the layer is unavailable and the caller must fall back to rules.
func (s *embedScorer) score(ctx context.Context, text string, timeout time.Duration) (Tag, float64, error) {
	if s.coolingDown() {
		return "", 0, errEmbedCooldown
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cents, err := s.ensureCentroids(ctx)
	if err != nil {
		s.fail()
		return "", 0, err
	}
	vecs, err := callEmbed(ctx, s.e, []string{text})
	if err != nil || len(vecs) != 1 {
		s.fail()
		if err == nil {
			err = errEmbedShape
		}
		return "", 0, err
	}
	q, ok := normalize(vecs[0])
	if !ok {
		s.fail()
		return "", 0, errEmbedShape
	}
	tag, cos := bestCentroid(q, cents)
	return tag, cos, nil
}

func (s *embedScorer) coolingDown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.failedAt.IsZero() && s.now().Sub(s.failedAt) < embedCooldown
}

func (s *embedScorer) fail() {
	s.mu.Lock()
	s.failedAt = s.now()
	s.mu.Unlock()
}

// bestCentroid applies the cosine and margin gates; "" = abstain.
func bestCentroid(q []float32, cents []centroid) (Tag, float64) {
	var best, second float64
	var bestTag Tag
	for _, c := range cents {
		d := dot(q, c.vec)
		switch {
		case d > best:
			second, best, bestTag = best, d, c.tag
		case d > second:
			second = d
		}
	}
	if best < embedMinCosine || best-second < embedMinMargin {
		return "", best
	}
	return bestTag, best
}

// ensureCentroids builds the centroids once; a failure is not cached here
// (the cooldown in score throttles retries).
func (s *embedScorer) ensureCentroids(ctx context.Context) ([]centroid, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.centroids != nil {
		return s.centroids, nil
	}
	var texts []string
	var owner []Tag
	for _, u := range utterances {
		for _, t := range u.texts {
			texts = append(texts, t)
			owner = append(owner, u.tag)
		}
	}
	vecs, err := callEmbed(ctx, s.e, texts)
	if err != nil {
		return nil, err
	}
	if len(vecs) != len(texts) {
		return nil, errEmbedShape
	}
	cents, err := buildCentroids(owner, vecs)
	if err != nil {
		return nil, err
	}
	s.centroids = cents
	return cents, nil
}

func buildCentroids(owner []Tag, vecs [][]float32) ([]centroid, error) {
	sums := map[Tag][]float32{}
	var order []Tag
	for i, v := range vecs {
		n, ok := normalize(v)
		if !ok {
			return nil, errEmbedShape
		}
		t := owner[i]
		sum, seen := sums[t]
		if !seen {
			order = append(order, t)
			sum = make([]float32, len(n))
		}
		if len(sum) != len(n) {
			return nil, errEmbedShape
		}
		for j := range n {
			sum[j] += n[j]
		}
		sums[t] = sum
	}
	out := make([]centroid, 0, len(order))
	for _, t := range order {
		c, ok := normalize(sums[t])
		if !ok {
			return nil, errEmbedShape
		}
		out = append(out, centroid{tag: t, vec: c})
	}
	return out, nil
}

// callEmbed runs e.Embed in its own goroutine and abandons it when ctx ends,
// so an embedder that ignores its context cannot hold a search.
func callEmbed(ctx context.Context, e Embedder, texts []string) ([][]float32, error) {
	type out struct {
		v   [][]float32
		err error
	}
	ch := make(chan out, 1)
	go func() {
		v, err := e.Embed(ctx, texts)
		ch <- out{v, err}
	}()
	select {
	case o := <-ch:
		return o.v, o.err
	case <-ctx.Done():
		return nil, errEmbedTimeout
	}
}

func normalize(v []float32) ([]float32, bool) {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	if sum == 0 || math.IsNaN(sum) || math.IsInf(sum, 0) {
		return nil, false
	}
	n := float32(math.Sqrt(sum))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x / n
	}
	return out, true
}

func dot(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var s float64
	for i := range a {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}
