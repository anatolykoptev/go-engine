// Package queryclass classifies a search query into an answer Format, a small
// set of domain and intent Tags, a freshness flag and a language, and selects
// which sources serve it.
//
// It generalises text.DetectQueryDomain (single label, dev-only, substring
// matched) into whole-token matching in Russian and English, and lets each
// source declare the tags it Serves or Avoids (Descriptor) so routing lives
// beside the adapter instead of in a second table.
//
// Layers:
//
//  1. Rules (always): pure string work on whole tokens, no IO, a few
//     microseconds. The only layer on a hot path.
//  2. Embedding centroids (optional, WithEmbedder): scores the query against
//     per-tag utterance centroids through an injected Embedder. Shadow mode
//     only records disagreement with the rules; On mode fills in a domain tag
//     when the rules abstained. Any embedder error or timeout fails open to
//     the rules-only result.
//
// General is not a tag: a query nothing clears tau for gets an empty Tags
// slice, which callers treat as "default sources" (today's behaviour). Tags
// only ADD sources; only a descriptor's Avoids set removes one (see Select).
//
// The package imports no other go-engine package so that search, sources and
// every consumer can depend on it without a cycle.
package queryclass
