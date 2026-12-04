// Package gosearch provides an MCP client for go-search's MCP tools (raw_web_search, research).
// Communicates via MCP Streamable HTTP (JSON-RPC over SSE).
//
//nolint:goconst
package gosearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"github.com/anatolykoptev/go-engine/internal/safeurl"
)

const (
	maxResponseBytes = 2 * 1024 * 1024
	healthTimeout    = 3 * time.Second
)

// Client calls go-search MCP tools over HTTP.
type Client struct {
	baseURL string
	http    *http.Client
	token   string // bearer consumer key; empty = no Authorization header
	ok      atomic.Bool
	authLog atomic.Bool // set once the first 401/403 has been logged
}

// ErrUnauthorized is returned (wrapped) when go-search answers 401/403, i.e. the
// consumer key is missing, wrong or not scoped for the tool. It does not mark the
// client unavailable: one bad key must not silently disable go-search for the
// whole process, and the caller can errors.Is it to tell it from an outage.
var ErrUnauthorized = errors.New("go-search: unauthorized")

// Option configures a Client.
type Option func(*Client)

// WithToken makes the client send "Authorization: Bearer <token>" on every MCP
// call (go-search consumer key, required once go-search enforces MCP auth).
// An empty token sends no header. The token is never logged or put in errors.
func WithToken(token string) Option {
	return func(c *Client) { c.token = strings.TrimSpace(token) }
}

// Result is a single search result from go-search.
type Result struct {
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	Description string  `json:"description"`
	Score       float64 `json:"score"`
}

// NewClient creates a new go-search MCP client.
// If baseURL is empty, the client is disabled (Available returns false).
func NewClient(baseURL string, httpClient *http.Client, opts ...Option) *Client {
	c := &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    httpClient,
	}
	for _, o := range opts {
		o(c)
	}
	if baseURL == "" {
		return c
	}
	if httpClient == nil {
		c.http = &http.Client{Timeout: 30 * time.Second} //nolint:mnd
	}
	return c
}

// setMCPHeaders sets the JSON-RPC content negotiation headers and, when a token
// is configured, the bearer credential. Shared by every /mcp call.
func (c *Client) setMCPHeaders(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
}

// checkStatus maps a non-200 /mcp status to an error. 401/403 become
// ErrUnauthorized (logged once, availability untouched); anything else marks the
// client unavailable like a transport failure.
func (c *Client) checkStatus(status int, who string) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		if c.authLog.CompareAndSwap(false, true) {
			slog.Warn("go-search rejected the consumer key", slog.Int("status", status))
		}
		return fmt.Errorf("%s returned status %d: %w", who, status, ErrUnauthorized)
	default:
		c.ok.Store(false)
		return fmt.Errorf("%s returned status %d", who, status)
	}
}

// Available reports whether go-search was reachable at last health check.
func (c *Client) Available() bool {
	return c.baseURL != "" && c.ok.Load()
}

// CheckHealth probes the go-search /health endpoint and updates availability.
func (c *Client) CheckHealth(ctx context.Context) bool {
	if c.baseURL == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, healthTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/health", nil)
	if err != nil {
		c.ok.Store(false)
		return false
	}
	resp, err := c.http.Do(req) //nolint:gosec // baseURL is server config, not user input
	if err != nil {
		slog.Warn("go-search health check failed", slog.Any("error", safeurl.RedactErr(err)))
		c.ok.Store(false)
		return false
	}
	defer resp.Body.Close() //nolint:errcheck
	reachable := resp.StatusCode == http.StatusOK
	c.ok.Store(reachable)
	return reachable
}

// Search calls go-search's raw_web_search tool via MCP JSON-RPC.
// If includeMedia is true, the request asks raw_web_search to include media/social domains.
func (c *Client) Search(ctx context.Context, query, timeRange string, includeMedia ...bool) ([]Result, error) {
	opts := SearchOpts{}
	if len(includeMedia) > 0 && includeMedia[0] {
		opts.IncludeMedia = true
	}
	return c.SearchWithOpts(ctx, query, timeRange, opts)
}

// SearchOpts configures a SearchWithOpts call.
type SearchOpts struct {
	// Source routes the query through a go-search source profile
	// (e.g. "piternow" for Saint Petersburg regional media + KudaGo API).
	// Empty = default web search (unchanged behavior).
	Source string
	// IncludeMedia allows image/video/social domains in results.
	IncludeMedia bool
}

// SearchWithOpts calls go-search's raw_web_search tool with full option control.
// Unlike Search, it supports the source parameter for source-profile routing
// (e.g. source=<profile> merges a local events API with a media SERP).
func (c *Client) SearchWithOpts(ctx context.Context, query, timeRange string, opts SearchOpts) ([]Result, error) {
	if c.baseURL == "" {
		return nil, errors.New("go-search client not configured")
	}

	args := map[string]any{"query": query}
	if timeRange != "" {
		args["time_range"] = timeRange
	}
	if opts.Source != "" {
		args["source"] = opts.Source
	}
	if opts.IncludeMedia {
		args["include_media"] = true
	}

	rpcReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "raw_web_search",
			"arguments": args,
		},
	}

	body, err := json.Marshal(rpcReq)
	if err != nil {
		return nil, fmt.Errorf("marshal rpc request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/mcp", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	c.setMCPHeaders(req)

	resp, err := c.http.Do(req) //nolint:gosec // baseURL is server config, not user input
	if err != nil {
		c.ok.Store(false)
		return nil, fmt.Errorf("go-search request: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck

	if err := c.checkStatus(resp.StatusCode, "go-search"); err != nil {
		return nil, err
	}

	jsonData, err := extractSSEData(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("parse SSE response: %w", err)
	}

	return parseRPCResponse(jsonData)
}
