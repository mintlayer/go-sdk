// Copyright (c) 2026 Mintlayer Institutional FZCO
// Contact: hello@mintlayer.org
//
// Use of this source code is governed by an MIT license
// that can be found in the LICENSE file.

// Package indexer provides an HTTP REST client for the Mintlayer indexer
// (api-web-server, default mainnet port 3000). All endpoints are under /api/v2/.
package indexer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// HTTPError is returned when the server responds with a non-2xx status code.
// Message carries the server's "error" field (the JSON body is preserved in
// Body), and Kind classifies the well-known api-server v2 error responses —
// see ErrorKind and the ErrInvalidCursor / ErrInvalidNumItems / ErrTokenNotFound
// sentinels, which errors.Is matches against.
type HTTPError struct {
	StatusCode int
	Body       string
	// Message is the value of the server's {"error": ...} field, or the raw
	// body when the response is not that JSON shape.
	Message string
	// Kind classifies the response; ErrorKindOther when unrecognised.
	Kind ErrorKind
}

func (e *HTTPError) Error() string {
	body := e.Body
	if len(body) > 256 {
		runes := []rune(body)
		if len(runes) > 256 {
			runes = runes[:256]
		}
		body = string(runes) + "...(truncated)"
	}
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, body)
}

// Client is an HTTP REST client for the Mintlayer indexer (api-web-server).
type Client struct {
	apiBase          string
	httpClient       *http.Client
	maxResponseBytes int64
	requestTimeout   time.Duration
}

// DefaultMaxResponseBytes is the response size cap applied to every reply:
// a single hostile response must not be able to exhaust the embedding
// application's memory (this includes error bodies, which are read fully
// before classification).
const DefaultMaxResponseBytes = 64 << 20 // 64 MiB

// ErrResponseTooLarge is returned when a reply exceeds the client's response
// size cap (WithMaxResponseBytes). Note the exact-cap edge: a reply whose
// length is exactly the cap decodes normally for object/array shapes; a
// top-level scalar exactly cap bytes long is rejected (the decoder needs one
// trailing byte to finish). At the 64 MiB default this is theoretical.
var ErrResponseTooLarge = errors.New("indexer: response exceeds the size cap")

// boundedReader caps cumulative reads at remaining bytes, failing with
// errTooLarge once the cap is hit.
type boundedReader struct {
	r         io.Reader
	remaining int64
	exceeded  bool
}

func (b *boundedReader) Read(p []byte) (int, error) {
	if b.remaining <= 0 {
		b.exceeded = true
		return 0, errTooLarge
	}
	if int64(len(p)) > b.remaining {
		p = p[:b.remaining]
	}
	n, err := b.r.Read(p)
	b.remaining -= int64(n)
	return n, err
}

var errTooLarge = errors.New("response exceeds size cap")

// maxErrorBodyBytes caps how much of an error body is retained in
// HTTPError.Body (diagnosability without unbounded retention).
const maxErrorBodyBytes = 4096

// Option configures a Client.
type Option func(*Client)

// WithMaxResponseBytes caps how many bytes of any single reply the client
// will read; replies beyond the cap fail with ErrResponseTooLarge.
func WithMaxResponseBytes(n int64) Option {
	return func(c *Client) {
		if n <= 0 {
			// A non-positive cap would fail every call; fall back to the
			// default so a misconfiguration cannot cause a total outage.
			n = DefaultMaxResponseBytes
		}
		c.maxResponseBytes = n
	}
}

// WithRequestTimeout sets the deadline floor applied to every request whose
// context carries no deadline. Unlike the http.Client timeout it survives
// WithHTTPClient: a hung or slow-dribbling server can never stall a call
// longer than this (set 0 to disable the floor).
func WithRequestTimeout(d time.Duration) Option {
	return func(c *Client) {
		c.requestTimeout = d
	}
}

// DefaultRequestTimeout is the deadline floor applied to requests when the
// caller's context carries no deadline.
const DefaultRequestTimeout = 60 * time.Second

// WithHTTPClient replaces the default HTTP client.
func WithHTTPClient(hc *http.Client) Option {
	return func(c *Client) {
		c.httpClient = hc
	}
}

// WithTimeout sets a per-request timeout on the default HTTP client.
// Cannot be combined with WithHTTPClient — the last option applied wins.
func WithTimeout(d time.Duration) Option {
	return func(c *Client) {
		c.httpClient = &http.Client{Timeout: d}
	}
}

// New creates a Client targeting baseURL (e.g. "http://127.0.0.1:3000").
func New(baseURL string, opts ...Option) *Client {
	c := &Client{
		apiBase:          strings.TrimRight(baseURL, "/") + "/api/v2",
		httpClient:       &http.Client{Timeout: 30 * time.Second},
		maxResponseBytes: DefaultMaxResponseBytes,
		requestTimeout:   DefaultRequestTimeout,
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// get performs a GET request to apiBase+path with optional query parameters.
// The JSON response body is decoded into out (pass nil to discard the body).
func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	rawURL := c.apiBase + path
	if len(query) > 0 {
		rawURL += "?" + query.Encode()
	}

	// Deadline floor: every request is bounded even when the caller passed a
	// context without a deadline and the HTTP client has no timeout.
	if _, ok := ctx.Deadline(); !ok && c.requestTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.requestTimeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	br := &boundedReader{r: resp.Body, remaining: c.maxResponseBytes}

	// classify non-2xx responses once at the transport boundary so every
	// endpoint method (and the paginator) returns typed errors for free.
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(io.LimitReader(br, maxErrorBodyBytes))
		trimmed := strings.TrimSpace(string(body))
		message, kind := classifyError(resp.StatusCode, trimmed)
		return &HTTPError{StatusCode: resp.StatusCode, Body: trimmed, Message: message, Kind: kind}
	}

	if out != nil {
		if err := json.NewDecoder(br).Decode(out); err != nil {
			if br.exceeded {
				return ErrResponseTooLarge
			}
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}

// post performs a POST request to apiBase+path with a plain-text body.
// The JSON response body is decoded into out (pass nil to discard the body).
func (c *Client) post(ctx context.Context, path string, body string, out any) error {
	// Deadline floor: same contract as get.
	if _, ok := ctx.Deadline(); !ok && c.requestTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.requestTimeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.apiBase+path, strings.NewReader(body))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "text/plain")
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("http request: %w", err)
	}
	defer resp.Body.Close()

	br := &boundedReader{r: resp.Body, remaining: c.maxResponseBytes}

	if resp.StatusCode >= 400 {
		respBody, _ := io.ReadAll(io.LimitReader(br, maxErrorBodyBytes))
		trimmed := strings.TrimSpace(string(respBody))
		message, kind := classifyError(resp.StatusCode, trimmed)
		return &HTTPError{StatusCode: resp.StatusCode, Body: trimmed, Message: message, Kind: kind}
	}

	if out != nil {
		if err := json.NewDecoder(br).Decode(out); err != nil {
			if br.exceeded {
				return ErrResponseTooLarge
			}
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
